package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoveryAttentionSuppressesRetry(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != "GET" || request.URL.Path != "/api/service-deployments/example" {
			t.Error("unexpected recovery action")
		}
		json.NewEncoder(writer).Encode(map[string]any{"id": "example", "owner": "alice", "state": "blocked", "run_id": 62, "retry_preparation_digest": "original", "recovery": map[string]any{"release_id": 70}, "grant": map[string]any{"spec": map[string]any{"service": "orders", "environment": "dev"}}})
	}))
	defer backend.Close()
	service := NewToolService(Upstreams{Deploy: backend.URL})
	token := &AccessToken{Owner: "alice", verified: true, Applications: []string{"orders"}, Environments: []string{"dev"}, Scopes: []string{"delivery:read", "changes:read", "builds:read"}}
	for _, canRead := range []bool{false, true} {
		if canRead {
			token.Scopes = append(token.Scopes, "releases:read")
		}
		result, err := service.callServiceDeployment(context.Background(), token, "get_service_deployment", map[string]any{"task_id": "example", "preview_preparation_retry": true})
		task := mapValue(result)
		if err != nil || task["recovery"] == nil || task["next_action"] != nil || task["diagnostics"] != nil || (mapValue(task["recovery"])["release_id"] != nil) != canRead {
			t.Fatal(result, err)
		}
	}
}

func TestReleaseDiagnosticsMCP(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/releases/51/diagnostics" || r.URL.Query().Get("environment") != "dev" {
			t.Error("unexpected upstream request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"service": "orders", "environment": "dev", "release_id": 51, "targets": []any{map[string]any{"log_tail": "old line\nSelected Java is not executable\ntoken=hidden-value"}}})
	}))
	defer backend.Close()
	svc := NewToolService(Upstreams{Deploy: backend.URL})
	token := &AccessToken{Applications: []string{"orders", "other"}, Environments: []string{"dev"}, Scopes: []string{"releases:read"}}
	args := map[string]any{"service": "orders", "environment": "dev", "release_id": 51, "tail_lines": 2}
	call := func() (any, error) {
		result, _, _, err := svc.Call(context.Background(), token, "get_release_diagnostics", args)
		return result, err
	}
	result, err := call()
	raw, _ := json.Marshal(result)
	if err != nil || !strings.Contains(string(raw), "Selected Java is not executable") || strings.Contains(string(raw), "old line") || strings.Contains(string(raw), "hidden-value") {
		t.Fatalf("unexpected diagnostic: %s %v", raw, err)
	}
	args["service"] = "other"
	if _, err := call(); err == nil {
		t.Fatal("accepted a different application's response")
	}
	args["environment"] = "test"
	if _, err := call(); err == nil {
		t.Fatal("accepted an unauthorized environment")
	}
	args["service"], args["environment"], token.Scopes = "orders", "dev", nil
	if _, err := call(); err == nil {
		t.Fatal("release read scope was not enforced")
	}
}

func TestFailedServiceDeploymentPointsToOriginalEvidence(t *testing.T) {
	for _, scenario := range []struct {
		id    int
		scope string
		tool  string
	}{
		{0, "builds:read", "get_build_log"},
		{51, "releases:read", "get_release_diagnostics"},
		{51, "builds:read", ""},
	} {
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			byChange := r.URL.Path == "/api/service-deployments/by-change" && r.URL.Query().Get("change_id") == "80" && r.URL.Query().Get("service") == "orders" && r.URL.Query().Get("environment") == "dev"
			if r.Method != "GET" || r.URL.Path != "/api/service-deployments/example" && !byChange {
				t.Error("unexpected upstream request")
				w.WriteHeader(400)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": "example", "owner": "alice", "state": "blocked", "run_id": 62, "release_id": scenario.id, "grant": map[string]any{"spec": map[string]any{"service": "orders", "environment": "dev"}}})
		}))
		svc := NewToolService(Upstreams{Deploy: backend.URL})
		token := &AccessToken{Owner: "alice", verified: true, Applications: []string{"orders"}, Environments: []string{"dev"}, Scopes: []string{"delivery:read", "changes:read", scenario.scope}}
		for _, args := range []map[string]any{{"task_id": "example"}, {"change_id": 80, "service": "orders", "environment": "dev"}} {
			result, err := svc.callServiceDeployment(context.Background(), token, "get_service_deployment", args)
			diagnostics := mapValue(mapValue(result)["diagnostics"])
			if err != nil || stringArg(diagnostics, "tool") != scenario.tool {
				t.Fatalf("expected %q for release %d, got %v %v", scenario.tool, scenario.id, result, err)
			}
			if scenario.tool == "get_build_log" && intArg(mapValue(diagnostics["arguments"]), "build_id", 0) != 62 {
				t.Fatal("missing original pipeline run", diagnostics)
			}
		}
		backend.Close()
	}
}

func TestServiceDeploymentBuildRetryContinuesOnlyOriginalGrant(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/service-deployments/example" {
			t.Error("reading retry state must not advance the task")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id": "example", "revision": 7, "owner": "alice", "state": "blocked", "can_continue_after_build_retry": true,
			"grant": map[string]any{"spec": map[string]any{"service": "orders", "environment": "dev"}},
		})
	}))
	defer backend.Close()
	svc := NewToolService(Upstreams{Deploy: backend.URL})
	token := &AccessToken{Owner: "alice", verified: true, Applications: []string{"orders"}, Environments: []string{"dev"}, Scopes: []string{"delivery:read"}}
	args := map[string]any{"task_id": "example"}
	read := func() map[string]any {
		t.Helper()
		result, err := svc.callServiceDeployment(context.Background(), token, "get_service_deployment", args)
		if err != nil {
			t.Fatal(err)
		}
		return mapValue(mapValue(result)["next_action"])
	}
	if got := read(); len(got) != 0 {
		t.Fatal("offered a release action to a read-only caller", got)
	}
	token.Scopes = append(token.Scopes, "delivery:execute")
	action := read()
	next := mapValue(action["arguments"])
	if stringArg(action, "tool") != "advance_service_deployment" || stringArg(next, "task_id") != "example" || intArg(next, "revision", 0) != 7 {
		t.Fatal("expected the original authorized task and current revision", action)
	}
}
