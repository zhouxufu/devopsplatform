package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const debugSQLPath = "/api/workbench/dbms/debug-sql"

func debugSQLToolScope(name string) string {
	switch name {
	case "list_change_events", "get_debug_sql_receipt":
		return "changes:read"
	case "preview_debug_sql", "execute_debug_sql":
		return "delivery:execute"
	case "attach_events_to_work_item", "promote_changes", "review_change_events":
		return "changes:write"
	default:
		return ""
	}
}

func isDebugSQLTool(name string) bool {
	return debugSQLToolScope(name) != ""
}

func debugSQLTools() []Tool {
	str := map[string]any{"type": "string"}
	id := map[string]any{"type": "integer"}
	zero := map[string]any{"type": "integer", "minimum": 0}
	ops := map[string]any{"type": "array", "items": str, "minItems": 1, "maxItems": 100}
	def := func(name, description string, readOnly bool, props map[string]any, required ...string) Tool {
		props["service"] = map[string]any{"type": "string", "description": "原应用稳定标识"}
		props["environment"] = map[string]any{"type": "string", "description": "调试记录的原环境"}
		return Tool{Name: name, Title: description, Description: description, Scope: debugSQLToolScope(name),
			InputSchema: objectSchema(props, append([]string{"service", "environment"}, required...)...),
			Annotations: map[string]any{"readOnlyHint": readOnly, "destructiveHint": name == "execute_debug_sql", "idempotentHint": name != "preview_debug_sql", "openWorldHint": true}}
	}
	return []Tool{
		def("preview_debug_sql", "预检非受保护开发环境的应用绑定 SQL，返回待执行的原操作编号。需要环境允许免审写入。预检不写目标数据库。", false, map[string]any{"resource_alias": str, "sql": str, "max_affected_rows": id, "work_item_id": id, "session_ref": str}, "resource_alias", "sql", "max_affected_rows"),
		def("execute_debug_sql", "按本人明确授权执行原调试预检。返回后用 get_debug_sql_receipt 查询原编号，结果未知时只读回执。", false, map[string]any{"operation_id": str}, "operation_id"),
		def("get_debug_sql_receipt", "读取原调试预检或执行回执，包括冻结的 SQL 原文。", true, map[string]any{"operation_id": str}, "operation_id"),
		def("list_change_events", "查询本人调试回执或指定工作项的调试候选。session_ref 仅用于分组与查找。", true, map[string]any{"work_item_id": id, "session_ref": str, "unassigned_only": map[string]any{"type": "boolean"}, "offset": zero}),
		def("attach_events_to_work_item", "将本人的开发记录整组或部分关联到工作项。认领时传 unassigned_only=true 避免覆盖其他窗口。work_item_id=0 撤回归属。", false, map[string]any{"operation_ids": ops, "work_item_id": zero, "unassigned_only": map[string]any{"type": "boolean"}}, "operation_ids", "work_item_id"),
		def("review_change_events", "将有依据的临时或已撤销调试记录标为忽略，或恢复为候选。忽略须填 reason。work_item_id=0 仅限本人待归属记录。保留回执，不执行 SQL。", false, map[string]any{"operation_ids": ops, "work_item_id": zero, "decision": map[string]any{"type": "string", "enum": []string{"ignore", "restore"}}, "reason": str}, "operation_ids", "work_item_id", "decision"),
		def("promote_changes", "将选中的成功 SQL 回执定稿为就绪变更。按业务意图合并反复调试，分批或累计操作按需单独保留。定稿不执行 SQL。", false, map[string]any{
			"operation_ids": ops, "work_item_id": id, "intent": str, "verify": str,
			"separate_operation_ids": map[string]any{"type": "array", "items": str, "maxItems": 100, "uniqueItems": true,
				"description": "operation_ids 中需要各自生成独立变更的回执。其余同工作项、执行人和摘要的回执合并。重试沿用原编号。"},
		}, "operation_ids", "work_item_id", "intent", "verify"),
	}
}

func (s *ToolService) callDebugSQL(ctx context.Context, t *AccessToken, name string, args map[string]any) (any, error) {
	if !t.verified || t.Owner == "" || t.Owner == "local" {
		return nil, fmt.Errorf("请使用本人平台 Key")
	}
	service, env := stringArg(args, "service"), stringArg(args, "environment")
	if err := t.Allows(service, env); err != nil {
		return nil, err
	}
	method, path := http.MethodGet, debugSQLPath
	query := url.Values{"service": {service}, "environment": {env}}
	var body any
	switch name {
	case "preview_debug_sql":
		method, path, body = http.MethodPost, path+"/preview", args
	case "get_debug_sql_receipt", "execute_debug_sql":
		id := stringArg(args, "operation_id")
		if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
			return nil, fmt.Errorf("无效的原操作编号")
		}
		path += "/" + id
		if name == "execute_debug_sql" {
			method, path = http.MethodPost, path+"/execute"
		}
	case "list_change_events":
		for _, key := range []string{"work_item_id", "session_ref", "unassigned_only", "offset"} {
			if value, ok := args[key]; ok {
				query.Set(key, fmt.Sprint(value))
			}
		}
	case "attach_events_to_work_item":
		method, path, body = http.MethodPost, path+"/attach", args
	case "promote_changes":
		method, path, body = http.MethodPost, path+"/promote", args
	case "review_change_events":
		method, path, body = http.MethodPost, path+"/review", args
	}
	return s.platformRequest(ctx, t, method, path, query, body)
}
