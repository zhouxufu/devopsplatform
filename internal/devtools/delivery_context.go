package devtools

import (
	"encoding/json"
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
	if raw := mapValue(run["delivery_context"]); raw != nil {
		var c deliverycontext.Context
		data, _ := json.Marshal(raw)
		if json.Unmarshal(data, &c) == nil && c.ProtocolVersion == deliverycontext.Version && c.State == stringArg(run, "status") && c.Environment == stringArg(mapValue(mapValue(run["plan"])["environment"]), "name") && c.PlanDigest == stringArg(run, "digest") {
			return &c
		}
		return &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, State: "uncertain", Decision: deliverycontext.DecisionForRunState("uncertain")}
	}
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
	decision := deliverycontext.DecisionForRunState(state)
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
			switch stringArg(step, "status") {
			case "uncertain", "needs_review", "timed_out":
				decision = deliverycontext.DecisionForRunState("uncertain")
			}
			if runID > 0 && stringArg(step, "node_id") != "" {
				refs = append(refs, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("delivery:%d/node:%s", runID, stringArg(step, "node_id")), Kind: "delivery_step", OperationID: fmt.Sprintf("%d/%s", runID, stringArg(step, "node_id")), Environment: stringArg(mapValue(plan["environment"]), "name"), State: stringArg(step, "status"), Digest: stringArg(run, "digest")})
			}
			if id := deliveryContextID(step, "release_id"); id > 0 {
				refs = append(refs, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("release:%d", id), Kind: "application_release", OperationID: fmt.Sprint(id), Environment: stringArg(mapValue(plan["environment"]), "name"), State: "referenced"})
			}
		}
	}
	evidenceRefs := make([]string, 0, len(refs))
	for _, ref := range refs {
		evidenceRefs = append(evidenceRefs, ref.Ref)
	}
	taskRef := fmt.Sprintf("delivery:%d", runID)
	if prep := deliveryContextID(plan, "preparation_run_id"); prep > 0 {
		taskRef = fmt.Sprintf("delivery:%d", prep)
	}
	decision.EvidenceRefs = evidenceRefs
	return &deliverycontext.Context{ProtocolVersion: "devops-delivery-context/v1", TaskRef: taskRef, PlanRevision: deliveryContextID(run, "revision"), PlanDigest: stringArg(run, "digest"), State: state, SourceType: stringArg(mapValue(plan["scope"]), "type"), Environment: stringArg(mapValue(plan["environment"]), "name"), WorkItemIDs: workIDs, ChangeIDs: changeIDs, Services: services, Decision: decision, Evidence: refs}
}

func actionContext(a PlatformAction) *deliverycontext.Context {
	c := &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, TaskRef: "action:" + a.ID, State: a.State, Environment: a.Query.Get("environment"), Decision: deliverycontext.DecisionForRunState("uncertain")}
	switch a.State {
	case "preview":
		c.Decision = deliverycontext.Decision{Decision: "requires_confirmation", NextAction: "confirm_platform_action"}
	case "success":
		c.Decision = deliverycontext.Decision{Decision: "accepted", NextAction: "inspect_original_receipt"}
	case "not_submitted":
		c.Decision = deliverycontext.Decision{Decision: "not_submitted", NextAction: a.Tool, Reason: "原请求已封存，按原指令重新预检"}
	case "stale", "failed", "superseded":
		c.Decision = deliverycontext.DecisionForRunState("blocked")
	}
	c.AddEvidence(deliverycontext.EvidenceRef{Ref: c.TaskRef, Kind: "platform_action", OperationID: a.ID, State: a.State})
	return c
}

func attachPreviewContext(a PlatformAction, out map[string]any) {
	c := actionContext(a)
	if raw := publicationDeliveryContext(a.Preview); raw != nil && (a.Tool == "deploy_service" || a.Tool == "publish_delivery" || a.Tool == "create_delivery_run") {
		data, _ := json.Marshal(raw)
		var plan deliverycontext.Context
		if json.Unmarshal(data, &plan) == nil && plan.ProtocolVersion == deliverycontext.Version {
			c = &plan
		}
	}
	difference := mapValue(a.Preview["difference"])
	if a.Tool == "advance_service_deployment" && a.State == "preview" {
		if id := stringArg(difference, "task_id"); id != "" {
			c.TaskRef = "service-deployment:" + id
			c.PlanRevision = deliveryContextID(difference, "revision")
			c.Link("preparation", "preparation", deliveryContextID(difference, "preparation_id"), "", stringArg(difference, "service"))
			c.Decide(deliverycontext.Decision{Decision: "requires_delta", NextAction: "confirm_platform_action"})
		}
	} else if delta := mapValue(difference["decision"]); delta != nil {
		data, _ := json.Marshal(delta)
		var d deliverycontext.Decision
		if json.Unmarshal(data, &d) == nil && d.Decision != "" {
			c.Decide(d)
		}
	}
	// This hint is derived locally for the exact stored action. Never inherit
	// it from the embedded platform plan or from a superseding difference.
	c.Decision.OnMatchingReleaseInstruction = ""
	if a.State == "preview" {
		if scope := releaseInstructionScope(a); scope != nil {
			out["release_instruction_scope"] = scope
			out["warning"] = releaseInstructionGuidance
			c.Decision.Decision = "allow"
			c.Decision.NextAction = "confirm_platform_action"
			c.Decision.OnMatchingReleaseInstruction = "submit_without_prompt"
		}
	}
	out["delivery_context"] = c
}

