package deploy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type handoffSelection struct {
	Snapshot  int64   `json:"snapshot_id"`
	Operation string  `json:"id"`
	Note      *string `json:"note,omitempty"`
}
type handoffSyncRequest struct {
	Work         int64              `json:"work_item_id"`
	ID           int64              `json:"handoff_id,omitempty"`
	Revision     int64              `json:"base_revision,omitempty"`
	Env          string             `json:"environment"`
	Service      string             `json:"service,omitempty"`
	Title        string             `json:"title,omitempty"`
	SelectedOnly bool               `json:"selected_only,omitempty"`
	Items        []handoffSelection `json:"items,omitempty"`
	Digest       string             `json:"expected_digest,omitempty"`
}
type handoffPlan struct {
	Handoff  apiHandoff    `json:"handoff"`
	State    string        `json:"state"`
	Added    int           `json:"added"`
	Updated  int           `json:"updated"`
	Retained int           `json:"retained"`
	Removed  []handoffItem `json:"removed_in_source,omitempty"`
	Digest   string        `json:"digest,omitempty"`
	Unbound  []string      `json:"unbound_design_items,omitempty"`
	lastID   int64
}

func registerHandoffSync(mux *http.ServeMux, s *Store, path string) {
	for _, mode := range []string{"preview", "sync"} {
		mux.HandleFunc("POST "+path+"/"+mode, func(w http.ResponseWriter, r *http.Request) {
			var in handoffSyncRequest
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Work <= 0 || strings.TrimSpace(in.Env) == "" || in.ID < 0 || in.Revision < 0 || in.Revision > 0 && in.ID == 0 || len(in.Items) > 200 || in.SelectedOnly && len(in.Items) == 0 {
				deliveryWriteError(w, 400, "请核对工作项、环境、清单编号及接口选择")
				return
			}
			actor := deliveryActor(r)
			item := s.GetWorkItem(in.Work)
			if actor == "local" || s.canReadResearchItem(r.Context(), actor, item) != nil {
				deliveryWriteError(w, 403, "工作项不存在或无权访问")
				return
			}
			p, err := s.planHandoff(r.Context(), actor, item.Title, in)
			if err != nil {
				deliveryWriteError(w, 400, err)
				return
			}
			p.Digest = digestJSON([]any{actor, p.lastID, p})
			if mode == "preview" {
				deliveryJSON(w, p)
				return
			}
			if in.Digest != p.Digest || (p.State != "create" && p.State != "update") {
				deliveryWriteError(w, 409, "清单或来源已变化，请重新预览")
				return
			}
			s.persistHandoff(w, r, actor, p.Handoff, &p.lastID)
		})
	}
}

