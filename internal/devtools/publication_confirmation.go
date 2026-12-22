package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

func publicationSnapshot(a PlatformAction) map[string]any {
	if a.Path == "/api/delivery/publications" || a.Path == "/api/delivery/mcp/runs" {
		return mapValue(a.Preview["plan"])
	}
	return a.Preview
}

// An intent is comparable, not an execution credential. Only routes which
// resolve the target again in refreshPublication may outlive the preview.
func (a PlatformAction) renewablePublication() bool {
	if a.Baseline == "" || a.Query.Get("environment") == "" || a.Body["confirm_protected"] == true {
		return false
	}
	switch a.Path {
	case "/api/service-deployments":
		return (a.Tool == "deploy_service" || a.Tool == "publish_delivery") && stringArg(a.Preview, "digest") != "" && mapValue(a.Body["spec"]) != nil
	case "/api/delivery/publications", "/api/delivery/mcp/runs":
		return ((a.Tool == "publish_delivery" && a.Path == "/api/delivery/publications") || (a.Tool == "create_delivery_run" && a.Path == "/api/delivery/mcp/runs")) && stringArg(publicationSnapshot(a), "execution_digest") == a.Baseline
	}
	return false
}

func describePublication(a PlatformAction, result map[string]any) map[string]any {
	if a.renewablePublication() {
		delete(result, "expires_at")
		result["revalidate_on_confirm"] = true
		result["renewal"] = "未提交时沿用原编号，确认时自动重新预检。内容一致不重复询问，仅核对差异。已提交或结果未知只查询原回执。"
	}
	return result
}

func publicationActionReview(action PlatformAction) map[string]any {
	grant := publicationSnapshot(action)
	if review := mapValue(grant["publication_review"]); review != nil {
		return review
	}
	spec, change := mapValue(grant["spec"]), mapValue(grant["change"])
	shared := map[string]any{"service": spec["service"], "environment": spec["environment"], "branch": spec["branch"], "commit": grant["commit"], "artifact_id": spec["artifact_id"], "artifact_digest": grant["artifact_digest"], "targets": grant["targets"], "target_digest": grant["target_digest"], "configuration_digest": grant["configuration_digest"], "target_branch": change["target_branch"], "target_commit": change["target_commit"], "workflow": change["template_digest"], "git_identity": change["git_identity"]}
	items := []any{}
	if id := intArg(spec, "change_id", 0); id > 0 {
		items = append(items, map[string]any{"id": id, "service": spec["service"], "title": change["title"], "source_branch": change["source_branch"], "source_commit": change["source_commit"], "digest": fingerprint([]any{change["scope_digest"], change["source_branch"], change["source_commit"], change["mark_ready_draft_digest"]})})
	}
	return map[string]any{"context": fingerprint(shared), "shared": shared, "items": items}
}

func publicationReviewRows(review map[string]any) map[int64]map[string]any {
	rows := make(map[int64]map[string]any)
	items, _ := review["items"].([]any)
	for _, raw := range items {
		item := mapValue(raw)
		rows[intArg(item, "id", 0)] = item
	}
	return rows
}

func publicationChanges(previous, current map[string]any) map[string]any {
	old := publicationReviewRows(previous)
	changed := []any{}
	unchanged := 0
	items, _ := current["items"].([]any)
	for _, raw := range items {
		after := mapValue(raw)
		id := intArg(after, "id", 0)
		before := old[id]
		if before == nil {
			changed = append(changed, map[string]any{"status": "added", "after": after})
		} else if stringArg(before, "digest") != stringArg(after, "digest") {
			changed = append(changed, map[string]any{"status": "modified", "before": before, "after": after})
		} else {
			unchanged++
		}
		delete(old, id)
	}
	items, _ = previous["items"].([]any)
	for _, raw := range items {
		id := intArg(mapValue(raw), "id", 0)
		if old[id] != nil {
			changed = append(changed, map[string]any{"status": "removed", "before": old[id]})
		}
	}
	shared := previous["context"] == nil || previous["context"] != current["context"] || len(changed) == 0
	result := map[string]any{"changed": changed, "unchanged_count": unchanged, "review_shared_conditions": shared}
	if shared && previous["shared"] != nil && current["shared"] != nil {
		result["shared_before"], result["shared_after"] = previous["shared"], current["shared"]
	}
	return result
}

