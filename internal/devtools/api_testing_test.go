package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTestingMCPBugRegressionFreezesOriginAndRechecksAccess(t *testing.T) {
	var writes atomic.Int32
	var sourceUnavailable atomic.Bool
	target := map[string]any{"key": "entry", "fingerprint": "fp", "base_url": "https://fixture.invalid", "credential_references_valid": true}
	scenario := map[string]any{"id": 1, "revision": 1, "services": []string{"orders"}}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/research/work-items/7", "/api/research/work-items/8":
			bug := map[string]any{"item": map[string]any{"id": 7, "kind": "bug", "title": "订单回归"}}
			if strings.HasSuffix(r.URL.Path, "/8") {
				bug["item"] = map[string]any{"id": 8, "kind": "requirement"}
			}
			if sourceUnavailable.Load() {
				bug["source_error"] = "来源权限已变化"
			}
			json.NewEncoder(w).Encode(bug)
		case "/api/api-testing/mcp/context":
			json.NewEncoder(w).Encode(map[string]any{"enabled": true, "variables_digest": "vars", "targets": []any{target}})
		case "/api/api-testing/scenario-cases/1":
			json.NewEncoder(w).Encode(scenario)
		case "/api/api-testing/scenario-cases/1/context":
			app := map[string]any{"service": "orders", "enabled": true, "variables_digest": "vars", "targets": []any{target}}
			json.NewEncoder(w).Encode(map[string]any{"applications": []any{app}, "case": scenario})
		case "/api/api-testing/mcp/runs", "/api/api-testing/scenario-runs":
			var input map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&input) != nil || intArg(input, "bug_id", 0) != 7 || stringArg(input, "request_id") == "" {
				t.Error("回归请求丢失原 Bug 或确认编号")
			}
			writes.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"id": 12, "bug_id": 7, "status": "queued"})
		default:
			t.Error("unexpected path", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	svc.actions = store
	token := workflowToken(t, store)
	token.Scopes = append(token.Scopes, "apitests:execute")
	single := map[string]any{"service": "orders", "environment": "test", "target_key": "entry", "target_fingerprint": "fp", "request": map[string]any{"method": "GET", "path": "/order"}, "bug_id": 8}
	if _, _, _, err := svc.Call(context.Background(), token, "execute_api_test", single); err == nil {
		t.Fatal("接受了需求编号")
	}
	single["bug_id"] = 7
	token.Applications = []string{"orders"}
	if _, _, _, err := svc.Call(context.Background(), token, "execute_api_test", single); err == nil {
		t.Fatal("缺少工作项权限仍接受关联")
	}
	token.Applications = []string{"*"}
	for _, revoked := range []struct {
		reason string
		change func(*AccessToken)
	}{
		{"workitems:write", func(key *AccessToken) {
			key.Scopes = slices.DeleteFunc(slices.Clone(key.Scopes), func(scope string) bool { return scope == "workitems:write" })
		}},
		{"来源访问权限", func(_ *AccessToken) { sourceUnavailable.Store(true) }},
	} {
		preview := mapValue(docCall(t, svc, token, "execute_api_test", single))
		narrowed := *token
		revoked.change(&narrowed)
		confirm := map[string]any{"confirmation_id": preview["confirmation_id"], "confirm": true, "reason": "验证原 Bug 回归"}
		if _, _, _, err := svc.Call(context.Background(), &narrowed, "confirm_platform_action", confirm); err == nil || !strings.Contains(err.Error(), revoked.reason) || writes.Load() != 0 {
			t.Fatalf("权限变化后应因 %q 拒绝执行，实际错误 %v，执行次数 %d", revoked.reason, err, writes.Load())
		}
		sourceUnavailable.Store(false)
	}
	multi := map[string]any{"environment": "test", "case_id": 1, "case_revision": 1, "targets": map[string]any{"orders": map[string]any{"key": "entry", "fingerprint": "fp", "variables_digest": "vars"}}, "bug_id": 7}
	for index, args := range []map[string]any{single, multi} {
		preview := mapValue(docCall(t, svc, token, "execute_api_test", args))
		second := mapValue(docCall(t, svc, token, "execute_api_test", args))
		if second["confirmation_id"] != preview["confirmation_id"] {
			t.Fatal("simultaneous windows received distinct execution IDs")
		}
		store.mu.Lock()
		store.data.Actions[len(store.data.Actions)-1].ExpiresAt = 1
		store.mu.Unlock()
		renewed := mapValue(docCall(t, svc, token, "execute_api_test", args))
		if preview["operation_review_digest"] == nil || preview["operation_review_digest"] != renewed["operation_review_digest"] || preview["operation_instruction_scope"] == renewed["operation_instruction_scope"] {
			t.Fatal("re-preview should preserve the execution identity but use a fresh confirmation", index)
		}
		preview = renewed
		bug := mapValue(mapValue(preview["preview"])["regression_bug"])
		if intArg(bug, "id", 0) != 7 || bug["title"] != "订单回归" || writes.Load() != int32(index) {
			t.Fatal("预览未冻结 Bug 或提前执行", bug)
		}
		receipt := docConfirm(t, svc, token, preview)
		docConfirm(t, svc, token, preview)
		if intArg(mapValue(receipt["result"]), "bug_id", 0) != 7 || writes.Load() != int32(index+1) {
			t.Fatal("回执丢失关联或重复执行", receipt)
		}
	}
}