// Automatic targeting is limited to a unique list owned by the caller in this
// work item and environment. Mixed lists remain available in the page editor.
func (s *Store) handoffTarget(ctx context.Context, actor string, in handoffSyncRequest) (apiHandoff, int64, error) {
	var target apiHandoff
	q := "SELECT id,revision,title,document FROM api_handoffs WHERE owner=? AND work_item_id=?"
	args := []any{actor, in.Work}
	if in.ID > 0 {
		q += " AND id=?"
		args = append(args, in.ID)
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY id DESC", args...)
	if err != nil {
		return target, 0, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		var h apiHandoff
		var raw string
		if err := rows.Scan(&h.ID, &h.Revision, &h.Title, &raw); err != nil {
			return target, 0, err
		}
		if last == 0 {
			last = h.ID
		}
		if json.Unmarshal([]byte(raw), &h.Items) != nil || len(h.Items) == 0 {
			return target, 0, fmt.Errorf("清单读取失败")
		}
		if !slices.ContainsFunc(h.Items, func(i handoffItem) bool { return i.Environment == in.Env }) {
			continue
		}
		if slices.ContainsFunc(h.Items, func(i handoffItem) bool {
			return i.Environment != in.Env || in.Service != "" && i.Service != in.Service
		}) {
			return target, 0, fmt.Errorf("已有清单跨应用或环境，请核对整份清单范围")
		}
		if target.ID != 0 {
			return target, 0, fmt.Errorf("有多份本人清单，请按 handoff_id 指定")
		}
		target = h
	}
	if err := rows.Err(); err != nil {
		return target, 0, err
	}
	if in.ID != 0 && target.ID == 0 {
		return target, 0, fmt.Errorf("未找到本人在该工作项和环境的清单")
	}
	if in.Revision > 0 && in.Revision != target.Revision {
		return target, 0, fmt.Errorf("清单版本已变化，请回读")
	}
	return target, last, nil
}

type handoffKey struct{ service, environment, protocol, operation string }

func (i handoffItem) key() handoffKey {
	return handoffKey{i.Service, i.Environment, i.Protocol, i.Operation}
}

type handoffSource struct {
	item    handoffItem
	removed bool
	note    *string
}

func (s *Store) handoffSources(ctx context.Context, in handoffSyncRequest, plan *handoffPlan) ([]handoffSource, error) {
	var out []handoffSource
	index := map[handoffKey]int{}
	add := func(v handoffSource, explicit bool) error {
		k := v.item.key()
		if i, ok := index[k]; ok {
			old := out[i]
			if explicit && (old.item.Snapshot > v.item.Snapshot || old.removed && old.item.Snapshot == v.item.Snapshot) {
				return fmt.Errorf("选中接口与工作项快照冲突")
			}
			if v.item.Snapshot > old.item.Snapshot || explicit || v.item.Snapshot == old.item.Snapshot && v.removed {
				out[i] = v
			}
			return nil
		}
		if len(out) >= 400 {
			return fmt.Errorf("候选过多，请缩小应用或选择明确接口")
		}
		index[k] = len(out)
		out = append(out, v)
		return nil
	}
	// Only revisions attributed to this work item qualify. Field events also
	// reference their operation. Removing a field does not remove the operation.
	if !in.SelectedOnly {
		q := "SELECT v.id,v.service,COALESCE(p.protocol,'http'),e.document FROM api_document_work_item_events e JOIN api_document_versions v ON v.id=e.snapshot_id JOIN services s ON s.application_id=v.application_id AND s.name=v.service LEFT JOIN api_document_protocols p ON p.snapshot_id=v.id WHERE e.work_item_id=? AND v.environment=?"
		args := []any{in.Work, in.Env}
		if in.Service != "" {
			q += " AND v.service=?"
			args = append(args, in.Service)
		}
		rows, err := s.db.QueryContext(ctx, q+" ORDER BY v.id DESC", args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var v handoffItem
			var raw string
			v.Environment = in.Env
			var events []struct {
				Operation string `json:"operation"`
				Kind      string `json:"entity_kind"`
				Change    string `json:"change"`
			}
			if rows.Scan(&v.Snapshot, &v.Service, &v.Protocol, &raw) != nil || json.Unmarshal([]byte(raw), &events) != nil {
				return nil, fmt.Errorf("接口变更记录无效")
			}
			for _, event := range events {
				if event.Operation == "" {
					continue
				}
				v.Operation = event.Operation
				if err := add(handoffSource{item: v, removed: event.Kind == "operation" && event.Change == "removed"}, false); err != nil {
					return nil, err
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	resolve := func(id int64, op, service string) (handoffItem, error) {
		v := handoffItem{Snapshot: id, Operation: op, Environment: in.Env}
		if id <= 0 || op == "" || s.db.QueryRowContext(ctx, "SELECT v.service,COALESCE(p.protocol,'http') FROM api_document_versions v LEFT JOIN api_document_protocols p ON p.snapshot_id=v.id WHERE v.id=? AND v.environment=?", id, in.Env).Scan(&v.Service, &v.Protocol) != nil || service != "" && v.Service != service {
			return v, fmt.Errorf("请核对接口快照及应用环境归属")
		}
		return v, nil
	}
	if !in.SelectedOnly {
		var raw string
		err := s.db.QueryRowContext(ctx, "SELECT document FROM research_design_revisions WHERE work_item_id=? ORDER BY revision DESC LIMIT 1", in.Work).Scan(&raw)
		var design []designItem
		if !errors.Is(err, sql.ErrNoRows) && (err != nil || json.Unmarshal([]byte(raw), &design) != nil) {
			return nil, fmt.Errorf("设计引用读取失败")
		}
		for _, entry := range design {
			parts := strings.SplitN(entry.Ref, ":", 5)
			if entry.Kind != "api" {
				continue
			}
			if len(parts) != 5 || parts[0] != "api" || parts[1] == "" || parts[2] == "" {
				plan.Unbound = append(plan.Unbound, entry.ID)
				continue
			}
			if parts[2] != in.Env || in.Service != "" && parts[1] != in.Service {
				continue
			}
			id, _ := strconv.ParseInt(parts[3], 10, 64)
			op := parts[4]
			if !strings.HasPrefix(op, "dubbo:") {
				op = designOperation(op)
			}
			v, err := resolve(id, op, parts[1])
			if err != nil {
				return nil, err
			}
			if err = add(handoffSource{item: v}, false); err != nil {
				return nil, err
			}
		}
	}
	seen := map[handoffKey]bool{}
	for _, sel := range in.Items {
		v, err := resolve(sel.Snapshot, sel.Operation, in.Service)
		if err != nil {
			return nil, err
		}
		if seen[v.key()] {
			return nil, fmt.Errorf("重复选择同一接口")
		}
		seen[v.key()] = true
		if err = add(handoffSource{item: v, note: sel.Note}, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) planHandoff(ctx context.Context, actor, title string, in handoffSyncRequest) (handoffPlan, error) {
	var p handoffPlan
	h, last, err := s.handoffTarget(ctx, actor, in)
	if err != nil {
		return p, err
	}
	p.lastID = last
	h.Owner, h.Work, h.CanEdit = actor, in.Work, true
	oldTitle := h.Title
	if in.Title != "" {
		h.Title = strings.TrimSpace(in.Title)
	} else if h.ID == 0 {
		h.Title = fmt.Sprintf("#%d %s · %s 对接清单", in.Work, string([]rune(title)[:min(80, utf8.RuneCountInString(title))]), in.Env)
	}
	if h.Title == "" || utf8.RuneCountInString(h.Title) > 120 {
		return p, fmt.Errorf("清单标题须为 1–120 字")
	}
	sources, err := s.handoffSources(ctx, in, &p)
	if err != nil {
		return p, err
	}
	positions := map[handoffKey]int{}
	for i, v := range h.Items {
		if _, ok := positions[v.key()]; ok {
			return p, fmt.Errorf("清单保留了同一接口的多个版本，请先核对")
		}
		positions[v.key()] = i
	}
	for _, source := range sources {
		v := source.item
		if source.removed {
			p.Removed = append(p.Removed, v)
			continue
		}
		if source.note != nil {
			v.Note = *source.note
		}
		if i, ok := positions[v.key()]; ok {
			old := h.Items[i]
			if v.Snapshot < old.Snapshot {
				if source.note != nil {
					return p, fmt.Errorf("备注目标版本早于清单快照")
				}
				continue
			}
			if source.note == nil {
				v.Note = old.Note
			}
			if old.Snapshot == v.Snapshot && old.Note == v.Note {
				continue
			}
			h.Items[i] = v
			p.Updated++
		} else {
			h.Items = append(h.Items, v)
			p.Added++
		}
	}
	if len(h.Items) > 200 {
		return p, fmt.Errorf("清单最多 200 个接口，请缩小范围")
	}
	if err := s.hydrateHandoff(ctx, h.Items); err != nil {
		return p, err
	}
	h.Count = len(h.Items)
	p.Handoff = h
	p.Retained = h.Count - p.Added - p.Updated
	switch {
	case h.Count == 0:
		p.State = "empty"
	case h.ID == 0:
		p.State = "create"
	case p.Added+p.Updated > 0 || oldTitle != h.Title:
		p.State = "update"
	default:
		p.State = "unchanged"
	}
	return p, nil
}
