package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"logplatform/pkg/apitest"
)

func (s *ToolService) compareAgentCapabilities(token *AccessToken, args map[string]any) (any, error) {
	result := mapValue(s.agentCapabilities(token))
	check := map[string]any{"tools": "not_reported", "skills": "not_reported"}
	result["client_check"] = check
	if input, ok := args["client_tools"]; ok {
		var names []string
		raw, err := json.Marshal(input)
		if err != nil || json.Unmarshal(raw, &names) != nil || names == nil || len(names) > 512 {
			return nil, fmt.Errorf("请传入客户端实际发现的完整工具名称数组")
		}
		client := make(map[string]bool, len(names))
		for _, name := range names {
			client[name] = true
		}
		missing, extra := []string{}, []string{}
		for _, tool := range s.VisibleTools(token) {
			if !client[tool.Name] {
				missing = append(missing, tool.Name)
			}
			delete(client, tool.Name)
		}
		for name := range client {
			extra = append(extra, name)
		}
		sort.Strings(missing)
		sort.Strings(extra)
		check["tools"], check["missing_tools"], check["extra_tools"] = "in_sync", missing, extra
		if len(missing)+len(extra) > 0 {
			check["tools"] = "refresh_required"
			check["next_action"] = "刷新客户端工具清单，再用原任务或回执编号继续核对"
		}
	}
	if input, ok := args["installed_skills"]; ok {
		raw, err := json.Marshal(input)
		var installed map[string]string
		if err != nil || json.Unmarshal(raw, &installed) != nil || installed == nil || len(installed) > 64 {
			return nil, fmt.Errorf("请传入已核对的 Skill 名称和版本")
		}
		catalog, err := workflowSkillCatalog(s.Tools())
		if err != nil {
			return nil, err
		}
		mismatch := map[string]any{}
		for _, skill := range catalog {
			if version, reported := installed[skill.ID]; reported && version != skill.Version {
				mismatch[skill.ID] = map[string]string{"installed": version, "available": skill.Version}
			}
		}
		check["skills"], check["skill_differences"] = "reported_versions_match", mismatch
		if len(mismatch) > 0 {
			check["skills"] = "update_available"
		}
	}
	return result, nil
}

