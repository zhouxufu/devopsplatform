package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestResourceOperationConfirmation(t *testing.T) {
	store, _ := OpenTokenStore(t.TempDir())
	tok := workflowToken(t, store)
	tok.role = "admin"
	tok.Scopes = append(tok.Scopes, "resources:read", "resources:write", "delivery:execute")
	var writes atomic.Int32
	var drift atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/environments":
			out.Encode([]any{map[string]any{"name": "test", "purpose": "test", "protected": false}})
		case "/api/resources/es-mapping":
			if r.URL.Query().Get("alias") != "search" {
				t.Error(r.URL)
			}
			out.Encode(map[string]any{"exists": false})
		case "/api/resources/es-mapping/preview", "/api/resources/xxl-trigger/preview":
			if r.Header.Get("X-Work-Loop-Key-ID") != tok.ID || r.Header.Get("X-Work-Loop-Authority") != "mcp" {
				t.Error("missing authority")
			}
			digest := "frozen"
			if drift.Load() {
				digest = "different"
			}
			delete(body, "expected_digest")
			out.Encode(map[string]any{"digest": digest, "request": body})
		case "/api/resources/es-mapping/execute", "/api/resources/xxl-trigger/execute":
			if body["expected_digest"] != "frozen" || body["request_id"] == nil {
				t.Error(body)
			}
			writes.Add(1)
			out.Encode(map[string]any{"ok": true})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	docCall(t, svc, tok, "get_es_mapping", map[string]any{"service": "orders", "environment": "test", "alias": "search"})
	for tool, args := range map[string]map[string]any{
		"apply_es_mapping":     {"alias": "search", "mode": "create", "fields": []any{map[string]any{"path": "name", "type": "keyword"}}},
		"trigger_xxl_job_once": {"alias": "jobs", "task_id": 15, "handler": "ordersJob", "parameters": ""},
	} {
		args["service"], args["environment"], args["request_id"] = "orders", "test", "orders-20261225-01"
		limited := *tok
		limited.Scopes = tok.Scopes[:len(tok.Scopes)-1]
		if _, _, _, err := svc.Call(context.Background(), &limited, tool, args); err == nil {
			t.Fatal("execute permission")
		}
		preview := func() map[string]any {
			p := mapValue(docCall(t, svc, tok, tool, args))
			if p["operation_instruction_scope"] == nil || p["confirmation_id"] != mapValue(docCall(t, svc, tok, tool, args))["confirmation_id"] {
				t.Fatal("lost preview", p)
			}
			return map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "operation_instruction": p["operation_instruction_scope"]}
		}
		n := writes.Load()
		a := preview()
		drift.Store(true)
		if _, _, _, err := svc.Call(context.Background(), tok, "confirm_platform_action", a); err == nil || writes.Load() != n {
			t.Fatal("stale execution")
		}
		drift.Store(false)
		args["request_id"] = "orders-20261225-02"
		a = preview()
		for range 2 {
			docCall(t, svc, tok, "confirm_platform_action", a)
		}
		if writes.Load() != n+1 {
			t.Fatal(writes.Load())
		}
	}
}
