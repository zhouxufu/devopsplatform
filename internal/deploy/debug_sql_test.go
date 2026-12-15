package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestDebugSQLReviewAndSessionHints(t *testing.T) {
	store, _, _ := resourceGroupFixture(t)
	first := &WorkItem{Kind: "requirement", Source: "manual", Title: "补偿", Owner: "alice"}
	second := &WorkItem{Kind: "bug", Source: "manual", Title: "另一项", Owner: "alice"}
	for _, w := range []*WorkItem{first, second} {
		if err := store.CreateWorkItem(w); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	registerDebugSQLRoutes(mux, store)
	add := func(owner, status string, work int64) string {
		id := randomToken()
		_, err := store.db.Exec(`INSERT INTO change_events(operation_id,actor,service,environment,session_ref,work_item_id,promoted_id,digest,status,created_at,started_at,document,detail)
			VALUES(?,?,'orders','dev','same-window',?,0,'digest',?,0,1,'{}','')`, id, owner, work, status)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	add("bob", "success", second.ID)
	ok := add("alice", "success", first.ID)
	unknown := add("alice", "uncertain", first.ID)
	free := add("alice", "success", 0)
	hint := func() sqlWorkHint {
		res := policyRequest(t, mux, "GET", debugSQLPath+"?unassigned_only=true&suggest=true", "alice", "member", nil)
		var payload struct {
			Suggestions map[string]sqlWorkHint `json:"suggestions"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil || res.Code != 200 {
			t.Fatal(res.Body.String())
		}
		return payload.Suggestions["same-window"]
	}
	if h := hint(); h.ID != first.ID || h.Title != first.Title {
		t.Fatal(h)
	}
	add("alice", "success", second.ID)
	if h := hint(); h.ID != 0 {
		t.Fatal("ambiguous session suggested", h)
	}
	check := func(pending int) {
		r, _ := http.NewRequest("POST", "/", nil)
		r.Header.Set("X-User", "alice")
		hints := store.pendingSQLReview(r, DeliveryRequest{WorkItemIDs: []int64{first.ID}}, nil)
		if len(hints) != 1 || hints[0].Pending != pending || hints[0].Uncertain != 1 || hints[0].WorkItemID != first.ID {
			t.Fatal(hints)
		}
	}
	call := func(path, actor string, sel changeEventSelection, status int) {
		res := policyRequest(t, mux, "POST", debugSQLPath+path, actor, "member", sel)
		if res.Code != status {
			t.Fatal(path, res.Code, res.Body.String())
		}
	}
	sel := changeEventSelection{IDs: []string{free}, Decision: "ignore", Reason: "调试数据已撤销"}
	call("/review", "bob", sel, 409)
	sel.IDs = []string{ok, unknown}
	sel.WorkItemID = first.ID
	call("/review", "alice", sel, 409)
	check(1)
	linked := sqlChangeFixture(t, store, "INSERT INTO credits (amount) VALUES (10)")
	if _, err := store.db.Exec(`INSERT INTO work_item_changes(work_item_id,change_id) VALUES(?,?)`, first.ID, linked.ID); err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("POST", "/", nil)
	r.Header.Set("X-User", "alice")
	req := DeliveryRequest{SourceType: "changes", SourceChangeIDs: []int64{linked.ID}}
	for _, scope := range []*DeliveryScope{nil, {Type: "changes", Changes: []Change{*store.GetChange(linked.ID)}}} {
		if hints := store.pendingSQLReview(r, req, scope); len(hints) != 1 || hints[0].WorkItemID != first.ID || hints[0].Pending != 1 {
			t.Fatal("linked change omitted SQL review", hints)
		}
	}
	sel.IDs = []string{ok}
	call("/review", "alice", sel, 200)
	call("/review", "alice", sel, 200)
	check(0)
	if e, err := store.changeEvent(ok); err != nil || e.IgnoreReason != sel.Reason || e.Status != "success" {
		t.Fatal(e, err)
	}
	call("/promote", "alice", changeEventSelection{IDs: sel.IDs, WorkItemID: first.ID, Intent: "test", Verify: "check"}, 409)
	sel.Decision = "restore"
	call("/review", "alice", sel, 200)
	check(1)
	call("/attach", "alice", changeEventSelection{IDs: []string{ok}, WorkItemID: second.ID, UnassignedOnly: true}, 409)
}

func TestDebugSQLPromotionPreservesDeliveryBoundaries(t *testing.T) {
	store, _, _ := resourceGroupFixture(t)
	work := &WorkItem{Kind: "requirement", Source: "manual", Title: "分批补偿", Owner: "alice"}
	if err := store.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	doc, err := json.Marshal(debugSQLDocument{Script: SQLChange{
		ResourceAlias: "db", Content: "INSERT INTO credits (order_id, amount) VALUES (1, 10)", MaxAffectedRows: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	ops := []string{randomToken(), randomToken(), randomToken()}
	for i, op := range ops {
		_, err := store.db.Exec(`INSERT INTO change_events(operation_id,actor,service,environment,session_ref,work_item_id,change_id,promoted_id,digest,status,created_at,started_at,document,detail)
			VALUES(?,'alice','orders','dev','',?,?,0,'same','success',0,1,?,'')`, op, work.ID, 100+i, string(doc))
		if err != nil {
			t.Fatal(err)
		}
	}
	selection := changeEventSelection{IDs: ops, SeparateIDs: ops[2:], WorkItemID: work.ID, Intent: "累计两次", Verify: "核对总数"}
	events, err := store.mutateChangeEvents(context.Background(), "alice", selection, true)
	if err != nil {
		t.Fatal(err)
	}
	first, second := events[0].PromotedID, events[2].PromotedID
	if first == 0 || events[1].PromotedID != first || second <= first {
		t.Fatal("wrong mapping for repeated SQL", first, events[1].PromotedID, second)
	}
	last := sqlChangeFixture(t, store, "UPDATE audit SET processed=1 WHERE id=1")
	nodes := []DeliveryNode{
		{ID: "sql", Kind: "mysql", ChangeIDs: []int64{first, second, last.ID}},
		{ID: "check", Kind: "manual", DependsOn: []string{"sql"}},
	}
	expanded, _, err := store.expandDeliveryResourceNodes(nodes, nil, "test")
	if err != nil || len(expanded) != 4 || len(expanded[3].DependsOn) != 3 {
		t.Fatal("missing split or downstream prerequisite", expanded, err)
	}
	for i, id := range nodes[0].ChangeIDs {
		if len(expanded[i].ChangeIDs) != 1 || expanded[i].ChangeIDs[0] != id || expanded[3].DependsOn[i] != expanded[i].ID {
			t.Fatal("split reordered changes or lost a prerequisite", expanded)
		}
	}
	nodes[0].ChangeIDs = []int64{first, last.ID}
	ordinary, _, err := store.expandDeliveryResourceNodes(nodes, nil, "test")
	if err != nil || len(ordinary) != 2 || ordinary[0].ID != "sql" {
		t.Fatal("ordinary changes should retain the original SQL node", ordinary, err)
	}
}

func TestDebugSQLMySQLReceiptAndPromotion(t *testing.T) {
	store, manager, db, table := sqlTargetFixture(t)
	env := Environment{Name: "dev", DisplayName: "开发", Purpose: "development"}
	if err := store.UpsertEnvironment(env); err != nil {
		t.Fatal(err)
	}
	resources := store.ApplicationResources("orders")
	resources.Bindings = append(resources.Bindings, ApplicationEnvironmentResource{Alias: "db", Environment: "dev", Connection: "qa-mysql", Config: map[string]string{"database": "delivery_qa"}})
	if err := store.SaveApplicationResources("orders", resources); err != nil {
		t.Fatal(err)
	}
	work := &WorkItem{Kind: "requirement", Source: "manual", Title: "SQL 调试验证", Owner: "alice"}
	if err := store.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE " + table + " (id INT AUTO_INCREMENT PRIMARY KEY, note VARCHAR(32)) ENGINE=InnoDB"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDebugSQLRoutes(mux, store)
	request := debugSQLRequest{Service: "orders", Environment: "dev", ResourceAlias: "db", SessionRef: "agent-session-qa",
		SQL: "INSERT INTO " + table + " (note) VALUES ('qa')", MaxAffectedRows: 1}
	call := func(method, path, actor string, value any, status int) []byte {
		t.Helper()
		reply := policyRequest(t, mux, method, debugSQLPath+path, actor, "member", value)
		if reply.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, reply.Code, reply.Body.String())
		}
		return reply.Body.Bytes()
	}
	call("POST", "/preview", "alice", request, 409)
	if _, err := store.db.Exec(`INSERT INTO deploy_meta(key,value) VALUES(?,?)`, "workbench_policy:dbms:dev", `{"change_approval":false}`); err != nil {
		t.Fatal(err)
	}
	prod := request
	prod.Environment = "prod"
	call("POST", "/preview", "alice", prod, 409)
	call("POST", "/preview", "local", request, 403)
	run := func() *changeEvent {
		t.Helper()
		var preview struct {
			Event *changeEvent `json:"event"`
		}
		if err := json.Unmarshal(call("POST", "/preview", "alice", request, 200), &preview); err != nil {
			t.Fatal(err)
		}
		op := "/" + preview.Event.OperationID
		call("POST", op+"/execute", "bob", nil, 409)
		call("POST", op+"/execute", "alice", nil, 200)
		call("POST", op+"/execute", "alice", nil, 200)
		deadline := time.Now().Add(5 * time.Second)
		for {
			if err := json.Unmarshal(call("GET", op, "alice", nil, 200), &preview); err != nil {
				t.Fatal(err)
			}
			if preview.Event.Status == "success" {
				return preview.Event
			}
			if preview.Event.Status != "running" || time.Now().After(deadline) {
				t.Fatal(preview.Event)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	first, second := run(), run()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected two writes for two operations despite replay: count=%d error=%v", count, err)
	}
	if store.GetChange(first.ChangeID) != nil {
		t.Fatal("debug execution record visible as a delivery change")
	}
	if _, err := store.SetChangeReady(first.ChangeID, true); err == nil {
		t.Fatal("debug execution record accepted by normal readiness")
	}
	if _, err := store.prepareSQLNode(context.Background(), "normal", []int64{first.ChangeID}, "test"); err == nil {
		t.Fatal("debug execution record accepted by normal SQL planner")
	}
	if _, _, err := store.selectDeliveryScope(DeliveryRequest{SourceType: "changes", SourceChangeIDs: []int64{first.ChangeID}}, &DeliveryTemplate{Mode: "version"}); err == nil {
		t.Fatal("debug execution record accepted by release scope")
	}
	if err := store.SaveReleaseDraft(&ReleaseVersion{Title: "调试版本入口检查", Version: "debug-excluded", Owner: "alice"}, VersionScope{ManualChangeIDs: []int64{first.ChangeID}}); err == nil {
		t.Fatal("debug execution record accepted by draft version")
	}
	selection := changeEventSelection{IDs: []string{first.OperationID, second.OperationID}, WorkItemID: work.ID}
	call("POST", "/attach", "bob", selection, 409)
	call("POST", "/attach", "alice", selection, 200)
	call("POST", "/promote", "bob", selection, 409)
	selection.Intent, selection.Verify = "验证测试写入", "检查准确行数"
	call("POST", "/promote", "bob", selection, 200)
	call("POST", "/promote", "bob", selection, 200)
	delivery, err := store.WorkDelivery(work.ID)
	if err != nil || len(delivery.Changes) != 1 || delivery.Changes[0].Status != ChangeReady || delivery.Changes[0].Owner != "alice" {
		t.Fatalf("expected one promoted, ready change: %+v, %v", delivery, err)
	}
	promoted := delivery.Changes[0]
	if promoted.ID == first.ChangeID || promoted.SQL.Content != request.SQL {
		t.Fatal("promote reused the execution identity or changed SQL")
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 2 {
		t.Fatalf("promote executed SQL: count=%d error=%v", count, err)
	}

	third, fourth := run(), run()
	selection.IDs = []string{third.OperationID, fourth.OperationID}
	call("POST", "/attach", "alice", selection, 200)
	selection.SeparateIDs = []string{first.OperationID}
	call("POST", "/promote", "bob", selection, 409)
	selection.SeparateIDs = []string{third.OperationID, third.OperationID}
	call("POST", "/promote", "bob", selection, 409)
	// Third is an intentional additional operation. Fourth is another trial.
	selection.SeparateIDs = []string{third.OperationID}
	call("POST", "/promote", "bob", selection, 200)
	call("POST", "/promote", "bob", selection, 200)
	selection.SeparateIDs = nil
	call("POST", "/promote", "bob", selection, 409)
	extra, err := store.changeEvent(third.OperationID)
	if err != nil || !extra.SeparateDelivery || extra.PromotedID == promoted.ID || extra.PromotedID == 0 {
		t.Fatalf("independent operation lost: %+v %v", extra, err)
	}
	trial, err := store.changeEvent(fourth.OperationID)
	if err != nil || trial.PromotedID != promoted.ID {
		t.Fatalf("trial merged into wrong change: %+v %v", trial, err)
	}
	delivery, err = store.WorkDelivery(work.ID)
	if err != nil || len(delivery.Changes) != 2 {
		t.Fatalf("replay changed the number of delivery items: %+v %v", delivery, err)
	}
	ids := []int64{promoted.ID, extra.PromotedID}
	ctx := context.Background()
	plan, err := store.prepareSQLNode(ctx, "sql", ids, "dev")
	if err != nil || plan.Mode != "applied" || len(plan.Applied) != 2 || len(plan.Statements) != 0 {
		t.Fatalf("development SQL would run twice: %+v %v", plan, err)
	}
	runDev := &DeliveryRun{Plan: DeliveryPlan{Environment: env, Scope: &DeliveryScope{Changes: delivery.Changes},
		Nodes: []DeliveryNode{{ID: "sql", Kind: "mysql", ChangeIDs: ids}}, SQLPlans: []*SQLExecutionPlan{plan}}}
	if _, err := store.executeSQLNode(ctx, runDev, plan); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 4 {
		t.Fatalf("unexpected development replay: count=%d err=%v", count, err)
	}
	if items := releaseChecklist(&runDev.Plan)[0].Items; len(items) != 2 || items[0].Status != "applied" || items[0].PriorRunID != 0 {
		t.Fatal(items)
	}
	if _, err := store.prepareSQLNode(ctx, "sql", ids, "test"); err == nil {
		t.Fatal("shared database was treated as independent test evidence")
	}
	nodes := []DeliveryNode{{ID: "sql", Name: "数据库变更", Kind: "mysql", ChangeIDs: ids}}
	stages, targets, err := store.expandDeliveryResourceNodes(nodes, nil, "test")
	if err != nil || len(stages) != 2 || len(targets) != 2 || stages[0].ID == stages[1].ID {
		t.Fatal("missing separate SQL stages", stages, targets, err)
	}
	for i, stage := range stages {
		if len(stage.ChangeIDs) != 1 || stage.ChangeIDs[0] != ids[i] || targets[i].NodeID != stage.ID || targets[i].OriginNodeID != "sql" {
			t.Fatal("changed SQL order or identity", stage, targets[i])
		}
	}
	if os.Getenv("DEVOPS_RESOURCE_GROUP_SQL_TEST") == "1" {
		if _, err := db.Exec("CREATE TABLE delivery_qa_groups." + table + " LIKE " + table); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS delivery_qa_groups." + table) })
		resources = store.ApplicationResources("orders")
		for i, b := range resources.Bindings {
			if b.Environment == "test" {
				resources.Bindings[i].Config["database"] = "delivery_qa_groups"
			}
		}
		if err := store.SaveApplicationResources("orders", resources); err != nil {
			t.Fatal(err)
		}
		tpl := &DeliveryTemplate{Name: "保留两次有效写入", Mode: "fixed", Nodes: nodes}
		if err := store.SaveDeliveryTemplate(tpl); err != nil {
			t.Fatal(err)
		}
		next, err := store.CreateDeliveryRun(DeliveryRequest{TemplateID: tpl.ID, Environment: "test", Reason: "两次独立补偿"}, "alice", manager)
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Plan.SQLPlans) != 2 || !next.Plan.SQLPlans[1].DeferredData || next.Status != "pending_approval" {
			t.Fatal("lost approval or stage check", next.Plan.SQLPlans, next.Status)
		}
		next, err = store.ReviewDeliveryRun(next.ID, "reviewer", next.Digest, true)
		if err != nil {
			t.Fatal(err)
		}
		for i := range ids {
			next, err = store.AdvanceDeliveryRun(next.ID, "alice", false, manager)
			if err != nil || next.Steps[i].Status != "success" {
				t.Fatal(next, err)
			}
		}
		replay, err := store.prepareSQLNode(ctx, "again", ids, "test")
		if err != nil || replay.Mode != "applied" || len(replay.Applied) != 2 {
			t.Fatal("repeated delivery not skipped", replay, err)
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM delivery_qa_groups." + table).Scan(&count); err != nil || count != 2 {
			t.Fatal("wrong delivery count", count, err)
		}
	}
	target, err := store.sqlBinding("orders", "dev", "db")
	if err != nil {
		t.Fatal(err)
	}
	target.Config["database"] = "other_db"
	if prior, err := store.appliedSQLChange(&promoted, target, "test"); err != nil || prior != nil {
		t.Fatal("another target must run its own SQL", prior, err)
	}
	if _, err := store.appliedSQLChange(&promoted, target, "dev"); err == nil {
		t.Fatal("development resource drift was ignored")
	}
	if _, err := store.db.Exec(`UPDATE sql_execution_ledger SET status='uncertain' WHERE change_id=?`, third.ChangeID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.executeSQLNode(ctx, runDev, plan); err == nil {
		t.Fatal("stale debug proof allowed at execution time")
	}
	if _, err := store.prepareSQLNode(ctx, "sql", ids, "dev"); err == nil {
		t.Fatal("uncertain debug proof was skipped or replayed")
	}
}

func TestDebugSQLReceiptRecoversWithoutReplaying(t *testing.T) {
	store, _, _ := deliveryFixture(t)
	for _, expected := range []string{"uncertain", "success"} {
		t.Run(expected, func(t *testing.T) {
			op := randomToken()
			plan := SQLExecutionPlan{NodeID: "debug-" + op, Connection: "connection", Database: "db"}
			document, _ := json.Marshal(debugSQLDocument{Plan: plan})
			_, err := store.db.Exec(`INSERT INTO change_events(operation_id,actor,service,environment,session_ref,work_item_id,change_id,promoted_id,digest,status,created_at,started_at,document,detail) VALUES(?, 'alice','orders','dev','',0,?,0,'sha','running',0,1,?,'')`, op, len(expected), string(document))
			if err != nil {
				t.Fatal(err)
			}
			if expected == "success" {
				_, err = store.db.Exec(`INSERT INTO sql_execution_ledger(connection,database_name,change_id,digest,status,run_id,node_id,detail) VALUES('connection','db',?,'sha','success',0,?,'完成')`, len(expected), plan.NodeID)
				if err != nil {
					t.Fatal(err)
				}
			}
			event, err := store.changeEvent(op)
			if err != nil {
				t.Fatal(err)
			}
			event, err = store.startDebugSQL(context.Background(), event)
			if err != nil || event.Status != expected {
				t.Fatal(fmt.Sprint(event), err)
			}
		})
	}
}
