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
)

func TestServiceDeploymentMCPConfirmOnceAndNarrowApplication(t *testing.T) {
	var creates, advances atomic.Int32
	var protected atomic.Bool
	id := strings.Repeat("d", 32)
	digest := "frozen"
	spec := map[string]any{"service": "orders", "environment": "test", "mode": "build", "branch": "shared-test"}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/environments" && (r.Header.Get("X-Work-Loop-Authority") != "mcp" || r.Header.Get("X-Work-Loop-Key-ID") == "") {
			t.Error("missing originating authority")
		}
		switch r.URL.Path {
		case "/api/environments":
			json.NewEncoder(w).Encode([]map[string]any{{"name": "test", "purpose": "test", "protected": protected.Load()}})
		case "/api/service-deployments/preview":
			json.NewEncoder(w).Encode(map[string]any{"spec": spec, "digest": digest})
		case "/api/service-deployments":
			creates.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"id": id, "state": "running"})
		case "/api/service-deployments/" + id:
			json.NewEncoder(w).Encode(map[string]any{"id": id, "owner": "alice", "state": "running", "stage": "authorized", "revision": 1, "grant": map[string]any{"spec": spec}})
		case "/api/service-deployments/" + id + "/advance":
			advances.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"id": id, "owner": "alice", "state": "running", "grant": map[string]any{"spec": spec}})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.Applications = []string{"orders"}
	tok.Environments = []string{"test"}
	tok.Scopes = []string{"delivery:execute", "delivery:read", "builds:trigger", "builds:read"}
	p := docCall(t, svc, tok, "deploy_service", spec)
	if creates.Load() != 0 {
		t.Fatal("preview wrote")
	}
	scope := mapValue(cloneJSON(mapValue(p)["release_instruction_scope"]))
	if scope["branch"] != "shared-test" || scope["environment"] != "test" {
		t.Fatal("发布预览应给出核对原指令所需的分支和环境", scope)
	}
	original := mapValue(p)["confirmation_id"]
	assertReleasePromptPolicy(t, mapValue(p))
	get := func() map[string]any {
		return mapValue(docCall(t, svc, tok, "get_platform_action", map[string]any{"confirmation_id": original}))
	}
	restricted := *tok
	restricted.Applications = []string{"other"}
	if _, _, _, err := svc.Call(context.Background(), &restricted, "get_platform_action", map[string]any{"confirmation_id": original}); err == nil {
		t.Fatal("preview visible after losing application access")
	}
	confirmation := map[string]any{"confirmation_id": original, "confirm": true, "release_instruction": scope}
	expirePublicationFixture(t, store, stringArg(mapValue(p), "confirmation_id"))
	resumed := get()
	assertReleasePromptPolicy(t, resumed)
	if fingerprint(resumed["release_instruction_scope"]) != fingerprint(scope) || resumed["preview"] == nil || resumed["confirmation_id"] != original || creates.Load() != 0 {
		t.Fatal("lost original preview", resumed)
	}
	protected.Store(true)
	if _, _, _, err := svc.Call(context.Background(), tok, "confirm_platform_action", confirmation); err == nil || creates.Load() != 0 {
		t.Fatal("protected target accepted empty reason")
	}
	protected.Store(false)
	scope["branch"] = "other"
	if _, _, _, err := svc.Call(context.Background(), tok, "confirm_platform_action", confirmation); err == nil || creates.Load() != 0 {
		t.Fatal("范围不一致的原指令不能执行或消耗预览")
	}
	scope["branch"] = "shared-test"
	receipt := docCall(t, svc, tok, "confirm_platform_action", confirmation)
	if mapValue(receipt)["consent_source"] != "explicit_release_instruction" {
		t.Fatal("缺少本次发布指令的授权回执", receipt)
	}
	docCall(t, svc, tok, "confirm_platform_action", confirmation)
	if creates.Load() != 1 {
		t.Fatal("duplicate confirmation dispatched")
	}
	if status := get(); status["release_instruction_scope"] != nil || status["preview"] != nil {
		t.Fatal("completed release offered again", status)
	}
	r := docCall(t, svc, tok, "advance_service_deployment", map[string]any{"task_id": id, "revision": 1})
	if advances.Load() != 1 || mapValue(r)["confirmation_id"] != nil {
		t.Fatal("repeated confirmation")
	}
	stale := docCall(t, svc, tok, "deploy_service", spec)
	digest = "changed"
	candidate := docCall(t, svc, tok, "confirm_platform_action", map[string]any{"confirmation_id": mapValue(stale)["confirmation_id"], "confirm": true, "reason": "confirmed"})
	if mapValue(candidate)["release_instruction_scope"] != nil || mapValue(candidate)["difference"] == nil || mapValue(candidate)["confirmation_id"] == mapValue(stale)["confirmation_id"] {
		t.Fatal("发生变化应返回差异预览", candidate)
	}
	confirmation["confirmation_id"] = mapValue(candidate)["confirmation_id"]
	if _, _, _, err := svc.Call(context.Background(), tok, "confirm_platform_action", confirmation); err == nil {
		t.Fatal("差异需要核对，不能再次使用原发布指令")
	}
	if creates.Load() != 1 {
		t.Fatal("drift dispatched")
	}
	tok.Scopes = []string{"delivery:read", "delivery:execute"}
	if _, _, _, e := svc.Call(context.Background(), tok, "advance_service_deployment", map[string]any{"task_id": id, "revision": 2}); e == nil {
		t.Fatal("removed build scope ignored")
	}
	tok.Applications = []string{"other"}
	if _, _, _, e := svc.Call(context.Background(), tok, "get_service_deployment", map[string]any{"task_id": id}); e == nil {
		t.Fatal("application scope ignored")
	}
}
func TestServiceDeploymentBackgroundUsesFreshKey(t *testing.T) {
	store, _ := OpenTokenStore(t.TempDir())
	key, _, e := store.Create(CreateTokenRequest{Name: "worker", Owner: "alice", Scopes: []string{"delivery:read", "delivery:execute"}, Applications: []string{"orders"}, Environments: []string{"test"}})
	if e != nil {
		t.Fatal(e)
	}
	var writes, blocks atomic.Int32
	id := strings.Repeat("d", 32)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/advance") {
			writes.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"id": id})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/blocked") {
			blocks.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"id": id})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": id, "owner": "alice", "state": "running", "authority": "mcp", "authority_key_id": key.ID, "revision": 1, "grant": map[string]any{"spec": map[string]any{"service": "orders", "environment": "test", "mode": "artifact"}}})
	}))
	defer up.Close()
	h := Routes(store, NewToolService(Upstreams{Deploy: up.URL}))
	call := func(enabled bool) int {
		r := httptest.NewRequest("POST", "/internal/service-deployment-advance", strings.NewReader(`{"task_id":"`+id+`","owner":"alice"}`))
		users, _ := json.Marshal([]any{map[string]any{"username": "alice", "role": "member", "enabled": enabled}})
		r.Header.Set("X-MCP-Users", string(users))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := call(true); code != 200 || writes.Load() != 1 {
		t.Fatal(code, writes.Load())
	}
	if call(false) != 403 || writes.Load() != 1 {
		t.Fatal("disabled user dispatched")
	}
	if e = store.Revoke(key.ID); e != nil {
		t.Fatal(e)
	}
	if call(true) != 403 || writes.Load() != 1 || blocks.Load() != 1 {
		t.Fatal("revoked key dispatched")
	}
}

