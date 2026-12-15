package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"logplatform/internal/deploy"
)

func TestDevelopmentRegistrationWithDraftScopes(t *testing.T) {
	svc, key, st, id, writes := changesFixture(t)
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read")
	work := map[string]any{"work_item_id": id, "compact": true}
	read := func() map[string]any {
		return mapValue(docCall(t, svc, key, "get_task_context", work))
	}
	before := mapValue(read()["change_registration"])
	if writes.Load() != 0 || intArg(before, "tasks", -1) != 0 || before["write_scope"] != true {
		t.Fatal("read created a task or required delivery scopes", before)
	}
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	save := func(digest any, delta []any) map[string]any {
		return map[string]any{"work_item_id": id, "content": map[string]any{"digest": digest, "changes": delta}}
	}
	reject := func(token *AccessToken, input map[string]any) {
		t.Helper()
		if _, _, _, err := svc.Call(context.Background(), token, "save_work_loop_changes", input); err == nil {
			t.Fatal("unexpected draft acceptance")
		}
	}
	rows := developmentChanges()
	for _, row := range rows {
		mapValue(row)["service"] = "orders"
	}
	batch := save(before["digest"], rows)
	invalid := mapValue(cloneJSON(batch))
	mapValue(invalid["content"])["mark_ready"] = true
	reject(key, invalid)
	invalid = mapValue(cloneJSON(batch))
	invalid["task_id"] = "wrong"
	reject(key, invalid)
	readonly := *key
	readonly.Scopes = []string{"workitems:read", "changes:read"}
	reject(&readonly, batch)
	if intArg(mapValue(read()["change_registration"]), "tasks", -1) != 0 {
		t.Fatal("invalid request created a follow")
	}
	first := mapValue(docCall(t, svc, key, "save_work_loop_changes", batch))
	ids := mapValue(first["draft_receipt"])["change_ids"].([]any)
	if len(ids) != 3 || first["confirmation_id"] != nil {
		t.Fatal("expected code, SQL and Nacos in one draft save")
	}
	reject(key, batch) // stale digest must never create duplicate rows
	svc = NewToolService(Upstreams{Deploy: server.URL})
	snapshot := read()
	raw, _ := json.Marshal(snapshot)
	index := mapValue(snapshot["change_registration"])
	if intArg(index, "tasks", -1) != 1 || intArg(index, "count", -1) != 3 ||
		!strings.Contains(string(raw), "开发变更") || !strings.Contains(string(raw), stringArg(first, "id")) ||
		strings.Contains(string(raw), "ALTER TABLE") || strings.Contains(string(raw), "datasource.password") {
		t.Fatal("unexpected registration summary", string(raw))
	}
	code := mapValue(rows[0])
	code["id"], code["title"] = ids[0], "更新订单字段"
	update := save(index["digest"], []any{code})
	other := *key
	other.Owner = "bob"
	reject(&other, update)
	second := mapValue(docCall(t, svc, key, "save_work_loop_changes", update))
	if second["id"] != first["id"] || mapValue(second["draft_receipt"])["change_ids"].([]any)[0] != ids[0] {
		t.Fatal("lost original task or draft")
	}
	d, err := st.WorkDelivery(id)
	if err != nil || len(d.Changes) != 3 || d.Changes[0].Title != code["title"] {
		t.Fatal("did not resume existing draft", err)
	}
	for _, c := range d.Changes {
		if c.Status != deploy.ChangeDraft || c.Owner != key.Owner {
			t.Fatal("unexpected change state")
		}
	}
	docCall(t, svc, key, "control_change_tracking", map[string]any{"task_id": second["id"], "revision": second["revision"], "action": "pause"})
	reject(key, save(d.Digest, rows))
	if intArg(mapValue(read()["change_registration"]), "tasks", -1) != 1 {
		t.Fatal("bypassed paused task")
	}
}

func TestRegistrationHintOutsideFrozenPreview(t *testing.T) {
	plan := map[string]any{"sql_review": []any{map[string]any{"pending": 2}}, "digest": "original"}
	preview := map[string]any{"plan": plan}
	before := fingerprint(preview)
	out := map[string]any{"preview": preview}
	registrationHint("publish_delivery", out)
	if mapValue(out["change_registration"])["sql_review"] == nil || fingerprint(preview) != before {
		t.Fatal("missing advisory or mutated frozen preview")
	}
}

