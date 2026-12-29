package devtools

import (
	"context"
	"fmt"
	"logplatform/internal/deploy"
	"testing"
)

func TestDocumentMCPLargePatchPreservesFieldAttribution(t *testing.T) {
	work := &deploy.WorkItem{Source: "manual", Kind: "requirement", Owner: "alice", Title: "联调归属"}
	svc, tok, _, _ := documentMCPFixtureWithWork(t, work)
	call := func(name string, args map[string]any) map[string]any {
		return mapValue(docCall(t, svc, tok, name, args))
	}
	base := reportArgs(reportDocument)
	doc := mapValue(base["document"])
	props := map[string]any{}
	for i := 0; i < 500; i++ {
		props[fmt.Sprintf("field%d", i)] = map[string]any{"type": "integer"}
	}
	doc["components"] = map[string]any{"schemas": map[string]any{"Shared": map[string]any{"type": "object", "properties": props}}}
	resp := map[string]any{"description": "ok", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Shared"}}}}
	for i := 0; i < 200; i++ {
		mapValue(doc["paths"])[fmt.Sprintf("/bulk/%d", i)] = map[string]any{"get": map[string]any{"responses": map[string]any{"200": resp}}}
	}
	first := call("report_api_document", base)
	if stringArg(mapValue(first["preview"]), "field_additions_error") == "" {
		t.Fatal("fixture must exceed whole document budget")
	}
	saved := mapValue(docConfirm(t, svc, tok, first)["result"])
	id := intArg(saved, "id", 0)
	ptr := "/paths/~1orders/get/parameters"
	req := map[string]any{"id": work.ID}
	args := map[string]any{"service": "orders", "environment": "test", "document_id": id, "change_context": map[string]any{"work_item": req, "fields": map[string]any{"#" + ptr + "/0": req}}, "patches": []any{map[string]any{"op": "add", "path": ptr, "value": []any{map[string]any{"name": "transferUserId", "in": "query", "schema": map[string]any{"type": "integer"}}}}}}
	p := call("patch_api_document", args)
	v := mapValue(p["preview"])
	added, _ := v["field_additions"].([]any)
	if len(added) != 1 || intArg(mapValue(mapValue(added[0])["work_item"]), "id", 0) != work.ID || stringArg(v, "field_additions_error") != "" || v["candidate"] != nil || p["operation_instruction_scope"] == nil {
		t.Fatal("unexpected preview", added, v["field_additions_error"])
	}
	next := intArg(mapValue(docConfirm(t, svc, tok, p)["result"]), "id", 0)
	if next <= id {
		t.Fatal("patch was not saved", next)
	}
	args["document_id"] = next
	args["patches"] = []any{map[string]any{"op": "add", "path": "/paths/~1bulk~10/get/summary", "value": "批次"}}
	if _, _, _, err := svc.Call(context.Background(), tok, "patch_api_document", args); err == nil {
		t.Fatal("reassigned an unchanged field")
	}
	args["change_context"] = map[string]any{"work_item": req}
	last := intArg(mapValue(docConfirm(t, svc, tok, call("patch_api_document", args))["result"]), "id", 0)
	op := call("get_api_operation", map[string]any{"service": "orders", "environment": "test", "document_id": last, "operation": "get /orders"})
	line := mapValue(op["lineage"])
	if line["analysis_error"] != nil || line["legacy_unknown"] != true || len(line["events"].([]any)) != 0 {
		t.Fatal("lost historical boundary", line)
	}
	found := false
	for _, v := range mapValue(line["origins"]) {
		f := mapValue(v)
		if f["entity_kind"] == "field" && intArg(f, "first_snapshot", 0) == next && intArg(mapValue(f["introduced_by"]), "id", 0) == work.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("lost field origin", line)
	}
	changes := call("get_work_item_api_changes", map[string]any{"service": "orders", "environment": "test", "work_item_id": work.ID})
	if len(changes["items"].([]any)) != 2 {
		t.Fatal("missing work item history")
	}
}
