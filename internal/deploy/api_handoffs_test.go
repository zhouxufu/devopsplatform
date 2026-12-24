package deploy

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestAPIHandoff(t *testing.T) {
	store, handler := apiTestingFixture(t)
	add := func(app, title string) int64 {
		raw := fmt.Sprintf(`{"openapi":"3.0.3","info":{"title":"Order","version":"1"},"paths":{"/orders":{"get":{"summary":%q,"responses":{"200":{"description":"ok"}}}}}}`, title)
		id, err := store.recordAPIDocument(store.GetService(app), APIDocumentSnapshot{Environment: "test", Provider: "fixture"}, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	work := &WorkItem{Title: "订单确认联调", Kind: "requirement", Owner: "alice"}
	if err := store.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	request := func(user, query string, input *apiHandoff, status int, output any) {
		t.Helper()
		method := "GET"
		var data []byte
		if input != nil {
			method = "POST"
			data, _ = json.Marshal(input)
		}
		result := documentReportRequest(handler, method, "/api/api-documents/handoffs"+query, user, "developer", data)
		if result.Code != status {
			t.Fatalf("want %d got %d: %s", status, result.Code, result.Body.String())
		}
		if output != nil && json.Unmarshal(result.Body.Bytes(), output) != nil {
			t.Fatal(result.Body.String())
		}
	}
	first := handoffItem{Snapshot: add("orders", "订单详情"), Operation: "get /orders", Service: "orders", Environment: "test", Protocol: "http", Note: "用于确认页", Summary: "伪造"}
	second := first
	second.Snapshot = add("other", "支付详情")
	second.Service = "other"
	input := apiHandoff{Title: "  联调  ", Items: []handoffItem{first, second}}
	request("", "", &input, 403, nil)
	var saved apiHandoff
	request("alice", "", &input, 200, &saved)
	if saved.Title != "联调" || saved.Count != 2 || saved.Revision != 1 || saved.Items[0].Summary != "订单详情" || saved.Items[1].Summary != "支付详情" || saved.Owner != "alice" || !saved.CanEdit {
		t.Fatalf("%+v", saved)
	}
	add("orders", "新版订单详情")
	path := fmt.Sprintf("?id=%d", saved.ID)
	var shared apiHandoff
	request("bob", path, nil, 200, &shared)
	if shared.CanEdit || shared.Items[0].Note != first.Note || shared.Items[0].Snapshot != first.Snapshot || shared.Items[0].Summary != "订单详情" {
		t.Fatal(shared)
	}
	request("bob", "", &shared, 403, nil)
	shared.Work = work.ID
	var updated apiHandoff
	request("alice", "", &shared, 200, &updated)
	if updated.Revision != 2 || updated.Work != work.ID {
		t.Fatal(updated)
	}
	request("alice", "", &shared, 409, nil)
	var list struct{ Items []apiHandoff }
	request("alice", fmt.Sprintf("?work_item_id=%d&q=alice", work.ID), nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].ID != saved.ID || len(list.Items[0].Items) != 0 {
		t.Fatal(list)
	}
	input.Work = work.ID + 999
	request("alice", "", &input, 403, nil)
	input.Work = 0
	input.Items = []handoffItem{first, first}
	request("alice", "", &input, 400, nil)
	for _, field := range []string{"environment", "protocol", "service", "operation"} {
		bad := first
		switch field {
		case "environment":
			bad.Environment = "dev"
		case "protocol":
			bad.Protocol = "dubbo"
		case "service":
			bad.Service = "other"
		case "operation":
			bad.Operation = "post /orders"
		}
		input.Items = []handoffItem{bad}
		request("alice", "", &input, 400, nil)
	}
}
