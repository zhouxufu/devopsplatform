package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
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
		rows[integerValue(item["id"])] = item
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
		id := integerValue(after["id"])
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
		id := integerValue(mapValue(raw)["id"])
		if old[id] != nil {
			changed = append(changed, map[string]any{"status": "removed", "before": old[id]})
		}
	}
	shared := previous["context"] == nil || previous["context"] != current["context"]
	result := map[string]any{"changed": changed, "unchanged_count": unchanged, "review_shared_conditions": shared}
	changedIDs := []int64{}
	changedSet := map[int64]bool{}
	for _, row := range changed {
		entry := mapValue(row)
		item := mapValue(entry["after"])
		if item == nil {
			item = mapValue(entry["before"])
		}
		if id := integerValue(item["id"]); id > 0 {
			changedIDs = append(changedIDs, id)
			changedSet[id] = true
		}
	}
	reusedIDs := []int64{}
	if rows, ok := current["items"].([]any); ok {
		for _, raw := range rows {
			id := integerValue(mapValue(raw)["id"])
			if id > 0 && !containsInt64(changedIDs, id) {
				reusedIDs = append(reusedIDs, id)
			}
		}
	}
	byID := map[int64]map[string]any{}
	for _, raw := range currentItems(current) {
		item := mapValue(raw)
		byID[integerValue(item["id"])] = item
	}
	affected := map[int64]bool{}
	for id := range changedSet {
		affected[id] = true
	}
	previousByID := map[int64]map[string]any{}
	for _, raw := range anySlice(previous["items"]) {
		item := mapValue(raw)
		previousByID[integerValue(item["id"])] = item
	}
	for expanded := true; expanded; {
		expanded = false
		for _, graph := range []map[int64]map[string]any{previousByID, byID} {
			for id, item := range graph {
				if affected[id] {
					continue
				}
				for _, raw := range anySlice(item["prerequisites"]) {
					if affected[integerValue(raw)] {
						affected[id], expanded = true, true
						break
					}
				}
			}
		}
	}
	affectedIDs := make([]int64, 0, len(affected))
	for id := range affected {
		affectedIDs = append(affectedIDs, id)
	}
	reusable := reusedIDs[:0]
	for _, id := range reusedIDs {
		if !affected[id] {
			reusable = append(reusable, id)
		}
	}
	reusedIDs = reusable
	sort.Slice(affectedIDs, func(i, j int) bool { return affectedIDs[i] < affectedIDs[j] })
	sort.Slice(changedIDs, func(i, j int) bool { return changedIDs[i] < changedIDs[j] })
	sort.Slice(reusedIDs, func(i, j int) bool { return reusedIDs[i] < reusedIDs[j] })
	decision, next := "requires_delta", "confirm_changed_items"
	if shared {
		decision, next = "requires_shared_recheck", "review_shared_conditions"
	}
	result["decision"] = map[string]any{"decision": decision, "changed_ids": changedIDs, "affected_ids": affectedIDs, "reused_ids": reusedIDs, "next_action": next}
	if shared && previous["shared"] != nil && current["shared"] != nil {
		result["shared_before"], result["shared_after"] = previous["shared"], current["shared"]
	}
	return result
}

func currentItems(review map[string]any) []any { rows, _ := review["items"].([]any); return rows }
func anySlice(value any) []any                 { rows, _ := value.([]any); return rows }
func integerValue(value any) int64 {
	if row := mapValue(value); row != nil {
		if id := integerValue(row["change_id"]); id > 0 {
			return id
		}
		return integerValue(row["id"])
	}
	switch number := value.(type) {
	case int64:
		return number
	case int:
		return int64(number)
	case float64:
		return int64(number)
	case json.Number:
		parsed, _ := number.Int64()
		return parsed
	case string:
		parsed, _ := strconv.ParseInt(number, 10, 64)
		return parsed
	default:
		return 0
	}
}

func containsInt64(values []int64, wanted int64) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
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
	result := map[string]any{"confirmation_id": a.ID, "state": a.State, "tool": a.Tool, "environment": a.Query.Get("environment"), "expires_at": a.ExpiresAt, "preview": a.Preview, "difference": a.Preview["difference"], "warning": "展示变化项及变化的公共条件。用户同意后确认本编号，按完整范围执行本次操作。"}
	if context := publicationDeliveryContext(a.Preview["plan"]); context != nil {
		result["delivery_context"] = context
	}
	return describePublication(a, result)
}

func publicationDeliveryContext(value any) any {
	current := value
	for depth := 0; depth < 4; depth++ {
		plan := mapValue(current)
		if plan == nil {
			return nil
		}
		if context := plan["delivery_context"]; context != nil {
			return context
		}
		if nested := plan["plan"]; nested != nil {
			current = nested
			continue
		}
		return nil
	}
	return nil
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
