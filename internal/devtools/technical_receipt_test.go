package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestExternalReadbackScope(t *testing.T) {
	store, _ := OpenTokenStore(t.TempDir())
	tok := workflowToken(t, store)
	tok.Scopes = append(tok.Scopes, "delivery:execute")
	var writes atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/environments":
			out.Encode([]any{map[string]any{"name": "test", "purpose": "test", "protected": false}})
		case "/api/delivery/runs/58":
			out.Encode(map[string]any{"id": 58, "owner": "alice", "status": "running", "revision": 4, "digest": "frozen", "plan": map[string]any{"environment": map[string]any{"name": "test"}}, "steps": []any{map[string]any{"node_id": "es", "status": "pending", "kind": "manual"}}})
		case "/api/service-deployments/fixture":
			out.Encode(map[string]any{"id": "fixture", "owner": "alice", "authority": "mcp", "authority_key_id": tok.ID, "stage": "delivery", "state": "running", "grant": map[string]any{"spec": map[string]any{"environment": "test", "service": "orders"}}, "delivery_context": map[string]any{"task_ref": "service-deployment:fixture", "protocol_version": "devops-delivery-context/v1", "environment": "test", "state": "running", "decision": map[string]any{"decision": "in_progress", "next_action": "collect_readback"}}, "pending_record": map[string]any{"run_id": 58, "revision": 4, "node_id": "es", "check": map[string]any{"change_id": 117, "kind": "external_readback", "target": "guest_pool_read"}}})
		case "/api/delivery/mcp/runs/58/advance":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if r.Header.Get("X-Work-Loop-Key-ID") != tok.ID || mapValue(body["readback"])["evidence_ref"] != "read-57" || body["manual"] != true {
				t.Error("missing frozen proof")
			}
			writes.Add(1)
			out.Encode(map[string]any{"id": 58})
		default:
			t.Error(r.URL.Path)
			http.Error(w, "unexpected", 404)
		}
	}))
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	args := map[string]any{"environment": "test", "run_id": 58, "comment": "别名、映射和查询已核对"}
	const tool = "record_delivery_manual_step"
	manual := mapValue(docCall(t, svc, tok, tool, args))
	if manual["operation_instruction_scope"] != nil {
		t.Fatal("manual approval bypass")
	}
	proof := map[string]any{"task_id": "fixture", "revision": 4, "change_id": 117, "target": "guest_pool_read", "evidence_ref": "read-57", "outcome": "matched"}
	args["readback"] = proof
	for k, bad := range map[string]any{"change_id": 118, "target": "other", "revision": 3, "evidence_ref": "", "outcome": "partial"} {
		orig := proof[k]
		proof[k] = bad
		if _, _, _, err := svc.Call(context.Background(), tok, tool, args); err == nil {
			t.Fatal(k)
		}
		proof[k] = orig
	}
	p := mapValue(docCall(t, svc, tok, tool, args))
	if p["operation_instruction_scope"] == nil || writes.Load() != 0 {
		t.Fatal("preview")
	}
	action := map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "operation_instruction": p["operation_instruction_scope"]}
	docCall(t, svc, tok, "confirm_platform_action", action)
	docCall(t, svc, tok, "confirm_platform_action", action)
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
}
