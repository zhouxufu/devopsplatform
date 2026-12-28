package deploy

import (
	"encoding/json"
	"strings"
	"testing"
)

func technicalFixture(t *testing.T) (*Store, *ServiceDeployment, *DeliveryRun) {
	t.Helper()
	s, _, _ := deliveryFixture(t)
	id := standardNodeID("manual", "orders", "", "120")
	n := DeliveryNode{Kind: "manual", Name: "独立核对", ID: id, ChangeIDs: []int64{120}, Service: "orders"}
	p := &SQLExecutionPlan{Mode: "ddl", NodeID: "sql", Database: "orders", Connection: "conn", ChangeIDs: []int64{96}, Statements: []SQLStatement{{Action: "create-table", ChangeID: 96, Skip: true}}}
	plan := DeliveryPlan{Environment: Environment{Name: "test", Purpose: "test"}, ExecutionMode: dependencyExecution, SQLWriteReview: sqlNoWrite, SQLPlans: []*SQLExecutionPlan{p}, Nodes: []DeliveryNode{{ID: "sql", Kind: "mysql"}, n}, Scope: &DeliveryScope{Changes: []Change{
		{ID: 96, Service: "orders", Kind: "mysql"},
		{ID: 120, Owner: "alice", Service: "orders", Kind: "manual", RiskLevel: "medium", Summary: "核对 guest_pool_read"},
	}}}
	run := &DeliveryRun{Owner: "alice", ID: 58, Plan: plan, Revision: 4, Digest: "scope", Status: "running", Steps: []DeliveryStep{{NodeID: "sql", Kind: "mysql", Status: "success"}, {NodeID: id, Name: "结构", Kind: "manual", Status: "pending"}}}
	task := &ServiceDeployment{ID: strings.Repeat("c", 32), State: "running", Stage: "delivery", DeliveryID: 58, Owner: "alice", Authority: "mcp", AuthorityKeyID: "key", Grant: ServiceDeploymentGrant{Spec: ServiceDeploymentSpec{Environment: "test"}, Digest: "grant", Change: &changeDeploymentGrant{Batch: &publicationScope{}, Request: DeliveryRequest{TechnicalChecks: []TechnicalCheck{{ChangeID: 120, SQLChangeID: 96, Kind: "sql_schema"}}}}}}
	b, _ := json.Marshal(plan)
	steps, _ := json.Marshal(run.Steps)
	if _, err := s.db.Exec(`INSERT INTO delivery_runs(id,plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(58,?,'scope','running',?,'{}','alice','',0,4)`, string(b), string(steps)); err != nil {
		t.Fatal(err)
	}
	return s, task, run
}

func TestTechnicalSchemaReceipt(t *testing.T) {
	s, task, run := technicalFixture(t)
	st := s.pendingRecord(run)
	if st == nil || s.schemaReceipt(task, run, st) != nil {
		t.Fatal("cannot replace missing SQL evidence")
	}
	if v := s.serviceDeploymentReceipt(task); v.PendingRecord == nil || v.Context.Decision.NextAction != "wait_for_human" || v.PollAfter != 0 {
		t.Fatal(v)
	}
	digest := sqlChangeDigest(run.Plan.SQLPlans[0], 96)
	if _, err := s.db.Exec(`INSERT INTO sql_execution_ledger(connection,database_name,change_id,digest,status,run_id,node_id,detail) VALUES('conn','orders',96,?,'success',58,'sql','')`, digest); err != nil {
		t.Fatal(err)
	}
	proof := s.schemaReceipt(task, run, st)
	if proof == nil || proof.Ref != "delivery:58/node:sql" {
		t.Fatal(proof)
	}
	if v := s.serviceDeploymentReceipt(task); v.PendingRecord != nil || v.PollAfter == 0 {
		t.Fatal(v)
	}
	run.Plan.SQLPlans[0].Statements[0].Table = "changed"
	if s.schemaReceipt(task, run, st) != nil {
		t.Fatal("drift")
	}
	run.Plan.SQLPlans[0].Statements[0].Table = ""
	run.Steps[0].Status = "uncertain"
	if s.schemaReceipt(task, run, st) != nil || s.pendingRecord(run) != nil {
		t.Fatal("uncertain")
	}
	run.Steps[0].Status = "success"
	selected := *st
	selected.TechnicalReceipt = proof
	if _, err := s.advanceSelectedDeliveryStep(run, "alice", true, nil, nil, nil, &selected, "结构回读"); err != nil {
		t.Fatal(err)
	}
	got := s.deliveryRunLedger(58)
	if got.Steps[1].TechnicalReceipt == nil || len(got.Steps[1].Reviews) != 0 || got.Steps[1].Status != "success" || s.pendingRecord(got) != nil {
		t.Fatal(got.Steps)
	}
	if _, err := s.advanceSelectedDeliveryStep(&DeliveryRun{ID: 58, Plan: run.Plan, Revision: 4, Owner: "alice", Status: "running", Steps: []DeliveryStep{run.Steps[0], selected}}, "alice", true, nil, nil, nil, &selected, "重复"); err == nil {
		t.Fatal("stale revision accepted")
	}
}

