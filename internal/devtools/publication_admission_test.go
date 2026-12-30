package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicationAdmissionRecovery(t *testing.T) {
	for _, scenario := range []string{"accepted", "absent", "timeout", "mismatch", "restart", "wrong-key", "executing"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			store, _ := OpenTokenStore(dir)
			tok := workflowToken(t, store)
			tok.Scopes = append(tok.Scopes, "delivery:prepare", "delivery:execute", "delivery:write", "changes:read", "builds:trigger", "builds:read")
			id := strings.Repeat("a", 32)
			task := strings.Repeat("b", 32)
			var lookups atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/service-deployments/"+id+"/reconcile" || r.Method != "POST" || r.Header.Get("X-Work-Loop-Key-ID") != tok.ID {
					t.Error("unexpected request", r.URL)
					http.NotFound(w, r)
					return
				}
				lookups.Add(1)
				if scenario == "timeout" {
					http.NotFound(w, r)
					return
				}
				receipt := map[string]any{"confirmation_id": id, "environment": "test", "digest": "grant", "state": "not_submitted"}
				if scenario == "accepted" {
					receipt["task_id"] = task
					receipt["state"] = "accepted"
				}
				if scenario == "mismatch" {
					receipt["digest"] = "different"
				}
				json.NewEncoder(w).Encode(receipt)
			}))
			defer server.Close()
			svc := NewToolService(Upstreams{Deploy: server.URL})
			spec := map[string]any{"mode": "change", "environment": "test", "delivery": map[string]any{"environment": "test", "source_type": "work_items", "selected_change_ids": []int{142, 143}, "work_item_ids": []int{28}, "version_id": 0, "artifacts": nil}}
			a := PlatformAction{Tool: "publish_delivery", ID: id, Method: "POST", Path: "/api/service-deployments", Query: url.Values{"environment": {"test"}}, Scope: "delivery:execute", TokenID: tok.ID, Owner: tok.Owner, State: "uncertain", Error: "context canceled", ExpiresAt: 1, Baseline: "frozen", Body: map[string]any{"spec": spec, "id": id, "expected_digest": "grant"}, Preview: map[string]any{"spec": spec, "digest": "grant"}}
			if scenario == "restart" || scenario == "executing" {
				a.State = "executing"
			}
			if scenario == "wrong-key" {
				a.TokenID = "another"
			}
			if err := store.addAction(a); err != nil {
				t.Fatal(err)
			}
			if scenario == "restart" {
				store, _ = OpenTokenStore(dir)
			}
			svc.actions = store
			if scenario == "wrong-key" {
				if _, err := svc.publicationStatus(context.Background(), tok, id); err == nil || lookups.Load() != 0 {
					t.Fatal("other key reconciled")
				}
				return
			}
			call := func() map[string]any {
				return mapValue(docCall(t, svc, tok, "get_platform_action", map[string]any{"confirmation_id": id}))
			}
			got := call()
			next := mapValue(got["next_action"])
			switch scenario {
			case "accepted":
				if got["state"] != "success" || mapValue(next["arguments"])["task_id"] != task {
					t.Fatal(got)
				}
			case "absent", "restart":
				req := mapValue(mapValue(next["arguments"])["request"])
				if got["state"] != "not_submitted" || next["tool"] != "publish_delivery" || req["version_id"] != nil || len(req["selected_change_ids"].([]any)) != 2 {
					t.Fatal(got)
				}
			case "executing":
				if got["state"] != "executing" || lookups.Load() != 0 {
					t.Fatal(got)
				}
				return
			default:
				if got["state"] != "uncertain" || got["next_action"] != nil {
					t.Fatal(got)
				}
				return
			}
			if call()["state"] != got["state"] || lookups.Load() != 1 {
				t.Fatal("not durable")
			}
			a.ID = strings.Repeat("c", 32)
			a.State = "preview"
			a.ExpiresAt = time.Now().Unix() + 300
			if fresh, err := store.storeAction(a); err != nil || fresh.ID != a.ID {
				t.Fatal("stuck receipt", err)
			}
		})
	}
}
func TestPublicationAdmissionClientDisconnect(t *testing.T) {
	for _, mode := range []string{"complete", "accepted", "not_submitted", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			var posts atomic.Int32
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			spec := map[string]any{"service": "orders", "environment": "test", "mode": "build", "branch": "shared-test"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/api/environments":
					send([]map[string]any{{"name": "test", "purpose": "test", "protected": false}})
				case "/api/service-deployments/preview":
					send(map[string]any{"spec": spec, "digest": "grant"})
				case "/api/service-deployments":
					posts.Add(1)
					var b map[string]any
					if json.NewDecoder(r.Body).Decode(&b) != nil || b["expected_digest"] != "grant" {
						t.Error("bad identity")
					}
					cancel()
					if mode == "complete" {
						send(map[string]any{"id": b["id"], "state": "running"})
					} else {
						w.WriteHeader(http.StatusBadGateway)
					}
				default:
					if !strings.HasSuffix(r.URL.Path, "/reconcile") {
						t.Error(r.URL)
						return
					}
					if mode == "unknown" {
						http.NotFound(w, r)
						return
					}
					id := strings.Split(r.URL.Path, "/")[3]
					receipt := map[string]any{"confirmation_id": id, "digest": "grant", "environment": "test", "state": mode}
					if mode == "accepted" {
						receipt["task_id"] = id
					}
					send(receipt)
				}
			}))
			defer server.Close()
			store, _ := OpenTokenStore(t.TempDir())
			svc := NewToolService(Upstreams{Deploy: server.URL})
			svc.actions = store
			tok := workflowToken(t, store)
			tok.Scopes = []string{"delivery:read", "delivery:execute", "builds:read", "builds:trigger"}
			preview := func() map[string]any { return mapValue(docCall(t, svc, tok, "deploy_service", spec)) }
			p := preview()
			confirm := map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "release_instruction": p["release_instruction_scope"]}
			_, err := svc.confirmAction(ctx, tok, confirm)
			if (err != nil) != (mode == "unknown") {
				t.Fatal(err)
			}
			result := mapValue(docCall(t, svc, tok, "get_platform_action", map[string]any{"confirmation_id": p["confirmation_id"]}))
			switch mode {
			case "unknown":
				if result["state"] != "uncertain" || preview()["state"] != "uncertain" {
					t.Fatal(result)
				}
			case "not_submitted":
				if result["state"] != "not_submitted" {
					t.Fatal(result)
				}
				fresh := preview()
				if fresh["confirmation_id"] == p["confirmation_id"] {
					t.Fatal("reused sealed request")
				}
				assertReleasePromptPolicy(t, fresh)
			default:
				if result["state"] != "success" {
					t.Fatal(result)
				}
			}
			_, _ = svc.confirmAction(context.Background(), tok, confirm)
			if posts.Load() != 1 {
				t.Fatal("replayed", posts.Load())
			}
		})
	}
}
