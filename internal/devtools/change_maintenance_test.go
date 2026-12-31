package devtools

import (
	"context"
	"logplatform/internal/deploy"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAgentIndependentReadinessValidatesAndConfirmsWholeBatch(t *testing.T) {
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertService(deploy.Service{Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	code := &deploy.Change{Kind: "code", Title: "更新服务", Service: "orders", Reference: "feature/orders", Owner: "alice"}
	config := &deploy.Change{Kind: "nacos", Title: "服务配置", Service: "orders", Owner: "alice", Nacos: &deploy.NacosChange{
		ResourceAlias: "config", Group: "DEFAULT_GROUP", Format: "yaml", Entries: []deploy.NacosEntry{{Key: "feature.enabled", Action: "set", Value: "true"}},
	}}
	for _, change := range []*deploy.Change{code, config} {
		if err := st.CreateChange(change); err != nil {
			t.Fatal(err)
		}
	}
	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	token := workflowToken(t, store)
	token.Applications = []string{"orders"}
	const tool = "mark_independent_changes_ready"
	args := map[string]any{"service": "orders", "change_ids": []any{code.ID, config.ID}}
	if _, _, _, err := svc.Call(context.Background(), token, tool, args); err == nil || !strings.Contains(err.Error(), "未声明") {
		t.Fatal("accepted undeclared Nacos resource", err)
	}
	if err := st.SaveApplicationResources("orders", deploy.ApplicationResources{Requirements: []deploy.ApplicationResourceRequirement{{Alias: "config", Kind: "nacos"}}}); err != nil {
		t.Fatal(err)
	}
	preview := docCall(t, svc, token, tool, args)
	code.Reference = "feature/revised"
	if err := st.UpdateChange(code); err != nil {
		t.Fatal(err)
	}
	replacement := mapValue(docCall(t, svc, token, "confirm_platform_action", map[string]any{"confirmation_id": mapValue(preview)["confirmation_id"], "confirm": true, "reason": "确认就绪"}))
	diff := mapValue(replacement["difference"])
	items, _ := diff["changed"].([]any)
	if len(items) != 1 || intArg(mapValue(mapValue(items[0])["after"]), "id", 0) != code.ID || intArg(diff, "unchanged_count", 0) != 1 || st.GetChange(config.ID).Status != deploy.ChangeDraft {
		t.Fatal("仅变化的代码需要补充确认；本批应仍是草稿", diff)
	}
	preview = replacement
	token.Applications = []string{"other"}
	if _, _, _, err := svc.Call(context.Background(), token, "confirm_platform_action", map[string]any{"confirmation_id": mapValue(preview)["confirmation_id"], "confirm": true, "reason": "确认就绪"}); err == nil {
		t.Fatal("confirmation ignored revoked application access")
	}
	token.Applications = []string{"orders"}
	preview = docCall(t, svc, token, tool, args)
	for _, change := range []*deploy.Change{code, config} {
		if st.GetChange(change.ID).Status != deploy.ChangeDraft {
			t.Fatal("preview or stale confirmation wrote", change.ID)
		}
	}
	docConfirm(t, svc, token, preview)
	docConfirm(t, svc, token, preview)
	for _, change := range []*deploy.Change{code, config} {
		if st.GetChange(change.ID).Status != deploy.ChangeReady {
			t.Fatal("missing ready receipt", change.ID)
		}
	}
}

func TestWorkItemReadinessIgnoresUnselectedNewDraft(t *testing.T) {
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	work := &deploy.WorkItem{Title: "就绪范围隔离"}
	if err := st.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	save := func(title string) {
		t.Helper()
		current, err := st.WorkDelivery(work.ID)
		if err != nil {
			t.Fatal(err)
		}
		change := deploy.Change{Title: title, Kind: "manual", Reference: "记录结果"}
		if err := st.SaveWorkDelivery(work.ID, &deploy.WorkDeliverySave{Digest: current.Digest, Changes: []deploy.Change{change}}, "alice", false); err != nil {
			t.Fatal(err)
		}
	}
	save("待确认的草稿")
	initial, err := st.WorkDelivery(work.ID)
	if err != nil {
		t.Fatal(err)
	}
	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	token := workflowToken(t, store)
	preview := docCall(t, svc, token, "mark_work_item_changes_ready", map[string]any{"work_item_id": work.ID, "change_ids": []any{initial.Changes[0].ID}})
	save("另一窗口后来登记的草稿")
	result := docConfirm(t, svc, token, preview)
	current, err := st.WorkDelivery(work.ID)
	if err != nil || result["state"] != "success" || len(current.Changes) != 2 || current.Changes[0].Status != deploy.ChangeReady || current.Changes[1].Status != deploy.ChangeDraft {
		t.Fatal("无关新增应保留为草稿，原范围一次确认就绪", result, err)
	}
}

func TestMaintainChangeMCPRealHandlersPreviewConfirmAndCAS(t *testing.T) {
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.UpsertService(deploy.Service{Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	change := &deploy.Change{Kind: "code", Title: "old", Service: "orders", Reference: "feature/old", Owner: "alice"}
	if err = st.CreateChange(change); err != nil {
		t.Fatal(err)
	}
	hub := deploy.NewLogHub()
	routes := deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir()))
	var writes atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.URL.Path[len(r.URL.Path)-8:] != "/preview" {
			writes.Add(1)
		}
		routes.ServeHTTP(w, r)
	}))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	token := workflowToken(t, store)
	state := mapValue(docCall(t, svc, token, "get_change_maintenance", map[string]any{"service": "orders", "change_id": change.ID}))
	args := map[string]any{"service": "orders", "change_id": change.ID, "digest": state["digest"], "action": "edit", "reason": "correct branch", "patch": map[string]any{"reference": "master-house-claim", "summary": "new description"}}
	preview := docCall(t, svc, token, "maintain_change", args)
	if writes.Load() != 0 || st.GetChange(change.ID).Reference != "feature/old" {
		t.Fatal("preview saved")
	}
	confirmMatchingInstruction(t, svc, token, preview)
	docConfirm(t, svc, token, preview)
	if writes.Load() != 1 || st.GetChange(change.ID).Reference != "master-house-claim" || st.GetChange(change.ID).Title != "old" {
		t.Fatal("not atomic or repeated")
	}
	if _, _, _, err = svc.Call(context.Background(), token, "maintain_change", args); err == nil {
		t.Fatal("stale preview accepted")
	}
	state = mapValue(docCall(t, svc, token, "get_change_maintenance", map[string]any{"service": "orders", "change_id": change.ID}))
	args = map[string]any{"service": "orders", "change_id": change.ID, "digest": state["digest"], "action": "archive", "reason": "withdrawn"}
	preview = docCall(t, svc, token, "maintain_change", args)
	if mapValue(preview)["operation_instruction_scope"] != nil {
		t.Fatal("archive should require confirmation")
	}
	docConfirm(t, svc, token, preview)
	if st.GetChange(change.ID).Status != "archived" || writes.Load() != 2 {
		t.Fatal("not archived")
	}
}

