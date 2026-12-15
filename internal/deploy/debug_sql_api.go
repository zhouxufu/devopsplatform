package deploy

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const debugSQLPath = "/api/workbench/dbms/debug-sql"

type changeEventSelection struct {
	IDs            []string `json:"operation_ids"`
	SeparateIDs    []string `json:"separate_operation_ids,omitempty"`
	WorkItemID     int64    `json:"work_item_id"`
	Service        string   `json:"service,omitempty"`
	Environment    string   `json:"environment,omitempty"`
	Intent         string   `json:"intent,omitempty"`
	Verify         string   `json:"verify,omitempty"`
	Decision       string   `json:"decision,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	UnassignedOnly bool     `json:"unassigned_only,omitempty"`
}

func (s *Store) listChangeEvents(r *http.Request, actor string) ([]*changeEvent, error) {
	query := r.URL.Query()
	workID, _ := strconv.ParseInt(query.Get("work_item_id"), 10, 64)
	where, args := []string{"status<>'preview'"}, []any{}
	if workID > 0 {
		if err := s.changeEventWorkItem(r.Context(), workID, actor, false); err != nil {
			return nil, err
		}
		where, args = append(where, "work_item_id=?"), append(args, workID)
	} else {
		where, args = append(where, s.changeEventMatch("actor")), append(args, actor)
	}
	if query.Get("unassigned_only") == "true" {
		where = append(where, "work_item_id=0")
	}
	for _, field := range []string{"service", "environment", "session_ref"} {
		if value := query.Get(field); value != "" {
			where, args = append(where, s.changeEventMatch(field)), append(args, value)
		}
	}
	offset, _ := strconv.Atoi(query.Get("offset"))
	offset = max(offset, 0)
	rows, err := s.db.Query(changeEventSelect+` WHERE `+strings.Join(where, " AND ")+` ORDER BY started_at DESC,operation_id DESC LIMIT 100 OFFSET ?`, append(args, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []*changeEvent{}
	for rows.Next() {
		event, err := scanChangeEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, event := range events {
		if err := s.reconcileChangeEvent(event); err != nil {
			return nil, err
		}
	}
	return events, nil
}

func (s *Store) changeEventMatch(field string) string {
	if s.Driver() == "mysql" {
		return field + "=BINARY ?"
	}
	return field + "=?"
}

func (s *Store) mutateChangeEvents(ctx context.Context, actor string, selection changeEventSelection, promote bool) ([]*changeEvent, error) {
	if len(selection.IDs) == 0 || len(selection.IDs) > 100 || selection.WorkItemID < 0 {
		return nil, fmt.Errorf("请选择 1–100 条调试记录")
	}
	if selection.WorkItemID > 0 {
		if err := s.changeEventWorkItem(ctx, selection.WorkItemID, actor, true); err != nil {
			return nil, err
		}
	}
	selection.Intent, selection.Verify = strings.TrimSpace(selection.Intent), strings.TrimSpace(selection.Verify)
	selection.Reason = strings.TrimSpace(selection.Reason)
	if selection.Decision != "" {
		if promote || (selection.Decision != "ignore" && selection.Decision != "restore") ||
			(selection.Decision == "ignore" && (selection.Reason == "" || len([]rune(selection.Reason)) > 500)) {
			return nil, fmt.Errorf("请选择忽略或恢复，忽略须说明原因（最多 500 字）")
		}
	}
	if promote && (selection.WorkItemID == 0 || selection.Intent == "" || selection.Verify == "" || len(selection.Intent) > 2000 || len(selection.Verify) > 2000) {
		return nil, fmt.Errorf("定稿须关联工作项并填写变更意图和验证方法，各最多 2000 字节")
	}
	ids := slices.Clone(selection.IDs)
	slices.Sort(ids)
	separate := make(map[string]bool, len(selection.SeparateIDs))
	for _, id := range selection.SeparateIDs {
		if _, selected := slices.BinarySearch(ids, id); !promote || !selected || separate[id] {
			return nil, fmt.Errorf("单独定稿的回执必须在本次选择内且不能重复")
		}
		separate[id] = true
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if selection.WorkItemID > 0 {
		if _, err := tx.Exec(`UPDATE work_items SET updated_at=updated_at WHERE id=?`, selection.WorkItemID); err != nil {
			return nil, err
		}
		var state, external string
		if err := tx.QueryRow(`SELECT status,COALESCE(external_status,'') FROM work_items WHERE id=?`, selection.WorkItemID).Scan(&state, &external); err != nil || state == WorkItemClosed || external == "closed" {
			return nil, fmt.Errorf("工作项已关闭或不存在")
		}
	}
	results := []*changeEvent{}
	for pos, id := range ids {
		if !debugOperationID(id) || (pos > 0 && ids[pos-1] == id) {
			return nil, fmt.Errorf("调试记录编号不合法或重复")
		}
		if _, err := tx.Exec(`UPDATE change_events SET detail=detail WHERE operation_id=?`, id); err != nil {
			return nil, err
		}
		event, err := scanChangeEvent(tx.QueryRow(changeEventSelect+` WHERE operation_id=?`, id))
		if err != nil || event.Status == "preview" || (selection.Service != "" && selection.Service != event.Service) || (selection.Environment != "" && selection.Environment != event.Environment) {
			return nil, fmt.Errorf("调试记录不存在或不在本次范围")
		}
		if selection.Decision != "" {
			if event.WorkItemID != selection.WorkItemID || event.WorkItemID == 0 && event.Actor != actor ||
				event.PromotedID != 0 || (event.Status != "success" && event.Status != "failed") {
				return nil, fmt.Errorf("仅可处理原范围内尚未定稿、结果明确的记录")
			}
			if selection.Decision == "ignore" {
				if event.IgnoredBy != "" && (event.IgnoredBy != actor || event.IgnoreReason != selection.Reason) {
					return nil, fmt.Errorf("记录已由其他操作处理，请刷新核对")
				}
				event.IgnoredBy, event.IgnoreReason = actor, selection.Reason
			} else {
				event.IgnoredBy, event.IgnoreReason = "", ""
			}
			if _, err := tx.Exec(`UPDATE change_events SET ignored_by=?,ignore_reason=? WHERE operation_id=?`, event.IgnoredBy, event.IgnoreReason, id); err != nil {
				return nil, err
			}
		} else if event.IgnoredBy != "" {
			return nil, fmt.Errorf("记录已忽略，请先恢复再处理")
		} else if !promote {
			if selection.UnassignedOnly && event.WorkItemID != 0 && event.WorkItemID != selection.WorkItemID {
				return nil, fmt.Errorf("记录已关联其他工作项，请刷新核对")
			}
			if event.Actor != actor || event.PromotedID != 0 {
				return nil, fmt.Errorf("仅可调整本人尚未定稿的调试记录")
			}
			if _, err := tx.Exec(`UPDATE change_events SET work_item_id=? WHERE operation_id=?`, selection.WorkItemID, id); err != nil {
				return nil, err
			}
			event.WorkItemID = selection.WorkItemID
		} else {
			if event.WorkItemID != selection.WorkItemID || event.Status != "success" {
				return nil, fmt.Errorf("调试记录 %s 须属于本工作项且执行成功", id)
			}
		}
		results = append(results, event)
	}
	if promote {
		slices.SortFunc(results, func(left, right *changeEvent) int { return cmp.Compare(left.ChangeID, right.ChangeID) })
		for _, event := range results {
			if err := s.promoteSQLEvent(tx, event, actor, selection.Intent, selection.Verify, separate[event.OperationID]); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *Store) promoteSQLEvent(tx *deployTx, event *changeEvent, actor, intent, verify string, separate bool) error {
	// The original operation is the retry key, including for intentional repeats.
	if event.PromotedID > 0 {
		if separate != event.SeparateDelivery {
			return fmt.Errorf("回执 %s 已定稿为变更 #%d，合并方式有变化，请核对该项交付次数", event.OperationID, event.PromotedID)
		}
		return nil
	}
	var existing int64
	if !separate {
		if err := tx.QueryRow(`SELECT COALESCE(MAX(promoted_id),0) FROM change_events WHERE separate_delivery=0 AND work_item_id=? AND `+s.changeEventMatch("actor")+` AND digest=?`, event.WorkItemID, event.Actor, event.Digest).Scan(&existing); err != nil {
			return err
		}
	}
	if existing > 0 {
		current, err := scanChange(tx.QueryRow(changeSelect+` WHERE id=? AND EXISTS (SELECT 1 FROM work_item_changes WHERE work_item_id=? AND change_id=changes.id)`, existing, event.WorkItemID))
		if err != nil || current.Status != ChangeReady || current.Service != event.Service || loadChangePayload(tx, &current) != nil ||
			current.SQL == nil || digestJSON(current.SQL) != digestJSON(event.document.Script) {
			return fmt.Errorf("已定稿变更 #%d 的内容、状态或归属已变化，请核对该项", existing)
		}
		event.PromotedID = existing
	} else {
		change := &Change{Kind: "mysql", Service: event.Service, Owner: event.Actor, Title: "数据库变更 · " + event.ResourceAlias, Summary: intent + "\n\n验证：" + verify, Status: ChangeReady, SQL: &event.document.Script}
		if err := normalizeChange(change); err != nil {
			return err
		}
		kinds, err := s.workDeliveryResourceKinds(tx, event.Service)
		if err != nil {
			return err
		}
		if kinds[event.ResourceAlias] != "mysql" {
			return fmt.Errorf("应用 %s 未声明数据库资源 %s", event.Service, event.ResourceAlias)
		}
		if err := insertDebugSQLChange(tx, change); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO work_item_changes(work_item_id,change_id) VALUES(?,?)`, event.WorkItemID, change.ID); err != nil {
			return err
		}
		if err := recordResearchRelation(tx, event.WorkItemID, actor, "participant"); err != nil {
			return err
		}
		activity, _ := json.Marshal(map[string]any{"change_id": change.ID, "title": change.Title, "kind": change.Kind, "status": change.Status, "source_actor": event.Actor, "operation_id": event.OperationID, "separate": separate, "intent": intent, "verify": verify})
		if _, err := tx.Exec(`INSERT INTO research_activity(work_item_id,actor,kind,content,created_at) VALUES(?,?,'change-created',?,?)`, event.WorkItemID, actor, string(activity), time.Now().Unix()); err != nil {
			return err
		}
		event.PromotedID = change.ID
	}
	event.SeparateDelivery = separate
	_, err := tx.Exec(`UPDATE change_events SET promoted_id=?, separate_delivery=? WHERE operation_id=?`, event.PromotedID, separate, event.OperationID)
	return err
}

