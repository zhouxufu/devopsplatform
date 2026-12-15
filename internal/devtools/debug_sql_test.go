package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDebugSQLReviewUsesScopedWrite(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != debugSQLPath+"/review" || r.Header.Get("X-User") != "alice" || r.URL.Query().Get("service") != "orders" {
			t.Error("wrong review scope")
		}
		_, _ = w.Write([]byte(`{"events":[]}`))
	}))
	defer upstream.Close()
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	token := &AccessToken{Owner: "alice", verified: true, Scopes: []string{"changes:read"}, Applications: []string{"orders"}, Environments: []string{"dev"}}
	args := map[string]any{"operation_ids": []any{"1234567890abcdef1234567890abcdef"}, "service": "orders", "environment": "dev", "work_item_id": 2, "decision": "ignore", "reason": "临时数据"}
	if _, _, _, err := svc.Call(context.Background(), token, "review_change_events", args); err == nil {
		t.Fatal("review requires write permission")
	}
	token.Scopes = []string{"changes:write"}
	if _, _, _, err := svc.Call(context.Background(), token, "review_change_events", args); err != nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
}

func TestPromoteChangesPassesSeparateOperations(t *testing.T) {
	const op = "1234567890abcdef1234567890abcdef"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Separate []string `json:"separate_operation_ids"`
		}
		if r.Method != http.MethodPost || r.URL.Path != debugSQLPath+"/promote" ||
			json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Separate) != 1 || body.Separate[0] != op {
			t.Error("lost SQL occurrence selection")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[]}`))
	}))
	defer upstream.Close()
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	token := &AccessToken{Owner: "alice", verified: true, Scopes: []string{"changes:write"}, Applications: []string{"orders"}, Environments: []string{"dev"}}
	args := map[string]any{"operation_ids": []any{op}, "separate_operation_ids": []any{op}, "work_item_id": 2, "service": "orders", "environment": "dev", "intent": "分批回填", "verify": "核对行数"}
	if _, _, _, err := svc.Call(context.Background(), token, "promote_changes", args); err != nil {
		t.Fatal(err)
	}
}

func TestDebugSQLMCPScopesAndOriginalOperation(t *testing.T) {
	const operation = "1234567890abcdef1234567890abcdef"
	var observed atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != debugSQLPath+"/"+operation+"/execute" ||
			r.Header.Get("X-User") != "alice" || r.URL.Query().Get("service") != "orders" || r.URL.Query().Get("environment") != "dev" {
			t.Error("unexpected debug dispatch", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"operation_id":"` + operation + `","status":"running"}`))
	}))
	defer upstream.Close()
	svc := NewToolService(Upstreams{Deploy: upstream.URL})
	token := &AccessToken{Owner: "alice", verified: true, Scopes: []string{"changes:read", "changes:write"}, Applications: []string{"orders"}, Environments: []string{"dev"}}
	args := map[string]any{"operation_id": operation, "service": "orders", "environment": "dev"}
	call := func() error {
		_, _, _, err := svc.Call(context.Background(), token, "execute_debug_sql", args)
		return err
	}
	if err := call(); err == nil {
		t.Fatal("draft-only key was allowed to execute")
	}
	token.Scopes = append(token.Scopes, "delivery:execute")
	args["environment"] = "prod"
	if err := call(); err == nil {
		t.Fatal("key was allowed to cross environments")
	}
	args["environment"] = "dev"
	args["service"] = "other"
	if err := call(); err == nil {
		t.Fatal("key was allowed to cross applications")
	}
	args["service"] = "orders"
	if err := call(); err != nil || observed.Load() != 1 {
		t.Fatalf("valid original operation did not reach backend once: %v, count=%d", err, observed.Load())
	}
}
