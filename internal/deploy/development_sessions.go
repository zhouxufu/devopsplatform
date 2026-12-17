package deploy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sessions are a private index over real changes. They never hold scripts,
// credentials, chat transcripts, or a second copy of delivery content.
type developmentNote struct {
	ApplicationScope string           `json:"application_scope,omitempty"`
	Findings         []sessionFinding `json:"findings,omitempty"`
	Ref              string           `json:"ref"`
	Revision         int64            `json:"revision"`
	Summary          string           `json:"summary"`
	SuggestedID      int64            `json:"suggested_work_item_id,omitempty"`
	Reason           string           `json:"reason,omitempty"`
}
type developmentSession struct {
	Ignored bool `json:"ignored,omitempty"`
	developmentNote
	UpdatedAt int64             `json:"updated_at"`
	Proofs    map[string]string `json:"finding_proofs,omitempty"`
	Entries   map[int64]string  `json:"entries"` // saved content digests
	LastIDs   []int64           `json:"last_change_ids,omitempty"`
	raw       string
}
type sessionChange struct {
	BranchIssue  string  `json:"branch_issue,omitempty"`
	SourceBranch string  `json:"source_branch,omitempty"`
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Kind         string  `json:"kind"`
	Service      string  `json:"service"`
	Status       string  `json:"status"`
	Linked       []int64 `json:"work_item_ids"`
	Fingerprint  string  `json:"fingerprint,omitempty"`
	Changed      bool    `json:"changed,omitempty"`
}
type sessionView struct {
	Ignored bool          `json:"ignored,omitempty"`
	Report  sessionReport `json:"report"`
	developmentNote
	UpdatedAt      int64           `json:"updated_at"`
	Changes        []sessionChange `json:"changes"`
	LastIDs        []int64         `json:"last_change_ids,omitempty"`
	SuggestedTitle string          `json:"suggested_title,omitempty"`
}

var developmentRef = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")

func sessionPrefix(actor string) string   { return "devsession:" + digestJSON(actor)[7:39] + ":" }
func sessionKey(actor, ref string) string { return sessionPrefix(actor) + digestJSON(ref)[7:] }

func (s *Store) sessionTarget(ctx context.Context, actor string, id int64) *WorkItem {
	w := s.GetWorkItem(id)
	if w == nil || (w.Kind != "bug" && w.Kind != "requirement") || w.Status == WorkItemClosed || w.ExternalStatus == "closed" || s.canReadResearchItem(ctx, actor, w) != nil {
		return nil
	}
	return w
}
func (s *Store) validateNote(ctx context.Context, actor string, n *developmentNote) error {
	if n == nil || !developmentRef.MatchString(n.Ref) || n.Revision < 0 {
		return fmt.Errorf("请提供会话标识和当前修订号")
	}
	n.Summary = strings.TrimSpace(n.Summary)
	n.Reason = strings.TrimSpace(n.Reason)
	if n.Summary == "" || len([]rune(n.Summary)) > 500 || len([]rune(n.Reason)) > 250 || deploymentSecretRE.MatchString(n.Summary+" "+n.Reason) {
		return fmt.Errorf("请填写脱敏的会话摘要（最多 500 字）和建议依据（最多 250 字）")
	}
	if n.SuggestedID < 0 || (n.SuggestedID > 0) != (n.Reason != "") || n.SuggestedID > 0 && s.sessionTarget(ctx, actor, n.SuggestedID) == nil {
		return fmt.Errorf("关联建议需要可访问的未关闭需求或 Bug 以及具体依据")
	}
	return nil
}

