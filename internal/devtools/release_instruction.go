package devtools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

type releaseInstruction struct {
	Environment       string   `json:"environment"`
	Services          []string `json:"services"`
	ChangeIDs         []int64  `json:"change_ids,omitempty"`
	ResourceChangeIDs []int64  `json:"resource_change_ids,omitempty"`
	Branch            string   `json:"branch,omitempty"`
	ArtifactID        int64    `json:"artifact_id,omitempty"`
	Digest            string   `json:"digest"`
}

func releaseInstructionSchema() map[string]any {
	id := map[string]any{"type": "integer", "minimum": 1}
	ids := map[string]any{"type": "array", "items": id, "maxItems": 200}
	return objectSchema(map[string]any{
		"environment":         map[string]any{"type": "string"},
		"services":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 200},
		"change_ids":          ids,
		"resource_change_ids": ids,
		"branch":              map[string]any{"type": "string"},
		"artifact_id":         id,
		"digest":              map[string]any{"type": "string"},
	}, "environment", "services", "digest")
}

func (scope *releaseInstruction) sort() {
	slices.Sort(scope.Services)
	slices.Sort(scope.ChangeIDs)
	slices.Sort(scope.ResourceChangeIDs)
}

func releasePreviewAccess(t *AccessToken, a PlatformAction) error {
	if !t.HasScope(a.Scope) {
		return fmt.Errorf("当前令牌没有原发布权限")
	}
	if a.Tool == "publish_delivery" {
		if err := publicationAccess(t, a.Query.Get("environment")); err != nil {
			return err
		}
	}
	if a.Path == "/api/service-deployments" {
		return deploymentGrantAccess(t, a.Preview)
	}
	return nil
}

func releaseInstructionScope(action PlatformAction) *releaseInstruction {
	if (action.Tool != "publish_delivery" && action.Tool != "deploy_service" && action.Tool != "retry_delivery_deployment") || action.Preview["difference"] != nil || action.Baseline == "" {
		return nil
	}
	if action.Body["confirm_protected"] == true || action.PriorUncertainID != "" {
		return nil
	}
	if raw := mapValue(cloneJSON(publicationDeliveryContext(action.Preview))); raw != nil {
		decision := mapValue(raw["decision"])
		if state := stringArg(raw, "state"); state != "" && state != "preview" {
			return nil
		}
		if choice := stringArg(decision, "decision"); choice != "" && choice != "allow" {
			return nil
		}
		if next := stringArg(decision, "next_action"); next != "" && next != "confirm_platform_action" {
			return nil
		}
		if env := stringArg(raw, "environment"); env != "" && env != action.Query.Get("environment") {
			return nil
		}
	}
	env := action.Query.Get("environment")
	if env == "" {
		return nil
	}
	scope := &releaseInstruction{Environment: env, Digest: action.Baseline}
	if action.Tool == "retry_delivery_deployment" {
		service := stringArg(action.Body, "service")
		scope.ArtifactID = intArg(action.Preview, "artifact_id", 0)
		if service == "" || service != action.Preview["service"] || env != action.Preview["environment"] || scope.ArtifactID <= 0 || action.Body["retry_digest"] != action.Baseline || action.Preview["retry_digest"] != action.Baseline {
			return nil
		}
		scope.Services = []string{service}
		return scope
	}
	plan := publicationSnapshot(action)
	target := mapValue(plan["environment"])
	if name := stringArg(target, "name"); name != "" && name != env {
		return nil
	}
	if target["protected"] == true || target["purpose"] == "production" || plan["can_submit"] == false || action.Preview["can_submit"] == false {
		return nil
	}
	spec := mapValue(plan["spec"])
	if actual := stringArg(spec, "environment"); actual != "" && actual != env {
		return nil
	}
	if service := stringArg(spec, "service"); service != "" {
		scope.Services = append(scope.Services, service)
	}
	rows, _ := mapValue(plan["publication_review"])["items"].([]any)
	for _, raw := range rows {
		item := mapValue(raw)
		id, service, kind := intArg(item, "id", 0), stringArg(item, "service"), stringArg(item, "kind")
		if id <= 0 || service == "" || kind == "" {
			return nil
		}
		scope.Services = append(scope.Services, service)
		scope.ChangeIDs = append(scope.ChangeIDs, id)
		if kind != "code" && kind != "artifact" {
			scope.ResourceChangeIDs = append(scope.ResourceChangeIDs, id)
		}
	}
	for _, list := range []any{plan["services"], mapValue(mapValue(plan["change"])["publication_scope"])["applications"]} {
		apps, _ := list.([]any)
		for _, raw := range apps {
			if name := stringArg(mapValue(raw), "service"); name != "" {
				scope.Services = append(scope.Services, name)
			}
		}
	}
	if len(scope.ChangeIDs) == 0 {
		switch stringArg(spec, "mode") {
		case "change":
			id := intArg(spec, "change_id", 0)
			if id <= 0 || spec["delivery"] != nil {
				return nil
			}
			scope.ChangeIDs = []int64{id}
		case "build":
			scope.Branch = stringArg(spec, "branch")
			if scope.Branch == "" {
				return nil
			}
		case "artifact":
			scope.ArtifactID = intArg(spec, "artifact_id", 0)
			if scope.ArtifactID <= 0 {
				return nil
			}
		default:
			return nil
		}
	}
	if len(scope.Services) == 0 {
		return nil
	}
	scope.sort()
	scope.Services = slices.Compact(scope.Services)
	return scope
}

func validateReleaseInstruction(action PlatformAction, input any) error {
	want := releaseInstructionScope(action)
	if want == nil {
		return fmt.Errorf("这份预览需要用户核对操作或差异，原发布指令不适用")
	}
	var supplied releaseInstruction
	data, err := json.Marshal(input)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err != nil || decoder.Decode(&supplied) != nil {
		return fmt.Errorf("发布指令范围无效")
	}
	supplied.sort()
	if fingerprint(want) != fingerprint(supplied) {
		return fmt.Errorf("原发布指令与冻结范围、资源或摘要不一致，请核对差异")
	}
	return nil
}
