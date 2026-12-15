package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestDeliveryStageBrowserFixture only accepts reviews and manual confirmations
// for a template that has no deployable resources. Other receipts are read-only.
func TestDeliveryStageBrowserFixture(t *testing.T) {
	port := os.Getenv("DELIVERY_STAGE_PORT")
	if port == "" {
		t.Skip("opt-in delivery browser fixture")
	}
	s, _, _ := recoveryFlowFixture(t)
	work := &WorkItem{Title: "订单验收", Kind: "requirement", Source: "manual", Owner: "alice"}
	if err := s.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	item := &Change{Title: "核对订单数量", Kind: "manual", Summary: "对照订单清单，核对订单总数。", Owner: "alice"}
	if err := s.CreateChange(item); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChangeWorkItems(item.ID, []int64{work.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChangeReady(item.ID, true); err != nil {
		t.Fatal(err)
	}
	env := Environment{Name: "test", DisplayName: "测试", Purpose: "test"}
	if err := s.UpsertEnvironment(env); err != nil {
		t.Fatal(err)
	}
	tpl := &DeliveryTemplate{Name: "订单验收", Mode: "fixed", Owner: "alice", Nodes: []DeliveryNode{
		{ID: "dev-review", Kind: "approval", Name: "开发审核", ApprovalMode: "any", Approvers: []string{"dev", "dev-backup"}},
		{ID: "test-review", Kind: "approval", Name: "测试审核", ApprovalMode: "all", Approvers: []string{"qa1", "qa2"}},
		{ID: "observe", Kind: "manual", Name: "核对订单数据", Instructions: "核对订单总数与执行前的记录是否一致。"},
	}}
	if err := s.SaveDeliveryTemplate(tpl); err != nil {
		t.Fatal(err)
	}
	hub := NewLogHub()
	run, err := s.CreateDeliveryRun(DeliveryRequest{TemplateID: tpl.ID, Environment: env.Name}, "alice", NewReleaseManager(s, NewDeployer(s, hub, "")))
	if err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("/api/delivery/runs/%d/", run.ID)
	d, err := s.WorkDelivery(1)
	if err != nil {
		t.Fatal(err)
	}
	nodes := []DeliveryNode{{ID: "warm", Kind: "manual", Name: "可选预热"}, {ID: "ship", Name: "发布订单服务", Service: "orders", Kind: "deploy"}}
	plan := DeliveryPlan{Scope: &DeliveryScope{WorkItems: []WorkItem{*s.GetWorkItem(1)}, Changes: d.Changes}, Template: DeliveryTemplate{Name: "订单发布", Mode: "fixed", Nodes: nodes}, Environment: env, Nodes: nodes}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []struct{ run, first, second, detail string }{
		{"failed", "skipped", "failed", "实例健康检查失败，核对日志后恢复"},
		{"running", "manual_done", "uncertain", "未收到执行回执"},
		{"success", "success", "success", "部署完成"},
		{"completed_with_exceptions", "skipped", "manual_done", "已通过人工核对"},
	} {
		steps, _ := json.Marshal([]DeliveryStep{{NodeID: "warm", Kind: "manual", Name: nodes[0].Name, Status: state.first}, {NodeID: "ship", Name: nodes[1].Name, Kind: "deploy", Service: "orders", Status: state.second, Detail: state.detail}})
		if _, err = s.db.Exec(`INSERT INTO delivery_runs(plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(?,'digest',?,?,'{}','alice','',?,1)`, string(raw), state.run, string(steps), time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	routes := Routes(s, NewBuilder(s, s.dataDir, hub), hub, "", NewStepLib("../../steps"))
	files := http.FileServer(http.Dir("../../web/dist"))
	stop := make(chan struct{})
	var once sync.Once
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/__fixture/stop" {
			once.Do(func() { close(stop) })
			return
		}
		preview := r.Method == "POST" && (path == "/api/delivery/draft-plan" || path == "/api/delivery/preview")
		if preview {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
			var req DeliveryRequest
			if err != nil || json.Unmarshal(body, &req) != nil || req.Environment != env.Name || req.SourceType != "work_items" || len(req.WorkItemIDs) != 1 || req.WorkItemIDs[0] != work.ID || req.TemplateID != 0 {
				deliveryWriteError(w, 403, "仅允许预检隔离的人工核对需求")
				return
			}
			for _, node := range req.Nodes {
				if node.Kind != "manual" {
					deliveryWriteError(w, 403, "仅允许人工核对节点")
					return
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		if r.Method != "GET" && !preview && !(r.Method == "POST" && (path == prefix+"approve" || path == prefix+"advance" || path == prefix+"confirm")) {
			deliveryWriteError(w, 403, "只允许隔离审批和人工节点")
			return
		}
		actor := "alice"
		if cookie, e := r.Cookie("fixture_actor"); e == nil {
			switch cookie.Value {
			case "dev", "qa1", "qa2":
				actor = cookie.Value
			}
		}
		r.Header.Set("X-User", actor)
		r.Header.Set("X-Role", "member")
		r.Header.Set("X-Reviewer-Directory", `["alice","dev","dev-backup","qa1","qa2"]`)
		if path == "/api/me" {
			deliveryJSON(w, map[string]any{"username": actor, "role": "member", "display_name": actor, "auth_enabled": true})
			return
		}
		if path == "/api/users" && !strings.Contains(r.Referer(), "missing_directory") {
			deliveryJSON(w, []string{})
			return
		}
		if strings.HasPrefix(path, "/api/") {
			routes.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: h}
	go server.Serve(l)
	t.Logf("http://127.0.0.1:%s/deploy.html#/orchestration?run=%d", port, run.ID)
	select {
	case <-stop:
	case <-time.After(30 * time.Minute):
		t.Error("fixture expired")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = server.Shutdown(ctx); err != nil {
		t.Error(err)
	}
}
