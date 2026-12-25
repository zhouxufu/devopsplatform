package devtools

import (
	"encoding/json"
	"strings"
)

type previewProblem struct {
	Phase    string `json:"phase"`
	Code     string `json:"code"`
	ChangeID int64  `json:"change_id,omitempty"`
	Message  string `json:"message"`
	State    string `json:"state"`
}
type previewProblems []previewProblem

func (items previewProblems) Error() string {
	messages := []string{}
	for _, item := range items {
		if item.State != "passed" && strings.TrimSpace(item.Message) != "" {
			messages = append(messages, item.Message)
		}
	}
	if len(messages) == 0 {
		return "预检阻塞"
	}
	return strings.Join(messages, "；")
}
func (items previewProblems) result() map[string]any {
	payload := map[string]any{"state": "blocked", "can_submit": false, "checks": items, "error": items.Error(), "contract_version": 2}
	encoded, _ := json.Marshal(payload)
	return map[string]any{"isError": true, "structuredContent": payload, "content": []map[string]any{{"type": "text", "text": string(encoded)}}}
}
func previewBlockers(phase string, blockers []any) error {
	var items previewProblems
	for _, value := range blockers {
		if message, ok := value.(string); ok {
			items = append(items, previewProblem{Phase: phase, Code: "PREFLIGHT_BLOCKED", Message: scrubString(message), State: "blocked"})
		}
	}
	if len(items) == 0 {
		items = append(items, previewProblem{Phase: phase, Code: "PREFLIGHT_BLOCKED", Message: "预检阻塞", State: "blocked"})
	}
	return items
}
