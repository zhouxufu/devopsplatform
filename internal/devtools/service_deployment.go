package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"logplatform/pkg/deliverycontext"
)

func serviceDeploymentTools() []Tool {
	str := func(d string) any { return map[string]any{"type": "string", "minLength": 1, "description": d} }
	props := map[string]any{"service": str("应用稳定标识"), "environment": str("明确开发/测试环境"), "mode": map[string]any{"type": "string", "enum": []string{"auto", "build", "artifact", "change"}}, "branch": str("build 可选分支；默认环境公共目标分支。需求源合并使用已有工作项跟进任务"), "artifact_id": map[string]any{"type": "integer", "minimum": 1}, "reason": str("本次部署目的")}
	props["change_id"] = map[string]any{"type": "integer", "minimum": 1, "description": "本次要部署的代码变更编号。平台核对目标环境已发布的跨应用前置代码，命中时由 prerequisite_receipts 返回原回执，只执行本项。"}
	props["preparation_id"] = map[string]any{"type": "integer", "minimum": 1, "description": "已有准备单时传原编号，接续该单"}
	return []Tool{
		{Name: "deploy_service", Title: "部署指定服务", Description: "发开发、发测试即本次发布授权，匹配后不弹窗。单服务制品、分支或单条代码变更的完整发布。多项用 publish_delivery 保留整批编号。按原发布指令核对应用、非受保护开发/测试环境、冻结提交或制品与部署目标；匹配 release_instruction_scope 后调用 confirm_platform_action，直接跟踪原任务，无需再次询问。本人单条代码草稿（含关联工作项）可按 change_id 随发布就绪。已有工作项授权继续 work_loop。重试先按 task_id 或 change_id 查原任务及 next_action。", Scope: "delivery:execute", InputSchema: objectSchema(props, "service", "environment"), Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false}},
		{Name: "get_service_deployment", Title: "查询原服务部署任务", Description: "按任务或变更编号读取原发布回执。失败应用按 next_action 预检原单。已要求发布新提交时沿用原变更重新预览，replaces_failed_publication 随同一次授权接替旧失败单，不另行确认或登录。按 poll_after_seconds 间隔跟踪同一任务，不并行轮询子单。pending_record 返回当前节点，collect_readback 只收集只读证据，wait_for_human 等待人工。有 recovery 时引用后续成功单，不重试原失败。失败时直接调用 diagnostics 指向的只读工具，按原构建日志或目标实例回执说明具体原因。原准备单读取 Git 分支失败时可对比当前基线。", Scope: "delivery:read", InputSchema: objectSchema(map[string]any{"task_id": str("原任务ID"), "service": str("按变更找回时的应用"), "environment": str("按变更找回时的环境"), "change_id": map[string]any{"type": "integer", "minimum": 1}, "preview_preparation_retry": map[string]any{"type": "boolean", "description": "只读对比原准备单和当前分支，不恢复任务"}}), Annotations: readonly("查询原服务部署任务")},
		{Name: "advance_service_deployment", Title: "继续已授权服务部署", Description: "按原冻结授权推进。只读分支准备失败时使用原任务的 retry_preparation_digest，目标提交变化时核对差异。失败构建在原代码任务重试后，若用户已要求发布且原任务返回 can_continue_after_build_retry，按 next_action 继续原发布。仅要求构建时止于构建回执。未知写入先核对回执。", Scope: "delivery:execute", InputSchema: objectSchema(map[string]any{"task_id": str("原任务ID"), "revision": map[string]any{"type": "integer", "minimum": 1}, "retry_preparation_digest": str("原任务返回的可恢复发布摘要，仅用于明确重试")}, "task_id", "revision"), Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false}},
	}
}
func serviceDeploymentAccess(t *AccessToken, spec map[string]any, write bool) error {
	if !t.verified || t.Owner == "" || t.Owner == "local" {
		return fmt.Errorf("需要本人已验证的平台Key")
	}
	if spec["delivery"] != nil && stringArg(spec, "service") == "" {
		if e := globalWorkScope(t); e != nil {
			return e
		}
	}
	if e := t.Allows(stringArg(spec, "service"), stringArg(spec, "environment")); e != nil {
		return e
	}
	scopes := []string{"delivery:read"}
	if write {
		scopes = append(scopes, "delivery:execute")
		if stringArg(spec, "mode") == "change" {
			scopes = append(scopes, "changes:read", "delivery:write", "delivery:prepare")
		}
		if stringArg(spec, "mode") == "build" || stringArg(spec, "mode") == "change" {
			scopes = append(scopes, "builds:trigger", "builds:read")
		}
	}
	for _, scope := range scopes {
		if !t.HasScope(scope) {
			return fmt.Errorf("缺少 %s 权限；部署任务不扩大Key权限", scope)
		}
	}
	return nil
}
func checkPublicationApps(t *AccessToken, grant map[string]any) error {
	apps, _ := mapValue(mapValue(grant["change"])["publication_scope"])["applications"].([]any)
	for _, raw := range apps {
		if err := t.Allows(stringArg(mapValue(raw), "service"), stringArg(mapValue(grant["spec"]), "environment")); err != nil {
			return err
		}
	}
	return nil
}
func deploymentGrantAccess(t *AccessToken, grant map[string]any) error {
	if err := checkPublicationApps(t, grant); err != nil {
		return err
	}
	if err := publicationReadinessAccess(t, mapValue(grant["change"])); err != nil {
		return err
	}
	return serviceDeploymentAccess(t, mapValue(grant["spec"]), true)
}

