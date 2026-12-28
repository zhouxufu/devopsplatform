package devtools

import (
	"net/url"
	"strings"
	"testing"
)

func assertReleasePromptPolicy(t *testing.T, result map[string]any) {
	t.Helper()
	decision := mapValue(mapValue(result["delivery_context"])["decision"])
	if decision["on_matching_release_instruction"] != "submit_without_prompt" || decision["decision"] != "allow" || decision["next_action"] != "confirm_platform_action" || !strings.Contains(stringArg(result, "warning"), "发开发") || !strings.Contains(stringArg(result, "warning"), "发测试") {
		t.Fatal("missing release instruction guidance", decision, result["warning"])
	}
}
func TestReleasePromptPolicy(t *testing.T) {
	for _, env := range []string{"test", "dev"} {
		for _, scenario := range []string{"matched", "delta", "blocked", "production", "protected", "prior_unknown", "target_name", "not_submittable", "different_target", "preview_only", "other_operation", "human"} {
			t.Run(env+"_"+scenario, func(t *testing.T) {
				server := map[string]any{"decision": "allow", "next_action": "confirm_platform_action"}
				context := map[string]any{"protocol_version": "devops-delivery-context/v1", "environment": env, "state": "preview", "decision": server}
				target := map[string]any{"name": env}
				plan := map[string]any{"delivery_context": context, "environment": target, "publication_review": map[string]any{"items": []any{map[string]any{"id": 45, "service": "orders", "kind": "code"}, map[string]any{"id": 46, "service": "goods", "kind": "mysql"}}}}
				a := PlatformAction{Tool: "publish_delivery", ID: "id", State: "preview", Owner: "alice", Query: url.Values{"environment": {env}}, Path: "/api/delivery/publications", Baseline: "digest", Preview: map[string]any{"plan": plan}}
				switch scenario {
				case "delta":
					a.Preview["difference"] = map[string]any{"decision": map[string]any{"decision": "requires_delta", "next_action": "confirm_changed_items"}}
				case "blocked":
					server["decision"] = "blocked"
					server["next_action"] = "resolve_blockers"
				case "production":
					target["purpose"] = "production"
				case "protected":
					target["protected"] = true
				case "prior_unknown":
					a.PriorUncertainID = "unknown"
				case "target_name":
					target["name"] = "other"
				case "not_submittable":
					a.Preview["can_submit"] = false
				case "different_target":
					context["environment"] = "elsewhere"
				case "preview_only":
					a.Tool = "preview_delivery"
				case "other_operation":
					a.Tool = "create_delivery_run"
				case "human":
					server["decision"] = "requires_approval"
					server["next_action"] = "wait_for_approval"
				}
				out := map[string]any{}
				attachPreviewContext(a, out)
				result := mapValue(cloneJSON(out))
				if scenario == "matched" {
					assertReleasePromptPolicy(t, result)
					if err := validateReleaseInstruction(a, result["release_instruction_scope"]); err != nil {
						t.Fatal(err)
					}
					scope := mapValue(result["release_instruction_scope"])
					delete(scope, "resource_change_ids")
					if validateReleaseInstruction(a, scope) == nil {
						t.Fatal("missing frozen resource accepted")
					}
				} else if result["release_instruction_scope"] != nil || mapValue(mapValue(result["delivery_context"])["decision"])["on_matching_release_instruction"] != nil {
					t.Fatal("unexpected release instruction", scenario)
				}
			})
		}
	}
}