// Writes without a preview have no confirmation ID. Preserve their original
// result shape and never infer deployment success from an HTTP response.
func handoffEvidence(c *deliverycontext.Context, h map[string]any) {
	if id := deliveryContextID(h, "work_item_id"); id > 0 {
		c.WorkItemIDs = []int64{id}
		if c.TaskRef == "" {
			c.TaskRef = fmt.Sprintf("work-item:%d", id)
		}
	}
	id, revision := deliveryContextID(h, "id"), deliveryContextID(h, "revision")
	if id > 0 && revision > 0 {
		c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("handoff:%d/v%d", id, revision), Kind: "api_handoff", State: "recorded"})
	}
}
func attachWriteReceipt(tool string, out map[string]any) {
	if out == nil || out["delivery_context"] != nil || out["confirmation_id"] != nil || out["isError"] == true || out["error"] != nil {
		return
	}
	state := stringArg(out, "state")
	if state == "" {
		state = stringArg(out, "status")
	}
	if state == "preview" {
		return
	}
	if tool == "sync_api_handoff" && (state == "empty" || state == "unchanged") {
		c := deliverycontext.Context{ProtocolVersion: deliverycontext.Version, SourceType: tool, State: state, Decision: deliverycontext.Decision{Decision: "complete", NextAction: "none"}}
		if state == "empty" {
			c.Decision = deliverycontext.Decision{Decision: "blocked", NextAction: "check_api_sources"}
		}
		handoffEvidence(&c, mapValue(out["handoff"]))
		out["delivery_context"] = mapValue(cloneJSON(c))
		return
	}
	d := deliverycontext.DecisionForRunState("uncertain")
	switch state {
	case "", "success", "saved", "accepted", "completed":
		if out["ok"] != false && out["success"] != false && out["outcome_unknown"] != true && out["receipt_unknown"] != true {
			d = deliverycontext.Decision{Decision: "accepted", NextAction: "inspect_original_receipt"}
			state = "accepted"
		}
	case "failed", "blocked", "rejected", "stale":
		d = deliverycontext.DecisionForRunState("blocked")
	}
	if state == "" {
		state = "uncertain"
	}
	c := deliverycontext.Context{ProtocolVersion: deliverycontext.Version, SourceType: tool, State: state, Decision: d}
	if id := deliveryContextID(out, "work_item_id"); id > 0 {
		c.WorkItemIDs = []int64{id}
		c.TaskRef = fmt.Sprintf("work-item:%d", id)
		if tool == "save_work_design" && deliveryContextID(out, "revision") > 0 {
			c.PlanRevision = deliveryContextID(out, "revision")
			c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("design:%d/v%d", id, c.PlanRevision), Kind: "design", State: state})
		}
	}
	out["delivery_context"] = mapValue(cloneJSON(c))
}

func attachActionContext(t *AccessToken, a PlatformAction, out map[string]any) {
	if a.State == "preview" {
		attachPreviewContext(a, out)
		return
	}
	out["delivery_context"] = actionContext(a)
	if a.State != "success" {
		return
	}
	result := mapValue(a.Result)
	if a.Tool == "sync_api_handoff" {
		c := actionContext(a)
		handoffEvidence(c, result)
		out["delivery_context"] = c
		return
	}
	if a.Tool == "create_work_loop" || a.Tool == "reauthorize_work_loop" {
		raw := mapValue(result["delivery_context"])
		if id := stringArg(result, "id"); id != "" && raw["protocol_version"] == deliverycontext.Version && raw["task_ref"] == "work-loop:"+id && raw["state"] == result["state"] {
			out["delivery_context"] = raw
		}
		return
	}
	if a.Path == "/api/service-deployments" || a.Tool == "advance_service_deployment" {
		// Never edit the stored grant or cache a previous reader's visibility.
		task := mapValue(cloneJSON(result))
		if stringArg(task, "id") == "" {
			return
		}
		attachServiceDeploymentContext(t, task)
		out["result"] = task
		out["delivery_context"] = task["delivery_context"]
	} else if deliveryContextID(result, "id") > 0 && mapValue(result["plan"]) != nil && (a.Tool == "publish_delivery" || a.Tool == "create_delivery_run" || a.Tool == "advance_delivery" || a.Tool == "retry_delivery_deployment" || a.Tool == "record_delivery_manual_step" || a.Tool == "confirm_delivery_scope") {
		out["delivery_context"] = deliveryContextFromRun(result)
	}
}