func TestMaintainReadyCodeMCPPreviewConfirm(t *testing.T) {
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.UpsertService(deploy.Service{Name: "orders"})
	change := &deploy.Change{Kind: "code", Title: "ready original", Summary: "original explanation", Reference: "feature/original", Service: "orders", Owner: "alice"}
	if err = st.CreateChange(change); err != nil {
		t.Fatal(err)
	}

	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	token := workflowToken(t, store)
	allApps := token.Applications
	token.Applications = []string{"orders"}
	state := mapValue(docCall(t, svc, token, "get_change_maintenance", map[string]any{"service": "orders", "change_id": change.ID}))
	ready := docCall(t, svc, token, "maintain_change", map[string]any{"service": "orders", "change_id": change.ID, "digest": state["digest"], "action": "ready", "reason": "validate independent code"})
	if st.GetChange(change.ID).Status != deploy.ChangeDraft {
		t.Fatal("preview marked ready")
	}
	docConfirm(t, svc, token, ready)
	docConfirm(t, svc, token, ready)
	state = mapValue(docCall(t, svc, token, "get_change_maintenance", map[string]any{"service": "orders", "change_id": change.ID}))
	if mapValue(state["maintenance"])["ready_code_description_keeps_ready"] != true {
		t.Fatal(state)
	}
	token.Applications = allApps
	args := map[string]any{"service": "orders", "change_id": change.ID, "digest": state["digest"], "action": "edit", "reason": "verified description correction", "patch": map[string]any{"summary": "corrected explanation"}}
	preview := docCall(t, svc, token, "maintain_change", args)
	if st.GetChange(change.ID).Summary != "original explanation" {
		t.Fatal("preview wrote")
	}
	docConfirm(t, svc, token, preview)
	docConfirm(t, svc, token, preview)
	got := st.GetChange(change.ID)
	if got.Status != deploy.ChangeReady || got.Reference != "feature/original" || got.Summary != "corrected explanation" {
		t.Fatal(got)
	}
}

