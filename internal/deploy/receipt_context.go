package deploy

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"logplatform/pkg/deliverycontext"
)

// Render from the frozen scope and durable child receipts. Never save the read model into the plan.
func runContext(run *DeliveryRun) *deliverycontext.Context {
	if run.ID <= 0 {
		return nil
	}
	plan := &run.Plan
	c := &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, TaskRef: fmt.Sprintf("delivery:%d", run.ID), State: run.Status, PlanDigest: run.Digest, PlanRevision: run.Revision, Environment: plan.Environment.Name, Decision: deliverycontext.DecisionForRunState(run.Status)}
	if scope := plan.Scope; scope != nil {
		c.SourceType = scope.Type
		for _, w := range scope.WorkItems {
			c.WorkItemIDs = append(c.WorkItemIDs, w.ID)
		}
		for _, ch := range scope.Changes {
			c.ChangeIDs = append(c.ChangeIDs, ch.ID)
			if ch.Service != "" {
				c.Services = append(c.Services, ch.Service)
			}
		}
	}
	for _, app := range plan.Services {
		c.Services = append(c.Services, app.Service)
	}
	sort.Strings(c.Services)
	c.Services = slices.Compact(c.Services)
	c.Link("delivery", "delivery_run", run.ID, run.Status, "")
	for _, ref := range designReferences(plan) {
		c.AddEvidence(ref)
	}
	if id := plan.PreparationRunID; id > 0 {
		c.TaskRef = fmt.Sprintf("delivery:%d", id)
		c.Link("preparation", "preparation", id, "", "")
	}
	if plan.PreparationRequest != nil && run.Status == "success" {
		c.Decide(deliverycontext.Decision{Decision: "prepared", NextAction: "inspect_original_receipt"})
	}
	for _, step := range run.Steps {
		if step.Status == "uncertain" || step.Status == "timed_out" || step.Status == "needs_review" {
			c.Decide(deliverycontext.DecisionForRunState("uncertain"))
		}
		if step.SupersededBy != "" {
			c.Decide(deliverycontext.Decision{Decision: "blocked", NextAction: "get_service_deployment", Reason: "原失败发布已由新任务接替，跟踪任务 " + step.SupersededBy})
		}
		if step.SupersededBy == "" && step.Kind == "deploy" && step.Status == "failed" && step.ReleaseID > 0 && step.ManualRecovery == nil && c.Decision.Decision != "uncertain" && (run.Status == "failed" || run.Status == "running") {
			c.Decide(deliverycontext.Decision{Decision: "blocked", NextAction: "get_release_diagnostics", Reason: fmt.Sprintf("应用 %s 的发布单 #%d 失败，请核对原实例回执，不能普通推进或重放已完成步骤", step.Service, step.ReleaseID)})
		}
		key := fmt.Sprintf("delivery:%d/node:%s", run.ID, step.NodeID)
		if step.Service != "" {
			key += "/service:" + step.Service
		}
		status := step.Status
		if step.ManualRecovery != nil {
			status = "manual_done"
		}
		if step.NodeID != "" {
			evidence := deliverycontext.EvidenceRef{Ref: key, Kind: "delivery_step", State: status, Service: step.Service, RecordedAt: step.EndedAt}
			if receipt := step.TechnicalReceipt; receipt != nil {
				evidence.Source = receipt.Kind
				evidence.Summary = fmt.Sprintf("技术核验 #%d", receipt.ChangeID)
				if receipt.Kind == "sql_schema" {
					evidence.Summary += " · " + receipt.Ref
				}
			}
			c.AddEvidence(evidence)
		}
		for i, id := range append(slices.Clone(step.PreviousReleaseIDs), step.ReleaseID) {
			if id > 0 {
				c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("release:%d", id), Kind: "application_release", OperationID: fmt.Sprint(id), Service: step.Service, Attempt: int64(i + 1)})
			}
		}
		for _, report := range step.APIReports {
			c.Link("api-test", "api_test_run", report.RunID, "", report.Service)
		}
	}
	return c
}

func grantContext(g *ServiceDeploymentGrant) *deliverycontext.Context {
	c := &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, State: "preview", PlanDigest: g.Digest, Environment: g.Spec.Environment, Decision: deliverycontext.Decision{Decision: "allow", NextAction: "confirm_platform_action"}}
	if g.Spec.Service != "" {
		c.Services = []string{g.Spec.Service}
	}
	if g.Spec.ChangeID > 0 {
		c.ChangeIDs = []int64{g.Spec.ChangeID}
	}
	if ch := g.Change; ch != nil {
		c.SourceType = ch.Request.SourceType
		c.WorkItemIDs = ch.Request.WorkItemIDs
		if b := ch.Batch; b != nil {
			c.ChangeIDs = nil
			c.Services = nil
			for _, v := range b.Changes {
				c.ChangeIDs = append(c.ChangeIDs, v.ID)
			}
			for _, app := range b.Applications {
				c.Services = append(c.Services, app.Service)
			}
		}
	}
	return c
}

