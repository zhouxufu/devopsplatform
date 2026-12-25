package deploy

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"logplatform/pkg/deliverycontext"
)

// A binding changes only a reference. The server copies the full original row,
// even when the caller read a compact index without its text or graph edges.
type designBinding struct {
	Step       string `json:"step,omitempty"`
	ChangeID   int64  `json:"change_id,omitempty"`
	Item       string `json:"item,omitempty"`
	ScenarioID int64  `json:"scenario_id,omitempty"`
}

func (s *Store) bindingRows(tx *deployTx, doc *workDesign, actor string, bindings []designBinding) ([]designItem, error) {
	if len(bindings) > 600 {
		return nil, fmt.Errorf("单次最多关联 600 项")
	}
	index := map[string]designItem{}
	changes := map[string][]designItem{}
	for _, item := range doc.Items {
		index[item.ID] = item
		if item.Kind == "change" {
			changes[item.Ref] = append(changes[item.Ref], item)
		}
	}
	owners := directStepOwners(doc.Items)
	var rows []designItem
	for _, b := range bindings {
		switch {
		case b.ChangeID > 0 && b.Item == "" && b.ScenarioID == 0 && index[b.Step].Kind == "step":
			var found int
			err := tx.QueryRow("SELECT 1 FROM changes WHERE id=? AND id IN (SELECT change_id FROM work_item_changes WHERE work_item_id=?) AND "+deliveryChangeOnly, b.ChangeID, doc.Work).Scan(&found)
			if err != nil {
				return nil, fmt.Errorf("变更 #%d 未关联当前工作项或不可核实", b.ChangeID)
			}
			ref := fmt.Sprintf("change:%d", b.ChangeID)
			item := designItem{Kind: "change", Ref: ref, ID: fmt.Sprintf("change_%d", b.ChangeID), Title: fmt.Sprintf("变更 #%d", b.ChangeID)}
			if existing := changes[ref]; len(existing) > 0 {
				owner := existing[0].Step
				if owner == "" {
					owner = owners[existing[0].ID]
				}
				if len(existing) != 1 || owner != "" && owner != b.Step {
					return nil, fmt.Errorf("变更 #%d 已存在其他步骤关联，请核对原条目", b.ChangeID)
				}
				item = existing[0]
			} else if _, exists := index[item.ID]; exists {
				return nil, fmt.Errorf("条目 %s 已占用，请核对原设计", item.ID)
			}
			item.Step = b.Step
			rows = append(rows, item)
		case b.ScenarioID > 0 && b.Step == "" && b.ChangeID == 0 && index[b.Item].Kind == "test":
			item := index[b.Item]
			ref := fmt.Sprintf("scenario:%d", b.ScenarioID)
			if item.Ref != "" && item.Ref != ref {
				return nil, fmt.Errorf("请核对 %s 已绑定的场景", item.ID)
			}
			var encrypted string
			err := tx.QueryRow(`SELECT c.document FROM api_test_cases c LEFT JOIN api_test_case_access a ON a.case_id=c.id WHERE c.application_id='' AND c.id=? AND c.deleted=0 AND (c.owner=? OR a.visibility='team')`, b.ScenarioID, actor).Scan(&encrypted)
			if err != nil {
				return nil, fmt.Errorf("场景不可用或无权读取")
			}
			raw, err := s.decryptSecret(encrypted)
			var scenario apiTestCase
			if err != nil || json.Unmarshal([]byte(raw), &scenario) != nil || scenario.Scope != "scenario" || scenario.DocumentOrigin != nil && scenario.DocumentOrigin.WorkItemID > 0 && scenario.DocumentOrigin.WorkItemID != doc.Work {
				return nil, fmt.Errorf("场景与当前工作项不匹配")
			}
			item.Ref = ref
			rows = append(rows, item)
		default:
			return nil, fmt.Errorf("请提供有效步骤和变更编号，或已有测试条目和场景编号")
		}
	}
	return rows, nil
}

// Application affinity supplies suggestions only. Explicit step ownership and
// direct step-to-change references determine actual coverage.
func bindingOptions(doc *workDesign, p *deliverycontext.DesignProgress) {
	if len(p.UnmappedChanges) == 0 {
		return
	}
	byID := map[string]designItem{}
	for _, item := range doc.Items {
		byID[item.ID] = item
	}
	candidates := map[string][]string{}
	for _, step := range p.Steps {
		services := map[string]bool{}
		add := func(item designItem) {
			if item.Kind == "app" && item.Ref != "" {
				services[item.Ref] = true
			}
			if parts := strings.SplitN(item.Ref, ":", 5); item.Kind == "api" && len(parts) == 5 && parts[0] == "api" {
				services[parts[1]] = true
			}
		}
		for _, id := range step.Items {
			item := byID[id]
			add(item)
			add(byID[item.From])
			add(byID[item.To])
			for _, key := range item.Related {
				add(byID[key])
			}
		}
		for service := range services {
			candidates[service] = append(candidates[service], step.ID)
		}
	}
	for _, change := range doc.Links.inventory {
		if !slices.Contains(p.UnmappedChanges, change.Ref) {
			continue
		}
		p.ChangeOptions = append(p.ChangeOptions, deliverycontext.DesignChangeOption{Ref: change.Ref, Service: change.Service, Kind: change.Kind, Title: change.Title, Steps: candidates[change.Service]})
	}
}
