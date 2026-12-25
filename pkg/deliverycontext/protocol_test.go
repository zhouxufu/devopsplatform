package deliverycontext

import "testing"

func TestDecisionForRunStateFailsClosed(t *testing.T) {
	tests := []struct {
		state, decision, next string
	}{
		{"pending_approval", "requires_approval", "wait_for_approval"},
		{"awaiting_approval", "requires_approval", "wait_for_approval"},
		{"failed", "blocked", "inspect_original_receipt"},
		{"uncertain", "uncertain", "read_original_receipt"},
		{"", "uncertain", "read_original_receipt"},
		{"future-state", "uncertain", "read_original_receipt"},
		{"running", "in_progress", "get_delivery_run"},
		{"success", "complete", "none"},
	}
	for _, test := range tests {
		t.Run(test.state, func(t *testing.T) {
			decision := DecisionForRunState(test.state)
			if decision.Decision != test.decision || decision.NextAction != test.next {
				t.Fatalf("DecisionForRunState(%q) = %+v", test.state, decision)
			}
		})
	}
}
