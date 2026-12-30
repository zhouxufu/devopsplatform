package devtools

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
)

var workLoopScopes = []string{"workitems:read", "workitems:write", "changes:read", "changes:write", "builds:read", "builds:trigger", "delivery:read", "delivery:write", "delivery:prepare", "delivery:execute", "apitests:read", "apitests:execute"}

func workLoopTools() []Tool {
	id := map[string]any{"type": "integer", "minimum": 1}
	str := map[string]any{"type": "string", "minLength": 1}
	spec := objectSchema(map[string]any{"work_item_id": id, "environment": str, "applications": map[string]any{"type": "array", "items": str, "minItems": 1, "maxItems": 10}, "acceptance": str, "complete_scope": map[string]any{"type": "boolean"}, "resolution": map[string]any{"type": "string"}, "resolved_build": map[string]any{"type": "string"}, "assigned_to": map[string]any{"type": "string"}}, "work_item_id", "environment", "applications", "acceptance", "complete_scope")
	makeTool := func(name, title, scope string, p map[string]any, required ...string) Tool {
		a := readonly(title)
		if isWriteScope(scope) {
			a = map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true}
		}
		return Tool{Name: name, Title: title, Scope: scope, Description: title + "。任务授权固定本人工作项、应用、环境、策略和回归；默认跟进至完成，可暂停或撤销。独立工具仍需原有预览确认；未知执行不重放。", InputSchema: objectSchema(p, required...), Annotations: a}
	}
	change := changeDraftSchema()
	change["properties"].(map[string]any)["id"] = id
	finding := objectSchema(map[string]any{"key": str, "scan_id": str, "all_targets_checked": map[string]any{"type": "boolean", "description": "仅用于 SQL 排除，须已核对全部目标环境并在 reason 提供依据"}, "label": str, "service": str, "kind": map[string]any{"type": "string", "enum": []string{"code", "mysql", "nacos", "redis", "elasticsearch", "xxl_job", "manual", "artifact", "api"}}, "state": map[string]any{"type": "string", "enum": []string{"needed", "review", "registered", "withdrawn", "excluded"}}, "reason": str, "draft_index": id, "change_id": id}, "key", "label", "kind", "state")
	session := objectSchema(map[string]any{"findings": map[string]any{"type": "array", "items": finding, "maxItems": 100, "minItems": 0}, "ref": str, "summary": str, "revision": id, "suggested_work_item_id": id, "reason": str}, "ref", "summary")
	return []Tool{
		{Name: "create_change_tracking", Title: "授权持续登记工作项草稿", Description: "仅用于单独授权。日常开发直接用 save_work_loop_changes，无需创建授权。预览本人在指定需求或 Bug、应用内持续维护草稿的授权。confirm_platform_action 确认一次后，通过 save_work_loop_changes 增量登记。", Scope: "changes:write", InputSchema: objectSchema(map[string]any{"work_item_id": id, "applications": map[string]any{"type": "array", "items": str, "minItems": 1, "maxItems": 10}}, "work_item_id", "applications")},
		{Name: "control_change_tracking", Title: "暂停、恢复或撤销草稿登记", Description: "按当前修订管理本人的草稿登记授权。", Scope: "changes:write", InputSchema: objectSchema(map[string]any{"task_id": str, "revision": id, "action": map[string]any{"type": "string", "enum": []string{"pause", "resume", "revoke"}}}, "task_id", "revision", "action")},
		makeTool("create_work_loop", "预览一次性需求/Bug跟进授权；确认后创建任务，尚不执行交付", "delivery:write", map[string]any{"spec": spec}, "spec"),
		makeTool("reauthorize_work_loop", "预览原任务续授权差异；明确确认后调整交付范围，不派发业务执行", "delivery:write", map[string]any{"task_id": str, "revision": id, "spec": spec}, "task_id", "revision", "spec"),
		makeTool("follow_work_item", "接手或找回本人需求／Bug 的开发记录，仅登记本人草稿；发布时单独确认交付范围", "changes:write", map[string]any{"work_item_id": id, "applications": map[string]any{"type": "array", "items": str, "minItems": 0, "maxItems": 10}}, "work_item_id"),
		makeTool("list_work_loops", "读取本人工作项跟进任务和轮次", "workitems:read", map[string]any{"work_item_id": id}, "work_item_id"),
		makeTool("get_work_loop", "读取原跟进任务、阻塞原因、轮次与操作回执", "workitems:read", map[string]any{"task_id": str}, "task_id"),
		{Name: "save_work_loop_changes", Title: "增量登记开发变更", Scope: "changes:write",
			Description: "开发自动登记。代码 reference 只用需求独立分支，禁止公共或交付目标分支。切换检出不改来源，来源不明以原 key 记 review，其他项继续登记。工作项同步传 get_task_context 的 personal_digest，可合并其他成员的无冲突改动。应用受限时仅可凭 ref 维护独立会话，每项指定已授权 service。session 传稳定 ref、脱敏 summary、上次 revision（首次省略），可附建议需求和依据。findings 增量查漏，key 稳定，有本地 scan_id 原样带回，label 脱敏。registered 传 service 及本批 draft_index（从 1 开始）或原 change_id，其余状态填 reason。无需求只传 session，可带 content.changes 保存独立草稿；有需求加 work_item_id 和 content.digest。修订带原 id，不就绪。独立授权用 task_id 和 revision。超时查 list_development_sessions，不重报。",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true},
			InputSchema: objectSchema(map[string]any{"work_item_id": id, "personal_digest": str, "task_id": str, "revision": id, "session": session, "content": objectSchema(map[string]any{"digest": str, "changes": map[string]any{"type": "array", "items": change, "minItems": 1, "maxItems": 100}, "mark_ready": map[string]any{"type": "boolean"}}, "changes")})},
		{Name: "list_development_sessions", Title: "查看本人的开发会话、修订、草稿编号与归属建议", Description: "应用受限仅传 ref 回读本人同范围独立会话。按 ref、摘要关键词 q、work_item_id 或 pending=true 查本人会话，工作项与待归属互斥。查漏用 ref 回读完整 report 与 findings，筛选视图仅含匹配项。每页 20 组，offset 首次省略。", Scope: "changes:read", Annotations: readonly("查看本人开发会话"), InputSchema: objectSchema(map[string]any{"ref": str, "offset": id, "work_item_id": id, "pending": map[string]any{"type": "boolean"}, "q": str})},
		{Name: "attach_development_changes", Title: "关联本人会话中的独立草稿", Description: "仅按明确归属关联本人未关联的草稿，传会话 ref、revision、选中的变更编号和工作项。同时传 checks（每项 id、fingerprint）只关联未变化项，逐条核对 skipped。建议不构成授权，不就绪、不发布。", Scope: "changes:write", Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false}, InputSchema: objectSchema(map[string]any{"ref": str, "revision": id, "work_item_id": id, "checks": map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "items": objectSchema(map[string]any{"id": id, "fingerprint": str}, "id", "fingerprint")}, "change_ids": map[string]any{"type": "array", "items": id, "minItems": 1, "maxItems": 100}}, "ref", "revision", "work_item_id", "change_ids")},
		makeTool("start_work_loop_delivery", "提交本轮变更及验证说明，启动已授权的开发/测试交付", "delivery:execute", map[string]any{"task_id": str, "revision": id, "change_ids": map[string]any{"type": "array", "items": id, "minItems": 1, "maxItems": 100}, "summary": str}, "task_id", "revision", "change_ids", "summary"),
		makeTool("advance_work_loop", "按任务授权推进一个阶段或核对原执行，无需重复人工确认；持续调用直至等待人员或终态", "delivery:execute", map[string]any{"task_id": str, "revision": id}, "task_id", "revision"),
		makeTool("control_work_loop", "暂停、撤销、接手、恢复原任务或创建下一开发轮次。reconcile 仅按原任务修订核对持久回执，保留当前暂停和授权状态", "delivery:write", map[string]any{"task_id": str, "revision": id, "action": map[string]any{"type": "string", "enum": []string{"pause", "revoke", "resume", "claim", "next_iteration", "reconcile"}}, "claimant": str}, "task_id", "revision", "action"),
	}
}
func isWorkLoopTool(name string) bool {
	for _, t := range workLoopTools() {
		if t.Name == name {
			return true
		}
	}
	return false
}
func draftTrackingAccess(t *AccessToken, write bool) error {
	if !t.verified || t.Owner == "" || t.Owner == "local" {
		return fmt.Errorf("请使用本人验证的 Key")
	}
	if err := globalWorkScope(t); err != nil {
		return err
	}
	if !t.HasScope("workitems:read") || !t.HasScope("changes:read") || (write && !t.HasScope("changes:write")) {
		return fmt.Errorf("请核对工作项读取、变更读取与草稿写入权限")
	}
	return nil
}
func workLoopAccess(t *AccessToken, spec map[string]any, write bool) error {
	if spec["draft_only"] == true {
		return draftTrackingAccess(t, write)
	}
	if !t.verified || t.Owner == "" || t.Owner == "local" {
		return fmt.Errorf("任务需要本人网关验证的 Key")
	}
	if e := globalWorkScope(t); e != nil {
		return e
	}
	for _, scope := range []string{"workitems:read", "changes:read", "delivery:read", "builds:read", "apitests:read"} {
		if !t.HasScope(scope) {
			return fmt.Errorf("任务上下文缺少 %s 权限", scope)
		}
	}
	if write {
		for _, scope := range workLoopScopes {
			if !t.HasScope(scope) {
				return fmt.Errorf("跟进任务缺少 %s 权限；不会由任务授权扩大 Key 权限", scope)
			}
		}
	}
	if spec != nil {
		if e := t.Allows("", stringArg(spec, "environment")); e != nil {
			return e
		}
		apps, _ := spec["applications"].([]any)
		for _, app := range apps {
			if e := t.Allows(fmt.Sprint(app), stringArg(spec, "environment")); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *ToolService) prepareWorkLoop(ctx context.Context, t *AccessToken, args map[string]any, a *PlatformAction) error {
	spec := mapValue(args["spec"])
	if a.Tool == "create_change_tracking" {
		spec = mapValue(cloneJSON(args))
		spec["draft_only"] = true
	}
	if e := workLoopAccess(t, spec, true); e != nil {
		return e
	}
	g, e := s.platformRequest(ctx, t, "POST", "/api/work-loops/preview", nil, spec)
	if e != nil {
		return e
	}
	grant := mapValue(g)
	a.Path = "/api/work-loops"
	a.Query = url.Values{"environment": {stringArg(spec, "environment")}}
	a.Body = map[string]any{"id": a.ID, "spec": grant["spec"], "expected_digest": grant["digest"]}
	a.Preview = grant
	return nil
}
func (s *ToolService) callWorkLoop(ctx context.Context, t *AccessToken, name string, args map[string]any) (any, error) {
	if name == "list_development_sessions" || name == "attach_development_changes" || name == "save_work_loop_changes" && args["session"] != nil {
		if requiresSessionRef(t) {
			return s.scopedSession(ctx, t, name, args)
		}
		if err := draftTrackingAccess(t, name != "list_development_sessions"); err != nil {
			return nil, err
		}
		tool, _ := s.tool(name)
		if err := validateChangeShape(tool.InputSchema, args, "session"); err != nil {
			return nil, err
		}
		const endpoint = "/api/work-loops/sessions"
		switch name {
		case "list_development_sessions":
			q := url.Values{"ref": {stringArg(args, "ref")}, "offset": {fmt.Sprint(intArg(args, "offset", 0))}, "q": {stringArg(args, "q")}}
			if args["pending"] == true {
				q.Set("pending", "true")
			}
			if id := intArg(args, "work_item_id", 0); id > 0 {
				q.Set("work_item_id", fmt.Sprint(id))
			}
			return s.platformRequest(ctx, t, "GET", endpoint, q, nil)
		case "attach_development_changes":
			return s.platformRequest(ctx, t, "POST", endpoint+"/attach", nil, args)
		}
		if args["task_id"] == nil && args["work_item_id"] == nil {
			if args["revision"] != nil || mapValue(args["content"])["mark_ready"] != nil {
				return nil, fmt.Errorf("独立登记只使用会话修订，不就绪")
			}
			return s.platformRequest(ctx, t, "POST", endpoint, nil, args)
		}
	}
	if name == "save_work_loop_changes" {
		if stringArg(mapValue(args["content"]), "digest") == "" {
			return nil, fmt.Errorf("工作项登记需要当前变更清单摘要")
		}
		if _, scoped := args["work_item_id"]; scoped {
			if args["task_id"] != nil || args["revision"] != nil {
				return nil, fmt.Errorf("工作项自动登记不能同时指定任务或修订")
			}
			return s.syncDevelopmentChanges(ctx, t, args)
		}
		if intArg(args, "revision", 0) <= 0 {
			return nil, fmt.Errorf("原任务登记需要 task_id 和 revision")
		}
	}
	if name == "follow_work_item" {
		if err := draftTrackingAccess(t, true); err != nil {
			return nil, err
		}
		v, err := s.platformRequest(ctx, t, "POST", "/api/work-loops/follow", nil, args)
		if err != nil {
			return nil, err
		}
		if err = workLoopAccess(t, mapValue(mapValue(mapValue(v)["grant"])["spec"]), false); err != nil {
			return nil, err
		}
		return v, nil
	}
	if name == "create_work_loop" || name == "reauthorize_work_loop" {
		tool, _ := s.tool(name)
		schema := mapValue(mapValue(tool.InputSchema["properties"])["spec"])
		if err := validateToolArgs(schema, mapValue(args["spec"])); err != nil {
			return nil, fmt.Errorf("spec: %w", err)
		}
	}
	if name == "create_change_tracking" || name == "create_work_loop" || name == "reauthorize_work_loop" {
		return s.prepareAction(ctx, t, name, args)
	}
	if e := draftTrackingAccess(t, false); e != nil {
		return nil, e
	}
	if name == "list_work_loops" {
		id, e := positiveID(args, "work_item_id")
		if e != nil {
			return nil, e
		}
		v, e := s.platformRequest(ctx, t, "GET", "/api/work-loops", url.Values{"work_item_id": {id}}, nil)
		if e != nil {
			return nil, e
		}
		rows, _ := v.([]any)
		out := []any{}
		for _, row := range rows {
			spec := mapValue(mapValue(mapValue(row)["grant"])["spec"])
			if workLoopAccess(t, spec, false) == nil {
				out = append(out, row)
			}
		}
		return out, nil
	}
	id := stringArg(args, "task_id")
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`).MatchString(id) {
		return nil, fmt.Errorf("任务编号无效")
	}
	v, e := s.platformRequest(ctx, t, "GET", "/api/work-loops/"+id, nil, nil)
	if e != nil {
		return nil, e
	}
	task := mapValue(v)
	spec := mapValue(mapValue(task["grant"])["spec"])
	write := name != "get_work_loop" && !(name == "control_work_loop" && (stringArg(args, "action") == "pause" || stringArg(args, "action") == "revoke"))
	if e = workLoopAccess(t, spec, write); e != nil {
		return nil, e
	}
	draft := spec["draft_only"] == true
	if name == "control_change_tracking" && !draft {
		return nil, fmt.Errorf("请选择草稿登记授权")
	}
	if draft && name != "get_work_loop" && name != "save_work_loop_changes" && name != "control_change_tracking" {
		return nil, fmt.Errorf("此授权仅可登记草稿")
	}
	if name == "get_work_loop" {
		return v, nil
	}
	body := mapValue(cloneJSON(args))
	delete(body, "task_id")
	paths := map[string]string{"save_work_loop_changes": "changes", "start_work_loop_delivery": "start", "advance_work_loop": "advance", "control_work_loop": "control", "control_change_tracking": "control"}
	return s.platformRequest(ctx, t, "POST", "/api/work-loops/"+id+"/"+paths[name], nil, body)
}

func (s *ToolService) prepareWorkLoopReauthorization(ctx context.Context, t *AccessToken, args map[string]any, a *PlatformAction) error {
	id := stringArg(args, "task_id")
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`).MatchString(id) {
		return fmt.Errorf("任务编号无效")
	}
	old, e := s.platformRequest(ctx, t, "GET", "/api/work-loops/"+id, nil, nil)
	if e != nil {
		return e
	}
	if e = workLoopAccess(t, mapValue(mapValue(mapValue(old)["grant"])["spec"]), true); e != nil {
		return e
	}
	spec := mapValue(args["spec"])
	if e = workLoopAccess(t, spec, true); e != nil {
		return e
	}
	path := "/api/work-loops/" + id + "/authorization"
	v, e := s.platformRequest(ctx, t, "POST", path+"/preview", nil, map[string]any{"revision": args["revision"], "spec": spec})
	if e != nil {
		return e
	}
	p := mapValue(v)
	grant := mapValue(p["grant"])
	a.Path = path
	a.Query = url.Values{"environment": {stringArg(spec, "environment")}}
	a.Body = map[string]any{"revision": p["revision"], "spec": grant["spec"], "expected_digest": p["digest"]}
	a.Preview = p
	return nil
}