func TestTechnicalBoundaries(t *testing.T) {
	_, task, run := technicalFixture(t)
	checks := task.Grant.Change.Request.TechnicalChecks
	if err := validateTechnicalChecks(&run.Plan, "alice", checks); err != nil {
		t.Fatal(err)
	}
	if validateTechnicalChecks(&run.Plan, "alice", append(checks, checks[0])) == nil || validateTechnicalChecks(&run.Plan, "bob", checks) == nil {
		t.Fatal("duplicate or foreign")
	}
	for name, mutate := range map[string]func(*DeliveryPlan){
		"protected": func(p *DeliveryPlan) { p.Environment.Protected = true },
		"prod":      func(p *DeliveryPlan) { p.Environment.Purpose = "production" },
		"explicit":  func(p *DeliveryPlan) { p.Template.Nodes = p.Nodes },
		"verify":    func(p *DeliveryPlan) { p.Nodes[1].XXLJobVerification = true },
		"approval":  func(p *DeliveryPlan) { p.Nodes[1].Approvers = []string{"bob"} },
		"write":     func(p *DeliveryPlan) { p.SQLPlans[0].Statements[0].Skip = false },
		"other app": func(p *DeliveryPlan) { p.Scope.Changes[0].Service = "other" },
		"high risk": func(p *DeliveryPlan) { p.Scope.Changes[1].RiskLevel = "high" },
	} {
		t.Run(name, func(t *testing.T) {
			var p DeliveryPlan
			b, _ := json.Marshal(run.Plan)
			if err := json.Unmarshal(b, &p); err != nil {
				t.Fatal(err)
			}
			mutate(&p)
			if validateTechnicalChecks(&p, "alice", checks) == nil {
				t.Fatal(name)
			}
		})
	}
}

func TestTechnicalExternalReadback(t *testing.T) {
	s, task, run := technicalFixture(t)
	check := TechnicalCheck{Kind: "external_readback", ChangeID: 120, Target: "guest_pool_read"}
	task.Grant.Change.Request.TechnicalChecks = []TechnicalCheck{check}
	if err := s.saveServiceDeployment(task); err != nil {
		t.Fatal(err)
	}
	if v := s.serviceDeploymentReceipt(task); v.PendingRecord == nil || v.PendingRecord.Check == nil || v.Context.Decision.NextAction != "collect_readback" {
		t.Fatal(v)
	}
	st := s.pendingRecord(run)
	proof := externalReadback{TaskID: task.ID, Revision: run.Revision, ChangeID: 120, Target: check.Target, Ref: "lookup-12", Outcome: "matched"}
	if _, err := s.externalReceipt(run, st, "alice", "key", proof); err != nil {
		t.Fatal(err)
	}
	if _, err := s.externalReceipt(run, st, "alice", "other", proof); err == nil {
		t.Fatal("foreign key")
	}
	for _, mutate := range []func(*externalReadback){
		func(p *externalReadback) { p.Revision-- }, func(p *externalReadback) { p.Target = "other" }, func(p *externalReadback) { p.Outcome = "partial" }, func(p *externalReadback) { p.Ref = "" }, func(p *externalReadback) { p.ChangeID++ },
	} {
		bad := proof
		mutate(&bad)
		if _, err := s.externalReceipt(run, st, "alice", "key", bad); err == nil {
			t.Fatal(bad)
		}
	}
	task.ReceiptUnknown = true
	if v := s.serviceDeploymentReceipt(task); v.PendingRecord != nil || v.PollAfter != 0 || v.Context.Decision.Decision != "uncertain" {
		t.Fatal(v)
	}
}