func TestManualToESMaintenanceMCP(t *testing.T) {
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.UpsertService(deploy.Service{Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	if err = st.SaveApplicationResources("orders", deploy.ApplicationResources{Requirements: []deploy.ApplicationResourceRequirement{{Alias: "search", Kind: "elasticsearch"}}}); err != nil {
		t.Fatal(err)
	}
	work := &deploy.WorkItem{Kind: "requirement", Title: "Order search", Owner: "alice", Source: "manual"}
	if err = st.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	c := &deploy.Change{Service: "orders", Kind: "manual", Owner: "alice", Title: "ES", Summary: "Verify isolation", RollbackPlan: "Keep original index"}
	if err = st.CreateChange(c); err != nil {
		t.Fatal(err)
	}
	if err = st.SetChangeWorkItems(c.ID, []int64{work.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SetChangeReady(c.ID, true); err != nil {
		t.Fatal(err)
	}
	hub := deploy.NewLogHub()
	up := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer up.Close()
	store, _ := OpenTokenStore(t.TempDir())
	svc := NewToolService(Upstreams{Deploy: up.URL})
	svc.actions = store
	token := workflowToken(t, store)
	args := map[string]any{"service": "orders", "change_id": c.ID}
	state := mapValue(docCall(t, svc, token, "get_change_maintenance", args))
	args["digest"] = state["digest"]
	args["action"] = "edit"
	args["reason"] = "convert manual to ES"
	fields := []any{map[string]any{"path": "lines", "type": "nested"}, map[string]any{"path": "lines.id", "type": "long"}}
	payload := map[string]any{"resource_alias": "search", "fields": fields}
	for _, patch := range []map[string]any{
		{"kind": "elasticsearch"},
		{"kind": "mysql", "elasticsearch": payload},
		{"kind": "elasticsearch", "elasticsearch": payload, "summary": "overwrite"},
		{"kind": "elasticsearch", "elasticsearch": map[string]any{"resource_alias": "other", "fields": fields}},
	} {
		args["patch"] = patch
		if _, _, _, err = svc.Call(context.Background(), token, "maintain_change", args); err == nil {
			t.Fatal("invalid conversion accepted", patch)
		}
	}
	args["patch"] = map[string]any{"kind": "elasticsearch", "elasticsearch": payload}
	preview := docCall(t, svc, token, "maintain_change", args)
	if before := st.GetChange(c.ID); before.Kind != "manual" || before.Status != deploy.ChangeReady {
		t.Fatal(before)
	}
	if result := docConfirm(t, svc, token, preview); result["state"] != "success" {
		t.Fatal(result)
	}
	got := st.GetChange(c.ID)
	if got.Kind != "elasticsearch" || got.Status != deploy.ChangeDraft || got.Owner != c.Owner || got.Summary != c.Summary || got.RollbackPlan != c.RollbackPlan || len(got.WorkItems) != 1 || got.WorkItems[0].ID != work.ID || got.Elasticsearch == nil || len(got.Elasticsearch.Fields) != 2 {
		t.Fatal(got)
	}
	if _, _, _, err = svc.Call(context.Background(), token, "maintain_change", args); err == nil {
		t.Fatal("reused stale digest")
	}
	if _, err = st.SetChangeReady(c.ID, true); err != nil {
		t.Fatal(err)
	}
}
