package devtools

import (
	"context"
	"fmt"
	"net/url"
)

// A run may still say running while a failed release is paused for recovery.
// Use the actual execution ID, never the preparation ID or application number.
func failedDeployments(run map[string]any) []map[string]any {
	if run["status"] != "running" && run["status"] != "failed" {
		return nil
	}
	var failed []map[string]any
	steps, _ := run["steps"].([]any)
	for _, row := range steps {
		step := mapValue(row)
		switch step["status"] {
		case "uncertain", "timed_out", "needs_review", "executing":
			return nil
		}
		if stringArg(step, "superseded_by") == "" && step["kind"] == "deploy" && step["status"] == "failed" && intArg(step, "release_id", 0) > 0 && step["manual_recovery"] == nil {
			failed = append(failed, step)
		}
	}
	return failed
}

func attachDeploymentRecovery(t *AccessToken, run map[string]any) {
	target := mapValue(mapValue(run["plan"])["environment"])
	if target["protected"] != false || target["purpose"] != "development" && target["purpose"] != "test" || run["owner"] != t.Owner && t.role != "admin" {
		return
	}
	var choices []any
	for _, step := range failedDeployments(run) {
		args := map[string]any{"environment": target["name"], "run_id": run["id"], "release_id": step["release_id"]}
		choices = append(choices, map[string]any{"service": step["service"], "node_id": step["node_id"], "diagnostics": map[string]any{"tool": "get_release_diagnostics", "arguments": map[string]any{"environment": target["name"], "service": step["service"], "release_id": step["release_id"]}}, "tool": "preview_delivery_deployment_retry", "arguments": args})
	}
	if len(choices) > 0 {
		if t.HasScope("delivery:execute") {
			for _, raw := range choices {
				choice := mapValue(raw)
				choice["retry_tool"] = "retry_delivery_deployment"
				choice["on_matching_release_instruction"] = "submit_without_prompt"
			}
		}
		run["deployment_recovery"] = choices
	}
}

func (s *ToolService) deploymentRetry(ctx context.Context, t *AccessToken, args map[string]any, a *PlatformAction) (map[string]any, error) {
	if !t.HasScope("delivery:read") {
		return nil, fmt.Errorf("需要 delivery:read 核对原执行单")
	}
	id, err := positiveID(args, "run_id")
	if err != nil {
		return nil, err
	}
	env := stringArg(args, "environment")
	if err = s.deliveryEnvironment(ctx, t, env); err != nil {
		return nil, err
	}
	if _, ok := args["release_id"]; ok {
		if _, err = positiveID(args, "release_id"); err != nil {
			return nil, err
		}
	}
	raw, err := s.platformRequest(ctx, t, "GET", "/api/delivery/runs/"+id, nil, nil)
	if err != nil {
		return nil, err
	}
	run := mapValue(raw)
	plan := mapValue(run["plan"])
	target := mapValue(plan["environment"])
	if intArg(run, "id", 0) != intArg(args, "run_id", -1) || run["owner"] != t.Owner && t.role != "admin" || plan["preparation_request"] != nil || target["name"] != env || target["protected"] != false || target["purpose"] != "development" && target["purpose"] != "test" {
		return nil, fmt.Errorf("请使用发起人或管理员身份核对原开发或测试执行单")
	}
	if err = checkPlanApps(t, plan); err != nil {
		return nil, err
	}
	var step map[string]any
	for _, f := range failedDeployments(run) {
		if rid := intArg(args, "release_id", 0); rid != 0 && rid != intArg(f, "release_id", 0) {
			continue
		}
		if step != nil {
			return nil, fmt.Errorf("存在多个失败应用，请从 deployment_recovery 指定 release_id")
		}
		step = f
	}
	if step == nil {
		return nil, fmt.Errorf("未找到匹配的明确失败应用，请回读原单，不重试在途或未知结果")
	}
	service, node := stringArg(step, "service"), stringArg(step, "node_id")
	rid, _ := positiveID(step, "release_id")
	var artifact int64
	apps, _ := plan["services"].([]any)
	for _, app := range apps {
		if mapValue(app)["service"] == service {
			artifact = intArg(mapValue(mapValue(app)["artifact"]), "id", 0)
		}
	}
	if service == "" || node == "" || artifact < 1 || stringArg(run, "digest") == "" || intArg(run, "revision", 0) < 1 {
		return nil, fmt.Errorf("原发布快照不完整")
	}
	path := "/api/delivery/mcp/runs/" + id
	query := url.Values{"environment": {env}, "node_id": {node}, "service": {service}, "release_id": {rid}}
	raw, err = s.platformRequest(ctx, t, "GET", path+"/retry-preview", query, nil)
	if err != nil {
		return nil, err
	}
	p := mapValue(raw)
	hosts, _ := p["targets"].([]any)
	digest := stringArg(p, "retry_digest")
	if digest == "" || len(hosts) == 0 || p["environment"] != env || p["service"] != service || p["node_id"] != node || p["digest"] != run["digest"] || intArg(p, "run_id", 0) != intArg(run, "id", 0) || intArg(p, "revision", 0) != intArg(run, "revision", 0) || intArg(p, "release_id", 0) != intArg(step, "release_id", 0) || intArg(p, "artifact_id", 0) != artifact {
		return nil, fmt.Errorf("重试范围与原发布不一致，请重新核对")
	}
	if a != nil {
		a.Path = path + "/retry-deployment"
		a.Query = url.Values{"environment": {env}, "service": {service}}
		a.Body = map[string]any{"confirm": true, "node_id": node, "service": service, "release_id": p["release_id"], "revision": p["revision"], "digest": p["digest"], "retry_digest": digest}
		a.Preview = p
		a.Baseline = digest
	}
	return p, nil
}
