package devtools

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The index deliberately omits scripts, configuration values and execution history.
func registrationIndex(content map[string]any) map[string]any {
	rows, _ := content["changes"].([]any)
	index := make([]any, 0, len(rows))
	for _, raw := range rows {
		c := mapValue(raw)
		row := map[string]any{}
		for _, key := range []string{"id", "title", "kind", "status", "service", "owner", "reference", "prerequisites"} {
			if v, ok := c[key]; ok {
				row[key] = v
			}
		}
		index = append(index, row)
	}
	return map[string]any{"digest": content["digest"], "change_digests": content["change_digests"], "changes": index}
}

// Decorate only the response copy. Reminders never enter a grant, fingerprint
// or execution plan and never turn a debugging receipt into a delivery step.
func registrationHint(name string, out map[string]any) {
	if out == nil {
		return
	}
	switch name {
	case "get_work_item":
		out["change_registration"] = map[string]any{"inventory": "not_read", "on_development": "get_task_context", "compact": true}
	case "follow_work_item", "get_work_loop", "save_work_loop_changes":
		out["change_registration"] = map[string]any{"last_change_ids": mapValue(out["draft_receipt"])["change_ids"], "check": "交接、提交与结束前对照 get_task_context 查漏；未确认结果只查原回执。"}
	case "preview_delivery", "publish_delivery", "create_delivery_run", "deploy_service":
		preview := out
		if name != "preview_delivery" {
			preview = mapValue(out["preview"])
			if preview == nil {
				return
			}
		}
		review := preview["sql_review"]
		if review == nil {
			review = mapValue(preview["plan"])["sql_review"]
		}
		hint := map[string]any{"check": "核对本次代码、SQL、配置及依赖是否漏登。调试候选不自动纳入发布，不重复确认未变化项。"}
		if dev := preview["development_review"]; dev != nil {
			hint["development_review"] = dev
		} else if dev := mapValue(preview["plan"])["development_review"]; dev != nil {
			hint["development_review"] = dev
		}
		if review != nil {
			hint["sql_review"] = review
		}
		out["change_registration"] = hint
	}
}

// Only the typed, explicit development operation can create a local source
// reference directly. Other writes and the legacy attach preview stay separate.
func (s *ToolService) attachDevelopmentReference(ctx context.Context, t *AccessToken, args map[string]any) (any, error) {
	if err := draftTrackingAccess(t, true); err != nil {
		return nil, err
	}
	kind, external := stringArg(args, "kind"), stringArg(args, "external_id")
	connection, sourceURL := stringArg(args, "connection"), stringArg(args, "source_url")
	n, err := strconv.ParseInt(external, 10, 64)
	if args["purpose"] != "development" || (kind != "bug" && kind != "requirement") || err != nil || n <= 0 || strconv.FormatInt(n, 10) != external || strings.TrimSpace(sourceURL) == "" || connection == "manual" {
		return nil, fmt.Errorf("开发关联需要明确的禅道连接、类型、来源编号和 list_work_items 原始 url")
	}
	body := map[string]any{"connection": connection, "kind": kind, "external_id": external, "source_url": sourceURL}
	out, err := s.platformRequest(ctx, t, "POST", "/api/research/work-items/development-reference", nil, body)
	if err != nil {
		return nil, fmt.Errorf("请只读 list_work_items 核对来源编号，未核实不重发或改建独立草稿：%w", err)
	}
	row := mapValue(out)
	if intArg(row, "work_item_id", 0) <= 0 || row["source"] != "zentao:"+connection || row["kind"] != kind || row["external_id"] != external {
		return nil, fmt.Errorf("来源关联回执不匹配，请只读 list_work_items 核对，不重发")
	}
	row["next_action"] = "get_task_context"
	row["compact"] = true
	return row, nil
}