func TestTestingMCPScopesPreviewDriftConfirmationAndOnce(t *testing.T) {
	var writes atomic.Int32
	var drift atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-User") != "alice" {
			t.Error("identity lost")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			revision := 1
			if drift.Load() {
				revision = 2
			}
			json.NewEncoder(w).Encode(map[string]any{"revision": revision, "enabled": true, "protected": false, "variables_digest": "private-digest", "targets": []any{map[string]any{"key": "endpoint:gateway", "fingerprint": "target-v1", "base_url": "https://api.invalid/gateway", "login_url": "https://login.invalid/login"}}, "profile": map[string]any{"revision": revision, "enabled": true, "auth": map[string]any{"mode": "login", "path": "/login", "body": `{"password":"{{var.PASS}}"}`, "token_pointer": "/token"}}})
			return
		}
		writes.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/api/api-testing/mcp/runs" {
			if body["expected_variables_digest"] != "private-digest" || body["verify_auth"] != true {
				t.Error("missing frozen execution contract")
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 17, "service": "orders", "environment": "test", "status": "queued"})
	}))
	defer upstream.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.Scopes = append(tok.Scopes, "apitests:read", "apitests:write", "apitests:execute")
	tok.role = "admin"
	call := func(name string, args map[string]any) any {
		t.Helper()
		v, _, _, e := svc.Call(context.Background(), tok, name, args)
		if e != nil {
			t.Fatal(name, e)
		}
		return v
	}
	scope := map[string]any{"service": "orders", "environment": "test"}
	profile := mapValue(call("get_api_test_profile", scope))
	if stringArg(mapValue(mapValue(profile["profile"])["auth"]), "token_pointer") != "/token" {
		t.Fatal("structural pointer redacted")
	}
	args := map[string]any{"service": "orders", "environment": "test", "target_key": "endpoint:gateway", "target_fingerprint": "target-v1"}
	preview := mapValue(call("verify_api_authentication", args))
	if writes.Load() != 0 {
		t.Fatal("preview performed login")
	}
	id := preview["confirmation_id"]
	for i := 0; i < 2; i++ {
		call("confirm_platform_action", map[string]any{"confirmation_id": id, "confirm": true, "reason": "verify login"})
	}
	if writes.Load() != 1 {
		t.Fatal("confirmation replayed")
	}
	preview = mapValue(call("verify_api_authentication", args))
	drift.Store(true)
	if _, _, _, e := svc.Call(context.Background(), tok, "confirm_platform_action", map[string]any{"confirmation_id": preview["confirmation_id"], "confirm": true, "reason": "verify"}); e == nil || writes.Load() != 1 {
		t.Fatal("drift permitted")
	}
	drift.Store(false)
	bad := map[string]any{"service": "orders", "environment": "test", "profile": map[string]any{"revision": 1, "enabled": true, "auth": map[string]any{"mode": "login", "path": "/login", "token_pointer": "/token", "body": `{"password":"do-not-store"}`}}}
	if _, _, _, e := svc.Call(context.Background(), tok, "configure_api_testing", bad); e == nil {
		t.Fatal("plaintext accepted")
	}
	raw, _ := json.Marshal(store.data.Actions)
	if strings.Contains(string(raw), "do-not-store") {
		t.Fatal("secret persisted before confirmation")
	}
	wrong := map[string]any{"service": "orders", "environment": "prod"}
	if _, _, _, e := svc.Call(context.Background(), tok, "get_api_test_context", wrong); e == nil {
		t.Fatal("environment scope widened")
	}
	tok.role = "member"
	if _, _, _, e := svc.Call(context.Background(), tok, "get_api_test_profile", scope); e == nil {
		t.Fatal("member profile access")
	}
	tok.Scopes = []string{"apitests:read"}
	if _, _, _, e := svc.Call(context.Background(), tok, "verify_api_authentication", args); e == nil {
		t.Fatal("read scope executed login")
	}
}

func TestTestingMCPUncertainExecutionIsNeverReplayed(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(map[string]any{"revision": 1, "enabled": true, "variables_digest": "bound-v1", "targets": []any{map[string]any{"key": "entry", "fingerprint": "frozen", "base_url": "https://business.invalid"}}})
			return
		}
		calls.Add(1)
		w.Write([]byte("incomplete-json"))
	}))
	defer upstream.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.Scopes = append(tok.Scopes, "apitests:execute")
	args := map[string]any{"service": "orders", "environment": "test", "target_key": "entry", "target_fingerprint": "frozen", "request": map[string]any{"method": "POST", "path": "/orders", "body_type": "json", "body": `{"title":"test"}`}}
	value, _, _, err := svc.Call(context.Background(), tok, "execute_api_test", args)
	if err != nil {
		t.Fatal(err)
	}
	preview := mapValue(value)
	if stringArg(mapValue(preview["preview"]), "request_url") != "https://business.invalid/orders" {
		t.Fatal("actual reviewed URL missing")
	}
	confirm := map[string]any{"confirmation_id": preview["confirmation_id"], "confirm": true, "reason": "synthetic execution"}
	if _, _, _, err = svc.Call(context.Background(), tok, "confirm_platform_action", confirm); err == nil {
		t.Fatal("unknown outcome shown as success")
	}
	if _, _, _, err = svc.Call(context.Background(), tok, "confirm_platform_action", confirm); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("unknown execution replayed")
	}
	status, _, _, err := svc.Call(context.Background(), tok, "get_platform_action", map[string]any{"confirmation_id": preview["confirmation_id"]})
	if err != nil || stringArg(mapValue(status), "state") != "uncertain" {
		t.Fatal(status, err)
	}
}