func loadDevelopmentSession(tx *deployTx, actor, ref string, revision int64) (*developmentSession, error) {
	var raw string
	err := tx.QueryRow("SELECT value FROM deploy_meta WHERE key=?", sessionKey(actor, ref)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) && revision == 0 {
		return &developmentSession{developmentNote: developmentNote{Ref: ref}, Entries: map[int64]string{}}, nil
	}
	var row developmentSession
	if err != nil || json.Unmarshal([]byte(raw), &row) != nil || row.Ref != ref || (revision >= 0 && row.Revision != revision) || row.Entries == nil {
		return nil, fmt.Errorf("会话已变更或不可用，请回读原会话，不要重复登记")
	}
	row.raw = raw
	return &row, nil
}
func (row *developmentSession) commit(tx *deployTx, actor string) error {
	row.Ignored = false // Surface new reports and associations, including resumed sessions.
	row.Revision++
	row.UpdatedAt = time.Now().Unix()
	return row.persist(tx, actor)
}

func (row *developmentSession) persist(tx *deployTx, actor string) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	key := sessionKey(actor, row.Ref)
	if row.raw == "" {
		if _, err = tx.Exec("INSERT INTO deploy_meta(key,value) VALUES(?,?)", key, string(raw)); err != nil {
			return fmt.Errorf("会话首次登记未确认，请回读原会话")
		}
		return nil
	}
	res, err := tx.Exec("UPDATE deploy_meta SET value=? WHERE key=? AND value=?", string(raw), key, row.raw)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrRunConflict
	}
	return nil
}

func sessionDraft(tx *deployTx, id int64) (Change, error) {
	c, err := scanChange(tx.QueryRow(changeSelect+" WHERE id=?", id))
	if err == nil {
		err = loadChangePayload(tx, &c)
	}
	return c, err
}

// Take locks before the first consistent read on MySQL. A read taken before
// waiting for another editor could otherwise see the old payload and links.
func lockSessionDrafts(tx *deployTx, actor string, ids []int64) error {
	slices.Sort(ids)
	for _, id := range ids {
		if _, err := tx.Exec("UPDATE changes SET updated_at=updated_at WHERE id=? AND owner=?", id, actor); err != nil {
			return err
		}
	}
	return nil
}

// A previous association, freeze, ownership transfer or manual edit stops adoption.
func (row *developmentSession) pendingDrafts(tx *deployTx, actor string, ids []int64) (map[int64]Change, error) {
	old := map[int64]Change{}
	for _, id := range ids {
		if id <= 0 || row.Entries[id] == "" || old[id].ID != 0 {
			return nil, fmt.Errorf("只能选择该会话内不重复的草稿")
		}
		c, err := sessionDraft(tx, id)
		if err != nil || c.Owner != actor || c.Status != ChangeDraft || c.DeliveryOwnership != nil || digestJSON(c) != row.Entries[id] {
			return nil, fmt.Errorf("变更 #%d 已调整，请核对原变更", id)
		}
		if err = checkTrackedDraftEdit(tx, c, &c, 0); err != nil {
			return nil, err
		}
		old[id] = c
	}
	return old, nil
}

func (row *developmentSession) record(tx *deployTx, actor string, n developmentNote, changes []Change) error {
	if n.ApplicationScope != "" && row.raw != "" && row.ApplicationScope != n.ApplicationScope {
		return fmt.Errorf("会话应用范围发生变化，请核对原记录")
	}
	if err := row.mergeFindings(tx, actor, n.Findings, changes); err != nil {
		return err
	}
	n.Findings = row.Findings
	row.developmentNote = n
	if len(changes) > 0 {
		row.LastIDs = nil
	}
	for _, change := range changes {
		c, err := sessionDraft(tx, change.ID)
		if err != nil {
			return err
		}
		row.Entries[c.ID] = digestJSON(c)
		row.LastIDs = append(row.LastIDs, c.ID)
	}
	if len(row.Entries) > 300 {
		return fmt.Errorf("单个会话最多登记 300 项变更")
	}
	return row.commit(tx, actor)
}

type draftConflict string

func (d draftConflict) Error() string { return string(d) }

type sessionCheck struct {
	ID          int64  `json:"id"`
	Fingerprint string `json:"fingerprint"`
}
type sessionAttachment struct {
	Ref        string         `json:"ref"`
	Revision   int64          `json:"revision"`
	WorkItemID int64          `json:"work_item_id"`
	IDs        []int64        `json:"change_ids"`
	Checks     []sessionCheck `json:"checks,omitempty"`
}
type sessionSkip struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}
type sessionReceipt struct {
	WorkItemID int64         `json:"work_item_id"`
	Revision   int64         `json:"revision"`
	IDs        []int64       `json:"change_ids"`
	Skipped    []sessionSkip `json:"skipped"`
}

