package deploy

import (
	"fmt"
	"logplatform/pkg/deliverycontext"
	"sort"
)

const deliveryContextProtocol = "devops-delivery-context/v1"

func deliveryContextFor(req DeliveryRequest, plan *DeliveryPlan) *deliverycontext.Context {
	changeIDs := []int64{}
	workItemIDs := []int64{}
	serviceSet := map[string]bool{}
	if plan.Scope != nil {
		for _, change := range plan.Scope.Changes {
			changeIDs = append(changeIDs, change.ID)
			if change.Service != "" {
				serviceSet[change.Service] = true
			}
		}
		for _, item := range plan.Scope.WorkItems {
			workItemIDs = append(workItemIDs, item.ID)
		}
	}
	services := make([]string, 0, len(serviceSet))
	for service := range serviceSet {
		services = append(services, service)
	}
	sort.Slice(changeIDs, func(i, j int) bool { return changeIDs[i] < changeIDs[j] })
	sort.Slice(workItemIDs, func(i, j int) bool { return workItemIDs[i] < workItemIDs[j] })
	sort.Strings(services)
	state, decision, nextAction := "preview", "allow", "confirm_platform_action"
	reason := "冻结计划通过基础校验，执行仍受当前授权和审批规则约束"
	if len(plan.Blockers) > 0 {
		state, decision, nextAction, reason = "blocked", "blocked", "resolve_blockers", plan.Blockers[0]
	} else if plan.Environment.Protected || plan.Environment.Purpose == "production" {
		decision, nextAction, reason = "requires_approval", "wait_for_approval", "受保护环境保留平台审批与人工启动控制"
	}
	evidence := []deliverycontext.EvidenceRef{}
	if plan.PreparationRunID > 0 {
		evidence = append(evidence, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("preparation:%d", plan.PreparationRunID), Kind: "preparation", Environment: plan.Environment.Name, State: "referenced", Summary: "沿用显式准备单关联"})
	}
	if plan.CodePreparationID != "" {
		evidence = append(evidence, deliverycontext.EvidenceRef{Ref: "code-preparation:" + plan.CodePreparationID, Kind: "code_preparation", Environment: plan.Environment.Name, State: "referenced", OperationID: plan.CodePreparationID})
	}
	evidence = append(evidence, designReferences(plan)...)
	refs := make([]string, 0, len(evidence))
	for _, item := range evidence {
		refs = append(refs, item.Ref)
	}
	taskRef := ""
	if plan.PreparationRunID > 0 {
		taskRef = fmt.Sprintf("delivery:%d", plan.PreparationRunID)
	}
	return &deliverycontext.Context{ProtocolVersion: deliveryContextProtocol, TaskRef: taskRef, PlanDigest: plan.RequestDigest, State: state, SourceType: req.SourceType, Environment: plan.Environment.Name, WorkItemIDs: workItemIDs, ChangeIDs: changeIDs, Services: services, Decision: deliverycontext.Decision{Decision: decision, NextAction: nextAction, Reason: reason, EvidenceRefs: refs}, Evidence: evidence}
}
