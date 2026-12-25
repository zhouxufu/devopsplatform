package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"logplatform/internal/deploy"
)

func TestDevelopmentSessionOfflineReadback(t *testing.T) {
	svc, key, st, _, _ := changesFixture(t)
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read")
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	home, repo := t.TempDir(), t.TempDir()
	script, err := filepath.Abs("skills/devops-change-report/scripts/change_candidates.py")
	if err != nil {
		t.Fatal(err)
	}
	command := func(input, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		cmd.Dir = repo
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %s %v", name, out, err)
		}
		return string(out)
	}
	command("", "git", "init", "-q")
	command("", "git", "-c", "user.name=dev", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "base")
	command("", "git", "checkout", "-qb", "feature/order-note")
	const ref = "orders-window"
	run := func(receipt any, args ...string) map[string]any {
		t.Helper()
		data, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		out := command(string(data), "python3", append([]string{script, "--session", ref}, args...)...)
		var result map[string]any
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	run(nil, "--start")
	changes := developmentChanges()
	var findings []any
	index := map[string]int{"code": 1, "mysql": 2, "nacos": 3}
	for path, value := range map[string]string{"Order.java": "class Order {}", "orders.sql": "ALTER TABLE orders ADD COLUMN note VARCHAR(64);", "orders.yaml": "timeout: 30"} {
		if err := os.WriteFile(filepath.Join(repo, path), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() []any { return run(nil, "--inventory", "--service", "orders")["pending"].([]any) }
	for _, row := range scan() {
		h := mapValue(mapValue(row)["finding"])
		pos := index[stringArg(h, "kind")]
		if pos == 0 {
			t.Fatal("unexpected candidate")
		}
		mapValue(changes[pos-1])["service"] = "orders"
		h["draft_index"], h["state"] = pos, "registered"
		delete(h, "reason")
		findings = append(findings, h)
	}
	if len(findings) != 3 {
		t.Fatal("missing observations")
	}
	// Lose the response to a successful save. Restart with the same ref and
	// the only network operation needed for recovery should be a session read.
	docCall(t, svc, key, "save_work_loop_changes", map[string]any{
		"session": map[string]any{"ref": ref, "summary": "订单变更", "findings": findings},
		"content": map[string]any{"changes": changes},
	})
	run(nil, "--start")
	command("", "git", "checkout", "-qb", "dev-common")
	run(nil, "--start")
	branch := mapValue(run(nil, "--inventory", "--service", "orders")["branch_context"])
	if branch["start"] != "feature/order-note" || branch["current"] != "dev-common" || branch["switched"] != true || branch["candidate"] != "feature/order-note" || branch["needs_review"] != true {
		t.Fatal("integration checkout lost the original branch", branch)
	}
	command("", "git", "checkout", "--detach", "-q")
	detached := mapValue(run(nil, "--inventory", "--service", "orders")["branch_context"])
	if detached["current"] != nil || detached["switched"] != nil || detached["start"] != "feature/order-note" || detached["needs_review"] != true {
		t.Fatal("guessed a detached branch", detached)
	}
	if len(scan()) != 3 {
		t.Fatal("lost unresolved observations")
	}
	command("", "git", "checkout", "-q", "dev-common")
	other := func(mode string) map[string]any {
		t.Helper()
		out := command("", "python3", script, "--session", "other-window", mode, "--service", "orders")
		var result map[string]any
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		return mapValue(result["branch_context"])
	}
	if b := other("--start"); b["candidate"] != nil || b["needs_review"] != true {
		t.Fatal("started on shared branch", b)
	}
	command("", "git", "checkout", "-qb", "bug/123")
	if b := other("--inventory"); b["candidate"] != "bug/123" || b["needs_review"] != false {
		t.Fatal("missed independent branch", b)
	}
	command("", "git", "checkout", "-qb", "test-release")
	if b := other("--inventory"); b["candidate"] != "bug/123" || b["needs_review"] != true {
		t.Fatal("lost original after integration", b)
	}
	receipt := docCall(t, svc, key, "list_development_sessions", map[string]any{"ref": ref})
	item := mapValue(mapValue(receipt)["items"].([]any)[0])
	registered := item["changes"].([]any)
	if mapValue(registered[0])["source_branch"] != "feature/order-note" || mapValue(registered[1])["source_branch"] != nil {
		t.Fatal("session reference escaped or replaced", registered)
	}
	counts := mapValue(run(receipt, "--reconcile")["counts"])
	if intArg(counts, "registered", 0) != 3 || len(scan()) != 0 {
		t.Fatalf("original receipts did not reconcile: %v", counts)
	}
	if err := os.WriteFile(filepath.Join(repo, "orders.yaml"), []byte("timeout: 40"), 0600); err != nil {
		t.Fatal(err)
	}
	if entries := scan(); len(entries) != 1 || mapValue(mapValue(entries[0])["finding"])["kind"] != "nacos" {
		t.Fatal("expected only the edited configuration")
	}
	if err := os.WriteFile(filepath.Join(repo, "SyncJob.java"), []byte(`@XxlJob("syncIndexJob")`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, entry := range scan() {
		finding := mapValue(mapValue(entry)["finding"])
		if finding["kind"] == "xxl_job" && finding["state"] == "review" && strings.Contains(stringArg(finding, "reason"), "执行周期") {
			return
		}
	}
	t.Fatal("调度任务需要单独核对周期")
}

func TestDevelopmentSessionRegistration(t *testing.T) {
	svc, key, st, id, _ := changesFixture(t)
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read")
	hub := deploy.NewLogHub()
	server := httptest.NewServer(deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir())))
	defer server.Close()
	svc.up.Deploy = server.URL
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		return mapValue(docCall(t, svc, key, name, args))
	}
	const save = "save_work_loop_changes"
	const list = "list_development_sessions"
	const link = "attach_development_changes"
	reject := func(token *AccessToken, name string, args map[string]any) {
		t.Helper()
		if _, _, _, err := svc.Call(context.Background(), token, name, args); err == nil {
			t.Fatalf("%s unexpectedly succeeded", name)
		}
	}
	session := map[string]any{"ref": "window-one", "summary": "房源字段与配置"}
	request := map[string]any{"session": session}
	first := call(save, request)
	if intArg(first, "session_revision", 0) != 1 {
		t.Fatal(first)
	}
	reject(key, save, request)
	session["revision"] = 1
	const scanID = "f1c37e5a0ce14ebf866420d37c39ad7e"
	session["findings"] = []any{map[string]any{"key": "note", "scan_id": "not-a-marker", "kind": "code", "label": "备注", "state": "review", "reason": "需核对"}}
	reject(key, save, request)
	session["findings"] = []any{
		map[string]any{"key": "note", "scan_id": scanID, "service": "orders", "kind": "code", "label": "订单备注", "state": "registered", "draft_index": 1},
		map[string]any{"key": "table", "service": "orders", "kind": "mysql", "label": "迁移", "state": "registered", "draft_index": 2},
		map[string]any{"key": "options", "service": "orders", "kind": "nacos", "label": "超时", "state": "registered", "draft_index": 3},
		map[string]any{"key": "backfill", "service": "orders", "kind": "mysql", "label": "历史记录", "state": "needed", "reason": "待补回填条件"},
	}
	session["suggested_work_item_id"] = id
	session["reason"] = "订单字段和需求描述相符"
	delta := developmentChanges()
	for _, v := range delta {
		mapValue(v)["service"] = "orders"
	}
	request["content"] = map[string]any{"changes": delta}
	readonly := *key
	readonly.Scopes = []string{"workitems:read", "changes:read"}
	reject(&readonly, save, request)
	saved := call(save, request)
	ids := mapValue(saved["draft_receipt"])["change_ids"].([]any)
	if len(ids) != 3 || intArg(saved, "session_revision", 0) != 2 {
		t.Fatal(saved)
	}
	reject(key, save, request)
	read := func() map[string]any {
		t.Helper()
		result := call(list, map[string]any{"ref": "window-one"})
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), "fixture-sensitive") || strings.Contains(string(raw), "ALTER TABLE") {
			t.Fatal("exposed payload")
		}
		return mapValue(result["items"].([]any)[0])
	}
	view := read()
	if mapValue(view["findings"].([]any)[0])["scan_id"] != scanID || mapValue(mapValue(saved["change_registration"])["readback"])["ref"] != session["ref"] {
		t.Fatal("missing scan marker or reconciliation target")
	}
	if r := mapValue(view["report"]); intArg(r, "registered", 0) != 3 || intArg(r, "missing", 0) != 1 {
		t.Fatal(r)
	}
	delete(session, "findings")
	if len(view["changes"].([]any)) != 3 || view["suggested_title"] != "开发变更" {
		t.Fatal(view)
	}
	d, err := st.WorkDelivery(id)
	if err != nil || len(d.Changes) != 0 {
		t.Fatal("suggestion linked without permission")
	}
	other := *key
	other.Owner = "bob"
	if got := mapValue(docCall(t, svc, &other, list, map[string]any{})); intArg(got, "total", -1) != 0 {
		t.Fatal("session exposed")
	}
	code := mapValue(delta[0])
	code["id"] = ids[0]
	code["title"] = "新版订单字段"
	session["revision"] = 2
	request["content"] = map[string]any{"changes": []any{code}}
	reject(&other, save, request)
	call(save, request)
	if r := mapValue(read()["report"]); intArg(r, "review", 0) != 1 || intArg(r, "registered", 0) != 2 {
		t.Fatal("stale evidence", r)
	}
	if got := read()["changes"].([]any); len(got) != 3 || mapValue(got[0])["title"] != code["title"] {
		t.Fatal("did not update in place")
	}
	attach := map[string]any{"ref": "window-one", "revision": 3, "work_item_id": id, "change_ids": []any{ids[0], ids[1]}}
	reject(&other, link, attach)
	reject(&readonly, link, attach)
	items := read()["changes"].([]any)
	checks := []any{}
	for _, v := range items[:2] {
		row := mapValue(v)
		checks = append(checks, map[string]any{"id": row["id"], "fingerprint": row["fingerprint"]})
	}
	attach["checks"] = checks
	rec := call(link, attach)
	if len(rec["change_ids"].([]any)) != 2 || len(rec["skipped"].([]any)) != 0 {
		t.Fatal(rec)
	}
	delete(attach, "checks")
	linked := call(list, map[string]any{"work_item_id": id, "q": "房源"})
	if findings := mapValue(linked["items"].([]any)[0])["findings"].([]any); len(findings) != 2 {
		t.Fatal("cross-work item evidence", findings)
	}
	matrixArgs := map[string]any{"work_item_id": id, "matrix_only": true}
	reject(&readonly, "get_work_item_changes", matrixArgs)
	key.Scopes = append(key.Scopes, "delivery:read")
	matrix := call("get_work_item_changes", matrixArgs)
	for _, item := range matrix["changes"].([]any) {
		for _, cell := range mapValue(item)["cells"].([]any) {
			if mapValue(cell)["environment"] != "test" {
				t.Fatal("matrix environment leaked", cell)
			}
		}
	}
	if len(matrix["changes"].([]any)) != 2 || strings.Contains(fmt.Sprint(matrix), "ALTER TABLE") {
		t.Fatal("invalid matrix")
	}
	if len(mapValue(linked["items"].([]any)[0])["changes"].([]any)) != 2 {
		t.Fatal("work filter ignored")
	}
	pending := call(list, map[string]any{"pending": true})
	if len(mapValue(pending["items"].([]any)[0])["changes"].([]any)) != 1 {
		t.Fatal("pending filter ignored")
	}
	reject(key, link, attach)
	attach["revision"] = 4
	attach["change_ids"] = []any{ids[2], ids[0]}
	reject(key, link, attach)
	session["revision"] = 4
	reject(key, save, request)
	d, err = st.WorkDelivery(id)
	if err != nil || len(d.Changes) != 2 || d.Changes[0].Status != "draft" {
		t.Fatal("partial adoption or draft failure", err)
	}
	request["work_item_id"] = id
	request["content"] = map[string]any{"digest": d.Digest, "changes": []any{code}}
	delete(session, "suggested_work_item_id")
	delete(session, "reason")
	result := call(save, request)
	if intArg(result, "session_revision", 0) != 5 {
		t.Fatal("linked save missing receipt")
	}
	view = read()
	if intArg(view, "revision", 0) != 5 || len(view["changes"].([]any)) != 3 || len(mapValue(view["changes"].([]any)[2])["work_item_ids"].([]any)) != 0 {
		t.Fatal("session did not preserve independent draft", view)
	}
	session["revision"] = 5
	session["summary"] = "完成订单字段改造，剩余配置待归属"
	call(save, map[string]any{"session": session})
	if len(read()["last_change_ids"].([]any)) != 1 {
		t.Fatal("summary update removed draft receipt")
	}
	attach["revision"] = 6
	attach["change_ids"] = ids[2:]
	call(link, attach)
	d, err = st.WorkDelivery(id)
	if err != nil || len(d.Changes) != 3 {
		t.Fatal("remaining draft missing")
	}
	// Even without a draft, unresolved observations must be discoverable.
	only := map[string]any{"ref": "window-two", "summary": "独立迁移", "findings": []any{
		map[string]any{"key": "migration", "kind": "mysql", "label": "迁移", "state": "needed", "reason": "目标库待核对"},
	}}
	call(save, map[string]any{"session": only})
	search := map[string]any{"pending": true, "ref": "window-two"}
	rows := call(list, search)["items"].([]any)
	if len(rows) != 1 || intArg(mapValue(mapValue(rows[0])["report"]), "missing", 0) != 1 {
		t.Fatal("unreported migration was lost")
	}
	only["revision"] = 1
	only["findings"] = []any{map[string]any{"key": "migration", "kind": "mysql", "label": "迁移", "state": "excluded", "reason": "仅测试用"}}
	call(save, map[string]any{"session": only})
	if len(call(list, search)["items"].([]any)) != 0 {
		t.Fatal("excluded observation left pending")
	}
}
