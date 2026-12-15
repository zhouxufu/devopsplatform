package deploy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const debugSQLPreviewLifetime = 10 * time.Minute

type debugSQLRequest struct {
	Service         string `json:"service"`
	Environment     string `json:"environment"`
	ResourceAlias   string `json:"resource_alias"`
	SQL             string `json:"sql"`
	MaxAffectedRows int    `json:"max_affected_rows"`
	WorkItemID      int64  `json:"work_item_id,omitempty"`
	SessionRef      string `json:"session_ref,omitempty"`
}

type debugSQLDocument struct {
	Script SQLChange
	Plan   SQLExecutionPlan
}

type changeEvent struct {
	OperationID      string   `json:"operation_id"`
	Actor            string   `json:"actor"`
	Service          string   `json:"service"`
	Environment      string   `json:"environment"`
	SessionRef       string   `json:"session_ref,omitempty"`
	WorkItemID       int64    `json:"work_item_id"`
	ChangeID         int64    `json:"debug_change_id,omitempty"`
	PromotedID       int64    `json:"promoted_change_id,omitempty"`
	SeparateDelivery bool     `json:"separate_delivery,omitempty"`
	IgnoredBy        string   `json:"ignored_by,omitempty"`
	IgnoreReason     string   `json:"ignore_reason,omitempty"`
	Digest           string   `json:"digest"`
	Status           string   `json:"status"`
	CreatedAt        int64    `json:"created_at"`
	StartedAt        int64    `json:"started_at,omitempty"`
	Detail           string   `json:"detail,omitempty"`
	Database         string   `json:"database"`
	ResourceAlias    string   `json:"resource_alias"`
	Tables           []string `json:"tables"`
	document         debugSQLDocument
}

const changeEventSelect = `SELECT operation_id,actor,service,environment,session_ref,work_item_id,COALESCE(change_id,0),promoted_id,digest,status,created_at,started_at,detail,document,separate_delivery,ignored_by,ignore_reason FROM change_events`

func scanChangeEvent(row rowScanner) (*changeEvent, error) {
	event := &changeEvent{}
	var raw string
	err := row.Scan(&event.OperationID, &event.Actor, &event.Service, &event.Environment, &event.SessionRef, &event.WorkItemID, &event.ChangeID, &event.PromotedID, &event.Digest, &event.Status, &event.CreatedAt, &event.StartedAt, &event.Detail, &raw, &event.SeparateDelivery, &event.IgnoredBy, &event.IgnoreReason)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &event.document); err != nil {
		return nil, err
	}
	event.Database, event.Tables = event.document.Plan.Database, event.document.Plan.Tables
	event.ResourceAlias = event.document.Script.ResourceAlias
	return event, nil
}

func (s *Store) changeEvent(operation string) (*changeEvent, error) {
	return scanChangeEvent(s.db.QueryRow(changeEventSelect+` WHERE operation_id=?`, operation))
}

func (s *Store) debugSQLEnvironment(name string) (*Environment, error) {
	env := s.GetEnvironment(name)
	if env == nil || env.Purpose != "development" || env.Protected {
		return nil, fmt.Errorf("调试 SQL 仅限非受保护的开发环境")
	}
	policy, err := s.workbenchPolicy("dbms", name)
	if err != nil {
		return nil, err
	}
	if policy.ChangeApproval {
		return nil, fmt.Errorf("当前环境要求数据库变更审批，请使用变更提交")
	}
	return env, nil
}

func (s *Store) changeEventWorkItem(ctx context.Context, id int64, actor string, write bool) error {
	item := s.GetWorkItem(id)
	if err := s.canReadResearchItem(ctx, actor, item); err != nil {
		return err
	}
	if write && (item.Status == WorkItemClosed || item.ExternalStatus == "closed") {
		return fmt.Errorf("工作项已关闭")
	}
	return nil
}

func (s *Store) previewDebugSQL(ctx context.Context, req debugSQLRequest, actor string) (*changeEvent, error) {
	if len(req.SessionRef) > 120 || req.WorkItemID < 0 {
		return nil, fmt.Errorf("会话标识过长或工作项编号无效")
	}
	if _, err := s.debugSQLEnvironment(req.Environment); err != nil {
		return nil, err
	}
	if req.WorkItemID > 0 {
		if err := s.changeEventWorkItem(ctx, req.WorkItemID, actor, true); err != nil {
			return nil, err
		}
	}
	change := &Change{ID: -1, Kind: "mysql", Title: "开发 SQL 调试", Service: req.Service, Owner: actor,
		SQL: &SQLChange{ResourceAlias: req.ResourceAlias, Content: req.SQL, MaxAffectedRows: req.MaxAffectedRows}}
	if err := normalizeChange(change); err != nil {
		return nil, err
	}
	operation := randomToken()
	plan, err := s.prepareSQLStageChanges(ctx, "debug-"+operation, []int64{change.ID}, req.Environment, nil, func(int64) *Change { return change })
	if err != nil {
		return nil, err
	}
	event := &changeEvent{OperationID: operation, Actor: actor, Service: change.Service, Environment: req.Environment, SessionRef: req.SessionRef, WorkItemID: req.WorkItemID,
		Digest: digestJSON([]any{change.Service, req.Environment, plan.DestinationDigest, change.SQL}), Status: "preview", CreatedAt: time.Now().Unix(),
		Database: plan.Database, ResourceAlias: req.ResourceAlias, Tables: plan.Tables, document: debugSQLDocument{Script: *change.SQL, Plan: *plan}}
	raw, err := json.Marshal(event.document)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`DELETE FROM change_events WHERE status='preview' AND created_at<?`, event.CreatedAt-int64(debugSQLPreviewLifetime/time.Second)); err != nil {
		return nil, err
	}
	_, err = s.db.Exec(`INSERT INTO change_events(operation_id,actor,service,environment,session_ref,work_item_id,promoted_id,digest,status,created_at,started_at,document,detail) VALUES(?,?,?,?,?,?,0,?,?,?,0,?,'')`,
		event.OperationID, event.Actor, event.Service, event.Environment, event.SessionRef, event.WorkItemID, event.Digest, event.Status, event.CreatedAt, string(raw))
	return event, err
}

