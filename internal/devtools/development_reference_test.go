package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"logplatform/internal/deploy"
)

func TestDevelopmentSourceRegistrationMCP(t *testing.T) {
	svc, key, st, _, _ := changesFixture(t)
	key.Applications = []string{"*"}
	key.Scopes = append(key.Scopes, "workitems:read", "workitems:write")
	key.compactMCP = true
	var writes, attachments atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		m, f := q.Get("m"), q.Get("f")
		var v any
		switch f {
		case "getSessionID":
			v = map[string]string{"sessionName": "zentaosid", "sessionID": "fixture"}
		case "login":
			v = map[string]any{"user": map[string]string{"account": "sync"}}
		case "view", "browse", "resolve":
			if f == "resolve" && r.Method == "GET" {
				t.Log("read-only GET bug/resolve (option labels)")
			}
			if r.Method != "GET" {
				writes.Add(1)
			}
			row := map[string]any{"id": "27126", "product": "1", "status": "active", "title": "登记验收", "deleted": "0", "assignedTo": "alice", "steps": "private-description"}
			if f == "browse" {
				v = map[string]any{"orderBy": q.Get("orderBy"), "bugs": []any{row}, "products": map[string]string{"1": "产品"}, "pager": map[string]int{"recTotal": 1, "recPerPage": 50, "pageID": 1}}
			} else {
				v = map[string]any{m: row, "users": map[string]string{"alice": "Alice"}}
			}
		default:
			writes.Add(1)
			t.Errorf("unexpected source operation %s/%s", m, f)
			http.Error(w, "unexpected", 400)
			return
		}
		raw, _ := json.Marshal(v)
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": string(raw)})
	}))
	defer source.Close()
	if err := st.UpsertConnection(deploy.ResourceConnection{Name: "issues", Kind: "zentao", Endpoint: source.URL + "/zentao", Username: "sync", Password: "fixture", Config: map[string]string{"product_ids": "1"}}); err != nil {
		t.Fatal(err)
	}
	hub := deploy.NewLogHub()
	routes := deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			switch {
			case r.URL.Path == "/api/research/work-items/development-reference":
				attachments.Add(1)
			case strings.HasPrefix(r.URL.Path, "/api/work-loops/"):
			default:
				t.Errorf("unexpected platform write %s", r.URL.Path)
			}
		}
		routes.ServeHTTP(w, r)
	}))
	defer server.Close()
	svc.up.Deploy = server.URL
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{}
	for _, owner := range []string{"alice", "bob"} {
		_, secret, e := store.Create(CreateTokenRequest{Owner: owner, Name: "development", Scopes: key.Scopes, Applications: key.Applications, Environments: key.Environments})
		if e != nil {
			t.Fatal(e)
		}
		secrets[owner] = secret
	}
	// Exercise compact JSON-RPC with actual token checks, not just the tool functions.
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-MCP-Users", `[{"username":"alice","role":"member","enabled":true},{"username":"bob","role":"member","enabled":true}]`)
		NewMCPHandler(store, NewToolService(Upstreams{Deploy: server.URL})).ServeHTTP(w, r)
	}))
	defer gateway.Close()
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		req, err := http.NewRequest("POST", gateway.URL+"/mcp", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+secrets[key.Owner])
		req.Header.Set("Content-Type", "application/json")
		resp, err := gateway.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer resp.Body.Close()
		var envelope struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err = json.NewDecoder(resp.Body).Decode(&envelope); err != nil || len(envelope.Result.Content) == 0 {
			t.Fatal(name, resp.StatusCode, err)
		}
		var out map[string]any
		body := envelope.Result.Content[0].Text
		if envelope.Result.IsError || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatal(name, body)
		}
		return out
	}
	const attach = "attach_source_work_item"
	found := call(findTools, map[string]any{"name": attach})
	if found["via"] != runTool || mapValue(mapValue(found["inputSchema"])["properties"])["purpose"] == nil {
		t.Fatal(found)
	}
	lookup := func() map[string]any {
		t.Helper()
		page := call("list_work_items", map[string]any{"connection": "issues", "kind": "bug", "product": "1"})
		rows, _ := page["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(page)
		}
		return mapValue(rows[0])
	}
	hit := lookup()
	if hit["registered"] != false || intArg(hit, "id", -1) != 0 || attachments.Load() != 0 {
		t.Fatal(hit)
	}
	input := map[string]any{"connection": "issues", "kind": "bug", "external_id": "27126", "purpose": "development", "source_url": hit["url"]}
	invoke := func(args map[string]any) map[string]any {
		return call(runTool, map[string]any{"name": attach, "arguments": args})
	}
	refuse := func(k *AccessToken, args map[string]any) {
		t.Helper()
		if _, _, _, _, err := svc.callMCP(context.Background(), k, runTool, map[string]any{"name": attach, "arguments": args}); err == nil {
			t.Fatal("unexpected authorization", args)
		}
	}
	for _, field := range []string{"kind", "source_url", "purpose"} {
		bad := mapValue(cloneJSON(input))
		delete(bad, field)
		refuse(key, bad)
	}
	for field, value := range map[string]string{"kind": "unknown", "purpose": "read", "external_id": "027126", "mark_ready": "true"} {
		bad := mapValue(cloneJSON(input))
		bad[field] = value
		refuse(key, bad)
	}
	for _, scope := range []string{"workitems:write", "workitems:read", "changes:write", "changes:read"} {
		k := *key
		k.Scopes = nil
		for _, s := range key.Scopes {
			if s != scope {
				k.Scopes = append(k.Scopes, s)
			}
		}
		refuse(&k, input)
	}
	limited := *key
	limited.Applications = []string{"orders"}
	refuse(&limited, input)
	local := *key
	local.verified = false
	refuse(&local, input)
	if attachments.Load() != 0 {
		t.Fatal("insufficient scope reached backend")
	}
	legacy := invoke(map[string]any{"connection": "issues", "kind": "bug", "external_id": "27126"})
	if legacy["state"] != "preview" || legacy["confirmation_id"] == nil || attachments.Load() != 0 {
		t.Fatal(legacy)
	}
	// Treat the first response as lost. Resolve it through a fresh read.
	first := invoke(input)
	stored := lookup()
	wid := intArg(stored, "id", 0)
	if wid <= 0 || stored["registered"] != true || intArg(first, "work_item_id", 0) != wid || first["confirmation_id"] != nil || first["description"] != nil || attachments.Load() != 1 {
		t.Fatal(first, stored)
	}
	second := invoke(input)
	if intArg(second, "work_item_id", 0) != wid {
		t.Fatal(second)
	}
	story := mapValue(cloneJSON(input))
	story["kind"] = "requirement"
	refuse(key, story) // same number, wrong URL
	story["source_url"] = source.URL + "/zentao/index.php?m=story&f=view&storyID=27126"
	sid := intArg(invoke(story), "work_item_id", 0)
	if sid <= 0 || sid == wid || st.GetWorkItem(sid).Kind != "requirement" {
		t.Fatal(sid, wid)
	}
	read := func() map[string]any {
		return mapValue(call("get_task_context", map[string]any{"work_item_id": wid, "compact": true})["change_registration"])
	}
	index := read()
	if intArg(index, "tasks", -1) != 0 {
		t.Fatal(index)
	}
	batch := developmentChanges()
	for _, v := range batch {
		mapValue(v)["service"] = "orders"
	}
	save := func(ref string, rows []any) map[string]any {
		t.Helper()
		return call("save_work_loop_changes", map[string]any{"work_item_id": wid, "session": map[string]any{"ref": ref, "summary": "订单开发"}, "content": map[string]any{"digest": read()["digest"], "changes": rows}})
	}
	orig := save("window-one", batch)
	ids := mapValue(orig["draft_receipt"])["change_ids"].([]any)
	if len(ids) != 3 || orig["confirmation_id"] != nil {
		t.Fatal(orig)
	}
	// The next client only knows the original work item and change ID.
	code := mapValue(batch[0])
	code["id"] = ids[0]
	code["title"] = "本次修改"
	updated := save("window-two", []any{code})
	if updated["id"] != orig["id"] || intArg(read(), "count", 0) != 3 {
		t.Fatal(updated)
	}
	key.Owner = "bob"
	if intArg(invoke(input), "work_item_id", 0) != wid || intArg(read(), "tasks", -1) != 0 {
		t.Fatal("unexpected ownership")
	}
	other := mapValue(developmentChanges()[0])
	other["title"] = "另一项改动"
	other["reference"] = "feature/new"
	other["service"] = "orders"
	peer := save("window-peer", []any{other})
	if peer["id"] == nil || peer["id"] == orig["id"] {
		t.Fatal("shared task")
	}
	result, err := st.WorkDelivery(wid)
	if err != nil || len(result.Changes) != 4 || writes.Load() != 0 {
		t.Fatal(err, writes.Load())
	}
	for _, row := range result.Changes {
		if row.Status != deploy.ChangeDraft || !slices.Contains([]string{"alice", "bob"}, row.Owner) {
			t.Fatal(row.Status)
		}
	}
	t.Logf("source #27126 -> bug #%d, story #%d, draft ids %v, two users, %d drafts, source mutations %d", wid, sid, ids, len(result.Changes), writes.Load())
}