func TestIndependentChangeMCPReturnsOriginalInsteadOfAnotherConfirmation(t *testing.T) {
	var creates atomic.Int32
	spec := map[string]any{"service": "gis", "environment": "dev", "change_id": 66, "mode": "change", "reason": "release"}
	id := strings.Repeat("c", 32)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var result any
		switch r.URL.Path {
		case "/api/service-deployments/by-change":
			result = map[string]any{}
			if creates.Load() > 0 {
				result = map[string]any{"id": id, "state": "running"}
			}
		case "/api/service-deployments/preview":
			result = map[string]any{"spec": spec, "digest": "frozen", "change": map[string]any{"mark_ready_draft_digest": "fixture-digest"}}
		case "/api/service-deployments":
			creates.Add(1)
			result = map[string]any{"id": id, "state": "running"}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	}))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.Applications = []string{"gis"}
	tok.Environments = []string{"dev"}
	tok.Scopes = []string{"changes:read", "delivery:read", "delivery:write", "delivery:execute", "builds:read", "builds:trigger"}
	if _, _, _, err := svc.Call(context.Background(), tok, "deploy_service", spec); err == nil {
		t.Fatal("missing preparation authority accepted")
	}
	tok.Scopes = append(tok.Scopes, "delivery:prepare")
	if _, _, _, err := svc.Call(context.Background(), tok, "deploy_service", spec); err == nil {
		t.Fatal("draft readiness without changes:write")
	}
	tok.Scopes = append(tok.Scopes, "changes:write")
	stale := docCall(t, svc, tok, "deploy_service", spec)
	tok.Scopes = tok.Scopes[:len(tok.Scopes)-1]
	_, _, _, err := svc.Call(context.Background(), tok, "confirm_platform_action", map[string]any{"confirmation_id": mapValue(stale)["confirmation_id"], "confirm": true, "reason": "confirmed"})
	if err == nil || creates.Load() != 0 {
		t.Fatal("removed readiness permission did not stop confirmation")
	}
	tok.Scopes = append(tok.Scopes, "changes:write")
	preview := docCall(t, svc, tok, "deploy_service", spec)
	docConfirm(t, svc, tok, preview)
	again := mapValue(docCall(t, svc, tok, "deploy_service", spec))
	if creates.Load() != 1 || again["id"] != id || again["confirmation_id"] != nil {
		t.Fatal(again, creates.Load())
	}
}

