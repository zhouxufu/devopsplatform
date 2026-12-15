package deploy

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Findings are hints from the developer's private inventory. A batch index
// binds a hint to a real draft inside the same transaction as the save.
type sessionFinding struct {
	Key        string `json:"key"`
	ScanID     string `json:"scan_id,omitempty"`
	Kind       string `json:"kind"`
	Service    string `json:"service,omitempty"`
	Label      string `json:"label"`
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
	DraftIndex int    `json:"draft_index,omitempty"`
	ChangeID   int64  `json:"change_id,omitempty"`
}

type sessionReport struct {
	Applications []string       `json:"applications"`
	Counts       map[string]int `json:"counts"`
	Unassigned   int            `json:"unassigned"`
	Missing      int            `json:"missing"`
	Review       int            `json:"review"`
	Registered   int            `json:"registered"`
	Excluded     int            `json:"excluded"`
}

// An opaque scan marker is only for matching local observations to receipts.
// The server still verifies each change and computes the proof independently.
var scanMarker = regexp.MustCompile("^[a-f0-9]{32}$")

func (row *developmentSession) mergeFindings(tx *deployTx, actor string, updates []sessionFinding, changes []Change) error {
	if len(updates) > 100 {
		return fmt.Errorf("一次最多登记 100 条线索")
	}
	positions := map[string]int{}
	for i, f := range row.Findings {
		positions[f.Key] = i
	}
	seen := map[string]bool{}
	if row.Proofs == nil {
		row.Proofs = map[string]string{}
	}
	for _, f := range updates {
		if f.ScanID != "" && !scanMarker.MatchString(f.ScanID) {
			return fmt.Errorf("扫描标识须为 32 位小写十六进制随机值")
		}
		f.Label = strings.TrimSpace(f.Label)
		f.Reason = strings.TrimSpace(f.Reason)
		if !developmentRef.MatchString(f.Key) || seen[f.Key] || f.Label == "" || len([]rune(f.Label)) > 100 || len([]rune(f.Reason)) > 160 || len(f.Service) > 128 || strings.ContainsAny(f.Label+f.Reason+f.Service, "\r\n") || deploymentSecretRE.MatchString(strings.Join([]string{f.Key, f.Label, f.Reason, f.Service}, " ")) {
			return fmt.Errorf("线索标识须唯一，请使用脱敏的简短标题和依据")
		}
		seen[f.Key] = true
		switch f.Kind {
		case "code", "mysql", "nacos", "redis", xxlJobKind, "manual", "artifact", "api":
		default:
			return fmt.Errorf("不支持的线索类型")
		}
		i, ok := positions[f.Key]
		var old sessionFinding
		if ok {
			old = row.Findings[i]
			if old.Kind != f.Kind || old.Service != "" && old.Service != f.Service {
				return fmt.Errorf("线索应用或类型变化，请使用独立标识")
			}
		}
		switch f.State {
		case "registered":
			if f.Service == "" || f.DraftIndex < 0 || f.DraftIndex > len(changes) || f.ChangeID < 0 || (f.ChangeID > 0) == (f.DraftIndex > 0) {
				return fmt.Errorf("已登记线索必须指向本批序号或原变更编号")
			}
			if f.DraftIndex > 0 {
				f.ChangeID = changes[f.DraftIndex-1].ID
				f.DraftIndex = 0
			} else if row.Entries[f.ChangeID] == "" {
				return fmt.Errorf("只能核对本会话原变更")
			}
			if old.ChangeID > 0 && old.ChangeID != f.ChangeID {
				return fmt.Errorf("该线索已登记为 #%d，请回读原变更，勿重复补录", old.ChangeID)
			}
			c, err := sessionDraft(tx, f.ChangeID)
			if err != nil || c.Owner != actor || c.Service != f.Service || c.Kind != f.Kind || c.Status == "archived" {
				return fmt.Errorf("线索与本人当前变更不匹配")
			}
			row.Proofs[f.Key] = deliveryWorkProof(c)
		case "needed", "review", "excluded", "withdrawn":
			if f.DraftIndex != 0 || f.ChangeID != 0 || f.Reason == "" {
				return fmt.Errorf("未登记、待核对或排除线索须提供依据，不可指定草稿")
			}
			// Keep the historical link for a withdrawn or revised finding. Removing
			// a hint must never silently retire a change from a release scope.
			f.ChangeID = old.ChangeID
			delete(row.Proofs, f.Key)
		default:
			return fmt.Errorf("线索状态无效")
		}
		if ok {
			row.Findings[i] = f
		} else {
			row.Findings = append(row.Findings, f)
		}
	}
	if len(row.Findings) > 500 {
		return fmt.Errorf("单个会话最多保留 500 条线索")
	}
	return nil
}

func (v *sessionView) summarize(proofs map[int64]string, original map[string]string) {
	r := sessionReport{Applications: []string{}, Counts: map[string]int{}}
	current := map[int64]bool{}
	for _, c := range v.Changes {
		if c.Status == "archived" {
			continue
		}
		current[c.ID] = true
		if c.Service != "" && !slices.Contains(r.Applications, c.Service) {
			r.Applications = append(r.Applications, c.Service)
		}
		r.Counts[c.Kind]++
		if len(c.Linked) == 0 && c.Status == ChangeDraft {
			r.Unassigned++
		}
	}
	slices.Sort(r.Applications)
	v.Findings = slices.Clone(v.Findings)
	for i := range v.Findings {
		f := &v.Findings[i]
		if f.State == "registered" && (!current[f.ChangeID] || original[f.Key] == "" || original[f.Key] != proofs[f.ChangeID]) {
			f.State = "review"
			f.Reason = "原变更已修改或不可用，请核对当前内容"
		}
		if (f.State == "excluded" || f.State == "withdrawn") && current[f.ChangeID] {
			f.State = "review"
			f.Reason = "线索已撤回或排除，原变更仍在清单中，请核对交付范围"
		}
		switch f.State {
		case "registered":
			r.Registered++
		case "needed":
			r.Missing++
		case "review":
			r.Review++
		default:
			r.Excluded++
		}
	}
	v.Report = r
}
