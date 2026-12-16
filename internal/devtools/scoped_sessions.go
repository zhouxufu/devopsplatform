package devtools

import (
	"context"
	"fmt"
	"net/url"
	"slices"
)

func requiresSessionRef(t *AccessToken) bool {
	return !contains(t.Applications, "*") || !t.HasScope("workitems:read")
}

// A restricted key may use an independent session, never the cross-application
// work-item APIs. Do not return partial sessions: even the summary, revision
// and inventory of a mixed session can reveal another application's changes.
func (s *ToolService) scopedSession(ctx context.Context, t *AccessToken, name string, args map[string]any) (any, error) {
	if !t.verified || t.Owner == "" || t.Owner == "local" || len(t.Applications) == 0 || !t.HasScope("changes:read") {
		return nil, fmt.Errorf("请使用已验证且有应用和变更读取权限的本人 Key")
	}
	const path = "/api/work-loops/sessions"
	write := name == "save_work_loop_changes"
	if name != "list_development_sessions" && !write || args["work_item_id"] != nil || args["task_id"] != nil || args["revision"] != nil || args["pending"] != nil || args["q"] != nil || args["offset"] != nil {
		return nil, fmt.Errorf("受限应用 Key 仅可按 ref 核对或保存本人独立会话，不能查询或关联工作项")
	}
	tool, _ := s.tool(name)
	if err := validateChangeShape(tool.InputSchema, args, "session"); err != nil {
		return nil, err
	}
	ref := stringArg(args, "ref")
	note := mapValue(args["session"])
	if write {
		if !t.HasScope("changes:write") || note["suggested_work_item_id"] != nil || note["reason"] != nil || mapValue(args["content"])["mark_ready"] != nil {
			return nil, fmt.Errorf("受限应用 Key 只能保存本人独立草稿")
		}
		ref = stringArg(note, "ref")
	}
	if ref == "" {
		return nil, fmt.Errorf("请提供独立会话 ref")
	}
	apps := slices.Clone(t.Applications)
	slices.Sort(apps)
	scope := fingerprint([]any{"independent", t.Owner, slices.Compact(apps)})
	allowed := func(rows any) bool {
		list, ok := rows.([]any)
		if rows != nil && !ok {
			return false
		}
		for _, item := range list {
			c := mapValue(item)
			links, ok := c["work_item_ids"].([]any)
			service := stringArg(c, "service")
			if service == "" || service == "*" || !contains(apps, service) || c["work_item_ids"] != nil && !ok || len(links) > 0 {
				return false
			}
		}
		return true
	}
	if !allowed(note["findings"]) || !allowed(mapValue(args["content"])["changes"]) {
		return nil, fmt.Errorf("每项线索和变更都需指定已授权应用")
	}
	result, err := s.platformRequest(ctx, t, "GET", path, url.Values{"ref": {ref}}, nil)
	if err != nil {
		return nil, err
	}
	items, ok := mapValue(result)["items"].([]any)
	if !ok || len(items) > 1 {
		return nil, fmt.Errorf("无法核实会话范围")
	}
	for _, i := range items {
		row := mapValue(i)
		if row["ref"] != ref || row["application_scope"] != scope || row["suggested_work_item_id"] != nil || !allowed(row["changes"]) || !allowed(row["findings"]) {
			return nil, fmt.Errorf("会话不属于当前独立应用范围")
		}
	}
	if !write {
		return result, nil
	}
	body := mapValue(cloneJSON(args))
	mapValue(body["session"])["application_scope"] = scope
	return s.platformRequest(ctx, t, "POST", path, nil, body)
}
