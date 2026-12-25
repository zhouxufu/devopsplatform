package devtools

import "testing"

func TestDeliveryContextFromRunUsesOriginalReceipt(t *testing.T) {
	run := map[string]any{"id": "34", "revision": "3", "digest": "sha256:test", "status": "failed", "plan": map[string]any{"preparation_run_id": "33", "scope": map[string]any{"type": "work_items", "work_items": []any{map[string]any{"id": "28"}}, "changes": []any{map[string]any{"id": "78", "service": "estate-bus"}}}, "environment": map[string]any{"name": "test"}}, "steps": []any{map[string]any{"node_id": "deploy-orders", "kind": "deploy", "status": "failed", "release_id": "85"}}}
	context := deliveryContextFromRun(run)
	if context.TaskRef != "delivery:33" || context.PlanRevision != 3 || context.Attempt != 0 || context.State != "failed" || context.Decision.Decision != "blocked" || context.Decision.NextAction != "inspect_original_receipt" {
		t.Fatalf("unexpected context: %+v", context)
	}
	if len(context.Evidence) != 4 || context.Evidence[0].Ref != "delivery:34" || context.Evidence[1].Ref != "preparation:33" || context.Evidence[2].Ref != "delivery:34/node:deploy-orders" || context.Evidence[3].Ref != "release:85" {
		t.Fatalf("missing original evidence: %+v", context.Evidence)
	}
}

func TestUncertainDeliveryContextNeverAllowsReplay(t *testing.T) {
	for _, test := range []struct {
		status   string
		decision string
		next     string
	}{{"uncertain", "uncertain", "read_original_receipt"}, {"interrupted", "blocked", "inspect_original_receipt"}, {"paused", "in_progress", "get_delivery_run"}, {"waiting_manual", "in_progress", "get_delivery_run"}, {"waiting_next_batch", "in_progress", "get_delivery_run"}, {"running", "in_progress", "get_delivery_run"}, {"success", "complete", "none"}, {"", "uncertain", "read_original_receipt"}} {
		context := deliveryContextFromRun(map[string]any{"id": "9", "status": test.status, "plan": map[string]any{"environment": map[string]any{"name": "test"}}})
		if context.Decision.Decision != test.decision || context.Decision.NextAction != test.next {
			t.Fatalf("status %q mapped unsafely: %+v", test.status, context.Decision)
		}
	}
}

func TestDeliveryContextDirectWrite(t *testing.T) {
	for _, state := range []string{"future", "uncertain", ""} {
		out := map[string]any{"state": state, "receipt_unknown": true}
		attachWriteReceipt("save_work_design", out)
		if mapValue(mapValue(out["delivery_context"])["decision"])["next_action"] != "read_original_receipt" {
			t.Fatal(out)
		}
	}
}

func TestActionReceiptNeverReusesPreviewOnUncertainty(t *testing.T) {
	for _, state := range []string{"uncertain", "executing", "future"} {
		a := PlatformAction{ID: "original", State: state, Tool: "publish_delivery", Preview: map[string]any{"plan": map[string]any{"delivery_context": map[string]any{"state": "preview"}}}}
		out := map[string]any{}
		attachActionContext(&AccessToken{}, a, out)
		c := mapValue(cloneJSON(out["delivery_context"]))
		if c["task_ref"] != "action:original" || mapValue(c["decision"])["next_action"] != "read_original_receipt" {
			t.Fatal(out)
		}
	}
}