func insertDebugSQLChange(tx *deployTx, change *Change) error {
	now := time.Now().Unix()
	result, err := tx.Exec(`INSERT INTO changes(kind,title,service,summary,risk_level,status,owner,created_at,updated_at) VALUES('mysql',?,?,?,'medium',?,?,?,?)`,
		change.Title, change.Service, change.Summary, change.Status, change.Owner, now, now)
	if err != nil {
		return err
	}
	change.ID, err = result.LastInsertId()
	if err != nil {
		return err
	}
	return saveSQLPayload(tx, change)
}

func (s *Store) startDebugSQL(ctx context.Context, event *changeEvent) (*changeEvent, error) {
	if event.Status != "preview" {
		return event, s.reconcileChangeEvent(event)
	}
	if time.Since(time.Unix(event.CreatedAt, 0)) >= debugSQLPreviewLifetime {
		return nil, fmt.Errorf("调试预检已过期，请重新预览")
	}
	if _, err := s.debugSQLEnvironment(event.Environment); err != nil {
		return nil, err
	}
	if event.WorkItemID > 0 {
		if err := s.changeEventWorkItem(ctx, event.WorkItemID, event.Actor, true); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	started := time.Now().Unix()
	result, err := tx.Exec(`UPDATE change_events SET status='running',started_at=? WHERE operation_id=? AND status='preview'`, started, event.OperationID)
	if err != nil {
		return nil, err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		tx.Rollback()
		if err != nil {
			return nil, err
		}
		return s.changeEvent(event.OperationID)
	}
	change := &Change{Kind: "mysql", Title: "开发 SQL 调试", Service: event.Service, Owner: event.Actor, Status: ChangeDraft, SQL: &event.document.Script}
	if err := insertDebugSQLChange(tx, change); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`UPDATE change_events SET change_id=? WHERE operation_id=?`, change.ID, event.OperationID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	event.StartedAt, event.Status, event.ChangeID = started, "running", change.ID
	go s.executeDebugSQL(event.OperationID, event.Environment, event.executionPlan(), change)
	return event, nil
}

// Previews are frozen before the debug change receives its durable ID.
func (event *changeEvent) executionPlan() SQLExecutionPlan {
	plan := event.document.Plan
	plan.ChangeIDs = []int64{event.ChangeID}
	plan.Statements = append([]SQLStatement(nil), plan.Statements...)
	for pos := range plan.Statements {
		plan.Statements[pos].ChangeID = event.ChangeID
	}
	return plan
}

func (s *Store) executeDebugSQL(operation, environment string, plan SQLExecutionPlan, change *Change) {
	ctx, cancel := sqlExecutionContext()
	defer cancel()
	status, detail := "failed", "SQL 执行校验未通过"
	env, err := s.debugSQLEnvironment(environment)
	if err == nil {
		snapshot := *change
		snapshot.Status = ChangeReady
		_, err = s.executeSQLNodeChanges(ctx, &DeliveryRun{Plan: DeliveryPlan{Environment: *env}}, &plan, func(id int64) *Change {
			if id == snapshot.ID {
				return &snapshot
			}
			return nil
		}, true)
		if err != nil {
			detail = "执行已停止，请检查目标绑定、表结构和影响范围"
		}
	} else {
		detail = err.Error()
	}
	ledgerStatus, ledgerDetail, ledgerErr := s.debugSQLLedger(&plan, change.ID)
	if ledgerErr == nil {
		status, detail = ledgerStatus, ledgerDetail
	} else if !errors.Is(ledgerErr, sql.ErrNoRows) || err == nil {
		status, detail = "uncertain", "执行结果待核对，请查看原回执"
	}
	_, _ = s.db.Exec(`UPDATE change_events SET status=?,detail=? WHERE operation_id=? AND status IN ('running','uncertain')`, status, detail, operation)
}

// Preserve explicit delivery boundaries when standard orchestration groups
// changes by database. No SQL text heuristics are used here.
func (s *Store) separateSQLChanges(ids []int64) (map[int64]bool, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT promoted_id FROM change_events WHERE separate_delivery=1 AND promoted_id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	separate := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		separate[id] = true
	}
	return separate, rows.Err()
}

