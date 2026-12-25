package devtools

import "testing"

func TestDeliveryContextFromRunUsesOriginalReceipt(t *testing.T) {
	run := map[string]any{"id": int64(34), "revision": int64(3), "digest": "sha256:test", "status": "failed", "plan": map[string]any{"preparation_run_id": int64(33), "scope": map[string]any{"type": "work_items", "work_items": []any{map[string]any{"id": int64(28)}}, "changes": []any{map[string]any{"id": int64(78), "service": "estate-bus"}}}, "environment": map[string]any{"name": "test"}}, "steps": []any{map[string]any{"kind": "deploy", "status": "failed", "release_id": int64(85)}}}
	context := deliveryContextFromRun(run)
	if context.TaskRef != "delivery:34" || context.PlanRevision != 3 || context.Attempt != 0 || context.State != "failed" || context.Decision.Decision != "blocked" || context.Decision.NextAction != "inspect_original_receipt" {
		t.Fatalf("unexpected context: %+v", context)
	}
	if len(context.Evidence) != 3 || context.Evidence[0].Ref != "delivery:34" || context.Evidence[2].Ref != "release:85" {
		t.Fatalf("missing original evidence: %+v", context.Evidence)
	}
}
