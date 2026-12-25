package deploy

import (
	"testing"
)

func TestDeliveryContextDecisionAndEvidence(t *testing.T) {
	plan := &DeliveryPlan{RequestDigest: "digest", Environment: Environment{Name: "test", Purpose: "test"}, Blockers: []string{"SQL 需要审核人"}, PreparationRunID: 33, Scope: &DeliveryScope{Changes: []Change{{ID: 78, Service: "orders"}}, WorkItems: []WorkItem{{ID: 28}}}}
	context := deliveryContextFor(DeliveryRequest{SourceType: "work_items"}, plan)
	if context.ProtocolVersion != "devops-delivery-context/v1" || context.TaskRef != "delivery:33" || context.State != "blocked" || context.Decision.Decision != "blocked" || context.Decision.NextAction != "resolve_blockers" {
		t.Fatalf("unexpected context: %+v", context)
	}
	if len(context.ChangeIDs) != 1 || context.ChangeIDs[0] != 78 || len(context.Evidence) != 1 || context.Evidence[0].Ref != "preparation:33" {
		t.Fatalf("missing scope or evidence: %+v", context)
	}
	if len(context.Decision.ChangedIDs) != 0 {
		t.Fatalf("a first plan without a difference baseline must not fabricate changed IDs: %+v", context.Decision)
	}
}

func TestDeliveryContextProtectedEnvironmentRequiresApproval(t *testing.T) {
	plan := &DeliveryPlan{Environment: Environment{Name: "prod", Purpose: "production", Protected: true}}
	context := deliveryContextFor(DeliveryRequest{}, plan)
	if context.Decision.Decision != "requires_approval" || context.Decision.NextAction != "wait_for_approval" {
		t.Fatalf("unexpected protected decision: %+v", context.Decision)
	}
}
