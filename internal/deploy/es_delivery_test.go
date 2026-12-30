package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"strings"
	"sync/atomic"
	"testing"
)

func TestESDeliveryContract(t *testing.T) {
	fields := []esField{{"demands", "nested", ""}, {"demands.id", "long", ""}, {"name", "text", "standard"}, {"demands.new", "date", ""}}
	v := esSnapshot{Exists: true, Fields: append([]esField{{"extra", "integer", ""}}, fields[:3]...)}
	props, missing, err := esDelta(v, fields)
	if err != nil || len(missing) != 1 || missing[0].Path != "demands.new" || len(props) != 1 || props["demands"].Type != "nested" || len(props["demands"].Properties) != 1 || props["demands"].Properties["new"] == nil {
		t.Fatalf("not additive %+v %v %v", props, missing, err)
	}
	for _, f := range []esField{{"demands", "object", ""}, {"name", "text", "other"}, {"demands.id", "integer", ""}} {
		bad := v
		bad.Fields = []esField{f}
		if _, _, err := esDelta(bad, fields); err == nil || !strings.Contains(err.Error(), f.Path) {
			t.Fatal("conflict ignored", f)
		}
	}
	v.Alias = "wrong"
	if _, _, err := esDelta(v, fields); err == nil {
		t.Fatal("unbound alias accepted")
	}
	scope := &DeliveryScope{Changes: []Change{{ID: 1, Kind: esKind, Service: "orders", Title: "index"}}}
	nodes := includeESNodes([]DeliveryNode{{Kind: "deploy", ID: "deploy"}}, scope)
	if len(nodes) != 2 || nodes[0].Kind != esKind || len(nodes[1].DependsOn) != 1 || validateESOverrides(nodes, nodes[1:]) == nil || disposableNode(&nodes[0]) {
		t.Fatal(nodes)
	}
	if !deliveryReviewRequired(&DeliveryPlan{Environment: Environment{Purpose: "production"}, Nodes: nodes}) {
		t.Fatal("missing review")
	}
}

func TestESDeliveryLifecycle(t *testing.T) {
	for _, mode := range []string{"create", "add_fields", "verify", "uncertain", "drift", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			var writes, stage atomic.Int32
			if mode == "add_fields" {
				stage.Store(1)
			}
			if mode == "verify" {
				stage.Store(2)
			}
			if mode == "conflict" {
				stage.Store(3)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == "/orders_v1" {
					if stage.Load() == 0 {
						http.Error(w, `{"error":{"type":"index_not_found_exception","index":"orders_v1"}}`, 404)
						return
					}
					props := map[string]any{"demands": map[string]any{"type": "nested", "properties": map[string]any{"old": map[string]string{"type": "keyword"}}}}
					if stage.Load() == 2 {
						props["demands"] = map[string]any{"type": "nested", "properties": map[string]any{"id": map[string]string{"type": "long"}}}
					}
					if stage.Load() == 3 {
						props["demands"] = map[string]string{"type": "object"}
					}
					deliveryJSON(w, map[string]any{"orders_v1": map[string]any{"settings": map[string]any{"index": map[string]string{"uuid": "one"}}, "mappings": map[string]any{"properties": props}}})
					return
				}
				if r.Method != "PUT" {
					t.Error("unexpected", r.Method)
					return
				}
				writes.Add(1)
				var body struct {
					Properties map[string]*esProperty
					Mappings   esProperty
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				props := body.Mappings.Properties
				if mode == "add_fields" {
					if r.URL.Path != "/orders_v1/_mapping" {
						t.Error("expected patch")
					}
					props = body.Properties
				} else if r.URL.Path != "/orders_v1" {
					t.Error("expected create")
				}
				if len(props) != 1 || props["demands"] == nil || props["demands"].Type != "nested" || len(props["demands"].Properties) != 1 || props["demands"].Properties["id"] == nil {
					t.Error("bad payload")
				}
				if mode != "uncertain" {
					stage.Store(2)
				}
				fmt.Fprint(w, `{"acknowledged":true}`)
			}))
			defer server.Close()
			s, m, _ := deliveryFixture(t)
			if err := s.UpsertConnection(ResourceConnection{Name: "search-test", Kind: esKind, Endpoint: server.URL, Config: map[string]string{"environment": "test"}}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveApplicationResources("orders", ApplicationResources{Requirements: []ApplicationResourceRequirement{{Alias: "search", Kind: esKind}}, Bindings: []ApplicationEnvironmentResource{{Environment: "test", Connection: "search-test", Alias: "search", Config: map[string]string{"index": "orders_v1"}}}}); err != nil {
				t.Fatal(err)
			}
			c := xxlFixtureChange(t, s, 0, Change{Kind: esKind, Title: "order mapping", Elasticsearch: &ESMappingChange{ResourceAlias: "search", Fields: []esField{{"demands", "nested", ""}, {"demands.id", "long", ""}}}})
			req := DeliveryRequest{StrategyKind: "standard", SourceType: "changes", SelectedChangeIDs: []int64{c.ID}, Environment: "test"}
			plan, secrets, err := s.ResolveDelivery(req, m)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "conflict" {
				if !strings.Contains(strings.Join(plan.Blockers, " "), "demands") || writes.Load() != 0 {
					t.Fatal(plan.Blockers)
				}
				return
			}
			if len(plan.Blockers) > 0 || len(plan.ESPlans) != 1 || writes.Load() != 0 {
				t.Fatal(plan.Blockers, len(plan.ESPlans))
			}
			if mode != "uncertain" && mode != "drift" && plan.ESPlans[0].Action != mode {
				t.Fatal(plan.ESPlans[0])
			}
			req.PreflightToken, _ = s.signDeliveryPreflight(req, plan, secrets, "alice")
			run, err := s.CreateDeliveryRun(req, "alice", m)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "drift" {
				stage.Store(1)
			}
			advance := func() error { _, err := s.AdvanceDeliveryRun(run.ID, "alice", false, m); return err }
			if err = advance(); err != nil {
				t.Fatal(err)
			}
			step := s.deliveryRunLedger(run.ID).Steps[0]
			if mode == "drift" {
				if step.Status != "failed" || writes.Load() != 0 {
					t.Fatal(step)
				}
				return
			}
			if mode == "uncertain" {
				if step.Status != "uncertain" || !errors.Is(advance(), errESUncertain) || writes.Load() != 1 {
					t.Fatal(step)
				}
				if s.checkESClaim(plan.ESPlans[0]) == nil {
					t.Fatal("missing replay guard")
				}
				stage.Store(2)
				if err = advance(); err != nil {
					t.Fatal(err)
				}
				step = s.deliveryRunLedger(run.ID).Steps[0]
			}
			want := int32(1)
			if mode == "verify" {
				want = 0
			}
			if step.Status != "success" || !strings.Contains(step.Detail, "es-") || writes.Load() != want || s.checkESClaim(plan.ESPlans[0]) != nil {
				t.Fatal(step, writes.Load())
			}
		})
	}
}
