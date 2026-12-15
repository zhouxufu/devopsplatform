package deploy

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

type deliveryRecord struct {
	ID            int64  `json:"id"`
	PreparationID int64  `json:"preparation_id,omitempty"`
	ExecutionID   int64  `json:"execution_id,omitempty"`
	Status        string `json:"status"`
	NextAction    string `json:"next_action"`
	Continue      bool   `json:"can_continue_preparation"`
	// Receipt provenance for display only, never used for scheduling or filters.
	ManualEvidence bool `json:"manual_evidence,omitempty"`
	ReviewReceipt  bool `json:"review_receipt,omitempty"`
}

func latestDeliveryRecordClause(driver string) string {
	parent := "json_extract(plan,'$.preparation_run_id')"
	if driver == "mysql" {
		parent = "JSON_UNQUOTE(" + parent + ")"
	}
	return "id IN (SELECT MAX(id) FROM delivery_runs GROUP BY COALESCE(NULLIF(" + parent + ",0),id))"
}

func recordForRun(run *DeliveryRun, summary ResearchTask) deliveryRecord {
	record := deliveryRecord{ID: run.ID, Status: run.Status, NextAction: summary.NextAction}
	for _, step := range run.Steps {
		if step.ManualRecovery != nil {
			record.ManualEvidence = true
		}
		if (run.Status == "running" || run.Status == "failed") && (step.Status == "uncertain" || step.Status == "timed_out" || step.Status == "needs_review") {
			record.ReviewReceipt = true
		}
	}
	if run.Plan.PreparationRequest != nil {
		record.PreparationID = run.ID
		record.Continue = run.Status == "success"
		if record.Continue {
			record.Status, record.NextAction = "prepared", "发起人继续发布交付"
		}
	} else {
		record.ExecutionID = run.ID
		if parent := run.Plan.PreparationRunID; parent > 0 {
			record.ID, record.PreparationID = parent, parent
			if run.Status == "success" && !record.ManualEvidence {
				record.NextAction = "查看执行结果"
			}
		}
	}
	return record
}

type preparationCoordinator struct{ Status, Next string }

func (s *Store) preparationCoordinators() (map[int64]preparationCoordinator, error) {
	rows, err := s.db.Query(`SELECT value FROM deploy_meta WHERE key LIKE 'work_loop:%' OR key LIKE 'service_deployment:%' AND json_extract(value,'$.preparation_id')>0 ORDER BY json_extract(value,'$.updated_at')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]preparationCoordinator{}
	for rows.Next() {
		var raw []byte
		var task struct {
			PreparationID         int64 `json:"preparation_id"`
			State, Stage, Message string
			Paused, Revoked       bool
			Iterations            []struct {
				PreparationID int64 `json:"preparation_id"`
			}
		}
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &task); err != nil {
			return nil, err
		}
		entry := preparationCoordinator{task.State, task.Message}
		switch {
		case task.Paused || task.Revoked:
			entry.Status = "paused"
		case task.Stage == "waiting_review":
			entry.Status = "pending_approval"
		case task.State == "waiting_human":
			entry.Status = "waiting_confirmation"
		case task.State == "completed" || task.State == "success":
			entry.Status = "uncertain"
		}
		if entry.Next == "" {
			entry.Next = "查看原交付任务进度"
		}
		if task.PreparationID > 0 {
			out[task.PreparationID] = entry
		}
		for index, iteration := range task.Iterations {
			if iteration.PreparationID == 0 {
				continue
			}
			if index == len(task.Iterations)-1 {
				out[iteration.PreparationID] = entry
			} else {
				out[iteration.PreparationID] = preparationCoordinator{"blocked", "此轮已结束，请查看原跟进任务"}
			}
		}
	}
	return out, rows.Err()
}

func (record *deliveryRecord) applyCoordinator(index map[int64]preparationCoordinator) {
	if task, ok := index[record.PreparationID]; ok && record.Continue {
		record.Continue, record.Status, record.NextAction = false, task.Status, task.Next
	}
}

func (s *Store) readDeliveryRecord(run *DeliveryRun) error {
	effective := run
	if run.Plan.PreparationRequest != nil {
		var id int64
		err := s.db.QueryRow(`SELECT id FROM delivery_runs WHERE json_extract(plan,'$.preparation_run_id')=? ORDER BY id DESC LIMIT 1`, run.ID).Scan(&id)
		if err == nil {
			effective = s.DeliveryRun(id)
			if effective == nil {
				return fmt.Errorf("无法读取关联执行单 #%d", id)
			}
		} else if err != sql.ErrNoRows {
			return err
		}
	}
	record := recordForRun(effective, s.researchSummary(effective))
	if record.Continue {
		index, err := s.preparationCoordinators()
		if err != nil {
			return err
		}
		record.applyCoordinator(index)
	}
	run.Record = &record
	return nil
}