// A submitted check describes one inspected draft, not a grant. Changes to
// another item or the session summary do not invalidate this association.
func (row *developmentSession) fingerprint(id int64, current string) string {
	return digestJSON([]any{row.Ref, id, row.Entries[id], current, row.SuggestedID, row.Reason})
}
func (row *developmentSession) checkedDrafts(tx *deployTx, actor string, a sessionAttachment, out *sessionReceipt) (map[int64]Change, error) {
	if a.Checks == nil {
		if row.Revision != a.Revision {
			return nil, ErrRunConflict
		}
		out.IDs = a.IDs
		return row.pendingDrafts(tx, actor, a.IDs)
	}
	if len(a.Checks) != len(a.IDs) || a.Revision > row.Revision {
		return nil, fmt.Errorf("请核对会话修订及所选草稿摘要")
	}
	expected := map[int64]string{}
	for _, check := range a.Checks {
		if check.Fingerprint == "" || expected[check.ID] != "" {
			return nil, fmt.Errorf("草稿摘要缺失或重复")
		}
		expected[check.ID] = check.Fingerprint
	}
	drafts := map[int64]Change{}
	for _, id := range a.IDs {
		mark := expected[id]
		if id <= 0 || mark == "" || row.Entries[id] == "" {
			return nil, fmt.Errorf("所选编号与会话草稿不匹配")
		}
		delete(expected, id)
		c, err := sessionDraft(tx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		var reason string
		switch {
		case err != nil || c.Owner != actor || c.Status != ChangeDraft || c.DeliveryOwnership != nil:
			reason = "已不属于本人可关联的草稿"
		case row.fingerprint(id, digestJSON(c)) != mark:
			reason = "内容或建议已变化，请重新核对"
		default:
			if err = checkTrackedDraftEdit(tx, c, &c, 0); err != nil {
				var conflict draftConflict
				if !errors.As(err, &conflict) {
					return nil, err
				}
				reason = conflict.Error()
			}
		}
		if reason != "" {
			out.Skipped = append(out.Skipped, sessionSkip{ID: id, Reason: reason})
			continue
		}
		drafts[id] = c
		out.IDs = append(out.IDs, id)
	}
	return drafts, nil
}

func (s *Store) attachSession(ctx context.Context, actor string, a sessionAttachment) (*sessionReceipt, error) {
	if !developmentRef.MatchString(a.Ref) || a.Revision <= 0 || len(a.IDs) == 0 || len(a.IDs) > 100 || a.WorkItemID <= 0 || s.sessionTarget(ctx, actor, a.WorkItemID) == nil {
		return nil, fmt.Errorf("请选择本人会话中的 1–100 个草稿和有效工作项")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	q := "SELECT status,COALESCE(external_status,'') FROM work_items WHERE id=?"
	if s.db.dialect == "mysql" {
		q += " FOR UPDATE"
	}
	var status, external string
	if tx.QueryRow(q, a.WorkItemID).Scan(&status, &external) != nil || status == WorkItemClosed || external == "closed" {
		return nil, fmt.Errorf("工作项已关闭或不可用")
	}
	if err := lockSessionDrafts(tx, actor, a.IDs); err != nil {
		return nil, err
	}

	row, err := loadDevelopmentSession(tx, actor, a.Ref, -1)
	if err != nil {
		return nil, err
	}
	result := &sessionReceipt{WorkItemID: a.WorkItemID, Revision: row.Revision, IDs: []int64{}, Skipped: []sessionSkip{}}
	drafts, err := row.checkedDrafts(tx, actor, a, result)
	if err != nil {
		return nil, err
	}
	if len(result.IDs) == 0 {
		return result, nil
	}
	if err = recordResearchRelation(tx, a.WorkItemID, actor, "participant"); err != nil {
		return nil, err
	}
	for _, id := range result.IDs {
		if _, err = tx.Exec("INSERT INTO work_item_changes(work_item_id,change_id) VALUES(?,?)", a.WorkItemID, id); err != nil {
			return nil, err
		}
		c := drafts[id]
		data, _ := json.Marshal(map[string]any{"change_id": id, "kind": c.Kind, "title": c.Title, "status": c.Status})
		if _, err = tx.Exec("INSERT INTO research_activity(work_item_id,actor,kind,content,created_at) VALUES(?,?,?,?,?)", a.WorkItemID, actor, "change-updated", string(data), time.Now().Unix()); err != nil {
			return nil, err
		}
	}
	if err = row.commit(tx, actor); err != nil {
		return nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	result.Revision = row.Revision
	return result, nil
}

// Associations are read from the canonical relation, including changes
// linked through the regular change editor after the original save.
func (s *Store) sessionView(ctx context.Context, actor string, row developmentSession) (sessionView, error) {
	v := sessionView{developmentNote: row.developmentNote, UpdatedAt: row.UpdatedAt, LastIDs: row.LastIDs, Changes: []sessionChange{}}
	if v.SuggestedID > 0 {
		if item := s.sessionTarget(ctx, actor, v.SuggestedID); item != nil {
			v.SuggestedTitle = item.Title
		} else {
			v.SuggestedID = 0
			v.Reason = ""
		}
	}
	proofs := map[int64]string{}
	if len(row.Entries) == 0 {
		v.summarize(proofs, row.Proofs)
		return v, nil
	}
	ids := make([]any, 0, len(row.Entries))
	for id := range row.Entries {
		ids = append(ids, id)
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := s.db.Query(`SELECT c.id,c.kind,c.title,COALESCE(c.service,''),COALESCE(c.reference,''),COALESCE(c.summary,''),c.risk_level,COALESCE(c.rollback_plan,''),c.status,COALESCE(c.owner,''),c.created_at,c.updated_at,
 w.work_item_id, p.document
 FROM changes c LEFT JOIN work_item_changes w ON w.change_id=c.id
 LEFT JOIN change_payloads p ON p.change_id=c.id
 WHERE c.id IN (`+marks+") ORDER BY c.id,w.work_item_id", ids...)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Change
		var wid sql.NullInt64
		var doc sql.NullString
		if err = rows.Scan(&c.ID, &c.Kind, &c.Title, &c.Service, &c.Reference, &c.Summary, &c.RiskLevel, &c.RollbackPlan, &c.Status, &c.Owner, &c.CreatedAt, &c.UpdatedAt, &wid, &doc); err != nil {
			return v, err
		}
		if c.Owner != actor {
			continue
		}
		if len(v.Changes) == 0 || v.Changes[len(v.Changes)-1].ID != c.ID {
			item := sessionChange{ID: c.ID, Title: c.Title, Kind: c.Kind, Service: c.Service, Status: c.Status, Linked: []int64{}}
			if c.Kind == "code" && validPreparationBranch(c.Reference) && !deploymentSecretRE.MatchString(c.Reference) {
				item.SourceBranch = c.Reference
			}
			if doc.Valid {
				if err = decodeChangePayload(doc.String, &c); err != nil {
					return v, err
				}
			}
			proofs[c.ID] = deliveryWorkProof(c)
			if !wid.Valid && c.Status == ChangeDraft {
				current := digestJSON(c)
				item.Changed = row.Entries[c.ID] != current
				item.Fingerprint = row.fingerprint(c.ID, current)
			}
			v.Changes = append(v.Changes, item)
		}
		if wid.Valid {
			last := &v.Changes[len(v.Changes)-1]
			last.Linked = append(last.Linked, wid.Int64)
		}
	}
	v.summarize(proofs, row.Proofs)
	return v, rows.Err()
}

type sessionFilter struct {
	Ignored    bool
	Ref        string
	WorkItemID int64
	Offset     int
	Pending    bool
	Query      string
}

func (s *Store) listSessions(ctx context.Context, actor string, f sessionFilter) (map[string]any, error) {
	ref, offset := f.Ref, f.Offset
	filtered := f.Pending || f.WorkItemID > 0
	search := strings.ToLower(strings.TrimSpace(f.Query))
	if len(search) > 512 || f.WorkItemID < 0 || f.Pending && f.WorkItemID > 0 {
		return nil, fmt.Errorf("查询范围无效")
	}
	// Filter before pagination. An existing draft may also be linked from the normal editor.
	matching := map[int64]bool{}
	if filtered {
		query := "SELECT id FROM changes c WHERE c.owner=? AND c.status='draft' AND NOT EXISTS(SELECT 1 FROM work_item_changes w WHERE w.change_id=c.id)"
		args := []any{actor}
		if f.WorkItemID > 0 {
			w := s.GetWorkItem(f.WorkItemID)
			if w == nil || s.canReadResearchItem(ctx, actor, w) != nil {
				return nil, fmt.Errorf("工作项不可用")
			}
			query = "SELECT c.id FROM changes c JOIN work_item_changes w ON c.id=w.change_id WHERE c.owner=? AND w.work_item_id=?"
			args = append(args, f.WorkItemID)
		}
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			matching[id] = true
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	q := "SELECT value FROM deploy_meta WHERE key LIKE ?"
	arg := sessionPrefix(actor) + "%"
	if ref != "" {
		q = "SELECT value FROM deploy_meta WHERE key=?"
		arg = sessionKey(actor, ref)
	}
	rows, err := s.db.Query(q, arg)
	if err != nil {
		return nil, err
	}
	var all []developmentSession
	for rows.Next() {
		var raw string
		var row developmentSession
		if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &row) != nil {
			rows.Close()
			return nil, fmt.Errorf("会话读取失败")
		}
		// Keep exact Agent readbacks and work item evidence independent of the personal list.
		if ref == "" && f.WorkItemID == 0 && row.Ignored != f.Ignored {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(row.Ref+" "+row.Summary), search) {
			continue
		}
		if filtered {
			row.LastIDs = nil
			showUnbound := f.Pending
			row.Findings = slices.DeleteFunc(row.Findings, func(f sessionFinding) bool {
				return !matching[f.ChangeID] && !(f.ChangeID == 0 && showUnbound)
			})
			if f.WorkItemID > 0 {
				row.SuggestedID = 0
				row.Reason = ""
			}
			for id := range row.Entries {
				if !matching[id] {
					delete(row.Entries, id)
				}
			}
			if len(row.Entries) == 0 && !(f.Pending && slices.ContainsFunc(row.Findings, func(h sessionFinding) bool {
				return h.ChangeID == 0 && (h.State == "needed" || h.State == "review" || needsSchemaReview(h))
			})) {
				continue
			}
		}
		all = append(all, row)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].UpdatedAt == all[j].UpdatedAt {
			return all[i].Ref < all[j].Ref
		}
		return all[i].UpdatedAt > all[j].UpdatedAt
	})
	items := []sessionView{}
	var branches developmentBranches
	for _, row := range all[min(offset, len(all)):min(offset+20, len(all))] {
		v, err := s.sessionView(ctx, actor, row)
		if err != nil {
			return nil, err
		}
		v.Ignored = row.Ignored
		for i, c := range v.Changes {
			if c.Kind != "code" {
				continue
			}
			if branches == nil {
				branches, err = s.developmentBranches()
				if err != nil {
					return nil, err
				}
			}
			v.Changes[i].BranchIssue = branches.issue(c.Service, c.SourceBranch)
		}
		items = append(items, v)
	}
	return map[string]any{"items": items, "total": len(all), "has_more": offset+len(items) < len(all)}, nil
}

// Only change visibility. The content revision and timestamp belong to the Agent.
func (s *Store) setSessionIgnored(actor, ref string, revision int64, ignored bool) error {
	if !developmentRef.MatchString(ref) || revision < 1 {
		return fmt.Errorf("请指定已有会话和修订号")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, err := loadDevelopmentSession(tx, actor, ref, revision)
	if err != nil {
		return err
	}
	if row.Ignored != ignored {
		row.Ignored = ignored
		if err = row.persist(tx, actor); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func registerDevelopmentSessions(mux *http.ServeMux, s *Store) {
	handle := func(path string, fn func(*http.Request, string) (any, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			actor := deliveryActor(r)
			if actor == "local" {
				deliveryWriteError(w, 403, "请使用已登录的本人账号")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			result, err := fn(r, actor)
			if err != nil {
				deliveryWriteError(w, 409, err)
				return
			}
			deliveryJSON(w, result)
		})
	}
	handle("GET /api/work-loops/sessions", func(r *http.Request, actor string) (any, error) {
		offset, err := strconv.ParseUint("0"+r.URL.Query().Get("offset"), 10, 30)
		if err != nil {
			return nil, fmt.Errorf("无效的分页位置")
		}
		q := r.URL.Query()
		var wid int64
		if q.Has("work_item_id") {
			wid, err = strconv.ParseInt(q.Get("work_item_id"), 10, 64)
			if err != nil || wid < 1 {
				return nil, fmt.Errorf("请选择有效工作项")
			}
		}
		return s.listSessions(r.Context(), actor, sessionFilter{Ref: q.Get("ref"), Offset: int(offset), Pending: q.Get("pending") == "true", WorkItemID: wid, Query: q.Get("q"), Ignored: q.Get("ignored") == "true"})
	})
	handle("POST /api/work-loops/sessions/visibility", func(r *http.Request, actor string) (any, error) {
		var req struct {
			Ref      string `json:"ref"`
			Revision int64  `json:"revision"`
			Ignored  *bool  `json:"ignored"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil || req.Ignored == nil {
			return nil, fmt.Errorf("请明确忽略或恢复会话")
		}
		if err := s.setSessionIgnored(actor, req.Ref, req.Revision, *req.Ignored); err != nil {
			return nil, err
		}
		return req, nil
	})
	handle("POST /api/work-loops/sessions/attach", func(r *http.Request, actor string) (any, error) {
		var a sessionAttachment
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&a) != nil {
			return nil, fmt.Errorf("关联参数无效")
		}
		return s.attachSession(r.Context(), actor, a)
	})
	handle("POST /api/work-loops/sessions", func(r *http.Request, actor string) (any, error) {
		var req struct {
			Session *developmentNote  `json:"session"`
			Content *WorkDeliverySave `json:"content"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil {
			return nil, fmt.Errorf("会话登记格式无效")
		}
		if err := s.validateNote(r.Context(), actor, req.Session); err != nil {
			return nil, err
		}
		c := req.Content
		if c == nil {
			c = &WorkDeliverySave{}
		} else if len(c.Changes) == 0 || c.MarkReady || len(c.AlsoWorkItemIDs) > 0 || len(c.ReadyDigests) > 0 {
			return nil, fmt.Errorf("只允许登记独立草稿")
		}
		for _, item := range c.Changes {
			if item.Service == "" || item.DeliveryOwnership != nil || item.Kind == "data-sync" || item.SQL != nil && item.SQL.DataSync != nil || item.Nacos != nil && item.Nacos.Restore != nil || len(item.Prerequisites) != 0 {
				return nil, fmt.Errorf("请明确应用，独立草稿暂不修改归属、依赖、恢复或同步计划")
			}
		}
		raw, _ := json.Marshal(c.Changes)
		if strings.Contains(string(raw), "[REDACTED]") {
			return nil, fmt.Errorf("请核对脱敏占位后保存")
		}
		c.session = req.Session
		if err := s.SaveWorkDelivery(0, c, actor, false); err != nil {
			return nil, err
		}
		ids := []int64{}
		for _, change := range c.Changes {
			ids = append(ids, change.ID)
		}
		return map[string]any{"session_revision": req.Session.Revision + 1, "draft_receipt": map[string]any{"change_ids": ids}}, nil
	})
}