func (s *ToolService) refreshPublication(ctx context.Context, t *AccessToken, old *PlatformAction) (any, bool, error) {
	fresh := *old
	fresh.State, fresh.ConfirmationReason, fresh.Result = "preview", "", nil
	if old.Path == "/api/service-deployments" {
		if err := s.prepareServiceDeployment(ctx, t, mapValue(old.Body["spec"]), &fresh); err != nil {
			return nil, false, err
		}
		if task := stringArg(fresh.Preview, "original_task_id"); task != "" {
			result, err := s.callServiceDeployment(ctx, t, "get_service_deployment", map[string]any{"task_id": task})
			if err == nil {
				err = s.actions.finishAction(old.ID, "success", scrubAny(result), nil)
			}
			return result, true, err
		}
	} else {
		req := mapValue(cloneJSON(old.Body))
		delete(req, "preflight_token")
		path := "/api/delivery/publications/preview"
		if old.Tool == "create_delivery_run" {
			path = "/api/delivery/preview"
		}
		value, err := s.platformRequest(ctx, t, "POST", path, nil, req)
		if err != nil {
			return nil, false, err
		}
		plan := mapValue(value)
		if err = checkPlanApps(t, plan); err != nil {
			return nil, false, err
		}
		if old.Tool == "publish_delivery" {
			if err = publicationReadinessAccess(t, plan); err != nil {
				return nil, false, err
			}
		}
		env := mapValue(plan["environment"])
		if stringArg(env, "name") != old.Query.Get("environment") || env["protected"] == true || (env["purpose"] != "development" && env["purpose"] != "test") {
			return nil, false, fmt.Errorf("目标环境或保护策略已变化")
		}
		token, digest := stringArg(plan, "preflight_token"), stringArg(plan, "execution_digest")
		if blockers, _ := plan["blockers"].([]any); len(blockers) > 0 || token == "" || digest == "" {
			return nil, false, fmt.Errorf("整批预检未通过：%v", plan["blockers"])
		}
		req["preflight_token"] = token
		fresh.Body, fresh.Baseline = req, digest
		fresh.Preview = mapValue(cloneJSON(old.Preview))
		fresh.Preview["plan"] = plan
	}
	if fresh.Baseline == old.Baseline {
		old.Body = fresh.Body
		return nil, false, nil
	}
	before, after := publicationActionReview(*old), publicationActionReview(fresh)
	return s.replaceConfirmation(*old, fresh, before, after)
}

func (s *ToolService) replaceConfirmation(old, fresh PlatformAction, before, after map[string]any) (any, bool, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, false, err
	}
	fresh.ID = hex.EncodeToString(random[:])
	if fresh.Path == "/api/service-deployments" {
		fresh.Body["id"] = fresh.ID
	}
	fresh.State, fresh.ConfirmationReason, fresh.Result = "preview", "", nil
	fresh.ConsentSource = ""
	fresh.Preview["difference"] = publicationChanges(before, after)
	fresh.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()
	if err := s.actions.replacePublication(old.ID, fresh); err != nil {
		return nil, false, err
	}
	return publicationConfirmation(fresh), true, nil
}

func publicationConfirmation(a PlatformAction) map[string]any {
	if a.Tool == "advance_service_deployment" {
		return map[string]any{"confirmation_id": a.ID, "tool": a.Tool, "state": a.State, "expires_at": a.ExpiresAt, "difference": a.Preview["difference"], "warning": "在原准备单继续。核对应用、环境、变更、源提交及目标分支的新旧基线。如果用户已明确同意这份相同差异，直接确认本编号；若有新差异，只询问该差异。"}
	}
	return describePublication(a, map[string]any{"confirmation_id": a.ID, "state": a.State, "tool": a.Tool, "environment": a.Query.Get("environment"), "expires_at": a.ExpiresAt, "preview": a.Preview, "difference": a.Preview["difference"], "warning": "展示变化项及变化的公共条件。用户同意后确认本编号，按完整范围执行本次操作。"})
}

func readinessReview(action PlatformAction) map[string]any {
	if action.Tool == "mark_independent_changes_ready" {
		return map[string]any{"context": action.Query.Get("service"), "items": action.Preview["items"]}
	}
	items := []any{}
	rows, _ := action.Preview["changes"].([]any)
	for _, row := range rows {
		item := mapValue(cloneJSON(row))
		item["digest"] = fingerprint(row)
		items = append(items, item)
	}
	return map[string]any{"context": action.Path, "items": items}
}

func (s *ToolService) refreshReadiness(ctx context.Context, t *AccessToken, action *PlatformAction) (any, bool, error) {
	fresh := *action
	if action.Tool == "mark_work_item_changes_ready" {
		ids := []any{}
		rows, _ := action.Body["changes"].([]any)
		for _, row := range rows {
			ids = append(ids, mapValue(row)["id"])
		}
		args := map[string]any{"work_item_id": json.Number(fmt.Sprint(action.Preview["work_item_id"])), "change_ids": ids}
		if err := s.prepareChangesReady(ctx, t, args, &fresh); err != nil {
			return nil, false, err
		}
	} else {
		fresh.Body = mapValue(cloneJSON(action.Body))
		delete(fresh.Body, "digest")
		value, err := s.platformRequest(ctx, t, "POST", fresh.Path+"/preview", nil, fresh.Body)
		if err != nil {
			return nil, false, err
		}
		fresh.Preview = mapValue(value)
		fresh.Baseline = stringArg(fresh.Preview, "digest")
		if fresh.Baseline == "" {
			return nil, false, fmt.Errorf("缺少就绪预览摘要")
		}
		fresh.Body["digest"] = fresh.Baseline
	}
	if fresh.Baseline == action.Baseline {
		return nil, false, nil
	}
	before, after := readinessReview(*action), readinessReview(fresh)
	if action.Tool == "mark_work_item_changes_ready" && fingerprint(before) == fingerprint(after) {
		action.Body = fresh.Body
		return nil, false, nil
	}
	return s.replaceConfirmation(*action, fresh, before, after)
}

func (s *TokenStore) replacePublication(id string, next PlatformAction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, old := range s.data.Actions {
		if old.ID == id && old.State == "executing" && old.Owner == next.Owner && old.TokenID == next.TokenID {
			s.data.Actions[index].State = "superseded"
			s.data.Actions[index].Result = map[string]any{"confirmation_id": next.ID}
			s.data.Actions = append(s.data.Actions, next)
			if err := s.saveLocked(); err != nil {
				s.data.Actions = s.data.Actions[:len(s.data.Actions)-1]
				s.data.Actions[index] = old
				return err
			}
			return nil
		}
	}
	return fmt.Errorf("原确认状态已变化，请查询原编号")
}