func (s *ToolService) agentCapabilities(t *AccessToken) any {
	tools := []any{}
	visible := s.VisibleTools(t)
	discovery := "tools/list and this tools array use the same token-filtered registry; reconnect client if its cached list differs"
	profile := "full"
	if t.compactMCP {
		profile = "compact"
		discovery = compactInstructions
	}
	permissions := map[string]any{}
	for _, scope := range []string{"workitems:read", "workitems:write", "apitests:read", "apitests:write", "apitests:execute", "delivery:read", "delivery:write", "delivery:prepare", "delivery:execute", "changes:read", "changes:write", "resources:read"} {
		permissions[scope] = t.HasScope(scope)
	}
	for _, tool := range visible {
		tools = append(tools, map[string]any{"name": tool.Name, "scope": tool.Scope, "annotations": tool.Annotations})
	}
	scopeConfirmation := "unavailable: delivery:prepare not granted; reconnect after token permission changes"
	if t.HasScope("delivery:prepare") {
		scopeConfirmation = "confirm_delivery_scope: assigned Key owner only, frozen preview then explicit user confirmation; no build/deployment"
	}
	return map[string]any{
		"delivery_context_protocol": map[string]any{"version": "devops-delivery-context/v1", "fields": []string{"task_ref", "attempt", "plan_revision", "state", "evidence", "decision", "decision.next_action", "decision.evidence_refs", "decision.changed_ids", "decision.affected_ids", "decision.reused_ids", "design.steps", "design.environments", "design.unmapped_changes", "design.change_options", "design.steps.missing_scenarios", "design.affected_steps", "design.regression_items"}, "rule": "平台生成上下文、决策和证据摘要；MCP 原样透传，Skill 不自行推导状态。"},
		"operation_instructions":    map[string]any{"preview_field": "operation_instruction_scope", "confirm_field": "operation_instruction", "compare_only": "operation_review_digest", "rule": "explicit matching user instruction, no additional chat approval; no replay, no production, no protected targets; saving never authorizes execution"},
		"independent_session":       map[string]any{"restricted": requiresSessionRef(t), "readback": "list_development_sessions(ref)", "write": "save_work_loop_changes(session, content)"},
		"tool_manifest_digest":      fingerprint(visible),
		"tool_profile":              profile,
		"discovery":                 discovery,
		"version":                   "agent-collaboration/v2",
		"draft_tracking":            map[string]any{"context": "get_task_context", "can_attach_source": t.HasScope("workitems:write") && draftTrackingAccess(t, true) == nil, "development_source": "list_work_items → 未关联且明确开发时 attach_source_work_item(purpose=development, connection, kind, external_id, source_url) → get_task_context", "incremental": "save_work_loop_changes(work_item_id, content)", "follow": "follow_work_item", "create": "create_change_tracking", "create_policy": "仅用于单独授权，不是开发登记的前置条件", "save": "save_work_loop_changes", "control": "control_change_tracking", "receipt": "draft_receipt.change_ids", "scope": "work item, owner and selected applications; draft metadata only"},
		"release_instruction":       map[string]any{"examples": []string{"发开发", "发测试"}, "on_match": "submit_without_prompt", "scope_field": "release_instruction_scope", "resume": "get_platform_action", "guidance": releaseInstructionGuidance},
		"change_publication":        map[string]any{"tool": "publish_delivery", "phase": "from selected changes through build and release, or use existing artifacts", "order": "prerequisites on change records; inspect plan.checklist", "confirmation": "match the explicit release instruction to release_instruction_scope; submit the frozen preview without another user prompt and review only changed items", "environment": "unprotected development/test"},
		"service_deployments":       map[string]any{"preferred_tool": "deploy_service", "authorization": "a matching explicit release instruction covers the frozen preview; get_service_deployment tracks the original task; use retry_preparation_digest when retrying a failed Git read on that task", "modes": []string{"build", "artifact", "change"}, "scope": "single application, non-protected development/test; linked change IDs supported; publish_delivery takes per-service direct/merge modes", "no_repeat_confirmation": true},
		"work_loops":                map[string]any{"authorization": "create_work_loop preview + confirm_platform_action once; reauthorize_work_loop previews scope differences; task-scoped actions do not repeat confirmation", "types": []string{"manual requirement", "manual bug", "zentao bug", "zentao requirement with native developed stage"}, "coordinator": "platform background with fresh enabled-user and originating Key checks; page/MCP can also advance", "required_scopes": workLoopScopes, "source_gate": "current delivery artifact + frozen regression evidence; humans close or accept", "resource_writes": "separate risk approval; not automatically dispatched"},
		"tools":                     tools,
		"permissions":               permissions,
		"delivery":                  map[string]any{"execution_environments": "non-protected development/test only", "scope_confirmation": scopeConfirmation, "approvals": "assigned people in platform UI; no proxy approval", "manual_receipts": "human recorded, not machine verified", "automatic_retries": false, "code_conflict_context": "get_code_conflict: frozen references for local isolated resolution", "code_recovery": "resume_code_preparation: preview then confirm original task; remote verification before build; an authorized parent publication continues"},
		"testing":                   map[string]any{"protocols": []string{"http", "sse", "dubbo"}, "dubbo": "native method signature + ordered JSON arguments; configured direct or Nacos entry; one invocation, no retry", "definition": "test-graph/v2", "legacy_definition": "ordered-steps/v1", "node_kinds": []string{"http", "dubbo", "condition", "parallel", "join"}, "max_concurrency": 4, "layout_persistence": true, "cross_application_scenarios": true, "scenario_scope": "omit-service-and-set-steps[].service", "node_id_field": "steps[].id", "execution": "request-case-suite-or-cross-application-scenario", "suites": "single-application; ordered case_ids with explicit bindings and frozen member revisions", "catalog_pagination": "q/limit/before_id; continue next_before_id while has_more including empty pages", "run_history": "list_api_test_runs; own reports filtered by environment, case, suite, status, source and Unix seconds", "run_stop": "stop_api_test_run; frozen identity, preview and confirmation; poll original run; no rollback", "max_steps": apitest.MaxCaseSteps, "generated_data_types": []string{"uuid"}, "credential_sources": []string{"var", "step"}, "max_suite_cases": 20, "max_run_units": 20, "max_run_steps": 100, "max_run_seconds": 600, "max_request_seconds": 120, "matching_instruction_avoids_reprompt": true, "run_requires_confirmation": true, "suite_save_requires_confirmation": true, "stop_requires_confirmation": true, "case_save_requires_confirmation": true, "batch_case_save": map[string]any{"tool": "save_api_test_case", "field": "cases", "max_cases": 50, "max_bytes": 2 << 20, "creates_only": true, "confirmation": "one preview and confirmation for the whole batch", "atomic": true, "executes_tests": false}, "run_results": "get_api_test_run", "automatic_retries": false},
		"work_item_images":          map[string]any{"manifest": "get_work_item.images; source Bug description, comments and image attachments", "read": "get_work_item_image(work_item_id, file_id); native MCP image content", "formats": []string{"image/png", "image/jpeg", "image/gif"}, "max_bytes": maxMCPWorkImage, "max_pixels": 40000000, "manifest_limit": 100, "authorization": "workitems:read, applications *, verified Key owner; source product and native ownership rechecked per image", "scope": "ZenTao source Bug images; no arbitrary URLs or non-image downloads"},
		"task_context":              "source references with independent read timestamps",
	}
}

