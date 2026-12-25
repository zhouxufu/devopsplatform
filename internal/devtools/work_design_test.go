package devtools

import (
	"context"
	"logplatform/internal/deploy"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestDesignMCPRealRoutes(t *testing.T) {
	st, e := deploy.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	item := &deploy.WorkItem{Title: "认领", Kind: "requirement", Owner: "alice", AssignedTo: "bob"}
	if e = st.CreateWorkItem(item); e != nil {
		t.Fatal(e)
	}
	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	tok := &AccessToken{Owner: "alice", verified: true, role: "member", Scopes: []string{"workitems:read", "workitems:write"}, Applications: []string{"*"}}
	call := func(tool string, args map[string]any, fail string) map[string]any {
		t.Helper()
		args["work_item_id"] = item.ID
		v, _, _, err := svc.Call(context.Background(), tok, tool, args)
		if fail == "" && err != nil || fail != "" && (err == nil || !strings.Contains(err.Error(), fail)) {
			t.Fatal(tool, fail, err, v)
		}
		return mapValue(v)
	}
	const get = "get_work_design"
	const save = "save_work_design"
	call(get, map[string]any{"schema_service": "shop", "schema_env": "test", "schema_alias": "db"}, "资源与变更读取权限")
	if call(get, map[string]any{"links": true}, "")["links"] != nil {
		t.Fatal("unscoped evidence")
	}
	tok.Scopes = append(tok.Scopes, "changes:read")
	links := mapValue(call(get, map[string]any{"links": true}, "")["links"])
	if links["changes"] == nil || links["operations"] != nil {
		t.Fatal(links)
	}
	tok.Scopes = tok.Scopes[:2]
	read := func() map[string]any { return call(get, map[string]any{}, "") }
	if intArg(read(), "revision", -1) != 0 {
		t.Fatal("initial revision")
	}
	a := map[string]any{"id": "a", "kind": "step", "title": "提交", "text": strings.Repeat("长", 110)}
	b := map[string]any{"id": "b", "kind": "table", "title": "房源"}
	patch := map[string]any{"base_revision": 0, "upsert": []any{a, b}}
	result := call(save, patch, "")
	link := "/#/research/work/" + strconv.FormatInt(item.ID, 10) + "/design"
	if result["link"] != link || read()["link"] != link {
		t.Fatal("design must open inside the platform workspace", result["link"])
	}
	if intArg(result, "revision", 0) != 1 || result["warnings"] == nil || result["items"] != nil {
		t.Fatal(result)
	}
	call(save, patch, "409")
	patch["base_revision"] = 1
	if intArg(call(save, patch, ""), "revision", 0) != 1 {
		t.Fatal("no-op version")
	}
	if mapValue(read()["items"].([]any)[0])["text"] != nil {
		t.Fatal("compact leaked text")
	}
	original := call(get, map[string]any{"item": "a"}, "")
	if mapValue(original["items"].([]any)[0])["text"] != a["text"] {
		t.Fatal(original)
	}
	tok.Scopes = append(tok.Scopes, "changes:read")
	direct := call(get, map[string]any{"links": true}, "")["delivery_context"]
	task := call("get_task_context", map[string]any{"design": true, "compact": true}, "")
	nested := mapValue(mapValue(task["change_registration"])["design"])["delivery_context"]
	if direct == nil || mapValue(direct)["design"] == nil || !reflect.DeepEqual(direct, nested) {
		t.Fatal(direct, nested)
	}
	tok.Owner = "mallory"
	call(save, patch, "403")
	tok.Owner = "bob"
	a["text"] = "new"
	call(save, map[string]any{"base_revision": 1, "upsert": []any{a}}, "")
	delta := call(get, map[string]any{"since": 1}, "")
	if !reflect.DeepEqual(delta["changed"], []any{"a"}) {
		t.Fatal(delta["changed"])
	}
	hist := call(get, map[string]any{"revision": 1, "item": "a", "links": true, "since": 1}, "")
	if hist["links"] != nil || hist["changed"] != nil {
		t.Fatal("historical snapshot polluted")
	}
	if !reflect.DeepEqual(original["items"], hist["items"]) || len(read()["items"].([]any)) != 2 {
		t.Fatal("history or preserved entries lost")
	}
	change := &deploy.Change{Owner: "bob", Kind: "code", Title: "申请", Service: "shop", Reference: "feature/demo"}
	if err := st.CreateChange(change); err != nil {
		t.Fatal(err)
	}
	if err := st.SetChangeWorkItems(change.ID, []int64{item.ID}); err != nil {
		t.Fatal(err)
	}
	bindings := map[string]any{"base_revision": 2, "bindings": []any{map[string]any{"step": "a", "change_id": change.ID}}}
	tok.Scopes = tok.Scopes[:2]
	call(save, bindings, "变更读取权限")
	tok.Scopes = append(tok.Scopes, "changes:read")
	call(save, bindings, "")
	progress := mapValue(mapValue(call(get, map[string]any{"links": true, "since": 2}, "")["delivery_context"])["design"])
	if !reflect.DeepEqual(progress["affected_steps"], []any{"a"}) {
		t.Fatal(progress)
	}
	tok.Applications = []string{"one"}
	call(get, map[string]any{}, "跨应用")
	tok.Applications = []string{"*"}
	tok.verified = false
	call(save, patch, "账号")
}

func TestDesignCompactDiscovery(t *testing.T) {
	svc := NewToolService(Upstreams{})
	tok := &AccessToken{Owner: "user", verified: true, compactMCP: true, Scopes: []string{"workitems:read", "workitems:write"}, Applications: []string{"*"}}
	for name, via := range map[string]string{"get_work_design": queryTool, "save_work_design": runTool} {
		v, _, _, _, err := svc.callMCP(context.Background(), tok, findTools, map[string]any{"name": name})
		if err != nil || mapValue(v)["via"] != via {
			t.Fatal(name, err, v)
		}
	}
	if _, _, _, _, err := svc.callMCP(context.Background(), tok, queryTool, map[string]any{"name": "save_work_design", "arguments": map[string]any{"work_item_id": 1}}); err == nil {
		t.Fatal("write dispatched by query")
	}
}
