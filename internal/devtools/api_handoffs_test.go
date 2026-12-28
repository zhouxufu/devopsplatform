package devtools

import (
	"context"
	"logplatform/internal/deploy"
	"strings"
	"testing"
)

func TestAPIHandoffMCP(t *testing.T) {
	w := &deploy.WorkItem{Title: "订单联调", Kind: "requirement", Owner: "alice", Source: "manual"}
	svc, admin, _, _ := documentMCPFixtureWithWork(t, w)
	tok := workflowToken(t, svc.actions)
	tok.Scopes = append(tok.Scopes, "apidocs:read")
	call := func(name string, args map[string]any) map[string]any {
		return mapValue(docCall(t, svc, tok, name, args))
	}
	deny := func(token *AccessToken, name string, args map[string]any) {
		t.Helper()
		if _, _, _, err := svc.Call(context.Background(), token, name, args); err == nil {
			t.Fatalf("%s 未拒绝", name)
		}
	}
	report := func(raw string) int64 {
		args := reportArgs(raw)
		args["change_context"] = map[string]any{"work_item": map[string]any{"id": w.ID}}
		v := docConfirm(t, svc, admin, docCall(t, svc, admin, "report_api_document", args))
		return intArg(mapValue(v["result"]), "id", 0)
	}
	args := map[string]any{"work_item_id": w.ID, "environment": "test"}
	if p := call("preview_api_handoff", args); p["state"] != "empty" {
		t.Fatal(p)
	}
	id := report(reportDocument)
	if id < 1 {
		t.Fatal("missing snapshot")
	}
	args["items"] = []any{map[string]any{"snapshot_id": id, "id": "get /orders", "note": "联调保留"}}
	p := call("sync_api_handoff", args)
	if p["operation_instruction_scope"] == nil || mapValue(p["preview"])["state"] != "create" {
		t.Fatal(p)
	}
	if again := call("sync_api_handoff", args); again["confirmation_id"] != p["confirmation_id"] {
		t.Fatal("duplicate preview", again)
	}
	if rows := call("list_api_handoffs", nil)["items"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	confirm := func(p map[string]any) map[string]any {
		return map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "operation_instruction": p["operation_instruction_scope"]}
	}
	saved := mapValue(call("confirm_platform_action", confirm(p))["result"])
	detail := map[string]any{"handoff_id": saved["id"]}
	if intArg(saved, "revision", 0) != 1 {
		t.Fatal(saved)
	}
	call("confirm_platform_action", confirm(p))
	if rows := call("list_api_handoffs", map[string]any{"work_item_id": w.ID})["items"].([]any); len(rows) != 1 {
		t.Fatal(rows)
	}
	delete(args, "items")
	if noop := call("sync_api_handoff", args); mapValue(mapValue(noop["delivery_context"])["decision"])["decision"] != "complete" || noop["state"] != "unchanged" || noop["confirmation_id"] != nil {
		t.Fatal(noop)
	}
	stale := call("sync_api_handoff", map[string]any{"work_item_id": w.ID, "environment": "test", "title": "新名称"})
	id2 := report(strings.Replace(reportDocument, `"responses"`, `"summary":"订单列表","responses"`, 1))
	deny(tok, "confirm_platform_action", confirm(stale))
	p = call("sync_api_handoff", args)
	if intArg(mapValue(p["preview"]), "updated", 0) != 1 {
		t.Fatal(p)
	}
	call("confirm_platform_action", confirm(p))
	h := call("get_api_handoff", detail)
	row := mapValue(h["items"].([]any)[0])
	if row["note"] != "联调保留" || intArg(row, "snapshot_id", 0) != id2 || intArg(h, "revision", 0) != 2 || h["title"] != saved["title"] || h["link"] == nil {
		t.Fatal(h)
	}
	other := *tok
	other.Applications = []string{"other"}
	deny(&other, "get_api_handoff", detail)
	deny(&other, "sync_api_handoff", args)
	if rows := mapValue(docCall(t, svc, &other, "list_api_handoffs", nil))["items"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	other = *tok
	other.Environments = []string{"prod"}
	deny(&other, "preview_api_handoff", args)
	other = *tok
	other.Scopes = []string{"apidocs:read", "workitems:read"}
	deny(&other, "sync_api_handoff", args)
	args["handoff_id"] = saved["id"]
	args["base_revision"] = 1
	deny(tok, "sync_api_handoff", args)
	delete(args, "base_revision")
	other = *tok
	other.Owner = "bob"
	deny(&other, "sync_api_handoff", args)
}
