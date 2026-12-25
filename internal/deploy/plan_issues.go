package deploy

import (
	"cmp"
	"slices"
	"strings"
)

type planIssue struct {
	Phase    string `json:"phase"`
	Code     string `json:"code"`
	ChangeID int64  `json:"change_id,omitempty"`
	Message  string `json:"message"`
	State    string `json:"state"`
}
type planIssues []planIssue

func (issues *planIssues) add(phase, code string, id int64, message string) {
	*issues = append(*issues, planIssue{phase, code, id, message, "blocked"})
}
func (issues planIssues) ordered() planIssues {
	sorted := slices.Clone(issues)
	slices.SortFunc(sorted, func(left, right planIssue) int {
		if left.Phase != right.Phase {
			return cmp.Compare(left.Phase, right.Phase)
		}
		if left.ChangeID != right.ChangeID {
			return cmp.Compare(left.ChangeID, right.ChangeID)
		}
		if left.Code != right.Code {
			return cmp.Compare(left.Code, right.Code)
		}
		return cmp.Compare(left.Message, right.Message)
	})
	return slices.Compact(sorted)
}
func (issues planIssues) Error() string {
	var messages []string
	for _, issue := range issues.ordered() {
		if issue.State == "blocked" {
			messages = append(messages, issue.Message)
		}
	}
	return strings.Join(messages, "；")
}
func (issues planIssues) response() map[string]any {
	return map[string]any{"error": issues.Error(), "state": "blocked", "can_submit": false, "checks": issues.ordered(), "contract_version": 2}
}
