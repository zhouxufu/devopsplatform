package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestDebugSQLMySQLReceiptAndPromotion(t *testing.T) {
	store, _, db, table := sqlTargetFixture(t)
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
