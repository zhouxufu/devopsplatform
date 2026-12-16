package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPCompactManifestAndDiscovery(t *testing.T) {
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var scopes []string
	for scope := range allowedScopes {
		scopes = append(scopes, scope)
	}
	_, secret, err := store.Create(CreateTokenRequest{Owner: "alice", Name: "catalog", Scopes: scopes, Applications: []string{"*"}, Environments: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/releases" || r.URL.Query().Get("service") != "orders" {
			t.Error("unexpected request", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"environment":"dev","id":8,"target_snapshot":"private"},{"environment":"prod","id":9}]`))
	}))
	defer up.Close()
	h := NewMCPHandler(store, NewToolService(Upstreams{Deploy: up.URL}))
	rpc := func(path, method string, params any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("X-MCP-Users", `[{"username":"alice","role":"admin","enabled":true}]`)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var response map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["error"] != nil {
			t.Fatal(w.Body.String())
		}
		return mapValue(response["result"])
	}
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		result := rpc("/mcp", "tools/call", map[string]any{"name": name, "arguments": args})
		var out map[string]any
		if result["isError"] != false || json.Unmarshal([]byte(stringArg(mapValue(result["content"].([]any)[0]), "text")), &out) != nil {
			t.Fatal(result)
		}
		return out
	}
	if !strings.Contains(stringArg(rpc("/mcp", "initialize", nil), "instructions"), findTools) {
		t.Fatal("missing discovery instructions")
	}
	full := rpc("/mcp?profile=full", "tools/list", nil)["tools"].([]any)
	compact := rpc("/mcp", "tools/list", nil)["tools"].([]any)
	original, _ := json.Marshal(full)
	reduced, _ := json.Marshal(compact)
	t.Logf("full %d tools / %d bytes, compact %d tools / %d bytes", len(full), len(original), len(compact), len(reduced))
	if len(compact) > 25 || len(compact) < 15 || len(reduced)*2 >= len(original) {
		t.Fatal("default tool list exceeds context budget")
	}
	var names []any
	listed := map[string]bool{}
	for _, v := range compact {
		name := stringArg(mapValue(v), "name")
		listed[name] = true
		names = append(names, name)
	}
	for _, name := range []string{"list_platform_skills", "get_platform_skill", "save_work_loop_changes", "publish_delivery", "deploy_service", "confirm_platform_action", "list_api_documents", "report_api_document", "patch_api_document", queryTool, runTool, findTools} {
		if !listed[name] {
			t.Fatal("missing core tool", name)
		}
	}
	if listed["execute_api_test"] || listed["start_code_preparation"] {
		t.Fatal("specialist tool leaked into core")
	}
	caps := call("get_agent_capabilities", map[string]any{"client_tools": names})
	if caps["tool_profile"] != "compact" || mapValue(caps["client_check"])["tools"] != "in_sync" || len(caps["tools"].([]any)) != len(names) {
		t.Fatal("false capability mismatch")
	}
	groups := mapValue(call(findTools, nil)["groups"])
	if intArg(groups, "接口测试", 0) == 0 || intArg(groups, "资源", 0) == 0 {
		t.Fatal(groups)
	}
	search := call(findTools, map[string]any{"group": "接口测试", "q": "execute_api_test"})["tools"].([]any)
	if len(search) != 1 || mapValue(search[0])["inputSchema"] != nil {
		t.Fatal("unexpected summary", search)
	}
	for name, route := range map[string]string{"get_task_context": "direct", "execute_api_test": runTool, "get_api_test_case": queryTool, "execute_debug_sql": runTool,
		"list_development_sessions": queryTool, "attach_development_changes": runTool,
		"report_api_document": "direct", "patch_api_document": "direct", "get_work_item_image": queryTool, "get_build_log": queryTool, "list_changes": queryTool} {
		item := call(findTools, map[string]any{"name": name})
		if item["via"] != route || item["inputSchema"] == nil {
			t.Fatal(name, item["via"])
		}
	}
	skill := call("get_platform_skill", map[string]any{"id": "devops-api-testing"})
	if mapValue(mapValue(skill["skill"])["access"])["ready"] != true {
		t.Fatal("indirect tools counted as missing")
	}
	// Same Key, different profile: no persistent mutation or cross-request caching.
	if got := rpc("/mcp?profile=full", "tools/list", nil)["tools"]; fingerprint(got) != fingerprint(full) {
		t.Fatal("full manifest changed")
	}
	args := map[string]any{"service": "orders", "environment": "dev"}
	legacy := call("get_recent_releases", args)
	indirect := call(queryTool, map[string]any{"name": "get_recent_releases", "arguments": args})
	releases := indirect["releases"].([]any)
	if fingerprint(legacy) != fingerprint(indirect) || len(releases) != 1 || mapValue(releases[0])["target_snapshot"] != nil {
		t.Fatal("indirect query lost filtering or redaction")
	}
	audit := store.AuditEvents(1)[0]
	if audit.Tool != "get_recent_releases" || audit.Actor != "alice" || audit.Service != "orders" || audit.Environment != "dev" || !audit.Success {
		t.Fatal("missing original audit identity", audit)
	}
}

func TestMCPReadScopesNeverExposeWriteRouter(t *testing.T) {
	svc := NewToolService(Upstreams{})
	for scope := range allowedScopes {
		if isWriteScope(scope) {
			continue
		}
		token := &AccessToken{Owner: "alice", verified: true, role: "admin", compactMCP: true, Scopes: []string{scope}, Applications: []string{"*"}, Environments: []string{"*"}}
		for _, tool := range svc.VisibleTools(token) {
			if tool.Name == runTool || tool.Annotations["readOnlyHint"] != true {
				t.Errorf("%s exposed %s", scope, tool.Name)
			}
		}
	}
}

func TestMCPCompactRoutingGuards(t *testing.T) {
	svc, token, _, _, writes := changesFixture(t)
	token.compactMCP = true
	call := func(route, target string, input map[string]any) (any, error) {
		t.Helper()
		result, actual, _, _, err := svc.callMCP(context.Background(), token, route, map[string]any{"name": target, "arguments": input})
		if err == nil && actual != target {
			t.Fatal("lost audit identity")
		}
		return result, err
	}
	args := map[string]any{"service": "orders", "changes": developmentChanges()}
	for _, denied := range [][2]string{{queryTool, "report_changes"}, {runTool, "get_change_maintenance"}, {runTool, "confirm_platform_action"}, {runTool, runTool}, {queryTool, findTools}, {queryTool, "list_resource_connections"}} {
		if _, err := call(denied[0], denied[1], args); err == nil {
			t.Fatal("accepted wrong route", denied)
		}
	}
	if _, err := call(runTool, "report_changes", map[string]any{"service": "other", "changes": developmentChanges()}); err == nil {
		t.Fatal("cross-app write")
	}
	preview, err := call(runTool, "report_changes", args)
	if err != nil || stringArg(mapValue(preview), "confirmation_id") == "" || writes.Load() != 0 {
		t.Fatal("must only preview", err)
	}
	confirmMatchingInstruction(t, svc, token, preview)
	docConfirm(t, svc, token, preview)
	if writes.Load() != 1 {
		t.Fatal("incorrect confirmation count")
	}
	token.Scopes = []string{"changes:read", "resources:read"}
	for _, tool := range svc.VisibleTools(token) {
		if tool.Name == runTool || tool.Name == "confirm_platform_action" {
			t.Fatal("read-only key has write path")
		}
	}
	if _, err = call(runTool, "report_changes", args); err == nil {
		t.Fatal("revoked scope reused")
	}
	for _, name := range []string{"report_changes", "list_resource_connections", "nonexistent"} {
		if _, err := discoverTools(svc.authorizedTools(token), map[string]any{"name": name}); err == nil {
			t.Fatal("exposed inaccessible tool", name)
		}
	}
}