func registerDebugSQLRoutes(mux *http.ServeMux, s *Store) {
	handle := func(pattern string, fn func(http.ResponseWriter, *http.Request, string) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			actor := deliveryActor(r)
			if actor == "" || actor == "local" || !sameOrigin(r) {
				deliveryWriteError(w, 403, "请以本人平台账号操作")
				return
			}
			if err := fn(w, r, actor); err != nil {
				deliveryWriteError(w, 409, err)
			}
		})
	}
	handle("POST "+debugSQLPath+"/preview", func(w http.ResponseWriter, r *http.Request, actor string) error {
		var req debugSQLRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
			return fmt.Errorf("调试 SQL 参数无效")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		event, err := s.previewDebugSQL(ctx, req, actor)
		if err == nil {
			deliveryJSON(w, map[string]any{"event": event, "sql": event.document.Script.Content, "max_affected_rows": req.MaxAffectedRows,
				"warnings": event.document.Plan.Warnings, "expires_at": event.CreatedAt + int64(debugSQLPreviewLifetime/time.Second)})
		}
		return err
	})
	readOperation := func(r *http.Request, actor string, execute bool) (*changeEvent, error) {
		id := r.PathValue("operation")
		if !debugOperationID(id) {
			return nil, fmt.Errorf("调试记录编号无效")
		}
		event, err := s.changeEvent(id)
		if err != nil || (r.URL.Query().Get("service") != "" && r.URL.Query().Get("service") != event.Service) || (r.URL.Query().Get("environment") != "" && r.URL.Query().Get("environment") != event.Environment) {
			return nil, fmt.Errorf("调试记录不存在或不在本次范围")
		}
		if event.Actor != actor {
			if execute || event.Status == "preview" || event.WorkItemID == 0 {
				return nil, fmt.Errorf("调试记录不属于当前账号")
			}
			if err := s.changeEventWorkItem(r.Context(), event.WorkItemID, actor, false); err != nil {
				return nil, err
			}
		}
		return event, nil
	}
	handle("GET "+debugSQLPath+"/{operation}", func(w http.ResponseWriter, r *http.Request, actor string) error {
		event, err := readOperation(r, actor, false)
		if err != nil {
			return err
		}
		if err := s.reconcileChangeEvent(event); err != nil {
			return err
		}
		deliveryJSON(w, map[string]any{"event": event, "sql": event.document.Script.Content, "max_affected_rows": event.document.Script.MaxAffectedRows})
		return nil
	})
	handle("POST "+debugSQLPath+"/{operation}/execute", func(w http.ResponseWriter, r *http.Request, actor string) error {
		event, err := readOperation(r, actor, true)
		if err != nil {
			return err
		}
		event, err = s.startDebugSQL(r.Context(), event)
		if err == nil {
			deliveryJSON(w, event)
		}
		return err
	})
	handle("GET "+debugSQLPath, func(w http.ResponseWriter, r *http.Request, actor string) error {
		events, err := s.listChangeEvents(r, actor)
		if err == nil {
			out := map[string]any{"events": events, "has_more": len(events) == 100}
			if r.URL.Query().Get("unassigned_only") == "true" && r.URL.Query().Get("suggest") == "true" {
				out["suggestions"] = s.sqlSessionSuggestions(r.Context(), actor, events)
			}
			deliveryJSON(w, out)
		}
		return err
	})
	for _, action := range []string{"attach", "promote", "review"} {
		handle("POST "+debugSQLPath+"/"+action, func(w http.ResponseWriter, r *http.Request, actor string) error {
			var selection changeEventSelection
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&selection); err != nil {
				return fmt.Errorf("调试记录参数无效")
			}
			if selection.Service != r.URL.Query().Get("service") && r.URL.Query().Get("service") != "" {
				return fmt.Errorf("应用超出本次范围")
			}
			if selection.Environment != r.URL.Query().Get("environment") && r.URL.Query().Get("environment") != "" {
				return fmt.Errorf("环境超出本次范围")
			}
			if (selection.Decision != "") != (action == "review") {
				return fmt.Errorf("调试记录处理方式不匹配")
			}
			out, err := s.mutateChangeEvents(r.Context(), actor, selection, action == "promote")
			if err == nil {
				deliveryJSON(w, map[string]any{"events": out})
			}
			return err
		})
	}
}