func publicationReadinessAccess(t *AccessToken, plan map[string]any) error {
	if (stringArg(plan, "mark_ready_draft_digest") != "" || len(mapValue(plan["mark_ready_on_confirm"])) > 0) && !t.HasScope("changes:write") {
		return fmt.Errorf("发布时校验并就绪本人草稿需要 changes:write 权限")
	}
	return nil
}
func (s *ToolService) prepareServiceDeployment(ctx context.Context, t *AccessToken, args map[string]any, a *PlatformAction) error {
	if e := serviceDeploymentAccess(t, args, true); e != nil {
		return e
	}
	v, e := s.platformRequest(ctx, t, "POST", "/api/service-deployments/preview", nil, args)
	if e != nil {
		return e
	}
	grant := mapValue(v)
	spec := mapValue(grant["spec"])
	if err := deploymentGrantAccess(t, grant); err != nil {
		return err
	}
	serviceMatches := stringArg(spec, "service") == stringArg(args, "service")
	if !serviceMatches && stringArg(grant, "original_task_id") != "" && stringArg(args, "service") == "" {
		req := mapValue(args["delivery"])
		ids, _ := req["source_change_ids"].([]any)
		serviceMatches = stringArg(req, "source_type") == "changes" && len(ids) == 1 && fmt.Sprint(ids[0]) == fmt.Sprint(spec["change_id"])
	}
	if !serviceMatches || stringArg(spec, "environment") != stringArg(args, "environment") || stringArg(grant, "digest") == "" {
		return fmt.Errorf("预览目标身份或摘要不完整")
	}
	a.Path = "/api/service-deployments"
	a.Query = url.Values{"service": {stringArg(spec, "service")}, "environment": {stringArg(spec, "environment")}}
	a.Body = map[string]any{"id": a.ID, "spec": spec, "expected_digest": grant["digest"]}
	a.Preview = grant
	a.Baseline = fingerprint(grant["digest"])
	return nil
}
func (s *ToolService) findChangeDeployment(ctx context.Context, t *AccessToken, args map[string]any) (map[string]any, error) {
	service, env, id := stringArg(args, "service"), stringArg(args, "environment"), intArg(args, "change_id", 0)
	if service == "" || env == "" || id <= 0 {
		return nil, fmt.Errorf("按变更查找需要应用、环境和变更编号")
	}
	if err := serviceDeploymentAccess(t, args, false); err != nil {
		return nil, err
	}
	if !t.HasScope("changes:read") {
		return nil, fmt.Errorf("缺少 changes:read 权限")
	}
	v, err := s.platformRequest(ctx, t, "GET", "/api/service-deployments/by-change", url.Values{"service": {service}, "environment": {env}, "change_id": {strconv.FormatInt(id, 10)}}, nil)
	if err != nil {
		return nil, err
	}
	task := mapValue(v)
	if err = checkPublicationApps(t, mapValue(task["grant"])); err != nil {
		return nil, err
	}
	if owner := stringArg(task, "owner"); owner != "" && owner != t.Owner {
		return nil, fmt.Errorf("原任务归属不匹配")
	}
	return attachServiceDeploymentContext(t, task), nil
}

func withPreparationRetry(task map[string]any) map[string]any {
	if digest := stringArg(task, "retry_preparation_digest"); digest != "" {
		task["next_action"] = map[string]any{"tool": "advance_service_deployment", "requires": "explicit_retry_instruction", "arguments": map[string]any{"task_id": task["id"], "revision": task["revision"], "retry_preparation_digest": digest}}
	}
	return task
}