// Exercise the MCP contract with the real store and routes, without any delivery environment.
func TestDraftTrackingIncrementalMCP(t *testing.T) {
	svc, key, st, wid, _ := changesFixture(t)
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read")
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		return mapValue(docCall(t, svc, key, name, args))
	}
	reject := func(name string, args map[string]any) {
		t.Helper()
		if _, _, _, err := svc.Call(context.Background(), key, name, args); err == nil {
			t.Fatal("unexpected success", name)
		}
	}
	work := map[string]any{"work_item_id": wid}
	reject("create_change_tracking", map[string]any{"work_item_id": wid, "applications": []any{"orders"}, "expires_at": 1})
	preview := call("create_change_tracking", map[string]any{"work_item_id": wid, "applications": []any{"orders"}})
	confirm := map[string]any{"confirmation_id": preview["confirmation_id"], "confirm": true, "reason": "登记本人草稿"}
	task := mapValue(call("confirm_platform_action", confirm)["result"])
	id := stringArg(task, "id")
	if id == "" {
		t.Fatal("missing confirmed tracking task")
	}
	call("confirm_platform_action", confirm)
	if all := docCall(t, svc, key, "list_work_loops", work).([]any); len(all) != 1 {
		t.Fatal("duplicate grant", len(all))
	}
	changes := developmentChanges()
	for _, c := range changes {
		mapValue(c)["service"] = "orders"
	}
	save := func(rows []any) map[string]any {
		t.Helper()
		return map[string]any{"task_id": id, "revision": task["revision"], "content": map[string]any{"digest": call("get_work_item_changes", work)["digest"], "changes": rows}}
	}
	read := func() *deploy.WorkDelivery {
		t.Helper()
		d, err := st.WorkDelivery(wid)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	initial := save(changes)
	task = call("save_work_loop_changes", initial)
	ids, ok := mapValue(task["draft_receipt"])["change_ids"].([]any)
	if !ok || len(ids) != 3 {
		t.Fatal("missing per-change IDs")
	}
	receipt := mapValue(task["draft_receipt"])
	items, ok := receipt["items"].([]any)
	if !ok || len(items) != len(changes) || receipt["saved_at"] == nil {
		t.Fatal("missing registration details", receipt)
	}
	for i, v := range items {
		row := mapValue(v)
		input := mapValue(changes[i])
		if row["created"] != true || row["id"] != ids[i] || row["kind"] != input["kind"] || row["title"] != input["title"] {
			t.Fatalf("incorrect receipt item %d: %v", i, row)
		}
	}
	before := mapValue(call("get_work_item_changes", work)["change_digests"])
	if len(before) != len(changes) {
		t.Fatal("missing per-change digests", before)
	}
	call("save_work_loop_changes", initial)
	records := read().Changes
	if len(records) != 3 || records[1].SQL == nil || records[2].Nacos == nil {
		t.Fatal("missing typed drafts or duplicate insert")
	}
	for _, c := range records {
		if c.Status != deploy.ChangeDraft || c.Owner != "alice" {
			t.Fatal("unexpected state or owner", c.ID)
		}
	}
	code := mapValue(changes[0])
	code["id"] = ids[0]
	code["summary"] = "使用新增备注列"
	code["prerequisites"] = []any{map[string]any{"change_id": ids[1], "reason": "先加列"}}
	update := save([]any{code})
	task = call("save_work_loop_changes", update)
	updatedItems, ok := mapValue(task["draft_receipt"])["items"].([]any)
	if !ok || len(updatedItems) != 1 || mapValue(updatedItems[0])["created"] != false || mapValue(updatedItems[0])["id"] != ids[0] {
		t.Fatal("incorrect update receipt", updatedItems)
	}
	after := mapValue(call("get_work_item_changes", work)["change_digests"])
	for i, id := range ids {
		k := fmt.Sprint(id)
		if after[k] == nil || before[k] == nil || (after[k] != before[k]) != (i == 0) {
			t.Fatalf("unexpected digest after a single edit: %v", id)
		}
	}
	records = read().Changes
	if len(records) != 3 || records[0].Summary != "使用新增备注列" || len(records[0].Prerequisites) != 1 || records[0].Prerequisites[0].ChangeID != records[1].ID {
		t.Fatal("in-place update lost identity or ordering")
	}
	reject("save_work_loop_changes", initial)
	// Omitting prerequisites preserves the chain. An explicit empty list clears it.
	delete(code, "prerequisites")
	preserve := save([]any{code})
	task = call("save_work_loop_changes", preserve)
	code["prerequisites"] = []any{}
	reject("save_work_loop_changes", preserve) // same revision, different intent
	if len(read().Changes[0].Prerequisites) != 1 {
		t.Fatal("lost existing dependency")
	}
	task = call("save_work_loop_changes", save([]any{code}))
	if len(read().Changes[0].Prerequisites) != 0 {
		t.Fatal("could not clear dependency")
	}
	guard := save([]any{code})
	guard["content"].(map[string]any)["mark_ready"] = true
	reject("save_work_loop_changes", guard)
	guard = save([]any{code})
	guard["content"].(map[string]any)["digest"] = "stale"
	reject("save_work_loop_changes", guard)
	foreign := *key
	foreign.Owner = "bob"
	if _, _, _, e := svc.Call(context.Background(), &foreign, "save_work_loop_changes", save([]any{code})); e == nil {
		t.Fatal("foreign owner wrote to grant")
	}
	reject("save_work_loop_changes", save([]any{map[string]any{"kind": "code", "service": "other", "reference": "main", "title": "越界"}}))
	control := func(action string) {
		t.Helper()
		task = call("control_change_tracking", map[string]any{"task_id": id, "revision": task["revision"], "action": action})
	}
	control("pause")
	reject("save_work_loop_changes", save([]any{code}))
	control("resume")
	code["summary"] = "已完成"
	task = call("save_work_loop_changes", save([]any{code}))
	control("revoke")
	reject("save_work_loop_changes", save([]any{code}))
	if d := read(); len(d.Changes) != 3 || d.Changes[0].Summary != "已完成" || d.Changes[0].Status != deploy.ChangeDraft || len(st.DeliveryRuns()) != 0 {
		t.Fatal("unexpected final state")
	}
}

