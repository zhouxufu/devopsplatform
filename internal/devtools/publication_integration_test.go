package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"logplatform/internal/deploy"
)

func TestPublicationFromMCPConfirmationToBackground(t *testing.T) {
	st, e := deploy.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	if e = st.UpsertEnvironment(deploy.Environment{Name: "test", DisplayName: "测试", Purpose: "test"}); e != nil {
		t.Fatal(e)
	}
	c := &deploy.Change{Title: "人工检查合成数据", Kind: "manual", Owner: "alice", Reference: "填写实际核对结果"}
	if e = st.CreateChange(c); e != nil {
		t.Fatal(e)
	}
	if _, e = st.SetChangeReady(c.ID, true); e != nil {
		t.Fatal(e)
	}
	second := &deploy.Change{Title: "核对发布回执", Kind: "manual", Owner: "alice", Reference: "对照回执版本"}
	if e = st.CreateChange(second); e != nil {
		t.Fatal(e)
	}
	if _, e = st.SetChangeReady(second.ID, true); e != nil {
		t.Fatal(e)
	}
	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	store, e := OpenTokenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	key, _, e := store.Create(CreateTokenRequest{Name: "release", Owner: "alice", Scopes: []string{"delivery:read", "delivery:write", "delivery:execute"}, Applications: []string{"*"}, Environments: []string{"test"}})
	if e != nil {
		t.Fatal(e)
	}
	key.verified, key.role, key.reviewers = true, "member", `["alice"]`
	svc := NewToolService(Upstreams{Deploy: up.URL})
	h := Routes(store, svc)
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		v, _, _, err := svc.Call(context.Background(), &key, name, args)
		if err != nil {
			t.Fatal(name, err)
		}
		return mapValue(v)
	}
	req := map[string]any{"environment": "test", "source_change_ids": []any{float64(c.ID), float64(second.ID)}, "reason": "隔离验证", "order_confirmed": true}
	preview := call("publish_delivery", map[string]any{"request": req})
	context := mapValue(preview["delivery_context"])
	if stringArg(context, "protocol_version") != "devops-delivery-context/v1" || stringArg(context, "environment") != "test" || stringArg(context, "state") != "preview" {
		t.Fatal("发布预览缺少统一交付上下文", preview["delivery_context"])
	}
	if nested := publicationDeliveryContext(mapValue(preview["preview"])["plan"]); nested == nil {
		t.Fatal("发布预览上下文应与原始计划一致")
	}
	id := stringArg(preview, "confirmation_id")
	if id == "" || len(st.DeliveryRuns()) != 0 {
		t.Fatal("preview created a run or missing confirmation")
	}
	if preview["revalidate_on_confirm"] != true || preview["expires_at"] != nil {
		t.Fatal("发布未启用重新核对")
	}
	expirePublicationFixture(t, store, id)
	if repeated := call("publish_delivery", map[string]any{"request": req}); stringArg(repeated, "confirmation_id") != id {
		t.Fatal("同一批待确认预览应复用原编号")
	}
	confirm := map[string]any{"confirmation_id": id, "confirm": true, "reason": "同意本次冻结清单"}
	if _, e = st.SetChangeReady(second.ID, false); e != nil {
		t.Fatal(e)
	}
	second.Summary = "同时核对结果与记录时间"
	if e = st.UpdateChange(second); e != nil {
		t.Fatal(e)
	}
	if _, e = st.SetChangeReady(second.ID, true); e != nil {
		t.Fatal(e)
	}
	replacement := call("confirm_platform_action", confirm)
	diff := mapValue(replacement["difference"])
	if mapValue(mapValue(replacement["delivery_context"])["decision"])["decision"] != "requires_delta" {
		t.Fatal("差异决策被旧预览覆盖", replacement["delivery_context"])
	}
	changed, _ := diff["changed"].([]any)
	if len(changed) != 1 || intArg(mapValue(mapValue(changed[0])["after"]), "id", 0) != second.ID || intArg(diff, "unchanged_count", 0) != 1 || diff["review_shared_conditions"] != false || len(st.DeliveryRuns()) != 0 {
		t.Fatal("单条修改应只确认该项，确认前不能创建执行单", diff)
	}
	again := call("confirm_platform_action", confirm)
	nextID := stringArg(replacement, "confirmation_id")
	if nextID == "" || nextID == id || stringArg(mapValue(again["result"]), "confirmation_id") != nextID {
		t.Fatal("旧确认应指向同一份差异", again)
	}
	expirePublicationFixture(t, store, nextID)
	confirm["confirmation_id"] = nextID
	confirmed := call("confirm_platform_action", confirm)
	call("confirm_platform_action", confirm)
	runs := st.DeliveryRuns()
	if len(runs) != 1 || len(st.DeliveryRun(runs[0].ID).Plan.Scope.Changes) != 2 || st.DeliveryControl(runs[0].ID).State != "running" {
		t.Fatal("missing original coordinator", runs)
	}
	confirmedContext := mapValue(confirmed["delivery_context"])
	if stringArg(confirmedContext, "task_ref") != fmt.Sprintf("delivery:%d", runs[0].ID) || stringArg(confirmedContext, "state") != "approved" || stringArg(mapValue(confirmedContext["decision"]), "next_action") != "get_delivery_run" {
		t.Fatal("确认回执应引用实际运行状态，不得将已接收请求误报为完成", confirmed["delivery_context"])
	}
	receipt := call("get_delivery_run", map[string]any{"run_id": float64(runs[0].ID), "environment": "test"})
	runContext := mapValue(receipt["delivery_context"])
	if stringArg(runContext, "task_ref") != fmt.Sprintf("delivery:%d", runs[0].ID) || stringArg(runContext, "environment") != "test" || len(anySlice(runContext["change_ids"])) != 2 {
		t.Fatal("执行单查询没有返回原范围的统一上下文", receipt["delivery_context"])
	}
	resp, e := http.NewRequest("GET", up.URL+"/api/delivery/publications", nil)
	if e != nil {
		t.Fatal(e)
	}
	resp.Header.Set("X-User", "alice")
	got, e := up.Client().Do(resp)
	if e != nil {
		t.Fatal(e)
	}
	defer got.Body.Close()
	var tasks []map[string]string
	if e = json.NewDecoder(got.Body).Decode(&tasks); e != nil || len(tasks) != 1 {
		t.Fatal("unlisted coordinator", e, tasks)
	}
	payload, _ := json.Marshal(map[string]string{"owner": "alice", "task_id": tasks[0]["id"]})
	r := httptest.NewRequest("POST", "/internal/delivery-publication-advance", bytes.NewReader(payload))
	r.Header.Set("X-MCP-Users", `[{"username":"alice","role":"member","enabled":true}]`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	control := st.DeliveryControl(runs[0].ID)
	if w.Code != 200 || control.State != "paused" || st.DeliveryRun(runs[0].ID).Steps[0].StartedAt != 0 {
		t.Fatal(w.Code, w.Body.String(), control)
	}
}

func expirePublicationFixture(t *testing.T, store *TokenStore, id string) {
	t.Helper()
	store.mu.Lock()
	found := false
	for i := range store.data.Actions {
		action := &store.data.Actions[i]
		if action.ID == id {
			found = true
			action.ExpiresAt = 1
			if action.Body["preflight_token"] != nil {
				action.Body["preflight_token"] = "expired-proof"
			}
		}
	}
	store.mu.Unlock()
	if !found {
		t.Fatal("missing preview")
	}
	if err := store.addAction(PlatformAction{ID: "cleanup-" + id, State: "preview", ExpiresAt: 1}); err != nil {
		t.Fatal(err)
	}
}