func serviceDeploymentContext(task map[string]any) *deliverycontext.Context {
	id := stringArg(task, "id")
	state := stringArg(task, "state")
	grant := mapValue(task["grant"])
	spec := mapValue(grant["spec"])
	context := &deliverycontext.Context{
		ProtocolVersion: deliverycontext.Version,
		TaskRef:         "service-deployment:" + id,
		PlanRevision:    deliveryContextID(task, "revision"),
		PlanDigest:      stringArg(grant, "digest"),
		State:           state,
		Environment:     stringArg(spec, "environment"),
		Services:        []string{},
		Evidence:        []deliverycontext.EvidenceRef{},
	}
	if service := stringArg(spec, "service"); service != "" {
		context.Services = append(context.Services, service)
	}
	context.Decision = deliverycontext.ServiceDecision(state, stringArg(task, "stage"), task["receipt_unknown"] == true)
	context.Attempt = deliveryContextID(task, "attempt")
	context.AddEvidence(deliverycontext.EvidenceRef{Ref: context.TaskRef, Kind: "service_deployment", OperationID: id, State: state, Digest: context.PlanDigest})
	context.Link("preparation", "preparation", deliveryContextID(task, "preparation_id"), stringArg(task, "preparation_state"), "")
	context.Link("delivery", "delivery_run", deliveryContextID(task, "delivery_id"), stringArg(task, "delivery_state"), "")
	build := deliveryContextID(task, "run_id")
	context.Link("build", "build", build, stringArg(task, "build_state"), "")
	if failed := deliveryContextID(task, "failed_build_id"); failed != build {
		context.Link("build", "build", failed, stringArg(task, "failed_build_state"), "")
	}
	context.Link("release", "application_release", deliveryContextID(task, "release_id"), stringArg(task, "release_state"), "")
	context.Link("release", "recovery_release", deliveryContextID(mapValue(task["recovery"]), "release_id"), "success", "")
	return context
}

// Prefer the platform projection. Legacy replies carry only references.
func attachServiceDeploymentContext(t *AccessToken, task map[string]any) map[string]any {
	id := stringArg(task, "id")
	if id == "" {
		return task
	}
	c := serviceDeploymentContext(task)
	if raw := task["delivery_context"]; raw != nil {
		var received deliverycontext.Context
		data, err := json.Marshal(raw)
		if err == nil && json.Unmarshal(data, &received) == nil && received.ProtocolVersion == deliverycontext.Version && received.TaskRef == c.TaskRef && received.State == c.State && received.PlanDigest == c.PlanDigest && received.PlanRevision == c.PlanRevision && received.Environment == c.Environment && received.Decision.Decision != "" {
			c = &received
		} else {
			c.Decide(deliverycontext.DecisionForRunState("uncertain"))
		}
	}
	evidence := c.Evidence
	c.Evidence = nil
	c.Decision.EvidenceRefs = nil
	for _, e := range evidence {
		if e.Environment != c.Environment || e.Service != "" && t.Allows(e.Service, c.Environment) != nil {
			continue
		}
		if (e.Kind == "recovery_release" || e.Kind == "application_release") && !t.HasScope("releases:read") || e.Kind == "build" && !t.HasScope("builds:read") || e.Kind == "api_test_run" && !t.HasScope("apitests:read") {
			continue
		}
		c.AddEvidence(e)
	}
	task["delivery_context"] = c
	if c.Decision.NextAction != "collect_readback" && c.Decision.NextAction != "wait_for_human" {
		delete(task, "pending_record")
	}
	if c.Decision.NextAction != "get_service_deployment" {
		delete(task, "poll_after_seconds")
	}
	if task["recovery"] != nil || c.Decision.Decision == "uncertain" || !t.HasScope("delivery:execute") {
		delete(task, "pending_record")
		delete(task, "next_action")
		delete(task, "retry_preparation_digest")
		delete(task, "can_continue_after_build_retry")
		if task["recovery"] != nil && !t.HasScope("releases:read") {
			task["recovery"] = map[string]any{"covered": true}
		}
	} else if c.Decision.Decision == "blocked" {
		withPreparationRetry(task)
	}
	return task
}

