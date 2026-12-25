package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"time"
)

func (s *ToolService) preparationRetryReview(ctx context.Context, token *AccessToken, task, body map[string]any) (map[string]any, error) {
	id, digest := stringArg(task, "id"), stringArg(body, "retry_preparation_digest")
	grant := mapValue(task["grant"])
	spec := mapValue(grant["spec"])
	if id == "" || stringArg(task, "owner") != token.Owner || stringArg(task, "authority_key_id") != token.ID ||
		digest == "" || digest != stringArg(task, "retry_preparation_digest") || intArg(task, "revision", 0) != intArg(body, "revision", -1) {
		return nil, fmt.Errorf("请核对原任务的修订、授权身份和只读分支失败回执")
	}
	if err := deploymentGrantAccess(token, grant); err != nil {
		return nil, err
	}
	value, err := s.platformRequest(ctx, token, "POST", "/api/service-deployments/"+id+"/preparation-retry-preview", nil, map[string]any{"revision": body["revision"], "retry_preparation_digest": digest})
	if err != nil {
		return nil, err
	}
	review := mapValue(value)
	if stringArg(review, "task_id") != id || stringArg(review, "retry_preparation_digest") != digest ||
		intArg(review, "revision", -1) != intArg(task, "revision", 0) || intArg(review, "preparation_id", -1) != intArg(task, "preparation_id", 0) ||
		intArg(review, "change_id", 0) != intArg(spec, "change_id", -1) || stringArg(review, "service") != stringArg(spec, "service") ||
		stringArg(review, "environment") != stringArg(spec, "environment") || stringArg(review, "previous_target_commit") == "" ||
		stringArg(review, "target_commit") == "" || stringArg(review, "digest") == "" {
		return nil, fmt.Errorf("恢复预览与原准备单的修订或发布范围不符")
	}
	return review, nil
}

func preparationRetryAction(token *AccessToken, review map[string]any) (PlatformAction, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return PlatformAction{}, err
	}
	id := hex.EncodeToString(nonce[:])
	return PlatformAction{
		ID: id, Tool: "advance_service_deployment", Scope: "delivery:execute", Owner: token.Owner, TokenID: token.ID,
		State: "preview", Method: "POST", Path: "/api/service-deployments/" + stringArg(review, "task_id") + "/advance",
		Query:     url.Values{"service": {stringArg(review, "service")}, "environment": {stringArg(review, "environment")}},
		ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), Baseline: stringArg(review, "digest"),
		Body:    map[string]any{"revision": review["revision"], "retry_preparation_digest": review["retry_preparation_digest"], "reviewed_retry_digest": review["digest"], "confirmation_id": id},
		Preview: map[string]any{"difference": review},
	}, nil
}

func (s *ToolService) previewPreparationRetry(token *AccessToken, review map[string]any) (any, error) {
	if s.actions == nil {
		return nil, fmt.Errorf("操作确认存储不可用")
	}
	action, err := preparationRetryAction(token, review)
	if err != nil {
		return nil, err
	}
	action, err = s.actions.storeAction(action)
	if err != nil {
		return nil, err
	}
	if action.State != "preview" {
		return s.actions.actionStatus(token, action.ID)
	}
	return publicationConfirmation(action), nil
}

func (s *ToolService) refreshPreparationRetry(ctx context.Context, token *AccessToken, action PlatformAction) (any, bool, error) {
	id := stringArg(mapValue(action.Preview["difference"]), "task_id")
	value, err := s.platformRequest(ctx, token, "GET", "/api/service-deployments/"+id, nil, nil)
	if err != nil {
		return nil, false, err
	}
	task := attachServiceDeploymentContext(token, mapValue(value))
	if task["recovery"] != nil || stringArg(task, "state") != "blocked" {
		return nil, false, fmt.Errorf("请核对原部署回执")
	}
	review, err := s.preparationRetryReview(ctx, token, task, action.Body)
	if err != nil || stringArg(review, "digest") == action.Baseline {
		return nil, false, err
	}
	next, err := preparationRetryAction(token, review)
	if err != nil {
		return nil, false, err
	}
	if err := s.actions.replacePublication(action.ID, next); err != nil {
		return nil, false, err
	}
	return publicationConfirmation(next), true, nil
}
