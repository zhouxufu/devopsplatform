package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestXXLJobMCPPreservesRunIdentityAndScope(t *testing.T) {
	const runID = "9007199254740999"
	var called atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		query := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/xxl-job/run" || query.Get("run_id") != runID ||
			query.Get("task_id") != "31" || query.Get("service") != "orders" ||
			query.Get("environment") != "test" || query.Get("alias") != "jobs" || r.Header.Get("X-User") != "alice" {
			t.Errorf("incorrect scoped run lookup: %s %s", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": runID, "jobId": 31, "handleCode": 500, "executorParam": "private fixture"})
	}))
	defer up.Close()
	service := NewToolService(Upstreams{Deploy: up.URL})
	token := &AccessToken{Owner: "alice", role: "admin", verified: true, Scopes: []string{"resources:read"}, Applications: []string{"orders"}, Environments: []string{"test"}}
	args := map[string]any{"service": "orders", "environment": "test", "alias": "jobs", "task_id": 31, "run_id": runID}
	result, _, _, err := service.Call(context.Background(), token, "get_xxl_job_run", args)
	if err != nil || mapValue(result)["id"] != runID || mapValue(result)["executorParam"] != nil {
		t.Fatalf("invalid run projection: %v, %v", result, err)
	}
	args["environment"] = "prod"
	if _, _, _, err := service.Call(context.Background(), token, "get_xxl_job_run", args); err == nil || called.Load() != 1 {
		t.Fatalf("outside environment reached the scheduler: %v", err)
	}
}

func TestScopedResourceOnboardingListsOnlyEnvironmentCandidatesAndForcesSourceProof(t *testing.T) {
	var discoveries atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/services/orders/resources":
			json.NewEncoder(w).Encode(map[string]any{"requirements": []any{}, "bindings": []any{}})
		case "/api/services/orders/resources/discovery-connections":
			if r.URL.Query().Get("environment") != "test" {
				t.Error("wrong environment")
			}
			json.NewEncoder(w).Encode([]any{map[string]any{"name": "same-environment", "kind": "nacos", "endpoint": "http://127.0.0.1:1", "password": "NEVER-EXPOSE", "config": map[string]any{"namespace": "test-space", "password": "NEVER-EXPOSE"}}})
		case "/api/services/orders/resources/discover":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["require_environment_scope"] != true || mapValue(body["connections"])["test"] != "same-environment" || body["runtime_name"] != "runtime-orders" || body["adapter"] != "flink" || body["job"] != "chosen" {
				t.Error("source guard or explicit selectors lost", body)
			}
			discoveries.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		default:
			t.Errorf("unscoped request %s", r.URL.Path)
			http.Error(w, "forbidden", 403)
		}
	}))
	defer up.Close()
	s := NewToolService(Upstreams{Deploy: up.URL})
	tok := &AccessToken{Owner: "alice", role: "admin", verified: true, Scopes: []string{"resources:read"}, Applications: []string{"orders"}, Environments: []string{"test"}}
	listed, _, _, err := s.Call(context.Background(), tok, "list_resource_connections", map[string]any{"service": "orders", "environment": "test"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(listed)
	if string(raw) == "[]" || strings.Contains(string(raw), "NEVER-EXPOSE") {
		t.Fatal(string(raw))
	}
	args := map[string]any{"service": "orders", "environment": "test", "connection": "same-environment", "runtime_name": "runtime-orders", "adapter": "flink", "job": "chosen", "config_data_id": "fixed.yaml", "config_group": "DI_GROUP"}
	if _, _, _, err = s.Call(context.Background(), tok, "discover_application_resources", args); err != nil || discoveries.Load() != 1 {
		t.Fatal(err, discoveries.Load())
	}
	for _, other := range []map[string]any{{"service": "orders", "environment": "prod", "connection": "same-environment"}, {"service": "other", "environment": "test", "connection": "same-environment"}, {"service": "orders", "environment": "test", "connection": "foreign-environment"}, {"service": "orders", "environment": "test", "connection": "same-environment", "require_environment_scope": false}} {
		if _, _, _, err = s.Call(context.Background(), tok, "discover_application_resources", other); err == nil {
			t.Fatal("scope widened", other)
		}
	}
	if discoveries.Load() != 1 {
		t.Fatal("foreign discovery reached backend")
	}
	if _, _, _, err = s.Call(context.Background(), tok, "list_resource_connections", map[string]any{}); err == nil {
		t.Fatal("scoped token read global registry")
	}
	if _, _, _, err = s.Call(context.Background(), tok, "configure_resource_connection", map[string]any{}); err == nil {
		t.Fatal("read scope gained configuration")
	}
	visible := false
	for _, tool := range s.VisibleTools(tok) {
		visible = visible || tool.Name == "list_resource_connections"
	}
	if !visible {
		t.Fatal("scoped onboarding remains undiscoverable")
	}
}

func TestESSourceMCPScopedBinding(t *testing.T) {
	store, _ := OpenTokenStore(t.TempDir())
	tok := workflowToken(t, store)
	tok.role = "admin"
	tok.Applications = []string{"orders"}
	tok.Scopes = append(tok.Scopes, "resources:read", "resources:write")
	var writes atomic.Int32
	digest := strings.Repeat("a", 64)
	binding := map[string]any{"environment": "test", "alias": "orders_read", "connection": "nacos-test", "config": map[string]any{"index": "orders_v1", "index_alias": "orders_read", "nacos_alias": "nacos_easy_es", "source_digest": digest}}
	req := map[string]any{"alias": "orders_read", "kind": "elasticsearch"}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/services/orders/resources/discover":
			if body["es_target"] != "orders_read" || body["connections"] != nil || body["environments"].([]any)[0] != "test" {
				t.Error(body)
			}
			out.Encode(map[string]any{"items": []any{map[string]any{"binding": binding, "requirement": req}}})
		case "/api/environments":
			out.Encode([]any{map[string]any{"name": "test", "purpose": "test", "protected": false}})
		case "/api/services/orders/resources/bindings/preview":
			out.Encode(map[string]any{"request": body, "before": []any{}, "no_execution": true})
		case "/api/services/orders/resources":
			out.Encode(map[string]any{"revision": 7})
		case "/api/services/orders/resources/bindings":
			writes.Add(1)
			out.Encode(map[string]any{"saved": true})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	args := map[string]any{"service": "orders", "environment": "test", "es_target": "orders_read"}
	found := mapValue(docCall(t, svc, tok, "discover_application_resources", args))
	candidate := mapValue(found["items"].([]any)[0])
	if mapValue(mapValue(candidate["binding"])["config"])["source_digest"] != digest {
		t.Fatal("lost source digest")
	}
	args["connection"] = "another"
	if _, _, _, err := svc.Call(context.Background(), tok, "discover_application_resources", args); err == nil {
		t.Fatal("connection override")
	}
	patch := map[string]any{"service": "orders", "environment": "test", "revision": 7, "requirements": []any{req}, "bindings": []any{candidate["binding"]}}
	p := mapValue(docCall(t, svc, tok, "configure_application_resources", patch))
	if p["operation_instruction_scope"] == nil || writes.Load() != 0 {
		t.Fatal(p)
	}
	action := map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "operation_instruction": p["operation_instruction_scope"]}
	for range 2 {
		docCall(t, svc, tok, "confirm_platform_action", action)
	}
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
	req["required"] = true
	if mapValue(docCall(t, svc, tok, "configure_application_resources", patch))["operation_instruction_scope"] != nil {
		t.Fatal("broadened scope")
	}
}
