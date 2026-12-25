package deploy

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func TestDesignBindingsAtomicAndScoped(t *testing.T) {
	st, h := scenarioFixture(t)
	scenario := saveScenario(t, h, crossCase())
	work := &WorkItem{Owner: "alice", AssignedTo: "bob", Title: "交接", Source: "manual", Kind: "requirement"}
	if err := st.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	change := &Change{Owner: "alice", Kind: "code", Service: "orders", Title: "下单实现", Reference: "feature/order"}
	if err := st.CreateChange(change); err != nil {
		t.Fatal(err)
	}
	if err := st.SetChangeWorkItems(change.ID, []int64{work.ID}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/research/work-items/%d/design", work.ID)
	patch := func(actor string, body any, want int) {
		t.Helper()
		out := loopRequest(h, "PATCH", path, actor, body)
		if out.Code != want {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	read := func() workDesign {
		t.Helper()
		out := loopRequest(h, "GET", path+"?links=true&since=1", "alice", nil)
		var d workDesign
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &d) != nil || d.Context == nil || d.Context.Design == nil {
			t.Fatal(out.Body.String())
		}
		return d
	}
	items := []designItem{{ID: "buy", Title: "下单", Kind: "step", Related: []string{"test", "service"}}, {ID: "service", Title: "服务", Kind: "app", Ref: "orders"}, {ID: "test", Kind: "test", Title: "验证", Text: "保留原说明"}, {ID: "next", Title: "后续", Kind: "step"}}
	patch("alice", map[string]any{"base_revision": 0, "upsert": items}, 200)
	p := read().Context.Design
	if len(p.ChangeOptions) != 1 || !slices.Equal(p.ChangeOptions[0].Steps, []string{"buy"}) || !slices.Equal(p.Steps[0].MissingScenarios, []string{"test"}) || len(p.Steps[0].Changes) != 0 {
		t.Fatal(p)
	}
	bindings := []designBinding{{Step: "buy", ChangeID: change.ID}, {Item: "test", ScenarioID: scenario.ID}}
	req := map[string]any{"base_revision": 1, "bindings": bindings}
	bindings[1].ScenarioID++
	patch("alice", req, 400)
	if read().Revision != 1 {
		t.Fatal("partial save")
	}
	bindings[1].ScenarioID--
	patch("mallory", req, 403)
	patch("alice", req, 200)
	patch("alice", req, 409)
	req["base_revision"] = 2
	patch("alice", req, 200)
	d := read()
	p = d.Context.Design
	if d.Revision != 2 || d.Items[2].Text != items[2].Text || len(p.ChangeOptions) > 0 || len(p.Steps[0].MissingScenarios) > 0 || !slices.Equal(p.AffectedSteps, []string{"buy"}) || !slices.Equal(p.RegressionItems, []string{"test"}) {
		t.Fatal(d, p)
	}
	bindings[0].Step = "next"
	patch("alice", req, 400)
	// Two links to the same unassigned row must let the author choose either step.
	row := designItem{ID: "implementation", Kind: "change", Title: "实现", Ref: fmt.Sprintf("change:%d", change.ID)}
	items[0].Related = append(items[0].Related, row.ID)
	items[3].Related = []string{row.ID}
	patch("alice", map[string]any{"base_revision": 2, "remove": []string{fmt.Sprintf("change_%d", change.ID)}, "upsert": []designItem{items[0], items[3], row}}, 200)
	patch("alice", map[string]any{"base_revision": 3, "bindings": bindings[:1]}, 200)
	if got := read().Context.Design.Steps[1].Changes; !slices.Equal(got, []string{row.Ref}) {
		t.Fatal(got)
	}
}

func TestDesignSharedFieldsInvalidateOnlyRelatedSteps(t *testing.T) {
	rows := []designItem{{ID: "a", Kind: "step", Related: []string{"table"}}, {ID: "b", Kind: "step"}, {ID: "table", Kind: "table"}, {ID: "field", Kind: "field", Table: "table"}}
	before := stepFingerprints(rows)
	rows[3].Text = "varchar(100)"
	rows[1].Order = 25
	after := stepFingerprints(rows)
	if before["a"] == after["a"] || before["b"] != after["b"] {
		t.Fatal(before, after)
	}
}