func (s *ToolService) callServiceDeployment(ctx context.Context, t *AccessToken, name string, args map[string]any) (any, error) {
	id := stringArg(args, "task_id")
	var task map[string]any
	if id == "" && name == "get_service_deployment" {
		var err error
		task, err = s.findChangeDeployment(ctx, t, args)
		if err != nil || len(task) == 0 {
			return task, err
		}
		id = stringArg(task, "id")
	} else {
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`).MatchString(id) {
			return nil, fmt.Errorf("任务ID无效")
		}
		value, err := s.platformRequest(ctx, t, "GET", "/api/service-deployments/"+id, nil, nil)
		if err != nil {
			return nil, err
		}
		task = mapValue(value)
	}
	if id == "" || stringArg(task, "id") != id {
		return nil, fmt.Errorf("原任务身份不匹配")
	}
	spec := mapValue(mapValue(task["grant"])["spec"])
	if stringArg(task, "owner") != t.Owner {
		return nil, fmt.Errorf("仅原授权人可查看任务")
	}
	if err := serviceDeploymentAccess(t, spec, name != "get_service_deployment"); err != nil {
		return nil, err
	}
	if err := checkPublicationApps(t, mapValue(task["grant"])); err != nil {
		return nil, err
	}
	attachServiceDeploymentContext(t, task)
	decision := task["delivery_context"].(*deliverycontext.Context).Decision
	if task["recovery"] != nil || decision.Decision == "uncertain" {
		if name != "get_service_deployment" {
			return nil, fmt.Errorf("请核对原部署回执")
		}
		return task, nil
	}
	if name == "get_service_deployment" {
		if task["failed_deployment"] == true && t.HasScope("delivery:execute") && t.HasScope("releases:read") && task["stage"] != "superseded" {
			args := map[string]any{"run_id": task["delivery_id"], "environment": spec["environment"], "release_id": task["release_id"]}
			task["next_action"] = map[string]any{"tool": "preview_delivery_deployment_retry", "arguments": args, "on_matching_release_instruction": "submit_without_prompt", "retry_tool": "retry_delivery_deployment", "guidance": "原提交先核实恢复依据再重试。已要求发布新提交时按原变更重新预览，平台在同一授权内接替已回滚或未派发的失败任务，无需网页登录。"}
		}
		if args["preview_preparation_retry"] == true && task["retry_preparation_digest"] != nil {
			review, err := s.preparationRetryReview(ctx, t, task, map[string]any{"revision": task["revision"], "retry_preparation_digest": task["retry_preparation_digest"]})
			if err != nil {
				return nil, err
			}
			task["preparation_retry_preview"] = review
		}
		if stringArg(task, "stage") == "waiting_conflict" && stringArg(task, "code_id") != "" {
			task["next_action"] = map[string]any{"tool": "get_code_conflict", "arguments": map[string]any{"publication_task_id": id, "preparation_id": task["code_id"], "environment": spec["environment"]}}
		}
		if decision.Decision == "blocked" && task["can_continue_after_build_retry"] == true {
			if t.HasScope("delivery:execute") {
				task["next_action"] = map[string]any{"tool": "advance_service_deployment", "requires": "existing_delivery_instruction", "arguments": map[string]any{"task_id": id, "revision": task["revision"]}}
			}
			return task, nil
		}
		state := stringArg(task, "state")
		if state == "failed" || state == "blocked" || state == "needs_review" || state == "rollback-failed" {
			service := stringArg(spec, "service")
			if failedService := stringArg(task, "failed_build_service"); failedService != "" {
				if err := t.Allows(failedService, stringArg(spec, "environment")); err != nil {
					return nil, err
				}
				service = failedService
			}
			releaseID, runID := deliveryContextID(task, "release_id"), deliveryContextID(task, "run_id")
			deliveryID := deliveryContextID(task, "delivery_id")
			switch {
			case service == "" && deliveryID > 0:
				task["diagnostics"] = map[string]any{"tool": "get_delivery_run", "arguments": map[string]any{"run_id": deliveryID, "environment": spec["environment"]}}
			case service == "" && stringArg(task, "code_id") != "" && t.HasScope("builds:read"):
				task["diagnostics"] = map[string]any{"tool": "get_code_preparation", "arguments": map[string]any{"preparation_id": task["code_id"]}}
			case service != "" && releaseID > 0 && t.HasScope("releases:read"):
				task["diagnostics"] = map[string]any{"tool": "get_release_diagnostics", "arguments": map[string]any{"service": service, "environment": stringArg(spec, "environment"), "release_id": releaseID}}
			case service != "" && runID > 0 && releaseID == 0 && t.HasScope("builds:read"):
				task["diagnostics"] = map[string]any{"tool": "get_build_log", "arguments": map[string]any{"service": service, "build_id": runID}}
			}
		}
		return task, nil
	}
	body := map[string]any{"revision": args["revision"]}
	if digest := stringArg(args, "retry_preparation_digest"); digest != "" {
		body["retry_preparation_digest"] = digest
		review, err := s.preparationRetryReview(ctx, t, task, body)
		if err != nil {
			return nil, err
		}
		if review["previous_target_commit"] != review["target_commit"] {
			return s.previewPreparationRetry(t, review)
		}
	}
	value, err := s.platformRequest(ctx, t, "POST", "/api/service-deployments/"+id+"/advance", nil, body)
	if err != nil {
		return nil, err
	}
	return attachServiceDeploymentContext(t, mapValue(value)), nil
}
