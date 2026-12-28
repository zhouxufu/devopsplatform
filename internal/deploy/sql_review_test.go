package deploy

import (
	"strings"
	"testing"
)

func TestDeliverySQLReview(t *testing.T) {
	store, _, _ := deliveryFixture(t)
	dev := Environment{Name: "dev", DisplayName: "开发", Purpose: "development"}
	if err := store.UpsertEnvironment(dev); err != nil {
		t.Fatal(err)
	}
	plan := func() DeliveryPlan {
		return DeliveryPlan{Environment: dev, StrategyKind: "custom", Nodes: []DeliveryNode{{Kind: "mysql", ID: "sql"}},
			SQLPlans: []*SQLExecutionPlan{{NodeID: "sql", Mode: "ddl", Statements: []SQLStatement{{Skip: true}, {Skip: false}}}}}
	}
	mixed := plan()
	if err := store.resolveSQLReview(&mixed); err != nil || !requiresDeliveryApproval(&mixed) || len(mixed.Checks) != 1 || mixed.Checks[0].Code != "SQL_REVIEWER_REQUIRED" {
		t.Fatal(err, mixed.Checks)
	}
	noop := plan()
	noop.SQLPlans[0].Statements[1].Skip = true
	if err := store.resolveSQLReview(&noop); err != nil || requiresDeliveryApproval(&noop) || len(noop.Blockers) > 0 {
		t.Fatal(err, noop.Blockers)
	}
	for _, kind := range []string{"approval", "redis"} {
		withGate := noop
		withGate.Nodes = append(withGate.Nodes, DeliveryNode{ID: "gate", Kind: kind})
		if !requiresDeliveryApproval(&withGate) {
			t.Fatal("missing gate", kind)
		}
	}
	legacy := noop
	legacy.SQLWriteReview = ""
	if !requiresDeliveryApproval(&legacy) {
		t.Fatal("lost historical SQL review")
	}
	if _, err := store.db.Exec(`INSERT INTO deploy_meta(key,value) VALUES('workbench_policy:dbms:dev','{"change_approval":false}')`); err != nil {
		t.Fatal(err)
	}
	if !requiresDeliveryApproval(&mixed) {
		t.Fatal("lost frozen review")
	}
	for _, kind := range []string{"custom", "standard"} {
		exempt := plan()
		exempt.StrategyKind = kind
		if err := store.resolveSQLReview(&exempt); err != nil || requiresDeliveryApproval(&exempt) || len(exempt.Blockers) > 0 || exempt.SQLWriteReview != sqlDevelopmentExempt {
			t.Fatal(kind, err, exempt.Blockers)
		}
		if publicationResourceDigest(&mixed) == publicationResourceDigest(&exempt) {
			t.Fatal("policy change lost")
		}
	}
	protected := plan()
	protected.Environment.Protected = true
	protected.Environment.Approvers = "bob"
	if err := store.resolveSQLReview(&protected); err != nil || !requiresDeliveryApproval(&protected) {
		t.Fatal("missing protected review", err)
	}
}

func TestDevelopmentSQLReviewExecution(t *testing.T) {
	store, manager, db, table := sqlTargetFixture(t)
	env := *store.GetEnvironment("test")
	env.Purpose = "development"
	env.Approvers = ""
	if err := store.UpsertEnvironment(env); err != nil {
		t.Fatal(err)
	}
	script := "CREATE TABLE " + table + " (id BIGINT NOT NULL PRIMARY KEY) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4"
	if _, err := db.Exec(script); err != nil {
		t.Fatal(err)
	}
	makeRequest := func(script string) DeliveryRequest {
		change := sqlChangeFixture(t, store, script)
		tpl := &DeliveryTemplate{Name: change.Title + script, Mode: "fixed", Owner: "alice", Nodes: []DeliveryNode{{ID: "sql", Kind: "mysql", Name: "SQL", ChangeIDs: []int64{change.ID}}}}
		if err := store.SaveDeliveryTemplate(tpl); err != nil {
			t.Fatal(err)
		}
		return DeliveryRequest{Environment: "test", TemplateID: tpl.ID}
	}
	run, err := store.CreateDeliveryRun(makeRequest(script), "alice", manager)
	if err != nil || run.Status != "approved" || run.Plan.SQLWriteReview != sqlNoWrite {
		t.Fatal(run, err)
	}
	next, err := store.AdvanceDeliveryRun(run.ID, "alice", false, manager)
	if err != nil || next.Steps[0].Status != "success" {
		t.Fatal(next, err)
	}
	req := makeRequest("INSERT INTO " + table + " (id) VALUES (7)")
	if _, err = store.CreateDeliveryRun(req, "alice", manager); err == nil || !strings.Contains(err.Error(), "审核人") {
		t.Fatal(err)
	}
	if _, err = store.db.Exec(`INSERT INTO deploy_meta(key,value) VALUES('workbench_policy:dbms:test','{"change_approval":false}')`); err != nil {
		t.Fatal(err)
	}
	run, err = store.CreateDeliveryRun(req, "alice", manager)
	if err != nil || run.Status != "approved" || run.Plan.SQLWriteReview != sqlDevelopmentExempt {
		t.Fatal(run, err)
	}
	if _, err = store.db.Exec("DELETE FROM deploy_meta WHERE key='workbench_policy:dbms:test'"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.AdvanceDeliveryRun(run.ID, "alice", false, manager); err == nil || !strings.Contains(err.Error(), "收紧") {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
