package deploy

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestAPIHandoffSyncDesignAndConcurrentCreate(t *testing.T) {
	st, h := apiTestingFixture(t)
	w := WorkItem{Source: "manual", Owner: "alice", Kind: "requirement", Title: "订单"}
	if err := st.CreateWorkItem(&w); err != nil {
		t.Fatal(err)
	}
	version := func(svc string, paths string) int64 {
		raw := []byte(`{"openapi":"3.0.3","info":{"title":"接口","version":"1"},"paths":{` + paths + `}}`)
		id, err := st.recordAPIDocument(st.GetService(svc), APIDocumentSnapshot{Environment: "test", Provider: "fixture"}, raw)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const orders = `"/orders":{"get":{"responses":{"200":{"description":"ok"}}}}`
	first := version("orders", orders)
	second := version("other", orders)
	design, _ := json.Marshal([]designItem{
		{Kind: "api", Ref: fmt.Sprintf("api:orders:test:%d:GET /orders", first)},
		{Kind: "api", Ref: fmt.Sprintf("api:other:test:%d:GET /orders", second)},
		{Kind: "api", Ref: "api:orders:prod:999:GET /ignore"},
		{ID: "unbound", Kind: "api", Ref: "POST /unknown"},
	})
	if _, err := st.db.Exec("INSERT INTO research_design_revisions(work_item_id,revision,actor,created_at,note,document) VALUES(?,?,?,?,?,?)", w.ID, 1, "alice", 1, "v1", string(design)); err != nil {
		t.Fatal(err)
	}
	in := handoffSyncRequest{Work: w.ID, Env: "test"}
	const path = "/api/api-documents/handoffs"
	request := func(suffix string, body any, status int, v any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := documentReportRequest(h, "POST", path+suffix, "alice", "developer", raw)
		if r.Code != status || v != nil && json.Unmarshal(r.Body.Bytes(), v) != nil {
			t.Fatal(suffix, r.Code, r.Body.String())
		}
	}
	var plan handoffPlan
	request("/preview", in, 200, &plan)
	if len(plan.Unbound) != 1 || plan.Unbound[0] != "unbound" || plan.Added != 2 || plan.State != "create" || plan.Handoff.Items[0].Service != "orders" {
		t.Fatal(plan)
	}
	in.Digest = plan.Digest
	payload, _ := json.Marshal(in)
	replies := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { replies <- documentReportRequest(h, "POST", path+"/sync", "alice", "developer", payload).Code }()
	}
	a, b := <-replies, <-replies
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatal(a, b)
	}
	request("/preview", in, 200, &plan)
	if plan.State != "unchanged" || plan.Retained != 2 || plan.Handoff.Revision != 1 {
		t.Fatal(plan)
	}
	in.ID = plan.Handoff.ID
	newVersion := version("orders", `"/new":{"get":{"responses":{"200":{"description":"new"}}}}`)
	events := `[{"operation":"get /orders","entity_kind":"operation","change":"removed"},{"operation":"get /new","entity_kind":"field","change":"removed"}]`
	if _, err := st.db.Exec("INSERT INTO api_document_work_item_events(work_item_id,snapshot_id,document) VALUES(?,?,?)", w.ID, newVersion, events); err != nil {
		t.Fatal(err)
	}
	request("/preview", in, 200, &plan)
	if len(plan.Removed) != 1 || plan.Added != 1 || plan.Retained != 2 || plan.Handoff.Items[2].Operation != "get /new" {
		t.Fatal(plan)
	}
	request("/sync", in, 409, nil)
	in.Digest = plan.Digest
	var saved apiHandoff
	request("/sync", in, 200, &saved)
	if saved.Revision != 2 || saved.Items[0].Snapshot != first || saved.Items[1].Snapshot != second {
		t.Fatal(saved)
	}
	in.SelectedOnly = true
	in.Items = []handoffSelection{{Snapshot: first, Operation: "get /missing"}}
	request("/preview", in, 400, nil)
	in.Items = []handoffSelection{{Snapshot: first, Operation: "get /orders"}, {Snapshot: first, Operation: "get /orders"}}
	request("/preview", in, 400, nil)
	saved.ID, saved.Revision = 0, 0
	request("", saved, 200, nil)
	in = handoffSyncRequest{Work: w.ID, Env: "test"}
	request("/preview", in, 400, nil)
}
