package devtools

import (
	"encoding/json"
	"testing"
)

func TestPlanIssuesNeverOfferConfirmation(test *testing.T) {
	report := previewProblems{{Phase: "plan", Code: "NODE_MISSING", ChangeID: 121, State: "blocked", Message: "节点缺失"}, {Phase: "build", Code: "BUILD_RESULT", State: "deferred", Message: "待构建"}}
	result := report.result()
	content := result["content"].([]map[string]any)
	var payload struct {
		Checks       previewProblems
		CanSubmit    bool   `json:"can_submit"`
		Confirmation string `json:"confirmation_id"`
	}
	if json.Unmarshal([]byte(content[0]["text"].(string)), &payload) != nil || len(payload.Checks) != 2 || payload.Checks[1].State != "deferred" || result["isError"] != true || payload.CanSubmit || payload.Confirmation != "" {
		test.Fatal(result)
	}
}
