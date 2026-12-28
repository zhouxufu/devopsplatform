package devtools

import (
	"context"
	"fmt"
	"strings"
)

const compactInstructions = "默认只列日常工具。Skill、回执或诊断提到的工具未直接列出时，先用 find_platform_tools(name=原名) 读取参数和 via，按 via 调用 query_platform_tool 或 run_platform_tool，传 name 和原 arguments。不要据此判定缺权限、换单或重试。只读发现不构成写入授权。"

const (
	findTools = "find_platform_tools"
	queryTool = "query_platform_tool"
	runTool   = "run_platform_tool"
)

// Keep the decision here, independent of which workflows the token can access.
// In particular a write must never be dispatched through a read-only tool.
func toolRoute(t Tool) string {
	switch t.Name {
	case "get_agent_capabilities", "list_platform_skills", "get_platform_skill",
		"list_applications", "list_environments", "search_logs",
		"list_work_items", "get_work_item", "get_task_context",
		"get_work_item_changes", "save_work_loop_changes", "get_work_loop", "get_change",
		"list_api_documents", "report_api_document", "patch_api_document",
		"deploy_service", "publish_delivery", "get_delivery_run", "get_service_deployment",
		"confirm_platform_action", "get_platform_action":
		return "direct"
	}
	if !isWriteScope(t.Scope) && t.Annotations["readOnlyHint"] == true && t.Annotations["destructiveHint"] != true {
		return queryTool
	}
	return runTool
}

func toolGroup(t Tool) string {
	switch {
	case t.Name == "sync_api_handoff":
		return "接口文档"
	case strings.Contains(t.Name, "xxl_job"):
		return "定时任务"
	case t.Name == "get_application_resources":
		return "资源"
	case isDebugSQLTool(t.Name), strings.Contains(t.Name, "change_tracking"):
		return "变更与SQL"
	case strings.Contains(t.Name, "work_loop"), t.Name == "follow_work_item", t.Name == "list_development_sessions", t.Name == "attach_development_changes":
		return "研发跟进"
	}
	scope, _, _ := strings.Cut(t.Scope, ":")
	switch scope {
	case "workitems":
		return "需求与Bug"
	case "changes":
		return "变更与SQL"
	case "delivery", "releases":
		return "发布"
	case "builds":
		return "构建"
	case "apidocs":
		return "接口文档"
	case "apitests":
		return "接口测试"
	case "resources":
		return "资源"
	case "logs", "metrics", "traces", "arthas":
		return "日志与诊断"
	default:
		return "平台"
	}
}

func compactTools(allowed []Tool) []Tool {
	var direct []Tool
	var read, write bool
	for _, t := range allowed {
		switch toolRoute(t) {
		case queryTool:
			read = true
		case runTool:
			write = true
		default:
			direct = append(direct, t)
		}
	}
	if !read && !write {
		return direct
	}
	text := map[string]any{"type": "string", "minLength": 1}
	direct = append(direct, Tool{Name: findTools, Title: "按需查找专业工具",
		Description: "Skill 或回执中的工具没列出时，传 name 取原参数定义及 via。按 q 搜名称和用途，或按 group 列出摘要。无参数查看分组，包括接口测试、接口文档、变更与SQL、资源、构建、发布、研发跟进、定时任务和诊断。",
		InputSchema: objectSchema(map[string]any{"name": text, "q": text, "group": text}), Annotations: readonly("按需查找专业工具")})
	schema := objectSchema(map[string]any{"name": text, "arguments": map[string]any{"type": "object", "additionalProperties": true}}, "name", "arguments")
	if read {
		direct = append(direct, Tool{Name: queryTool, Title: "查询专业工具",
			Description: "仅调用 find_platform_tools 返回 via=query_platform_tool 的查询。传原工具名 name 和参数对象 arguments。",
			InputSchema: schema, Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": false, "openWorldHint": true}})
	}
	if write {
		direct = append(direct, Tool{Name: runTool, Title: "调用专业操作",
			Description: "仅调用 find_platform_tools 返回 via=run_platform_tool 的操作。按原工具要求授权，传 name 和 arguments。可能直接写入，确认仍用 confirm_platform_action，结果不明只查原回执。",
			InputSchema: schema, Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true}})
	}
	return direct
}

func discoverTools(allowed []Tool, args map[string]any) (any, error) {
	for key, value := range args {
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" || len(text) > 256 || (key != "name" && key != "q" && key != "group") {
			return nil, fmt.Errorf("请传工具名 name，或用 q、group 搜索")
		}
	}
	name, group := stringArg(args, "name"), stringArg(args, "group")
	if name != "" && len(args) != 1 {
		return nil, fmt.Errorf("按名称获取参数时只传 name")
	}
	query := strings.ToLower(stringArg(args, "q"))
	counts := map[string]int{}
	rows := []any{}
	for _, t := range allowed {
		g := toolGroup(t)
		if name != "" {
			if name == t.Name {
				return map[string]any{"name": t.Name, "group": g, "via": toolRoute(t), "scope": t.Scope,
					"description": t.Description, "inputSchema": t.InputSchema, "annotations": t.Annotations}, nil
			}
			continue
		}
		if len(args) == 0 {
			counts[g]++
			continue
		}
		if (group != "" && g != group) || (query != "" && !strings.Contains(strings.ToLower(t.Name+" "+g+" "+t.Title), query)) {
			continue
		}
		title, _, _ := strings.Cut(t.Title, "。")
		rows = append(rows, map[string]any{"name": t.Name, "group": g, "title": title, "via": toolRoute(t)})
	}
	if name != "" {
		return nil, fmt.Errorf("未找到该工具或当前令牌不可用，请核对名称和授权")
	}
	if len(args) == 0 {
		return map[string]any{"groups": counts}, nil
	}
	return map[string]any{"tools": rows}, nil
}

// Resolve exactly once, then use the original validation, authorization,
// preview, redaction, response type and audit identity. Never dispatch recursively.
func (s *ToolService) callMCP(ctx context.Context, token *AccessToken, name string, args map[string]any) (any, string, string, string, error) {
	if token.compactMCP && (name == findTools || name == queryTool || name == runTool) {
		allowed := s.authorizedTools(token)
		if name == findTools {
			result, err := discoverTools(allowed, args)
			return result, name, "", "", err
		}
		target := stringArg(args, "name")
		input := mapValue(args["arguments"])
		if len(args) != 2 || target == "" || input == nil {
			return nil, name, "", "", fmt.Errorf("请传原工具名 name 和参数对象 arguments")
		}
		for _, t := range allowed {
			if t.Name == target && toolRoute(t) == name {
				value, service, environment, err := s.Call(ctx, token, t.Name, input)
				return value, t.Name, service, environment, err
			}
		}
		return nil, name, "", "", fmt.Errorf("工具不可用或入口不匹配，请用 find_platform_tools 核对 via")
	}
	value, service, environment, err := s.Call(ctx, token, name, args)
	return value, name, service, environment, err
}
