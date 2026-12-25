package deploy

import (
	"encoding/json"
	"fmt"
	"logplatform/pkg/deliverycontext"
	"testing"
)

func TestDesignClosureFromFrozenRunAndPersonalRegression(t *testing.T) {
	st, h := scenarioFixture(t)
	c := saveScenario(t, h, crossCase())
	w := &WorkItem{Source: "manual", Kind: "requirement", Title: "验收", Owner: "alice"}
	if err := st.CreateWorkItem(w); err != nil {
		t.Fatal(err)
	}
	change := &Change{Kind: "code", Service: "orders", Title: "订单", Reference: "feature/order", Owner: "alice"}
	if err := st.CreateChange(change); err != nil {
		t.Fatal(err)
	}
	if err := st.SetChangeWorkItems(change.ID, []int64{w.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetChangeReady(change.ID, true); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/research/work-items/%d/design", w.ID)
	patch := func(base int, items ...designItem) {
		t.Helper()
		out := loopRequest(h, "PATCH", path, "alice", map[string]any{"base_revision": base, "upsert": items})
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	patch(0, designItem{ID: "buy", Kind: "step", Title: "下单"}, designItem{ID: "code", Kind: "change", Step: "buy", Title: "订单实现", Ref: fmt.Sprintf("change:%d", change.ID)}, designItem{ID: "check", Kind: "test", Step: "buy", Title: "订单验证", Ref: fmt.Sprintf("scenario:%d", c.ID)})
	cell := func(actor, env string) deliverycontext.DesignEnvironment {
		t.Helper()
		out := loopRequest(h, "GET", path+"?links=true&compact=true", actor, nil)
		var d workDesign
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &d) != nil || d.Context == nil || d.Context.Design == nil {
			t.Fatal(out.Code, out.Body.String())
		}
		for _, e := range d.Context.Design.Steps[0].Environments {
			if e.Environment == env {
				return e
			}
		}
		t.Fatal(out.Body.String())
		return deliverycontext.DesignEnvironment{}
	}
	frozen := DeliveryPlan{DesignRevisions: map[int64]int64{w.ID: 1}, Scope: &DeliveryScope{WorkItems: []WorkItem{*w}, Changes: []Change{*st.GetChange(change.ID)}}, Environment: Environment{Name: "test"}, Nodes: []DeliveryNode{{ID: "ship", Kind: "deploy", Service: "orders"}}, Services: []DeliveryService{{Service: "orders", Artifact: Artifact{ID: 21, Digest: "sha256:one"}}}}
	plan, _ := json.Marshal(frozen)
	execution, _ := json.Marshal([]DeliveryStep{{NodeID: "ship", Service: "orders", Status: "success", EndedAt: 10}})
	res, err := st.db.Exec(`INSERT INTO delivery_runs(plan,digest,status,execution,env_secrets,owner,approver,created_at,revision) VALUES(?,'digest','success',?,'{}','alice','',1,1)`, string(plan), string(execution))
	if err != nil {
		t.Fatal(err)
	}
	runID, _ := res.LastInsertId()
	task := &WorkLoop{Owner: "alice", Grant: WorkLoopGrant{Spec: WorkLoopSpec{WorkItemID: w.ID, Environment: "test"}}, Iterations: []WorkLoopIteration{{DesignRevision: 1, DeliveryID: runID}}}
	report := func(status, digest string, index bool) {
		t.Helper()
		r := apiTestRun{Scenario: true, CaseID: c.ID, CaseRevision: c.Revision, Owner: "alice", Status: status, Environment: "test", StartedAt: 20, EndedAt: 21, Targets: []apiScenarioRunTarget{{Service: "orders", Environment: "test", Target: apiTestTarget{ArtifactID: 21, ArtifactDigest: digest}}}}
		if digest == "other-work" {
			r.BugID = w.ID + 99
		}
		raw, _ := json.Marshal(r)
		enc, err := st.encryptSecret(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		res, err := st.db.Exec(`INSERT INTO api_test_runs(application_id,service,owner,request_key,request_digest,document,status,created_at,updated_at) VALUES('','','alice',?,'fixture',?,?,20,21)`, status+digest, enc, status)
		if err != nil {
			t.Fatal(err)
		}
		r.ID, _ = res.LastInsertId()
		if index {
			if err := (&apiTestManager{st: st}).indexRun(&r, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	expect := func(state, decision string) {
		t.Helper()
		e := cell("alice", "test")
		if e.Verification != state || e.Decision.Decision != decision {
			t.Fatalf("want %s %s, got %+v", state, decision, e)
		}
	}
	expect("no_receipt", "observe")
	if st.checkLoopDesign(task) == nil {
		t.Fatal("missing scenario accepted")
	}
	report("success", "sha256:two", true)
	expect("target_mismatch", "observe")
	report("success", "sha256:one", true)
	expect("passed", "verified")
	report("failed", "other-work", true)
	expect("passed", "verified")
	if err := st.checkLoopDesign(task); err != nil {
		t.Fatal(err)
	}
	if e := cell("alice", "prod"); e.Verification != "no_receipt" {
		t.Fatal(e)
	}
	if e := cell("bob", "test"); e.Verification == "passed" || e.Delivery == "covered" {
		t.Fatal(e)
	}
	patch(1, designItem{ID: "elsewhere", Kind: "step", Title: "其他步骤"})
	expect("passed", "verified")
	patch(2, designItem{ID: "buy", Kind: "step", Title: "下单并预扣"})
	expect("stale", "observe")
	if st.checkLoopDesign(task) == nil {
		t.Fatal("stale design accepted")
	}
	report("failed", "sha256:one", true)
	expect("failed", "observe")
	report("unknown", "sha256:one", false)
	expect("unknown", "uncertain")
}
