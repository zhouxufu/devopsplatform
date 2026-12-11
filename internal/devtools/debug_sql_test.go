package devtools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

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