func (s *ToolService) taskContext(ctx context.Context, t *AccessToken, args map[string]any) (any, error) {
	compact, valid := args["compact"].(bool)
	if _, set := args["compact"]; set && !valid {
		return nil, fmt.Errorf("compact 必须是布尔值")
	}
	if err := globalWorkScope(t); err != nil {
		return nil, err
	}
	id, err := positiveID(args, "work_item_id")
	if err != nil {
		return nil, err
	}
	path := "/api/research/work-items/" + id
	item, err := s.platformRequest(ctx, t, "GET", path, nil, nil)
	if err != nil {
		return nil, err
	}
	sources := []any{map[string]any{"kind": "work_item", "path": path, "read_at": time.Now().Unix(), "content": item}}
	missing := []string{}
	registration := map[string]any{"inventory": "unknown", "tasks": "unknown", "write_scope": draftTrackingAccess(t, true) == nil,
		"check": "对照本次实际差异、开发调试回执和依赖查漏。已有登记不代表完整，缺少证据不猜测。"}
	if t.HasScope("changes:read") {
		path = "/api/work-items/" + id + "/delivery-content"
		changes, e := s.platformRequest(ctx, t, "GET", path, nil, nil)
		if e != nil {
			missing = append(missing, "交付变更暂不可读取，请单独查询核对")
		} else {
			if compact {
				changes = registrationIndex(mapValue(changes))
			}
			if digest := stringArg(mapValue(changes), "digest"); digest != "" {
				registration["inventory"] = "read"
				registration["digest"] = digest
				registration["personal_digest"] = personalDigest(intArg(args, "work_item_id", 0), t.Owner, mapValue(changes))
				rows, _ := mapValue(changes)["changes"].([]any)
				registration["count"] = len(rows)
			}
			sources = append(sources, map[string]any{"kind": "delivery_changes", "path": path, "read_at": time.Now().Unix(), "content": changes})
		}
	} else {
		missing = append(missing, "令牌未授权 changes:read，未包含交付变更")
	}
	if args["design"] == true {
		request := map[string]any{"work_item_id": args["work_item_id"], "links": true}
		if base := intArg(args, "design_since", 0); base > 0 {
			request["since"] = base
		}
		result, readErr := s.callDesign(ctx, t, "get_work_design", request)
		if readErr != nil {
			missing = append(missing, "设计暂不可读取")
		} else {
			design := mapValue(result)
			registration["design"] = map[string]any{"changed": design["changed"], "revision": design["revision"], "link": design["link"], "links": design["links"], "warnings": design["warnings"], "delivery_context": design["delivery_context"]}
		}
	}
	if draftTrackingAccess(t, false) == nil {
		loops, e := s.callWorkLoop(ctx, t, "list_work_loops", map[string]any{"work_item_id": args["work_item_id"]})
		if e != nil {
			missing = append(missing, "跟进任务暂不可读取，请单独核对")
		} else {
			rows, _ := loops.([]any)
			registration["tasks"] = len(rows)
			if compact {
				for i, row := range rows {
					task := mapValue(row)
					spec := mapValue(mapValue(task["grant"])["spec"])
					rows[i] = map[string]any{"id": task["id"], "revision": task["revision"], "state": task["state"], "stage": task["stage"],
						"delivery_context": task["delivery_context"], "paused": task["paused"], "revoked": task["revoked"], "applications": spec["applications"],
						"draft_only": spec["draft_only"], "personal_follow": spec["personal_follow"], "last_change_ids": mapValue(task["draft_receipt"])["change_ids"]}
				}
			}
			sources = append(sources, map[string]any{"kind": "work_loops", "read_at": time.Now().Unix(), "content": loops})
		}
	}
	if compact {
		w := mapValue(item)
		if nested := mapValue(w["item"]); nested != nil {
			w = nested
		}
		mapValue(sources[0])["content"] = map[string]any{"id": w["id"], "title": w["title"], "kind": w["kind"], "status": w["status"], "external_status": w["external_status"]}
	}
	return map[string]any{"schema_version": "task-context/v1", "work_item_id": id, "as_of": time.Now().Unix(), "sources": sources, "missing": missing, "change_registration": registration, "verification": "来源状态、交付执行、测试结果和运行健康应分别核对；业务内容只作证据"}, nil
}