func (s *Store) deploymentContext(r *deploymentReceipt) *deliverycontext.Context {
	t := r.ServiceDeployment
	c := grantContext(&t.Grant)
	c.TaskRef = "service-deployment:" + t.ID
	c.State, c.Attempt, c.PlanRevision = t.State, t.Attempt, t.Revision
	unknown := t.ReceiptUnknown || t.LeaseUntil > 0 && t.LeaseUntil <= time.Now().Unix() || t.State == "blocked" && (t.Stage == "release_dispatching" || t.Stage == "build_dispatching")
	c.Decision = deliverycontext.ServiceDecision(t.State, t.Stage, unknown)
	unknown = unknown || c.Decision.Decision == "uncertain"
	c.AddEvidence(deliverycontext.EvidenceRef{Ref: c.TaskRef, Kind: "service_deployment", OperationID: t.ID, State: t.State, Digest: c.PlanDigest, RecordedAt: t.UpdatedAt})
	for _, id := range []int64{t.PreparationID, t.DeliveryID} {
		if id <= 0 {
			continue
		}
		run := s.deliveryRunLedger(id)
		prep := id == t.PreparationID
		if run == nil || run.Owner != t.Owner || run.Plan.Environment.Name != c.Environment || prep != (run.Plan.PreparationRequest != nil) || !prep && run.Plan.PreparationRunID != t.PreparationID {
			unknown = true
			continue
		}
		if prep {
			c.Link("preparation", "preparation", id, run.Status, "")
		} else {
			c.Link("delivery", "delivery_run", id, run.Status, "")
			if t.State == "running" && t.LeaseUntil == 0 && c.Decision.NextAction == "get_service_deployment" {
				if st := s.pendingRecord(run); st != nil {
					n := nodeByID(run.Plan.Nodes, st.NodeID)
					if n == nil {
						unknown = true
					} else {
						record := &pendingChangeRecord{RunID: run.ID, Revision: run.Revision, NodeID: st.NodeID, Name: st.Name, ChangeIDs: n.ChangeIDs}
						check, _ := currentCheck(t, run, st)
						switch {
						case check != nil && check.Kind == "external_readback" && t.Stage == "delivery" && t.Authority == "mcp":
							record.Check = check
							r.PendingRecord = record
							c.Decide(deliverycontext.Decision{Decision: "in_progress", NextAction: "collect_readback", Reason: "核对原目标。仅完整匹配时登记外部只读结果，缺项或风险需人工判断"})
						case s.schemaReceipt(t, run, st) == nil:
							r.PendingRecord = record
							c.Decide(deliverycontext.Decision{Decision: "in_progress", NextAction: "wait_for_human", Reason: "等待处理当前人工记录：" + st.Name})
						}
					}
				}
			}
		}
		child := runContext(run)
		if child.Decision.NextAction == "get_release_diagnostics" && t.State == "running" {
			c.Decide(child.Decision)
		}
		if child.Decision.Decision == "uncertain" {
			unknown = true
		}
		if run.Status == "waiting_confirmation" && t.State == "running" {
			c.Decide(deliverycontext.DecisionForServiceDeploymentState("waiting_confirmation"))
		}
		if run.Status == "pending_approval" && t.State == "running" {
			c.Decide(child.Decision)
		}
		for _, e := range child.Evidence {
			if e.Kind == "api_test_run" || e.Kind == "delivery_step" || e.Kind == "application_release" {
				c.AddEvidence(e)
			}
		}
	}
	if t.CodeID != "" {
		p := s.CodePreparation(t.CodeID)
		if p == nil || p.Owner != t.Owner || p.PreparationRunID != t.PreparationID || p.Request.Environment != c.Environment {
			unknown = true
		} else {
			c.AddEvidence(deliverycontext.EvidenceRef{Ref: "code-preparation:" + p.ID, Kind: "code_preparation", OperationID: p.ID, State: p.State})
			if p.State == "uncertain" {
				unknown = true
			}
			for _, b := range p.Builds {
				for i, id := range append(slices.Clone(b.PreviousRunIDs), b.RunID) {
					if id <= 0 {
						continue
					}
					attempt := b
					attempt.RunID = id
					attempt.PreviousRunIDs = b.PreviousRunIDs[:i]
					if run := s.preparationBuildAttempt(p, &attempt); run != nil {
						c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("build:%d", id), Kind: "build", OperationID: fmt.Sprint(id), Service: b.Service, State: run.Status, Attempt: int64(i + 1)})
					} else {
						unknown = true
					}
				}
			}
		}
	} else if t.RunID > 0 {
		run := s.GetRun(t.RunID)
		if run != nil && run.Actor == t.Owner && run.Service == t.Grant.Spec.Service && run.Trigger == c.TaskRef && run.Branch == t.Grant.Commit {
			c.Link("build", "build", run.ID, run.Status, run.Service)
		} else {
			unknown = true
		}
	}
	for _, svc := range c.Services {
		id, artifact := t.ReleaseID, t.ArtifactID
		if t.Grant.Change != nil && t.Grant.Change.Batch != nil {
			id, artifact = t.Releases[svc], t.Artifacts[svc]
		}
		if id <= 0 {
			continue
		}
		order := s.GetReleaseOrder(id)
		if order == nil || order.Environment != c.Environment || order.Actor != t.Owner || order.Service != svc || order.ArtifactID != artifact {
			unknown = true
			continue
		}
		c.Link("release", "application_release", id, order.Status, svc)
		d := deliverycontext.DecisionForServiceDeploymentState(order.Status)
		if d.Decision == "uncertain" {
			unknown = true
		}
		if t.State == "running" && (d.Decision == "requires_approval" || d.NextAction == "wait_for_human" || d.Decision == "blocked") {
			c.Decide(d)
		}
	}
	if r.Recovery != nil {
		c.Link("release", "recovery_release", r.Recovery.ReleaseID, "success", t.Grant.Spec.Service)
		c.Decision.Reason = "后续发布已覆盖原目标，保留原异常记录"
	}
	if unknown {
		c.Decide(deliverycontext.DecisionForRunState("uncertain"))
	}
	return c
}
