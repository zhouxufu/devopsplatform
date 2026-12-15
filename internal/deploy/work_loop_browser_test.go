package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWorkLoopBrowserFixture(t *testing.T) {
	port := os.Getenv("WORK_LOOP_FIXTURE_PORT")
	if port == "" {
		t.Skip("opt-in local task fixture")
	}
	s, routes, task, _ := workLoopFixture(t, "requirement")
	bug := &WorkItem{Source: "manual", Kind: "bug", Owner: "alice", AssignedTo: "alice", Title: "合成 Bug · 跟进界面"}
	if e := s.CreateWorkItem(bug); e != nil {
		t.Fatal(e)
	}
	files := http.FileServer(http.Dir("../../web/dist"))
	demo := &WorkDeliverySave{
		session: &developmentNote{Ref: "orders-demo", Summary: "订单备注字段读写与兼容性修改", SuggestedID: bug.ID, Reason: "分支名称与该 Bug 中的订单备注问题一致"},
		Changes: []Change{
			{Kind: "code", Service: "orders", Title: "订单服务支持备注字段", Reference: "feature/order-note"},
			{Kind: "manual", Service: "orders", Title: "核对旧订单备注的显示", Summary: "核对旧订单及空值兼容"},
		},
	}
	if os.Getenv("WORK_LOOP_INVENTORY") == "1" {
		demo.session.Findings = []sessionFinding{
			{Key: "orders", Service: "orders", Kind: "code", Label: "订单备注读写", State: "registered", DraftIndex: 1},
			{Key: "manual", Service: "orders", Kind: "manual", Label: "旧版订单兼容", State: "registered", DraftIndex: 2},
			{Key: "schema", Service: "orders", Kind: "mysql", Label: "订单表新增备注字段", State: "needed", Reason: "迁移脚本已修改，尚未指定目标库"},
			{Key: "setting", Service: "orders", Kind: "nacos", Label: "备注长度限制", State: "review", Reason: "新增配置引用，需核对是否沿用默认值"},
		}
		w := s.GetWorkItem(task.Grant.Spec.WorkItemID)
		d, e := s.WorkDelivery(w.ID)
		if e != nil {
			t.Fatal(e)
		}
		for _, env := range []string{"dev", "test"} {
			plan := DeliveryPlan{Scope: &DeliveryScope{WorkItems: []WorkItem{*w}, Changes: d.Changes}, Environment: Environment{Name: env}, Nodes: []DeliveryNode{{ID: "ship", Kind: "deploy", Service: "orders"}}}
			status := "success"
			if env == "test" {
				status = "failed"
			}
			raw, _ := json.Marshal(plan)
			steps, _ := json.Marshal([]DeliveryStep{{NodeID: "ship", Service: "orders", Status: status}})
			if _, e = s.db.Exec(`INSERT INTO delivery_runs(plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(?,'digest',?,?,'{}','alice','',1,1)`, string(raw), status, string(steps)); e != nil {
				t.Fatal(e)
			}
		}
	}
	if err := s.SaveWorkDelivery(0, demo, "alice", false); err != nil {
		t.Fatal(err)
	}
	var concurrentEdit sync.Once
	stop := make(chan struct{})
	var once sync.Once
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__fixture/stop" {
			once.Do(func() { close(stop) })
			fmt.Fprint(w, "stopped")
			return
		}
		r.Header.Set("X-User", "alice")
		r.Header.Set("X-Role", "member")
		r.Header.Set("X-Work-Loop-Authority", "page")
		r.Header.Set("X-Reviewer-Directory", `["alice","reviewer"]`)
		for _, plugin := range []string{"research", "deploy"} {
			if strings.HasPrefix(r.URL.Path, "/api/plugins/"+plugin+"/api/") {
				r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api/plugins/"+plugin)
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/plugins/research/assets/") {
			r.URL.Path = "/assets/" + strings.TrimPrefix(r.URL.Path, "/api/plugins/research/assets/")
		}
		if r.URL.Path == "/api/plugins/deploy/ui" {
			r.URL.Path = "/deploy.html"
		}
		if r.URL.Path == "/api/plugins/research/ui" {
			r.URL.Path = "/research.html"
		}
		if strings.HasPrefix(r.URL.Path, "/api/resources/services/") {
			r.URL.Path = "/api/" + strings.TrimPrefix(r.URL.Path, "/api/resources/")
		}
		if r.URL.Path == "/api/me" {
			deliveryJSON(w, map[string]any{"username": "alice", "role": "member", "display_name": "本地验收", "auth_enabled": true})
			return
		}
		if os.Getenv("WORK_LOOP_SESSION_RACE") == "1" && r.Method == "POST" && r.URL.Path == "/api/work-loops/sessions/attach" {
			concurrentEdit.Do(func() {
				c := s.GetChange(demo.Changes[1].ID)
				c.Title = "补充旧订单与空备注的回归范围"
				if err := s.UpdateChange(c); err != nil {
					t.Error(err)
				}
			})
		}
		// Metadata-only fixture. Prevent any nested dispatch by blocking entry to
		// advance; the real coordinator is covered with disposable engine tests.
		if r.Method != "GET" && r.URL.Path != "/api/work-loops/sessions/attach" {
			allowed := r.URL.Path == "/api/work-loops/follow" || r.URL.Path == "/api/research/attention" || r.URL.Path == "/api/work-loops" || r.URL.Path == "/api/work-loops/preview" || strings.HasPrefix(r.URL.Path, "/api/work-loops/") && (strings.HasSuffix(r.URL.Path, "/control") || strings.HasSuffix(r.URL.Path, "/authorization") || strings.HasSuffix(r.URL.Path, "/authorization/preview"))
			if !allowed {
				deliveryWriteError(w, 403, "隔离界面验收不执行交付")
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			routes.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	l, e := net.Listen("tcp", "127.0.0.1:"+port)
	if e != nil {
		t.Fatal(e)
	}
	server := &http.Server{Handler: h}
	go server.Serve(l)
	t.Logf("http://127.0.0.1:%s/research.html#/work/%d ; bug=%d", port, task.Grant.Spec.WorkItemID, bug.ID)
	select {
	case <-stop:
	case <-time.After(30 * time.Minute):
		t.Error("fixture expired")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e = server.Shutdown(ctx); e != nil {
		t.Error(e)
	}
}
