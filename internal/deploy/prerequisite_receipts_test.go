package deploy

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func verifyDownstreamDeployment(t *testing.T, store *Store, mux *http.ServeMux, request *http.Request, upstream ServiceDeployment, prior Change) {
	t.Helper()
	app := *store.GetService(prior.Service)
	app.Name, app.ApplicationID = "billing", ""
	if err := store.UpsertService(app); err != nil {
		t.Fatal(err)
	}
	target := *store.GetServiceEnvironment(prior.Service, "test")
	target.Service = app.Name
	if err := store.UpsertServiceEnvironment(target); err != nil {
		t.Fatal(err)
	}
	next := &Change{Service: app.Name, Kind: "code", Owner: "alice", Title: "use orders update", Reference: prior.Reference, Prerequisites: []ChangePrerequisite{{ChangeID: prior.ID, Reason: "requires updated orders API"}}}
	if err := store.CreateChange(next); err != nil {
		t.Fatal(err)
	}
	spec := ServiceDeploymentSpec{Mode: "change", ChangeID: next.ID, Service: app.Name, Environment: "test"}
	var grant ServiceDeploymentGrant
	if err := loopCall(mux, request, "/api/service-deployments/preview", spec, &grant); err != nil {
		t.Fatal("single downstream preview", err)
	}
	receipt := grant.Change.PrerequisiteReceipts[prior.ID]
	if receipt.RunID != upstream.DeliveryID || receipt.ReleaseID != upstream.ReleaseID || receipt.ArtifactID != upstream.ArtifactID || receipt.ArtifactDigest != upstream.BuiltArtifactDigest || grant.Change.MarkReadyDraftDigest == "" {
		t.Fatal("missing original evidence or draft readiness", receipt)
	}
	batch := ServiceDeploymentSpec{Environment: "test", Delivery: &DeliveryRequest{SourceType: "changes", SourceChangeIDs: []int64{next.ID}, Environment: "test"}}
	var fromBatch ServiceDeploymentGrant
	if err := loopCall(mux, request, "/api/service-deployments/preview", batch, &fromBatch); err != nil || fromBatch.Change.PrerequisiteReceipts[prior.ID] != receipt {
		t.Fatal("batch downstream preview", err, fromBatch.Change)
	}
	if store.GetChange(next.ID).Status != ChangeDraft {
		t.Fatal("preview promoted the downstream draft")
	}
	if proof, err := store.deployedCodePrerequisite(prior, "prod"); err != nil || proof != nil {
		t.Fatal("receipt crossed environments", proof, err)
	}
	changed := prior
	changed.Reference = "feature/revised"
	if proof, err := store.deployedCodePrerequisite(changed, "test"); err != nil || proof != nil {
		t.Fatal("receipt covered changed content", proof, err)
	}
	frozen := DeliveryRun{Plan: DeliveryPlan{Environment: Environment{Name: "test"}, Scope: &DeliveryScope{Changes: []Change{*next}, PrerequisiteReceipts: grant.Change.PrerequisiteReceipts}}}
	store.SetReleaseStatus(receipt.ReleaseID, "rolling_back", "", false)
	if _, err := store.validateDeliveryExecution(&frozen); err == nil || !strings.Contains(err.Error(), "前置变更") {
		t.Fatal("rollback did not invalidate frozen evidence", err)
	}
	store.SetReleaseStatus(receipt.ReleaseID, "success", "", true)
	id := strings.Repeat("d", 32)
	submit := map[string]any{"id": id, "spec": grant.Spec, "expected_digest": grant.Digest}
	var downstream ServiceDeployment
	for count := 0; count < 2; count++ {
		if err := loopCall(mux, request, "/api/service-deployments", submit, &downstream); err != nil {
			t.Fatal(err)
		}
	}
	for deadline := time.Now().Add(60 * time.Second); downstream.State == "running" && time.Now().Before(deadline); {
		if err := loopCall(mux, request, "/api/service-deployments/"+id+"/advance", map[string]any{"revision": downstream.Revision}, &downstream); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if downstream.State != "success" || len(store.ReleaseOrders(prior.Service, 10)) != 1 || len(store.ReleaseOrders(app.Name, 10)) != 1 {
		t.Fatal("expected one upstream and one downstream release", downstream.State, downstream.Stage, downstream.Message)
	}
	run := store.DeliveryRun(downstream.DeliveryID)
	if run == nil || len(run.Plan.Scope.Changes) != 1 || run.Plan.Scope.Changes[0].ID != next.ID || run.Plan.Scope.PrerequisiteReceipts[prior.ID] != receipt {
		t.Fatal("incorrect frozen downstream scope", run)
	}
	records, err := store.DeliveryRunPage("", "", "test", "", "alice", 0, 0, 1, 20)
	if err != nil || records.Total != 2 || len(records.Items) != 2 {
		t.Fatal("expected one delivery record per application", records.Total, err)
	}
	for index, task := range []ServiceDeployment{downstream, upstream} {
		record := records.Items[index].Record
		if record.ID != task.PreparationID || record.ExecutionID != task.DeliveryID || record.Status != "success" || record.Continue {
			t.Fatal("completed delivery still requires action or lost its original record", record)
		}
	}
}

func TestExplicitCrossApplicationPrerequisiteOrder(t *testing.T) {
	scope := &DeliveryScope{Changes: []Change{{ID: 80, Kind: "code", Service: "housing", Prerequisites: []ChangePrerequisite{{ChangeID: 78}}}, {ID: 78, Kind: "code", Service: "platform"}}}
	nodes, err := orderChangeNodes([]DeliveryNode{{ID: "ship", Kind: "deploy", Name: "发布"}, {ID: "verify", Kind: "verify", DependsOn: []string{"ship"}}}, scope, true)
	if err != nil || len(nodes) != 3 || nodes[0].Service != "platform" || nodes[1].Service != "housing" || !slices.Contains(nodes[2].DependsOn, nodes[0].ID) || !slices.Contains(nodes[2].DependsOn, nodes[1].ID) {
		t.Fatal("scope or gate was lost", nodes, err)
	}
	nodes[0], nodes[1] = nodes[1], nodes[0]
	if _, err := orderChangeNodes(nodes, scope, false); err == nil || !strings.Contains(err.Error(), fmt.Sprint(scope.Changes[0].ID)) {
		t.Fatal("reversed dependency accepted", err)
	}
}
