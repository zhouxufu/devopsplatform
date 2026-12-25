package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"logplatform/internal/deploy"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt-in isolated fixture. All work item writes go through the actual scoped MCP
// tools or web routes. No credentials or existing platform data are used.
func TestDesignBrowser(t *testing.T) {
	if os.Getenv("DESIGN_BROWSER") != "1" {
		t.Skip("set DESIGN_BROWSER=1 after building web")
	}
	st, err := deploy.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertEnvironment(deploy.Environment{Name: "test", DisplayName: "测试"}); err != nil {
		t.Fatal(err)
	}
	item := &deploy.WorkItem{Title: "房主认领", Kind: "requirement", Owner: "alice"}
	if err = st.CreateWorkItem(item); err != nil {
		t.Fatal(err)
	}
	hub := deploy.NewLogHub()
	routes := deploy.Routes(st, deploy.NewBuilder(st, t.TempDir(), hub), hub, "", deploy.NewStepLib(t.TempDir()))
	up := httptest.NewServer(routes)
	defer up.Close()
	svc := NewToolService(Upstreams{Deploy: up.URL})
	tok := &AccessToken{Owner: "alice", verified: true, role: "member", Scopes: []string{"workitems:read", "workitems:write"}, Applications: []string{"*"}}
	var items []any
	raw, err := os.ReadFile("testdata/design.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	for i, rows := range [][]any{items, {map[string]any{"id": "intro", "kind": "section", "title": "认领规则", "text": "用户通过手机号验证后，可认领一套或多套房源。\n\n### 部分成功\n只跳过已下架房源，保留其余绑定。", "related": []string{"post", "s2", "sql"}}}} {
		_, _, _, err = svc.Call(context.Background(), tok, "save_work_design", map[string]any{"work_item_id": item.ID, "base_revision": i, "upsert": rows})
		if err != nil {
			t.Fatal(err)
		}
	}
	change := &deploy.Change{Kind: "code", Title: "新增认领校验", Service: "zfb-house", Reference: "feature/claim", Owner: "alice"}
	if err := st.CreateChange(change); err != nil {
		t.Fatal(err)
	}
	if err := st.SetChangeWorkItems(change.ID, []int64{item.ID}); err != nil {
		t.Fatal(err)
	}
	second := &deploy.WorkItem{Title: "重复提交时认领记录重复", Kind: "bug", Owner: "alice"}
	if err := st.CreateWorkItem(second); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkItem(&deploy.WorkItem{Title: "批量导入房源", Kind: "requirement", Owner: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.Call(context.Background(), tok, "save_work_design", map[string]any{"work_item_id": second.ID, "base_revision": 0, "note": "补充重复事件的幂等校验", "upsert": []any{map[string]any{"id": "retry", "kind": "section", "title": "重复提交", "text": "相同请求复用首次认领结果。"}}}); err != nil {
		t.Fatal(err)
	}
	const dir = "../../web/dist"
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		path := strings.TrimPrefix(r.URL.Path, "/api/plugins/research")
		switch {
		case path == "/ui", path == "/research.html":
			http.ServeFile(w, r, dir+"/research.html")
		case strings.HasPrefix(path, "/assets/"):
			r.URL.Path = path
			http.FileServer(http.Dir(dir)).ServeHTTP(w, r)
		case path == "/api/me":
			json.NewEncoder(w).Encode(map[string]any{"username": "alice", "role": "member"})
		case path == "/api/research/designs" || strings.HasPrefix(path, "/api/work-items/") || strings.HasPrefix(path, "/api/research/work-items/"):
			if r.Method != "GET" && !(r.Method == "PATCH" && strings.HasSuffix(path, "/design")) {
				http.Error(w, "isolated", 403)
				return
			}
			r.URL.Path = path
			r.Header.Set("X-User", "alice")
			r.Header.Set("X-Role", "member")
			routes.ServeHTTP(w, r)
		default:
			json.NewEncoder(w).Encode([]any{})
		}
	})
	server := httptest.NewServer(h)
	defer server.Close()
	fmt.Printf("DESIGN_URL=%s/research.html#/work/%d/design\n", server.URL, item.ID)
	stop := os.Getenv("DESIGN_STOP_FILE")
	for i := 0; i < 900; i++ {
		if _, e := os.Stat(stop); e == nil {
			return
		}
		time.Sleep(time.Second)
	}
}
