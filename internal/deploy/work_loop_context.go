package deploy

import (
	"fmt"
	"logplatform/pkg/deliverycontext"
)

// Produce an API view only. The stored task and its CAS bytes retain the original format.
type loopReceipt struct {
	*WorkLoop
	Context *deliverycontext.Context `json:"delivery_context"`
}

func workLoopReceipt(t *WorkLoop) loopReceipt {
	spec := t.Grant.Spec
	c := &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, TaskRef: "work-loop:" + t.ID, PlanRevision: t.Revision, PlanDigest: t.Grant.Digest, State: t.State, SourceType: "work_items", WorkItemIDs: []int64{spec.WorkItemID}, Services: spec.Applications, Environment: spec.Environment}
	c.AddEvidence(deliverycontext.EvidenceRef{Ref: c.TaskRef, Kind: "work_loop", State: t.State, RecordedAt: t.UpdatedAt})
	if len(t.Iterations) > 0 {
		it := t.current()
		c.Attempt = int64(it.Number)
		c.ChangeIDs = it.ChangeIDs
		if it.DesignRevision > 0 {
			c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("design:%d/v%d", spec.WorkItemID, it.DesignRevision), Kind: "design", State: "frozen"})
		}
		c.Link("preparation", "preparation", it.PreparationID, "", "")
		c.Link("delivery", "delivery_run", it.DeliveryID, "", "")
		for _, report := range it.Reports {
			c.Link("api-test", "api_test_run", report.RunID, "", report.Service)
		}
	}
	if len(c.ChangeIDs) == 0 && t.DraftReceipt != nil {
		c.ChangeIDs = t.DraftReceipt.ChangeIDs
	}
	for _, id := range c.ChangeIDs {
		c.Link("change", "change", id, "", "")
	}
	d := deliverycontext.DecisionForRunState("uncertain")
	switch {
	case t.Intent != nil && t.Intent.State == "dispatching":
		d.Reason = "上次派发结果待核对，请读取原任务"
		c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("%s/iteration:%d/intent:%s", c.TaskRef, c.Attempt, t.Intent.Name), Kind: "dispatch", State: "uncertain", Attempt: c.Attempt})
	case t.Revoked || t.Paused || t.State == "blocked" || t.State == "canceled":
		d = deliverycontext.DecisionForRunState("blocked")
	case t.State == "developing":
		d = deliverycontext.Decision{Decision: "in_progress", NextAction: "inspect_changes"}
	case t.State == "running":
		d = deliverycontext.Decision{Decision: "in_progress", NextAction: "get_work_loop"}
	case t.State == "awaiting_acceptance" || t.State == "waiting_human":
		d = deliverycontext.Decision{Decision: "in_progress", NextAction: "wait_for_human"}
	case t.State == "completed":
		d = deliverycontext.DecisionForRunState(t.State)
	}
	c.Decide(d)
	return loopReceipt{t, c}
}