// A normal request from chat (with no phase or artifact hints) must reach the
// same coordinator as an explicitly mixed direct/merge delivery.
func TestPublishDeliveryRoutesCodeAndRecoversOriginal(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "mixed"}[explicit], func(t *testing.T) {
			var creates atomic.Int32
			var grant map[string]any
			id := strings.Repeat("e", 32)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var result any
				switch r.URL.Path {
				case "/api/environments":
					result = []any{map[string]any{"name": "test", "purpose": "test"}}
				case "/api/environments/test/delivery-policy":
					result = map[string]any{"workflow_template_id": 9}
				case "/api/delivery/draft-plan":
					result = map[string]any{"scope": map[string]any{"changes": []any{map[string]any{"service": "orders", "kind": "code"}}}}
				case "/api/service-deployments/preview":
					var spec map[string]any
					if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
						t.Error(err)
					}
					req := mapValue(spec["delivery"])
					if spec["mode"] != "change" || req["source_type"] != "work_items" || len(req["selected_change_ids"].([]any)) != map[bool]int{false: 1, true: 2}[explicit] {
						t.Error("incorrect publication scope", spec)
					}
					if explicit && mapValue(req["code_modes"])["billing"] != "direct" {
						t.Error("lost direct mode")
					}
					grant = map[string]any{"spec": spec, "digest": "frozen", "change": map[string]any{"publication_scope": map[string]any{"applications": []any{map[string]any{"service": "orders"}, map[string]any{"service": "billing"}}}}}
					if creates.Load() > 0 {
						grant["original_task_id"] = id
					}
					result = grant
				case "/api/service-deployments":
					creates.Add(1)
					result = map[string]any{"id": id, "state": "running"}
				case "/api/service-deployments/" + id:
					result = map[string]any{"id": id, "owner": "alice", "state": "running", "grant": grant}
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				json.NewEncoder(w).Encode(result)
			}))
			defer up.Close()
			store, _ := OpenTokenStore(t.TempDir())
			svc := NewToolService(Upstreams{Deploy: up.URL})
			svc.actions = store
			tok := workflowToken(t, store)
			tok.Applications = []string{"*"}
			tok.Environments = []string{"test"}
			tok.Scopes = []string{"delivery:execute", "delivery:read", "delivery:prepare", "delivery:write", "builds:trigger", "builds:read", "changes:read"}
			req := map[string]any{"environment": "test", "reason": "fixture", "work_item_ids": []any{24}, "selected_change_ids": []any{13}}
			if explicit {
				req["selected_change_ids"] = []any{13, 14}
				req["code_modes"] = map[string]any{"orders": "merge", "billing": "direct"}
			}
			args := map[string]any{"request": req}
			preview := docCall(t, svc, tok, "publish_delivery", args)
			if creates.Load() != 0 {
				t.Fatal("preview dispatched")
			}
			docConfirm(t, svc, tok, preview)
			docConfirm(t, svc, tok, preview)
			original := mapValue(docCall(t, svc, tok, "publish_delivery", args))
			if creates.Load() != 1 || original["id"] != id || original["confirmation_id"] != nil {
				t.Fatal("original publication not recovered", original)
			}
		})
	}
}

func TestJointPublicationDraftWriteScope(t *testing.T) {
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := workflowToken(t, store)
	key.Applications = []string{"*"}
	key.Environments = []string{"dev"}
	key.Scopes = []string{"delivery:read", "delivery:write", "delivery:execute", "delivery:prepare", "changes:read", "builds:read", "builds:trigger"}
	change := map[string]any{"mark_ready_on_confirm": map[string]any{"77": map[string]any{"service": "house", "digest": "original"}}}
	grant := map[string]any{"spec": map[string]any{"mode": "change", "environment": "dev", "delivery": map[string]any{"source_change_ids": []any{77, 78}}}, "change": change}
	if err := deploymentGrantAccess(key, grant); err == nil {
		t.Fatal("含草稿的联合发布缺少变更写权限")
	}
	key.Scopes = append(key.Scopes, "changes:write")
	if err := deploymentGrantAccess(key, grant); err != nil {
		t.Fatal(err)
	}
}

