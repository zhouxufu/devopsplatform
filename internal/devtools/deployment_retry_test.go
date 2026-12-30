package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDeliveryMCPRetryFailedApplication(t *testing.T) {
	var writes atomic.Int32
	var drift, uncertain atomic.Bool
	env := map[string]any{"name": "test", "purpose": "test", "protected": false}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		encode := func(x any) { json.NewEncoder(w).Encode(x) }
		switch r.URL.Path {
		case "/api/environments":
			encode([]any{env})
		case "/api/delivery/runs/90":
			status := "failed"
			if uncertain.Load() {
				status = "uncertain"
			}
			encode(map[string]any{"id": 90, "status": "running", "owner": "alice", "revision": 12, "digest": "plan", "plan": map[string]any{"environment": env, "services": []any{map[string]any{"service": "orders", "artifact": map[string]any{"id": 172}}}}, "steps": []any{map[string]any{"kind": "xxl_job", "status": "success"}, map[string]any{"kind": "deploy", "service": "orders", "node_id": "ship", "release_id": 152, "status": status}}})
		case "/api/delivery/mcp/runs/90/retry-preview":
			q := r.URL.Query()
			if r.Method != "GET" || q.Get("node_id") != "ship" || q.Get("service") != "orders" || q.Get("release_id") != "152" || q.Get("environment") != "test" {
				t.Error(q)
			}
			digest := "expected"
			if drift.Load() {
				digest = "changed"
			}
			encode(map[string]any{"run_id": 90, "release_id": 152, "digest": "plan", "retry_digest": digest, "revision": 12, "node_id": "ship", "service": "orders", "environment": "test", "artifact_id": 172, "targets": []string{"instance-2"}, "skipped": 1})
		case "/api/delivery/mcp/runs/90/retry-deployment":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if r.Method != "POST" || r.Header.Get("X-User") != "alice" || r.Header.Get("X-Reviewer-Directory") != `["alice"]` || b["retry_digest"] != "changed" || b["confirm"] != true || intArg(b, "release_id", 0) != 152 || b["targets"] != nil || b["artifact_id"] != nil {
				t.Error(b)
			}
			writes.Add(1)
			encode(map[string]any{"id": 90, "status": "running"})
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.reviewers = `["alice"]`
	args := map[string]any{"run_id": 90, "environment": "test"}
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		return mapValue(docCall(t, svc, tok, name, args))
	}
	deny := func(name string, args map[string]any) {
		t.Helper()
		if _, _, _, err := svc.Call(context.Background(), tok, name, args); err == nil {
			t.Fatal("expected rejection", name)
		}
	}
	if call("get_delivery_run", args)["deployment_recovery"] == nil {
		t.Fatal("missing hint")
	}
	if call("preview_delivery_deployment_retry", args)["retry_digest"] != "expected" {
		t.Fatal("missing scope")
	}
	const retry = "retry_delivery_deployment"
	deny(retry, args)
	tok.Scopes = append(tok.Scopes, "delivery:execute")
	deny("advance_delivery", args)
	deny(retry, map[string]any{"run_id": 90, "environment": "test", "release_id": 153})
	uncertain.Store(true)
	deny(retry, args)
	uncertain.Store(false)
	confirm := func(p map[string]any) map[string]any {
		if intArg(mapValue(p["release_instruction_scope"]), "artifact_id", 0) != 172 {
			t.Fatal("missing frozen artifact", p)
		}
		return map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "release_instruction": p["release_instruction_scope"]}
	}
	first := call(retry, args)
	drift.Store(true)
	deny("confirm_platform_action", confirm(first))
	p := call(retry, args)
	if p["confirmation_id"] != call(retry, args)["confirmation_id"] || writes.Load() != 0 {
		t.Fatal("duplicate or premature write")
	}
	call("confirm_platform_action", confirm(p))
	call("confirm_platform_action", confirm(p))
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
}