func TestDraftTrackingTwoDevelopersOnOneWorkItem(t *testing.T) {
	svc, _, st, wid, _ := changesFixture(t)
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	type developer struct {
		key  AccessToken
		task map[string]any
	}
	authorize := func(owner string) developer {
		t.Helper()
		k, _, err := svc.actions.Create(CreateTokenRequest{Owner: owner, Name: "drafts", Scopes: []string{"workitems:read", "changes:read", "changes:write"}, Applications: []string{"*"}, Environments: []string{"test"}})
		if err != nil {
			t.Fatal(err)
		}
		k.verified = true
		k.role = "member"
		p := docCall(t, svc, &k, "create_change_tracking", map[string]any{"work_item_id": wid, "applications": []any{"orders"}})
		return developer{k, mapValue(docConfirm(t, svc, &k, p)["result"])}
	}
	alice, bob := authorize("alice"), authorize("bob")
	content := func() *deploy.WorkDelivery {
		t.Helper()
		d, e := st.WorkDelivery(wid)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	// Both clients started from the same digest. Bob must re-read Alice's committed change.
	original := content().Digest
	request := func(dev developer, digest string, row any) map[string]any {
		return map[string]any{"task_id": dev.task["id"], "revision": dev.task["revision"], "content": map[string]any{"digest": digest, "changes": []any{row}}}
	}
	a := map[string]any{"kind": "code", "title": "读取新增字段", "service": "orders", "reference": "feature/a"}
	b := map[string]any{"kind": "code", "title": "调整查询条件", "service": "orders", "reference": "feature/b"}
	docCall(t, svc, &alice.key, "save_work_loop_changes", request(alice, original, a))
	if _, _, _, e := svc.Call(context.Background(), &bob.key, "save_work_loop_changes", request(bob, original, b)); e == nil {
		t.Fatal("stale work-item digest accepted")
	}
	d := content()
	if len(d.Changes) != 1 {
		t.Fatal("unexpected partial write")
	}
	b["id"] = d.Changes[0].ID
	if _, _, _, e := svc.Call(context.Background(), &bob.key, "save_work_loop_changes", request(bob, d.Digest, b)); e == nil {
		t.Fatal("overwrote colleague's draft")
	}
	delete(b, "id")
	docCall(t, svc, &bob.key, "save_work_loop_changes", request(bob, d.Digest, b))
	d = content()
	if len(d.Changes) != 2 || d.Changes[0].Owner != "alice" || d.Changes[0].Reference != "feature/a" || d.Changes[1].Owner != "bob" || d.Changes[1].Reference != "feature/b" {
		t.Fatal("lost branch or author")
	}
}

func TestWorkItemFollowMCPResumesDraftWithoutDelivery(t *testing.T) {
	svc, key, st, id, _ := changesFixture(t)
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read")
	args := map[string]any{"work_item_id": id}
	first := mapValue(docCall(t, svc, key, "follow_work_item", args))
	args["applications"] = []any{"orders"}
	second := mapValue(docCall(t, svc, key, "follow_work_item", args))
	spec := mapValue(mapValue(second["grant"])["spec"])
	if stringArg(first, "id") == "" || first["id"] != second["id"] || second["confirmation_id"] != nil || spec["draft_only"] != true || spec["environment"] != "" {
		t.Fatal("unexpected follow response", second)
	}
	teammate := *key
	teammate.Owner = "bob"
	other := mapValue(docCall(t, svc, &teammate, "follow_work_item", args))
	if stringArg(other, "id") == "" || other["id"] == second["id"] || other["owner"] != teammate.Owner {
		t.Fatal("second developer did not receive a separate draft task", other)
	}
}
