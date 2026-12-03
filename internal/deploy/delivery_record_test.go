package deploy

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDeliveryRecordsGroupBeforeFilteringAndPaging(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	verifyDeliveryRecordPages(t, store)
}

func TestDeliveryRecordsMySQL(t *testing.T) {
	dsn := os.Getenv("DEVOPS_TEST_RELEASE_RECORD_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires an empty disposable release record schema")
	}
	store, err := OpenDatabase(t.TempDir(), DatabaseConfig{Driver: "mysql", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	verifyDeliveryRecordPages(t, store)
}

func verifyDeliveryRecordPages(t *testing.T, store *Store) {
	t.Helper()
	services := []DeliveryService{{Service: "house"}, {Service: "gateway"}, {Service: "bus"}}
	for id := int64(1); id <= 53; id++ {
		plan := DeliveryPlan{Environment: Environment{Name: "dev"}, Services: services, Template: DeliveryTemplate{Name: "发布"}}
		plan.Scope = &DeliveryScope{WorkItems: []WorkItem{{ID: 24}}}
		steps := []DeliveryStep{{NodeID: "deploy", Service: "house", Status: "success", ReleaseID: 77}, {NodeID: "gateway", Service: "gateway", Status: "success", ReleaseID: 78}, {NodeID: "bus", Service: "bus", Status: "success", ReleaseID: 79}}
		status := "success"
		switch id {
		case 28, 30, 31, 33:
			plan.PreparationRequest = &DeliveryRequest{Environment: "dev"}
			plan.Template.Workbench = "research"
			steps = []DeliveryStep{{NodeID: "scope", Status: "success"}, {NodeID: "build", Status: "success"}}
		case 34:
			plan.PreparationRunID = 33
		case 32:
			plan.PreparationRunID = 31
			status, steps[0].Status = "failed", "failed"
		}
		raw, _ := json.Marshal(plan)
		execution, _ := json.Marshal(steps)
		if _, err := store.db.Exec(`INSERT INTO delivery_runs(id,plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(?,?,'digest',?,?,'{}','alice','',?,1)`, id, string(raw), status, string(execution), id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.Exec(`INSERT INTO deploy_meta(key,value) VALUES(?,?)`, "service_deployment:fixture", `{"preparation_id":28,"state":"running","stage":"create_delivery","message":"后台建单"}`); err != nil {
		t.Fatal(err)
	}
	query := func(status string, page int) DeliveryRunPage {
		t.Helper()
		result, err := store.DeliveryRunPage("", status, "dev", "", "alice", 0, 0, page, 20)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first, second := query("", 1), query("", 2)
	history, more, err := store.WorkDeliveryRecords(24, 0, "alice", false)
	if err != nil || !more || len(history) != 20 || history[19].Record.PreparationID != 33 || history[19].Record.ExecutionID != 34 {
		t.Fatal("工作项历史缺少两阶段记录", err, history)
	}
	next, _, err := store.WorkDeliveryRecords(24, history[19].ID, "alice", false)
	if err != nil || len(next) == 0 || next[0].ID != 32 || next[0].Record.Status != "failed" {
		t.Fatal("工作项翻页重复准备或丢失失败回执", err, next)
	}
	if first.Total != 51 || len(first.Items) != 20 || first.Items[19].Record.ID != 33 || first.Items[19].Record.ExecutionID != 34 || second.Items[0].Record.ID != 31 {
		t.Fatal("跨页重复或丢失", first.Total, first.Items[19], second.Items[0])
	}
	if first.Items[0].ID != 53 || first.Items[1].ID != 52 || first.Items[0].Record.PreparationID != 0 {
		t.Fatal("独立发布不应按应用和环境合并")
	}
	failed := query("failed", 1)
	if failed.Total != 1 || failed.Items[0].Record.ID != 31 || failed.Items[0].Record.Continue {
		t.Fatal(failed)
	}
	pending := query("in_progress", 1)
	if pending.Total != 2 || pending.Items[0].ID != 30 || !pending.Items[0].Record.Continue || pending.Items[1].Record.Continue || pending.Items[1].NextAction != "后台建单" {
		t.Fatal("人工和自动接续", pending)
	}
	if got := query("success", 1).Total; got != 48 {
		t.Fatal("成功交付计数", got)
	}
	for _, id := range []int64{33, 34} {
		run := store.DeliveryRun(id)
		if err := store.readDeliveryRecord(run); err != nil {
			t.Fatal(err)
		}
		if run.Record.ID != 33 || run.Record.ExecutionID != 34 || run.Record.Continue || run.Record.Status != "success" {
			t.Fatal(run.Record)
		}
		actual := store.DeliveryRun(run.Record.ExecutionID)
		for index, step := range actual.Steps {
			if step.ReleaseID != int64(77+index) {
				t.Fatal("子发布回执", step)
			}
		}
	}
	if _, err := store.db.Exec(`UPDATE delivery_runs SET status='pending_approval' WHERE id=34`); err != nil {
		t.Fatal(err)
	}
	review := query("pending_approval", 1)
	if review.Total != 1 || review.Items[0].Record.ID != 33 || review.Items[0].Record.Continue || query("success", 1).Total != 47 {
		t.Fatal("已关联执行的实际审批状态", review)
	}
}