// Reuse the personal follow and its transactional draft save. Never refresh a
// stale content digest here: only the caller can reconcile its local edits.
func (s *ToolService) syncDevelopmentChanges(ctx context.Context, t *AccessToken, args map[string]any) (any, error) {
	if err := draftTrackingAccess(t, true); err != nil {
		return nil, err
	}
	tool, _ := s.tool("save_work_loop_changes")
	if err := validateChangeShape(tool.InputSchema, args, "sync"); err != nil {
		return nil, err
	}
	input := mapValue(args["content"])
	if _, ok := input["mark_ready"]; ok {
		return nil, fmt.Errorf("自动登记只保存草稿，请省略 mark_ready")
	}
	id, err := positiveID(args, "work_item_id")
	if err != nil {
		return nil, err
	}
	content, err := s.platformRequest(ctx, t, "GET", "/api/work-items/"+id+"/delivery-content", nil, nil)
	if err != nil {
		return nil, err
	}
	digest := stringArg(mapValue(content), "digest")
	if digest == "" || digest != stringArg(input, "digest") {
		return nil, fmt.Errorf("交付内容已被其他操作修改，先回读 get_task_context 和原登记回执，按编号核对差异")
	}
	existing := map[int64]map[string]any{}
	rows, _ := mapValue(content)["changes"].([]any)
	for _, row := range rows {
		existing[intArg(mapValue(row), "id", 0)] = mapValue(row)
	}
	apps := []string{}
	delta, _ := input["changes"].([]any)
	for _, row := range delta {
		c := mapValue(row)
		if c["delivery_ownership"] != nil {
			return nil, fmt.Errorf("自动登记不修改交付归属")
		}
		app := stringArg(c, "service")
		if strings.TrimSpace(app) == "" || strings.TrimSpace(stringArg(c, "title")) == "" {
			return nil, fmt.Errorf("请核对本次改动的应用及标题")
		}
		if cid := intArg(c, "id", 0); cid > 0 {
			old := existing[cid]
			if old["owner"] != t.Owner || old["status"] != "draft" || old["kind"] != c["kind"] || old["service"] != app {
				return nil, fmt.Errorf("变更 #%d 不属于本次可更新的本人草稿，请按原编号核对", cid)
			}
		}
		if !slices.Contains(apps, app) {
			apps = append(apps, app)
		}
	}
	if len(apps) > 10 {
		return nil, fmt.Errorf("单个开发记录最多涉及 10 个应用")
	}
	// Old non-personal grants may be hidden from a draft-only token. Do not
	// skip them and recreate a revoked or broader grant under another ID.
	prior, err := s.platformRequest(ctx, t, "GET", "/api/work-loops", url.Values{"work_item_id": {id}}, nil)
	if err != nil {
		return nil, err
	}
	tasks, ok := prior.([]any)
	if !ok {
		return nil, fmt.Errorf("无法核对原任务，未新建开发记录")
	}
	active := 0
	for _, raw := range tasks {
		task := mapValue(raw)
		if task["state"] == "completed" && task["revoked"] != true {
			continue
		}
		active++
		if active > 1 {
			return nil, fmt.Errorf("已有多个跟进任务，请核对原任务编号")
		}
		if !personalDraftTask(task, t.Owner, intArg(args, "work_item_id", 0)) {
			return nil, fmt.Errorf("原任务已暂停、撤销或有独立授权，请用 list_work_loops 核对原任务，不另建")
		}
	}
	v, err := s.callWorkLoop(ctx, t, "follow_work_item", map[string]any{"work_item_id": args["work_item_id"], "applications": apps})
	if err != nil {
		return nil, err
	}
	task := mapValue(v)
	if !personalDraftTask(task, t.Owner, intArg(args, "work_item_id", 0)) {
		return nil, fmt.Errorf("当前任务不允许自动登记，请核对原任务")
	}
	taskID := stringArg(task, "id")
	request := map[string]any{
		"task_id": taskID, "revision": task["revision"],
		"content": map[string]any{"digest": digest, "changes": delta},
	}
	if note := args["session"]; note != nil {
		request["session"] = note
	}
	saved, err := s.callWorkLoop(ctx, t, "save_work_loop_changes", request)
	if err != nil {
		return nil, fmt.Errorf("任务 %s 登记未确认，请回读 get_work_loop 和清单，勿直接重报：%w", taskID, err)
	}
	receipt := mapValue(mapValue(saved)["draft_receipt"])
	ids, _ := receipt["change_ids"].([]any)
	if mapValue(saved)["id"] != taskID || receipt["request_revision"] != task["revision"] || len(ids) != len(delta) {
		return nil, fmt.Errorf("任务 %s 保存回执不完整，请回读原任务与清单，不重报", taskID)
	}
	result := map[string]any{"id": taskID, "work_item_id": args["work_item_id"], "revision": mapValue(saved)["revision"],
		"state": mapValue(saved)["state"], "draft_receipt": receipt}
	if note := mapValue(args["session"]); note != nil {
		result["session_revision"] = intArg(note, "revision", 0) + 1
	}
	return result, nil
}

func personalDraftTask(task map[string]any, owner string, workID int64) bool {
	spec := mapValue(mapValue(task["grant"])["spec"])
	return task["owner"] == owner && task["stage"] == "development" && task["state"] == "developing" &&
		task["paused"] == false && task["revoked"] == false && intArg(task, "revision", 0) > 0 &&
		spec["draft_only"] == true && spec["personal_follow"] == true && intArg(spec, "work_item_id", 0) == workID
}
