package deploy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkDeliveryRecordsUseFrozenScopeAndPermissions(t *testing.T) {
	s, e := Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	work := &WorkItem{Title: "Bug", Source: "manual", Kind: "bug", Owner: "alice"}
	s.CreateWorkItem(work)
	other := &WorkItem{Title: "Other", Source: "manual"}
	s.CreateWorkItem(other)
	insert := func(plan DeliveryPlan, owner string, status string, steps ...DeliveryStep) int64 {
		raw, _ := json.Marshal(plan)
		execution, _ := json.Marshal(steps)
		result, err := s.db.Exec(`INSERT INTO delivery_runs(plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(?,'digest',?,?,'{}',?,'',1,1)`, string(raw), status, string(execution), owner)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		return id
	}
	plan := DeliveryPlan{Scope: &DeliveryScope{WorkItems: []WorkItem{*work}, Changes: []Change{{ID: 10, Kind: "mysql", Title: "冻结SQL", SQL: &SQLChange{Content: "UPDATE test SET n=1"}}}}, Environment: Environment{Name: "test"}}
	first := insert(plan, "alice", "failed")
	insert(DeliveryPlan{Scope: &DeliveryScope{WorkItems: []WorkItem{*other}}}, "alice", "success")
	// A newly linked implementation must not retroactively link an old run.
	foreign := insert(plan, "bob", "pending_approval")
	got, more, err := s.WorkDeliveryRecords(work.ID, 0, "alice", false)
	if err != nil || more || len(got) != 1 || got[0].ID != first || got[0].Status != "failed" || got[0].ChangeCount != 1 || got[0].Loaded {
		t.Fatal(got, more, err)
	}
	got, _, err = s.WorkDeliveryRecords(work.ID, 0, "admin", true)
	if err != nil || len(got) != 2 || got[0].ID != foreign {
		t.Fatal(got, err)
	}
	mux := http.NewServeMux()
	registerWorkDeliveryRecordRoutes(mux, s)
	read := func(item, run int64, actor, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/research/work-items/%d/delivery-records/%d", item, run), nil)
		req.Header.Set("X-User", actor)
		req.Header.Set("X-Role", role)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	if out := read(work.ID, first, "alice", ""); out.Code != 200 || !strings.Contains(out.Body.String(), "UPDATE test SET n=1") {
		t.Fatal(out.Code, out.Body.String())
	}
	if out := read(work.ID, foreign, "alice", ""); out.Code != 404 {
		t.Fatal("private run leaked", out.Code)
	}
	if out := read(other.ID, first, "admin", "admin"); out.Code != 404 {
		t.Fatal("unrelated work item matched run", out.Code)
	}
	// Legacy version and change-scoped snapshots are also matched exactly.
	insert(DeliveryPlan{Version: &ReleaseVersion{WorkItems: []WorkItem{*work}}}, "alice", "success")
	insert(DeliveryPlan{Scope: &DeliveryScope{Changes: []Change{{ID: 22, WorkItems: []WorkItem{*work}}}}}, "alice", "approved")
	for i := 0; i < 22; i++ {
		insert(plan, "alice", "success")
	}
	got, more, err = s.WorkDeliveryRecords(work.ID, 0, "alice", false)
	if err != nil || !more || len(got) != 20 {
		t.Fatal(len(got), more, err)
	}
	snapshot := workDeliveryRecord(s.DeliveryRun(first))
	if snapshot.Changes[0].SQL.Content != "UPDATE test SET n=1" || !snapshot.Loaded {
		t.Fatal("snapshot lost", snapshot)
	}
	cursor := got[len(got)-1].ID
	next, more, err := s.WorkDeliveryRecords(work.ID, cursor, "alice", false)
	if err != nil || more || len(next) != 5 {
		t.Fatal(fmt.Sprint(len(next)), more, err)
	}
	for _, r := range next {
		if r.ID >= cursor {
			t.Fatal("pagination duplicated a run")
		}
	}
	empty, more, err := s.WorkDeliveryRecords(other.ID, 0, "bob", false)
	if err != nil || more || len(empty) != 0 {
		t.Fatal(empty, more, err)
	}
	preparation := plan
	preparation.PreparationRequest = &DeliveryRequest{Environment: "test"}
	prepared := insert(preparation, "alice", "success")
	plan.PreparationRunID = prepared
	finished := insert(plan, "bob", "failed")
	adminRows, _, err := s.workDeliveryRunPage(work.ID, 0, "admin", true, 1)
	if err != nil || len(adminRows) != 1 || adminRows[0].ID != finished {
		t.Fatal("missing effective execution", err)
	}
	adminRows, _, err = s.workDeliveryRunPage(work.ID, finished, "admin", true, 1)
	if err != nil || len(adminRows) != 1 || adminRows[0].ID >= prepared {
		t.Fatal("prepared stage appeared on following page", err)
	}
	alice, _, err := s.WorkDeliveryRecords(work.ID, 0, "alice", false)
	if err != nil || alice[0].ID != prepared || alice[0].Record.ExecutionID != 0 || alice[0].Record.Continue || alice[0].Record.Status != "preparation_finished" {
		t.Fatal("should retain only visible stage", err, alice)
	}
	current := Change{ID: 42, Kind: "code", Status: ChangeReady, Service: "orders", Reference: "feature"}
	plan.Scope = &DeliveryScope{WorkItems: []WorkItem{*work}, Changes: []Change{current}}
	plan.Nodes = []DeliveryNode{{ID: "ship", Kind: "deploy", Service: current.Service}}
	step := DeliveryStep{NodeID: "ship", Service: current.Service, Status: "success"}
	covered := insert(plan, "alice", "success", step)
	step.Status = "failed"
	last := insert(plan, "alice", "failed", step)
	insert(plan, "bob", "failed", step)
	environments, err := s.workChangeEnvironments(work.ID, current, "alice", false)
	otherChange := current
	otherChange.ID++
	matrix, mErr := s.workEnvironmentMatrix(work.ID, []Change{current, otherChange}, "alice", false)
	if mErr != nil || len(matrix) != 2 || len(matrix[1].Cells) != len(environments) {
		t.Fatal("incomplete matrix", mErr)
	}
	for i, env := range environments {
		if matrix[0].Cells[i] != env || matrix[1].Cells[i].Status != "no_receipt" || matrix[1].Cells[i].RunID != 0 {
			t.Fatal("leaked across change ids", matrix)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range environments {
		if env.Environment != "test" {
			continue
		}
		if env.RunID != last || env.RunStatus != "failed" || env.Status != "step_failed" || env.CoveredBy != covered {
			t.Fatalf("latest visible attempt and earlier coverage: %+v", env)
		}
		return
	}
	t.Fatal("missing environment receipts")
}

func TestWorkChangeEnvironmentEvidenceUsesCurrentContentAndNode(t *testing.T) {
	current := Change{ID: 9, Kind: "code", Service: "orders", Reference: "feature", Status: ChangeReady}
	run := &DeliveryRun{Status: "success", Plan: DeliveryPlan{Scope: &DeliveryScope{Changes: []Change{current}}, Nodes: []DeliveryNode{{ID: "ship", Kind: "deploy", Service: "orders"}}}, Steps: []DeliveryStep{{NodeID: "ship", Service: "orders", Status: "success"}}}
	check := func(want string) {
		t.Helper()
		if got := workChangeSnapshotStatus(run, current, deliveryWorkProof(current)); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check("covered")
	run.Steps[0].ManualRecovery = &DeliveryManualRecovery{}
	check("manual_evidence")
	run.Steps[0].ManualRecovery = nil
	run.Steps[0].Status = "manual_done"
	check("manual_evidence")
	run.Steps[0].Status = "success"
	run.Plan.SkippedNodes = map[string]string{"ship": "不适用"}
	check("skipped")
	run.Plan.SkippedNodes = nil
	run.Steps[0].Service = "other"
	check("snapshot_only")
	run.Status = "failed"
	check("snapshot_only")
	run.Steps = []DeliveryStep{{NodeID: "ship", Service: "orders", Status: "success"}, {NodeID: "ship", Service: "other", Status: "failed"}}
	check("steps_succeeded")
	run.Steps[0].Status = "failed"
	check("step_failed")
	run.Steps[0].Status = "uncertain"
	check("step_uncertain")
	run.Steps[0].Status = "skipped"
	check("skipped")
	current.Reference = "later"
	check("changed")
	run.Plan.PreparationRequest = &DeliveryRequest{}
	check("")
}

func TestDeliveryProjectionAfterManualDisposition(t *testing.T) {
	run := &DeliveryRun{Owner: "alice", Status: "failed", Steps: []DeliveryStep{
		{NodeID: "warm", Kind: "manual", Status: "skipped"},
		{NodeID: "verified", Kind: "manual", Status: "manual_done"},
		{NodeID: "ship", Kind: "deploy", Name: "发布", Status: "failed", Detail: "实例未启动"},
	}}
	task := researchRunSummary(run)
	if task.NodeID != "ship" || task.Progress != "2 / 3" || task.BlockedReason != "实例未启动" {
		t.Fatalf("wrong failure: %+v", task)
	}
	run.Status, run.Steps[2].Status = "running", "uncertain"
	task = researchRunSummary(run)
	if !recordForRun(run, task).ReviewReceipt || task.Kind != "exception" || !strings.Contains(task.NextAction, "不要重试") {
		t.Fatalf("missing receipt warning: %+v", task)
	}
	run.Status, run.Steps[2].Status = "completed_with_exceptions", "manual_done"
	task = researchRunSummary(run)
	if task.NodeID != "" || task.Progress != "3 / 3" || len(task.Assignees) > 0 || !strings.Contains(task.NextAction, "处置") {
		t.Fatalf("exception was not terminal: %+v", task)
	}
	run.Status, run.Steps = "success", []DeliveryStep{{Status: "success", ManualRecovery: &DeliveryManualRecovery{}}}
	run.Plan.PreparationRunID = 1
	record := recordForRun(run, researchRunSummary(run))
	if !record.ManualEvidence || !strings.Contains(record.NextAction, "人工确认") || record.Status != "success" {
		t.Fatalf("lost provenance: %+v", record)
	}
}
