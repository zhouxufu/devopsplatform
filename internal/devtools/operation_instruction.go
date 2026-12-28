package devtools

import (
	"fmt"
	"maps"
	"strings"
)

// The client matches the user's instruction against a preview. The server
// binds that match to a single stored action, not to a tool or a whole session.
func operationInstruction(a PlatformAction) string {
	if a.Baseline == "" || a.ID == "" || a.Owner == "" || a.PriorUncertainID != "" || a.Body["confirm_protected"] == true || a.Preview["difference"] != nil {
		return ""
	}
	env := a.Query.Get("environment")
	switch a.Tool {
	case "report_changes", "add_work_item_changes":
		rows, _ := a.Body["changes"].([]any)
		if len(rows) == 0 {
			return ""
		}
		for _, r := range rows {
			c := mapValue(r)
			if c["status"] != "draft" || c["id"] != nil || (c["delivery_ownership"] != nil && mapValue(c["delivery_ownership"])["mode"] != "draft") {
				return ""
			}
		}
	case "maintain_change":
		before := mapValue(a.Preview["before"])
		if a.Body["action"] != "edit" || before["status"] != "draft" || before["owner"] != a.Owner || a.Body["work_item_ids"] != nil || a.Body["origin_work_item_id"] != nil {
			return ""
		}
		for _, k := range []string{"patch", "change"} {
			if _, changed := mapValue(a.Body[k])["delivery_ownership"]; changed {
				return ""
			}
		}
	case "sync_api_handoff":
		if env == "" || a.Body["environment"] != env || a.Body["expected_digest"] != a.Baseline || mapValue(a.Preview["handoff"])["owner"] != a.Owner {
			return ""
		}
	case "report_api_document", "patch_api_document":
		if env == "" || a.Query.Get("expected_maintainer_digest") == "" || a.Preview["truncated"] == true || intArg(mapValue(a.Preview["summary"]), "removed", 0) > 0 {
			return ""
		}
		changes, _ := a.Preview["maintainer_changes"].([]any)
		for _, c := range changes {
			if b := stringArg(mapValue(c), "before"); b != "" && b != stringArg(mapValue(c), "after") {
				return ""
			}
		}
	case "save_api_test_case", "save_api_test_suite", "save_api_test_layout":
		if env == "" {
			return ""
		}
		if a.Tool != "save_api_test_layout" && a.Method == "PUT" {
			old := mapValue(a.Preview["before"])
			if c := mapValue(old["case"]); c != nil {
				old = c
			}
			if old["owner"] != a.Owner && old["created_by"] != a.Owner {
				return ""
			}
			if owner := stringArg(old, "owner"); owner != "" && owner != a.Owner {
				return ""
			}
		}
	case "execute_api_test":
		if env == "" || a.Preview["target"] == nil && !a.TestingScenario {
			return ""
		}
	case "record_delivery_manual_step":
		if env == "" || a.Preview["manual_receipt"] != true || stringArg(mapValue(a.Body["readback"]), "outcome") != "matched" || a.Preview["readback"] == nil {
			return ""
		}
	case "configure_application_resources":
		if !isNewESReference(a) {
			return ""
		}
	case "apply_es_mapping", "trigger_xxl_job_once":
		if env == "" || env != a.Body["environment"] || a.Query.Get("service") != a.Body["service"] || a.Body["expected_digest"] != a.Baseline || stringArg(a.Body, "request_id") == "" {
			return ""
		}
	case "trigger_build":
		if a.Body["auto_deploy"] != false || strings.TrimSpace(stringArg(a.Body, "branch")) == "" {
			return ""
		}
	default:
		return ""
	}
	return fingerprint([]any{a.ID, operationReviewDigest(a)})
}

// Stable across a fresh preview only when the full target, policy, caller,
// body and baseline agree. Never accept this comparison digest for execution.
func operationReviewDigest(a PlatformAction) string {
	q := a.Query
	if (a.Tool == "report_api_document" || a.Tool == "patch_api_document") && q.Get("report_id") == a.ID {
		q = maps.Clone(q)
		q.Del("report_id")
	}
	body := a.Body
	if a.Tool == "execute_api_test" && body["request_id"] == a.ID {
		body = maps.Clone(body)
		delete(body, "request_id")
	}
	return fingerprint([]any{a.TokenID, a.Owner, a.Tool, a.Method, a.Path, q.Encode(), a.Baseline, body, a.TestingServices})
}

func describeInstruction(a PlatformAction, result map[string]any) map[string]any {
	if a.PriorUncertainID != "" {
		result["prior_uncertain_id"] = a.PriorUncertainID
		result["warning"] = "上次操作结果未知，请用 prior_uncertain_id 查询原回执并核对目标记录。禁止自动重放，仅在核对后用户明确要求重新执行时确认本次预览。"
		return result
	}
	if digest := operationInstruction(a); digest != "" {
		result["operation_instruction_scope"] = digest
		result["operation_review_digest"] = operationReviewDigest(a)
		result["warning"] = "仅匹配当前明确指令且目标和内容一致时，将 operation_instruction_scope 原值作为 operation_instruction 调用 confirm_platform_action，不重复询问。构建、执行测试、写入 ES 和单次触发任务均需用户明确要求该项操作；仅保存不执行。涉及环境仅限非受保护开发/测试。预览、歧义、越界或权限变化时不自动提交。"
	}
	return result
}

func validateOperationInstruction(a PlatformAction, value any) error {
	digest, ok := value.(string)
	if !ok || digest == "" || digest != operationInstruction(a) {
		return fmt.Errorf("本次操作指令与冻结预览不匹配或操作不支持复用授权")
	}
	return nil
}

func isNewESReference(a PlatformAction) bool {
	env := a.Query.Get("environment")
	bindings, _ := a.Body["bindings"].([]any)
	reqs, _ := a.Body["requirements"].([]any)
	before, ok := a.Preview["before"].([]any)
	if env == "" || a.Body["environment"] != env || !ok || len(before) != 0 || len(bindings) != 1 || len(reqs) != 1 || a.Preview["no_execution"] != true {
		return false
	}
	b, r := mapValue(bindings[0]), mapValue(reqs[0])
	cfg := mapValue(b["config"])
	return r["kind"] == "elasticsearch" && r["alias"] == b["alias"] && r["required"] != true && r["sources"] == nil && b["environment"] == env && stringArg(cfg, "index") != "" && stringArg(cfg, "nacos_alias") != "" && len(stringArg(cfg, "source_digest")) == 64
}
