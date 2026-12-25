package devtools

import (
	"context"
	"encoding/json"
	"logplatform/internal/deploy"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestRoutineInstructionIsolation(t *testing.T) {
	s, k, _, _, w := changesFixture(t)
	preview := func() map[string]any {
		return mapValue(docCall(t, s, k, "report_changes", map[string]any{"service": "orders", "changes": developmentChanges()}))
	}
	p, q := preview(), preview()
	a := map[string]any{"confirmation_id": p["confirmation_id"], "operation_instruction": q["operation_instruction_scope"], "confirm": true}
	reject := func() {
		t.Helper()
		if _, _, _, e := s.Call(context.Background(), k, "confirm_platform_action", a); e == nil || w.Load() != 0 {
			t.Fatal("invalid instruction was accepted")
		}
	}
	reject()
	a["operation_instruction"] = p["operation_instruction_scope"]
	a["release_instruction"] = map[string]any{}
	reject()
	delete(a, "release_instruction")
	for i := 0; i < 2; i++ {
		result := mapValue(docCall(t, s, k, "confirm_platform_action", a))
		if result["consent_source"] != "explicit_operation_instruction" || result["state"] != "success" {
			t.Fatal(result)
		}
	}
	if w.Load() != 1 {
		t.Fatal(w.Load())
	}
}

func TestConcurrentTestExecutionPreviews(t *testing.T) {
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := workflowToken(t, store)
	key.Scopes = append(key.Scopes, "apitests:execute")
	type outcome struct {
		id      string
		claimed bool
		err     error
	}
	start := make(chan struct{})
	out := make(chan outcome, 2)
	for _, id := range []string{"first", "second"} {
		go func(id string) {
			a := PlatformAction{ID: id, TokenID: key.ID, Owner: key.Owner, Tool: "execute_api_test", Scope: "apitests:execute",
				Method: "POST", Path: "/api/api-testing/mcp/runs", State: "preview", ExpiresAt: time.Now().Unix() + 600,
				Query: url.Values{"environment": {"test"}}, Body: map[string]any{"request_id": id, "case_id": 13},
				Baseline: "target", Preview: map[string]any{"target": "orders"}}
			<-start
			stored, err := store.storeAction(a)
			if err != nil {
				out <- outcome{err: err}
				return
			}
			_, claimed, err := store.claimWithInstruction(key, stored.ID, nil, operationInstruction(stored))
			out <- outcome{stored.ID, claimed, err}
		}(id)
	}
	close(start)
	first, second := <-out, <-out
	if first.err != nil || second.err != nil || first.id != second.id || first.claimed == second.claimed {
		t.Fatalf("expected one request and one claim: %+v %+v", first, second)
	}
}

func TestRoutinePolicy(t *testing.T) {
	a := PlatformAction{Owner: "alice", ID: "test", Baseline: "digest", Query: url.Values{"environment": {"test"}}, Body: map[string]any{}, Preview: map[string]any{}}
	for _, name := range []string{"change_work_item_state", "configure_resource_connection", "configure_api_testing", "confirm_delivery_scope", "mark_work_item_changes_ready", "advance_delivery", "publish_delivery", "deploy_service", "stop_api_test_run", "verify_api_authentication", "maintain_change"} {
		a.Tool = name
		if operationInstruction(a) != "" {
			t.Fatal(name)
		}
	}
	a.Tool = "maintain_change"
	a.Preview["before"] = map[string]any{"owner": "alice", "status": "draft"}
	a.Body["action"] = "edit"
	if operationInstruction(a) == "" {
		t.Fatal("owner edit")
	}
	a.Body["action"] = "archive"
	if operationInstruction(a) != "" {
		t.Fatal("archive")
	}
	a.Method = "PUT"
	a.Tool = "save_api_test_case"
	a.Preview["before"] = map[string]any{"case": map[string]any{"owner": "bob"}}
	if operationInstruction(a) != "" {
		t.Fatal("other owner")
	}
	a.Tool = "patch_api_document"
	a.Query.Set("expected_maintainer_digest", "ownership")
	a.Preview["maintainer_changes"] = []any{map[string]any{"before": "bob", "after": "alice"}}
	if operationInstruction(a) != "" {
		t.Fatal("owner transfer")
	}
	delete(a.Preview, "maintainer_changes")
	a.Preview["summary"] = map[string]any{"removed": float64(1)}
	if operationInstruction(a) != "" {
		t.Fatal("removed endpoint")
	}
	a.Preview["summary"] = map[string]any{"removed": float64(0)}
	a.Preview["truncated"] = true
	if operationInstruction(a) != "" {
		t.Fatal("incomplete comparison")
	}
	a.Preview["truncated"] = false
	if operationInstruction(a) == "" {
		t.Fatal("ordinary document patch")
	}
}

func TestRoutineRechecksEnvironmentAndBaseline(t *testing.T) {
	for _, tool := range []string{"trigger_build", "save_api_test_case", "save_api_test_suite", "save_api_test_layout", "execute_api_test", "report_api_document", "patch_api_document"} {
		t.Run(tool, func(t *testing.T) {
			s, k, _, _, _ := changesFixture(t)
			k.Scopes = []string{"*"}
			k.role = "admin"
			env := map[string]any{"name": "test", "purpose": "production", "protected": false}
			writes := 0
			baseline := map[string]any{"version": "1", "service": "orders", "environment": "test", "workflow_binding": map[string]any{"purpose": "test", "protected": false}}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/environments":
					json.NewEncoder(w).Encode([]any{env})
				case "/baseline":
					json.NewEncoder(w).Encode(baseline)
				case "/write":
					writes++
					json.NewEncoder(w).Encode(map[string]any{"ok": true})
				default:
					t.Error(r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			s.up.Deploy = server.URL
			a := PlatformAction{Owner: k.Owner, ID: "a", TokenID: k.ID, Method: "POST", Path: "/write", State: "preview", Tool: tool, Scope: "checks", Baseline: fingerprint(baseline), BaselinePath: "/baseline", Query: url.Values{"service": {"orders"}, "environment": {"test"}, "expected_maintainer_digest": {"d"}}, Body: map[string]any{"service": "orders", "branch": "feature", "auto_deploy": false}, Preview: map[string]any{"target": "orders"}, ExpiresAt: time.Now().Unix() + 600}
			if e := s.actions.addAction(a); e != nil {
				t.Fatal(e)
			}
			p := map[string]any{"confirmation_id": a.ID, "confirm": true, "operation_instruction": operationInstruction(a), "reason": "test"}
			for _, condition := range []string{"prod", "protected", "stale"} {
				if condition == "protected" {
					env["purpose"] = "test"
					env["protected"] = true
				}
				if condition == "stale" {
					env["protected"] = false
					baseline["version"] = "2"
				}
				if _, err := s.confirmAction(context.Background(), k, p); err == nil || writes != 0 {
					t.Fatal("unexpected write", condition)
				}
			}
			a.ID = "b"
			a.Baseline = fingerprint(baseline)
			if e := s.actions.addAction(a); e != nil {
				t.Fatal(e)
			}
			p["confirmation_id"] = a.ID
			p["operation_instruction"] = operationInstruction(a)
			if _, err := s.confirmAction(context.Background(), k, p); err != nil || writes != 1 {
				t.Fatal(err, writes)
			}
		})
	}
}

func TestRestrictedSessionAndContributorMerge(t *testing.T) {
	svc, key, st, id, _ := changesFixture(t)
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	save := "save_work_loop_changes"
	rows := developmentChanges()
	for _, raw := range rows {
		mapValue(raw)["service"] = "orders"
	}
	note := map[string]any{"ref": "restricted", "summary": "订单"}
	call := func(k *AccessToken, n string, a map[string]any) map[string]any {
		t.Helper()
		return mapValue(docCall(t, svc, k, n, a))
	}
	fail := func(k *AccessToken, n string, a map[string]any) {
		t.Helper()
		if _, _, _, e := svc.Call(context.Background(), k, n, a); e == nil {
			t.Fatal("unexpected acceptance", n)
		}
	}
	req := map[string]any{"session": note}
	call(key, save, req)
	note["revision"] = 1
	req["content"] = map[string]any{"changes": rows}
	other := *key
	other.Applications = []string{"other"}
	fail(&other, save, req)
	call(key, save, req)
	filter := map[string]any{"ref": "restricted"}
	fail(&other, "list_development_sessions", filter)
	fail(key, "list_development_sessions", map[string]any{})
	if intArg(call(key, "list_development_sessions", filter), "total", 0) != 1 {
		t.Fatal("readback")
	}
	key.Applications = []string{"*"}
	// A key with access to all applications but no work-item permission
	// must still be able to record its own independent changes by ref.
	standalone := map[string]any{"session": map[string]any{"ref": "changes-only", "summary": "独立开发"}, "content": map[string]any{"changes": rows}}
	call(key, save, standalone)
	if intArg(call(key, "list_development_sessions", map[string]any{"ref": "changes-only"}), "total", 0) != 1 {
		t.Fatal("changes-only key lost independent session")
	}
	fail(key, "list_development_sessions", map[string]any{})
	fail(key, "list_development_sessions", filter)
	fail(key, "list_development_sessions", map[string]any{"ref": "changes-only", "work_item_id": id})
	fail(key, save, map[string]any{"work_item_id": id, "session": note, "content": req["content"]})
	key.Scopes = append(key.Scopes, "workitems:read")
	work := map[string]any{"work_item_id": id, "compact": true}
	before := mapValue(call(key, "get_task_context", work)["change_registration"])
	other = *key
	other.Owner = "bob"
	batch := map[string]any{"work_item_id": id, "content": map[string]any{"digest": before["digest"], "changes": rows[:1]}}
	call(&other, save, batch)
	fail(key, save, batch)
	batch["personal_digest"] = before["personal_digest"]
	fail(key, save, batch) // same branch
	mapValue(rows[0])["title"] = "另一功能"
	mapValue(rows[0])["reference"] = "feature/other"
	if call(key, save, batch)["merged_unrelated_changes"] != true {
		t.Fatal("did not merge")
	}
	fail(key, save, batch)
	d, err := st.WorkDelivery(id)
	if err != nil || len(d.Changes) != 2 || d.Changes[0].Owner != "bob" || d.Changes[1].Owner != key.Owner {
		t.Fatal("lost contributor", err)
	}
}

func TestRoutineDocumentMCP(t *testing.T) {
	s, k, handler, _ := documentMCPFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/environments" {
			w.Write([]byte(`[{"name":"test","purpose":"test","protected":false}]`))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	s.up.Deploy = server.URL
	preview := func() map[string]any {
		return mapValue(docCall(t, s, k, "report_api_document", reportArgs(reportDocument)))
	}
	old := preview()
	again := preview()
	if again["confirmation_id"] != old["confirmation_id"] || again["operation_instruction_scope"] != old["operation_instruction_scope"] {
		t.Fatal("identical document preview not reused")
	}
	if old["operation_instruction_scope"] == nil {
		t.Fatal("missing instruction", old["warning"])
	}
	s.actions.mu.Lock()
	s.actions.data.Actions[0].ExpiresAt = 1
	s.actions.mu.Unlock()
	args := map[string]any{"confirm": true, "confirmation_id": old["confirmation_id"], "operation_instruction": old["operation_instruction_scope"]}
	if _, _, _, e := s.Call(context.Background(), k, "confirm_platform_action", args); e == nil {
		t.Fatal("expired approval")
	}
	fresh := preview()
	if old["operation_review_digest"] != fresh["operation_review_digest"] || old["operation_instruction_scope"] == fresh["operation_instruction_scope"] {
		t.Fatal("review or identity drift")
	}
	args["confirmation_id"] = fresh["confirmation_id"]
	if _, _, _, e := s.Call(context.Background(), k, "confirm_platform_action", args); e == nil {
		t.Fatal("reused expired grant")
	}
	args["operation_instruction"] = fresh["operation_instruction_scope"]
	r := mapValue(docCall(t, s, k, "confirm_platform_action", args))
	if r["state"] != "success" || r["consent_source"] != "explicit_operation_instruction" {
		t.Fatal("failed", r)
	}
}

func confirmMatchingInstruction(t *testing.T, s *ToolService, k *AccessToken, preview any) map[string]any {
	t.Helper()
	p := mapValue(preview)
	scope := stringArg(p, "operation_instruction_scope")
	if len(scope) != 64 {
		t.Fatalf("missing operation scope: %v", p["tool"])
	}
	receipt := mapValue(docCall(t, s, k, "confirm_platform_action", map[string]any{"confirmation_id": p["confirmation_id"], "operation_instruction": scope, "confirm": true}))
	if receipt["state"] != "success" || receipt["consent_source"] != "explicit_operation_instruction" {
		t.Fatal(receipt["state"])
	}
	return receipt
}