// A promoted change has a new ID. Reuse only its own original development
// receipt, never a different operation that happens to have the same script.
func (s *Store) appliedDebugSQL(c *Change, destination *ResourceConnection, environment string) (*AppliedSQLChange, error) {
	if c.ID <= 0 {
		return nil, nil
	}
	event, err := scanChangeEvent(s.db.QueryRow(changeEventSelect+` WHERE promoted_id=? ORDER BY change_id LIMIT 1`, c.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	plan := event.executionPlan()
	original := *destination
	original.Name = plan.Connection
	sameTarget := plan.Database == destination.Config["database"] && plan.DestinationDigest == sqlDestination(&original)
	if event.Environment != environment {
		if sameTarget || (plan.Database == destination.Config["database"] && (plan.Connection == destination.Name ||
			s.sqlPhysicalTarget(plan.Connection, plan.Database) == s.sqlPhysicalTarget(destination.Name, plan.Database))) {
			return nil, fmt.Errorf("变更 #%d 与开发调试共用目标库，请核对环境绑定", c.ID)
		}
		return nil, nil
	}
	env := s.GetEnvironment(environment)
	proof := digestJSON([]any{c.Service, c.SQL})
	if !sameTarget || env == nil || env.Purpose != "development" || env.Protected ||
		event.Status != "success" || event.ChangeID <= 0 || plan.NodeID != "debug-"+event.OperationID ||
		len(plan.ChangeDigests) != 1 || plan.ChangeDigests[0] != proof || event.Service != c.Service ||
		event.Digest != digestJSON([]any{c.Service, environment, plan.DestinationDigest, c.SQL}) {
		return nil, fmt.Errorf("变更 #%d 的开发调试目标或内容已变化，请核对原回执 %s", c.ID, event.OperationID)
	}
	var status, ledgerDigest string
	err = s.db.QueryRow(`SELECT status,digest FROM sql_execution_ledger WHERE connection=? AND database_name=? AND change_id=? AND run_id=0 AND node_id=?`,
		plan.Connection, plan.Database, event.ChangeID, plan.NodeID).Scan(&status, &ledgerDigest)
	if err != nil || status != "success" || ledgerDigest != sqlChangeDigest(&plan, event.ChangeID) {
		return nil, fmt.Errorf("变更 #%d 的调试台账无法验证，请核对原回执 %s", c.ID, event.OperationID)
	}
	return &AppliedSQLChange{ChangeID: c.ID, NodeID: plan.NodeID, Service: c.Service, Alias: c.SQL.ResourceAlias,
		ChangeDigest: proof, DestinationDigest: sqlDestination(destination), LedgerDigest: ledgerDigest}, nil
}

func (s *Store) debugSQLLedger(plan *SQLExecutionPlan, changeID int64) (string, string, error) {
	var status, detail string
	err := s.db.QueryRow(`SELECT status,detail FROM sql_execution_ledger WHERE connection=? AND database_name=? AND change_id=? AND run_id=0 AND node_id=?`,
		plan.Connection, plan.Database, changeID, plan.NodeID).Scan(&status, &detail)
	switch status {
	case "success":
		return status, detail, err
	case "failed":
		return status, "SQL 执行失败，事务已回滚", err
	case "partial":
		return status, "部分 DDL 已生效，请核对目标库和执行台账", err
	default:
		return "uncertain", "执行结果待核对，请查看原回执", err
	}
}

func (s *Store) reconcileChangeEvent(event *changeEvent) error {
	if event.Status != "running" || time.Since(time.Unix(event.StartedAt, 0)) < 3*time.Minute {
		return nil
	}
	status, detail, err := s.debugSQLLedger(&event.document.Plan, event.ChangeID)
	if errors.Is(err, sql.ErrNoRows) {
		status, detail = "uncertain", "执行中断，请核对目标库和原回执"
	} else if err != nil {
		return err
	}
	result, err := s.db.Exec(`UPDATE change_events SET status=?,detail=? WHERE operation_id=? AND status='running'`, status, detail, event.OperationID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 1 {
		event.Status, event.Detail = status, detail
		return nil
	}
	current, err := s.changeEvent(event.OperationID)
	if err == nil {
		*event = *current
	}
	return err
}

func (s *Store) reconcileInterruptedDebugSQL() error {
	for {
		rows, err := s.db.Query(changeEventSelect+` WHERE status='running' AND started_at<? ORDER BY started_at LIMIT 100`, time.Now().Add(-3*time.Minute).Unix())
		if err != nil {
			return err
		}
		events := []*changeEvent{}
		for rows.Next() {
			event, err := scanChangeEvent(rows)
			if err != nil {
				rows.Close()
				return err
			}
			events = append(events, event)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, event := range events {
			if err := s.reconcileChangeEvent(event); err != nil {
				return err
			}
		}
		if len(events) < 100 {
			return nil
		}
	}
}

func debugOperationID(value string) bool {
	return len(value) == 32 && strings.Trim(value, "0123456789abcdef") == ""
}
