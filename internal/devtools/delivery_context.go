package devtools

import (
	"fmt"
	"logplatform/pkg/deliverycontext"
	"strconv"
)

func deliveryContextID(value map[string]any, key string) int64 {
	if id := intArg(value, key, 0); id > 0 {
		return id
	}
	id, _ := strconv.ParseInt(stringArg(value, key), 10, 64)
	return id
}

func deliveryContextFromRun(run map[string]any) *deliverycontext.Context {
	plan := mapValue(run["plan"])
	workIDs, changeIDs, services := []int64{}, []int64{}, []string{}
	if scope := mapValue(plan["scope"]); scope != nil {
		if rows, ok := scope["work_items"].([]any); ok {
			for _, row := range rows {
				if id := deliveryContextID(mapValue(row), "id"); id > 0 {
					workIDs = append(workIDs, id)
				}
			}
		}
		if rows, ok := scope["changes"].([]any); ok {
			for _, row := range rows {
				item := mapValue(row)
				if id := deliveryContextID(item, "id"); id > 0 {
					changeIDs = append(changeIDs, id)
				}
				if service := stringArg(item, "service"); service != "" {
					services = append(services, service)
				}
			}
		}
	}
	state := stringArg(run, "status")
	decision, next := "allow", "get_delivery_run"
	if state == "pending_approval" {
		decision, next = "requires_approval", "wait_for_approval"
	} else if state == "failed" || state == "blocked" {
		decision, next = "blocked", "inspect_original_receipt"
	} else if state == "uncertain" {
		decision, next = "uncertain", "read_original_receipt"
	} else if state == "success" {
		decision, next = "complete", "none"
	}
	refs := []deliverycontext.EvidenceRef{}
	runID := deliveryContextID(run, "id")
	if runID > 0 {
		refs = append(refs, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("delivery:%d", runID), Kind: "delivery_run", OperationID: fmt.Sprint(runID), State: state})
	}
	if prep := deliveryContextID(plan, "preparation_run_id"); prep > 0 {
		refs = append(refs, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("preparation:%d", prep), Kind: "preparation", OperationID: fmt.Sprint(prep), State: "referenced"})
	}
	if rows, ok := run["steps"].([]any); ok {
		for _, raw := range rows {
			step := mapValue(raw)
			ref := stringArg(step, "evidence_ref")
			if ref == "" {
				if id := deliveryContextID(step, "release_id"); id > 0 {
					ref = fmt.Sprintf("release:%d", id)
				}
			}
			if ref != "" {
				refs = append(refs, deliverycontext.EvidenceRef{Ref: ref, Kind: stringArg(step, "kind"), OperationID: ref, Environment: stringArg(mapValue(plan["environment"]), "name"), State: stringArg(step, "status")})
			}
		}
	}
	evidenceRefs := make([]string, 0, len(refs))
	for _, ref := range refs {
		evidenceRefs = append(evidenceRefs, ref.Ref)
	}
	return &deliverycontext.Context{ProtocolVersion: "devops-delivery-context/v1", TaskRef: fmt.Sprintf("delivery:%d", runID), PlanRevision: deliveryContextID(run, "revision"), PlanDigest: stringArg(run, "digest"), State: state, SourceType: stringArg(mapValue(plan["scope"]), "type"), Environment: stringArg(mapValue(plan["environment"]), "name"), WorkItemIDs: workIDs, ChangeIDs: changeIDs, Services: services, Decision: deliverycontext.Decision{Decision: decision, NextAction: next, EvidenceRefs: evidenceRefs}, Evidence: refs}
}