func TestPreparationRetryUsesOriginalTaskAcrossPublicationTools(t *testing.T) {
	const taskID = "11111111111111111111111111111111"
	const base = "/api/service-deployments/"
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := workflowToken(t, store)
	key.Applications, key.Environments = []string{"*"}, []string{"dev"}
	key.Scopes = []string{"delivery:read", "delivery:write", "delivery:execute", "delivery:prepare", "changes:read", "builds:read", "builds:trigger"}
	spec := map[string]any{"service": "orders", "environment": "dev", "mode": "change", "change_id": 78}
	grant := map[string]any{"spec": spec, "digest": "original"}
	task := map[string]any{"id": taskID, "owner": key.Owner, "authority_key_id": key.ID, "revision": 7, "preparation_id": 35, "retry_preparation_digest": "original", "state": "blocked", "grant": grant}
	var generation, writes atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var value any
		switch r.URL.Path {
		case "/api/environments":
			value = []any{map[string]any{"name": "dev", "purpose": "development", "protected": false}}
		case "/api/environments/dev/delivery-policy":
			value = map[string]any{"workflow_template_id": 2}
		case base + "preview":
			value = map[string]any{"spec": spec, "digest": "original", "original_task_id": taskID}
		case base + taskID, base + "by-change":
			value = task
		case base + taskID + "/preparation-retry-preview":
			target := "new-target"
			if generation.Load() != 0 {
				target = "newer-target"
			}
			value = map[string]any{"task_id": taskID, "revision": 7, "preparation_id": 35, "change_id": 78, "service": "orders", "environment": "dev", "retry_preparation_digest": "original", "source_commit": "source", "previous_target_commit": "old-target", "target_commit": target, "digest": "review-" + target}
		case base + taskID + "/advance":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["reviewed_retry_digest"] != "review-newer-target" || body["confirmation_id"] == nil || body["retry_preparation_digest"] != "original" {
				t.Error("unexpected write", body, err)
			}
			writes.Add(1)
			value = map[string]any{"id": taskID, "preparation_id": 35, "state": "running"}
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(value)
	}))
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	request := map[string]any{"source_change_ids": []any{78}, "environment": "dev", "code_modes": map[string]any{"orders": "merge"}}
	history := PlatformAction{ID: strings.Repeat("2", 32), Owner: key.Owner, TokenID: key.ID, Tool: "publish_delivery", State: "uncertain",
		Path: "/api/service-deployments", Query: url.Values{"environment": {"dev"}}, Error: "平台返回 409: 请核对原准备单 #35，不能另起流程",
		Preview: map[string]any{"publication_review": map[string]any{"items": []any{map[string]any{"id": 78, "service": "orders"}}}},
	}
	if err := store.addAction(history); err != nil {
		t.Fatal(err)
	}
	historical := mapValue(docCall(t, svc, key, "get_platform_action", map[string]any{"confirmation_id": history.ID}))
	lookup := mapValue(mapValue(historical["next_action"])["arguments"])
	if historical["state"] != "uncertain" || intArg(lookup, "change_id", 0) != 78 || lookup["preview_preparation_retry"] != true {
		t.Fatal("prior conflict should point to a read-only lookup", historical)
	}
	original := mapValue(docCall(t, svc, key, "publish_delivery", map[string]any{"request": request}))
	if original["id"] != taskID || original["confirmation_id"] != nil {
		t.Fatal("cross-entry retry created another publication", original)
	}
	args := mapValue(mapValue(original["next_action"])["arguments"])
	key.Applications = []string{"orders"}
	readOnly := mapValue(docCall(t, svc, key, "get_service_deployment", map[string]any{"task_id": taskID, "preview_preparation_retry": true}))
	if mapValue(readOnly["preparation_retry_preview"])["target_commit"] != "new-target" || readOnly["confirmation_id"] != nil || writes.Load() != 0 {
		t.Fatal("read-only inspection changed the original task", readOnly)
	}
	preview := mapValue(docCall(t, svc, key, "advance_service_deployment", args))
	duplicate := mapValue(docCall(t, svc, key, "advance_service_deployment", args))
	for _, response := range []map[string]any{preview, duplicate} {
		c := mapValue(cloneJSON(response["delivery_context"]))
		if c["task_ref"] != "service-deployment:"+taskID || mapValue(c["decision"])["decision"] != "requires_delta" {
			t.Fatal("missing preparation difference context", c)
		}
	}
	if preview["confirmation_id"] == nil || preview["confirmation_id"] != duplicate["confirmation_id"] || writes.Load() != 0 {
		t.Fatal("identical retry should return the original difference preview")
	}
	generation.Add(1)
	confirm := map[string]any{"confirmation_id": preview["confirmation_id"], "confirm": true, "reason": "同意原准备单上显示的目标提交"}
	next := mapValue(docCall(t, svc, key, "confirm_platform_action", confirm))
	if mapValue(next["difference"])["target_commit"] != "newer-target" || next["confirmation_id"] == preview["confirmation_id"] || writes.Load() != 0 {
		t.Fatal("changed target did not supersede the difference", next)
	}
	confirm["confirmation_id"] = next["confirmation_id"]
	key.Scopes = key.Scopes[:len(key.Scopes)-1]
	if _, _, _, err := svc.Call(context.Background(), key, "confirm_platform_action", confirm); err == nil || writes.Load() != 0 {
		t.Fatal("revoked permission allowed dispatch")
	}
	key.Scopes = append(key.Scopes, "builds:trigger")
	next = mapValue(docCall(t, svc, key, "advance_service_deployment", args))
	confirm["confirmation_id"] = next["confirmation_id"]
	for range 2 {
		receipt := mapValue(docCall(t, svc, key, "confirm_platform_action", confirm))
		if receipt["state"] != "success" || mapValue(receipt["result"])["id"] != taskID {
			t.Fatal("missing receipt of original task", receipt)
		}
	}
	if writes.Load() != 1 {
		t.Fatal("expected one resumed dispatch", writes.Load())
	}
}
func TestMCPFailedPublicationWithoutSecondPrompt(t *testing.T) {
	var creates atomic.Int32
	var changed atomic.Bool
	id := strings.Repeat("a", 32)
	spec := map[string]any{"service": "orders", "environment": "test", "mode": "change", "change_id": 93}
	previous := map[string]any{"id": id, "owner": "alice", "state": "blocked", "stage": "delivery", "failed_deployment": true, "release_id": 153, "delivery_id": 90, "revision": 1, "grant": map[string]any{"spec": spec, "digest": "old"}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/api/environments":
			encode([]map[string]any{{"name": "test", "purpose": "test", "protected": false}})
		case "/api/service-deployments/by-change", "/api/service-deployments/" + id:
			encode(previous)
		case "/api/service-deployments/preview":
			if !changed.Load() {
				encode(map[string]any{"original_task_id": id, "spec": spec, "digest": "old"})
				return
			}
			encode(map[string]any{"spec": spec, "digest": "new", "change": map[string]any{"source_commit": "fresh"}, "replaces_failed_publication": map[string]any{"task_id": id, "run_id": 90, "release_id": 153}})
		case "/api/service-deployments":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["expected_digest"] != "new" {
				t.Error("request not bound to recovery")
			}
			creates.Add(1)
			encode(map[string]any{"id": body["id"], "state": "running", "owner": "alice", "grant": map[string]any{"spec": spec}})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	tok := workflowToken(t, store)
	tok.Scopes = []string{"delivery:execute", "delivery:write", "delivery:read", "delivery:prepare", "builds:trigger", "builds:read", "changes:read", "releases:read"}
	call := func(name string, args map[string]any) map[string]any {
		return mapValue(docCall(t, svc, tok, name, args))
	}
	old := call("deploy_service", spec)
	next := mapValue(old["next_action"])
	if old["confirmation_id"] != nil || next["tool"] != "preview_delivery_deployment_retry" || intArg(mapValue(next["arguments"]), "release_id", 0) != 153 || next["on_matching_release_instruction"] != "submit_without_prompt" {
		t.Fatal(old)
	}
	changed.Store(true)
	p := call("deploy_service", spec)
	assertReleasePromptPolicy(t, p)
	if creates.Load() != 0 || p["release_instruction_scope"] == nil {
		t.Fatal("unexpected dispatch or missing instruction")
	}
	confirm := map[string]any{"confirmation_id": p["confirmation_id"], "confirm": true, "release_instruction": p["release_instruction_scope"]}
	call("confirm_platform_action", confirm)
	call("confirm_platform_action", confirm)
	if creates.Load() != 1 {
		t.Fatalf("created %d", creates.Load())
	}
}
