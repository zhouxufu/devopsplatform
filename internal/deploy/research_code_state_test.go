package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func recoveryFlowFixture(t *testing.T) (*Store, *DeliveryRun, *CodePreparation) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.UpsertEnvironment(Environment{Name: "dev", DisplayName: "开发"}); err != nil {
		t.Fatal(err)
	}
	w := &WorkItem{Title: "冲突隔离测试", Source: "manual", Kind: "bug", Owner: "alice"}
	if err = s.CreateWorkItem(w); err != nil {
		t.Fatal(err)
	}
	c := &Change{Title: "代码", Kind: "code", Service: "orders", Reference: "feature/fix", Owner: "alice"}
	if err = s.CreateChange(c); err != nil {
		t.Fatal(err)
	}
	if err = s.SetChangeWorkItems(c.ID, []int64{w.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetChangeReady(c.ID, true); err != nil {
		t.Fatal(err)
	}
	tpl := &DeliveryTemplate{Name: "冲突恢复", Mode: "version", Workbench: "research", Owner: "alice", Nodes: []DeliveryNode{{ID: "code", Kind: "code-prepare", Name: "代码准备", Policies: map[string]CodePolicy{"orders": {Mode: "integration", TargetBranch: "dev"}}}, {ID: "confirm", Kind: "manual", Name: "后续确认", AssigneeSource: "work_item_resolvers", ApprovalMode: "all", Instructions: "人工核对"}}}
	if err = saveUnifiedPreparationFixture(s, tpl); err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateResearchFlow(DeliveryRequest{TemplateID: tpl.ID, SourceType: "work_items", WorkItemIDs: []int64{w.ID}, Environment: "dev"}, nil, []string{"alice"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := s.deliveryPolicy("dev")
	if err != nil {
		t.Fatal(err)
	}
	p := &CodePreparation{ID: "conflict-recovery", Owner: "alice", State: "conflict", Message: "fixture conflict", PreparationRunID: run.ID, Request: *run.Plan.PreparationRequest, PolicyRevision: policy.Revision, ScopeDigest: codeScopeDigest(run.Plan.Scope)}
	if err = s.saveCodePreparation(p); err != nil {
		t.Fatal(err)
	}
	run.Status = "running"
	run.Steps[0].Status = "running"
	run.Steps[0].Detail = p.ID
	if err = s.saveDeliveryRun(run); err != nil {
		t.Fatal(err)
	}
	return s, run, p
}

func TestResearchCodeBlockedProjectionAndRecovery(t *testing.T) {
	s, run, p := recoveryFlowFixture(t)
	originalRevision, digest := run.Revision, run.Digest
	// Reading an old running ledger reflects the child without any ledger write.
	got := s.DeliveryRun(run.ID)
	if got.Status != "blocked" || got.Steps[0].Status != "blocked" || got.Steps[0].Detail != p.ID {
		t.Fatalf("missing conflict projection: %+v", got)
	}
	raw, err := scanDeliveryRun(s.db.QueryRow(deliveryRunSelect+` WHERE id=?`, run.ID))
	if err != nil || raw.Status != "running" || raw.Revision != originalRevision {
		t.Fatal("read mutated ledger", raw, err)
	}
	summary := s.researchSummary(raw)
	if summary.Status != "blocked" || summary.Kind != "code-conflict" || summary.PreparationID != p.ID || len(summary.Assignees) != 1 {
		t.Fatal("owned inbox lost recovery", summary)
	}
	tasks, err := s.ResearchTasks("alice", "todo")
	if err != nil || len(tasks) != 1 || tasks[0].Status != "blocked" || tasks[0].PreparationID != p.ID {
		t.Fatal("recovery task missing", tasks, err)
	}
	s.reconcileResearchPreparation(p.ID)
	persisted, err := scanDeliveryRun(s.db.QueryRow(deliveryRunSelect+` WHERE id=?`, run.ID))
	if err != nil || persisted.Status != "blocked" {
		t.Fatal("worker state not persisted", persisted, err)
	}
	if err = s.preparationSourceValid(p); err != nil {
		t.Fatal("blocked parent prevents original task recovery", err)
	}
	rev := persisted.Revision
	s.reconcileResearchPreparation(p.ID)
	if s.DeliveryRun(run.ID).Revision != rev {
		t.Fatal("duplicate callback changed revision")
	}
	p.State = "merging"
	p.LeaseUntil = time.Now().Add(time.Minute).Unix()
	if err = s.saveCodePreparation(p); err != nil {
		t.Fatal(err)
	}
	s.reconcileResearchPreparation(p.ID)
	got = s.DeliveryRun(run.ID)
	if got.Status != "running" || got.Steps[0].Detail != p.ID || got.Digest != digest || len(got.Steps[0].Reviews) != len(run.Steps[0].Reviews) {
		t.Fatal("recovery replaced scope/task", got)
	}
	p.State = "ready"
	p.LeaseUntil = 0
	if err = s.saveCodePreparation(p); err != nil {
		t.Fatal(err)
	}
	s.reconcileResearchPreparation(p.ID)
	got = s.DeliveryRun(run.ID)
	if got.Status != "waiting_confirmation" || got.Steps[0].Status != "success" || got.Steps[1].Status == "success" {
		t.Fatal("recovery bypassed next human gate", got)
	}
	// A stale parent cannot overwrite the recovered ledger.
	if err = s.saveDeliveryRun(run); err != ErrRunConflict {
		t.Fatal("stale revision accepted", err)
	}
}

func TestResearchCodeRecoveryStatesAndBoundaries(t *testing.T) {
	for _, state := range []string{"conflict", "uncertain", "failed", "merging", "building"} {
		t.Run(state, func(t *testing.T) {
			s, run, p := recoveryFlowFixture(t)
			p.State = state
			p.LeaseUntil = 0
			if err := s.saveCodePreparation(p); err != nil {
				t.Fatal(err)
			}
			s.reconcileResearchPreparation(p.ID)
			if got := s.DeliveryRun(run.ID); got.Status != "blocked" {
				t.Fatal("blocked code reported running", got)
			}
			// Frozen source drift still blocks resumption.
			p.ScopeDigest = "changed"
			if err := s.preparationSourceValid(p); err == nil {
				t.Fatal("scope validation bypassed")
			}
			for _, terminal := range []string{"canceled", "rejected", "failed", "success"} {
				raw, err := scanDeliveryRun(s.db.QueryRow(deliveryRunSelect+` WHERE id=?`, run.ID))
				if err != nil {
					t.Fatal(err)
				}
				raw.Status = terminal
				if err = s.saveDeliveryRun(raw); err != nil {
					t.Fatal(err)
				}
				s.reconcileResearchPreparation(p.ID)
				if got := s.DeliveryRun(run.ID); got.Status != terminal {
					t.Fatal("terminal workflow resurrected", got)
				}
			}
		})
	}
}

func TestResearchWorkerFailurePersistsBlockedParent(t *testing.T) {
	s, run, p := recoveryFlowFixture(t)
	p.State = "merging"
	p.ScopeDigest = "drift"
	p.LeaseUntil = time.Now().Add(time.Minute).Unix()
	if err := s.saveCodePreparation(p); err != nil {
		t.Fatal(err)
	}
	s.performCodePreparation(p, nil, false) // Fails frozen scope before Git or build.
	raw, err := scanDeliveryRun(s.db.QueryRow(deliveryRunSelect+` WHERE id=?`, run.ID))
	if err != nil || raw.Status != "blocked" || s.CodePreparation(p.ID).State != "failed" {
		t.Fatal("failure callback lost", raw, err)
	}
	if _, err = s.AdvanceResearchFlow(context.Background(), run.ID, "alice", nil); err != nil {
		t.Fatal("blocked task cannot be inspected", err)
	}
}

func TestResearchFailedBuildRetryPointsToLatestOriginalReceipt(t *testing.T) {
	store, preparationRun, preparation := recoveryFlowFixture(t)
	build := PreparedBuild{Service: "orders", Commit: strings.Repeat("a", 40), Status: "failed"}
	failedRun := func(trigger string) int64 {
		t.Helper()
		run := &PipelineRun{
			Service: build.Service, Branch: build.Commit, Actor: preparation.Owner, Trigger: trigger,
			Stages: []Stage{{Name: "Java 构建", Status: "failed"}},
		}
		if err := store.CreateRun(run); err != nil {
			t.Fatal(err)
		}
		store.FinishRun(run.ID, "failed")
		return run.ID
	}
	firstID := failedRun(buildAttemptTrigger(preparation, &build))
	build.PreviousRunIDs = []int64{firstID}
	build.RunID = failedRun(buildAttemptTrigger(preparation, &build))
	preparation.State, preparation.Builds = "failed", []PreparedBuild{build}
	if err := store.saveCodePreparation(preparation); err != nil {
		t.Fatal(err)
	}
	task := &ServiceDeployment{
		ID: strings.Repeat("b", 32), CodeID: preparation.ID, PreparationID: preparationRun.ID,
		State: "blocked", Stage: "building", Message: "代码准备 failed：原构建失败", Owner: preparation.Owner, RunID: firstID,
		Grant: ServiceDeploymentGrant{Spec: ServiceDeploymentSpec{Service: build.Service, Environment: "dev"}},
	}
	if err := store.saveServiceDeployment(task); err != nil {
		t.Fatal(err)
	}
	type buildReceipt struct {
		RunID        int64   `json:"run_id"`
		Previous     []int64 `json:"previous_build_ids"`
		BuildService string  `json:"failed_build_service"`
		Message      string  `json:"message"`
	}
	receipt := func() buildReceipt {
		t.Helper()
		data, err := json.Marshal(store.serviceDeploymentReceipt(task))
		if err != nil {
			t.Fatal(err)
		}
		var view buildReceipt
		if err = json.Unmarshal(data, &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	got := receipt()
	if got.RunID != build.RunID || got.BuildService != build.Service || !slices.Equal(got.Previous, []int64{firstID}) || !strings.Contains(got.Message, "Java 构建") {
		t.Fatalf("wanted the failed retry and its original build, got %+v", got)
	}
	original, err := store.serviceDeployment(task.ID)
	if err != nil || original.RunID != firstID || task.RunID != firstID {
		t.Fatal("reading the retry changed the original task", original, err)
	}
	summary := store.researchSummary(store.DeliveryRun(preparationRun.ID))
	if !strings.Contains(summary.NextAction, fmt.Sprintf("orders 构建 #%d", build.RunID)) || strings.Contains(summary.NextAction, "冲突") {
		t.Fatalf("incorrect guidance for a compilation failure: %s", summary.NextAction)
	}
	task.Grant.Spec.Environment = "test"
	if got = receipt(); got.RunID != firstID || got.BuildService != "" {
		t.Fatal("used a receipt from another environment", got)
	}
	task.Grant.Spec.Environment = "dev"
	preparation.Builds[0].RunID = failedRun("manual")
	if err = store.saveCodePreparation(preparation); err != nil {
		t.Fatal(err)
	}
	if got = receipt(); got.RunID != firstID || got.BuildService != "" {
		t.Fatal("attached an unrelated build of the same commit", got)
	}
}
