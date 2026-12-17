package deploy

import (
	"context"
	"strings"
	"testing"
)

func TestDevelopmentBranchGuard(t *testing.T) {
	s, _, task, _ := workLoopFixture(t, "requirement")
	note := developmentNote{Ref: "demand-source", Summary: "需求分支"}
	code := Change{Kind: "code", Service: "orders", Title: "独立修复", Reference: "dev-common"}
	save := func(c Change) error {
		return s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note, Changes: []Change{c}}, "alice", false)
	}
	for _, branch := range []string{"main", "dev-common", "test-release", "refs/heads/dev-common", "origin/main", ""} {
		code.Reference = branch
		if err := save(code); err == nil || !strings.Contains(err.Error(), "独立分支") {
			t.Fatalf("unexpected branch validation %q: %v", branch, err)
		}
	}
	code.Reference = "feature/dev-common-fix"
	if err := save(code); err != nil {
		t.Fatal(err)
	}
	read := func() sessionView {
		t.Helper()
		result, err := s.listSessions(context.Background(), "alice", sessionFilter{Ref: note.Ref})
		if err != nil {
			t.Fatal(err)
		}
		return result["items"].([]sessionView)[0]
	}
	v := read()
	if len(v.Changes) != 1 || v.Changes[0].BranchIssue != "" {
		t.Fatal(v)
	}
	note.Revision, code.ID, code.Reference = v.Revision, v.Changes[0].ID, "feature/other"
	if err := save(code); err == nil || !strings.Contains(err.Error(), "自动改写") {
		t.Fatal("switched checkout rewrote the draft", err)
	}
	if _, err := s.db.Exec(`INSERT INTO deploy_meta(key,value) VALUES(?,?)`, "delivery_policy:qa-source", `{"defaults":{"applications":{"orders":{"code_policy":{"mode":"integration","target_branch":"feature/dev-common-fix"}}}}}`); err != nil {
		t.Fatal(err)
	}
	if current := read(); current.Revision != v.Revision || current.Changes[0].BranchIssue != "环境交付分支" {
		t.Fatal(current)
	}
	code.ID, code.Reference = 0, "feature/dev-common-fix"
	for _, req := range []*WorkDeliverySave{{tracking: task}, {loopReceiptKey: "loop"}, {session: &note}} {
		req.Changes = []Change{code}
		if err := s.SaveWorkDelivery(0, req, "alice", false); err == nil || !strings.Contains(err.Error(), "环境交付分支") {
			t.Fatal(err)
		}
	}
	rules, err := s.developmentBranches()
	if err != nil || rules.issue("other", code.Reference) != "" {
		t.Fatal("cross-application branch restriction", err)
	}
	// A finding-only save must remain available even for an old shared source.
	note.Findings = []sessionFinding{{Key: "source", Kind: "code", Service: "orders", State: "review", Label: "分支待核对", Reason: "核对独立分支"}}
	if err := s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note}, "alice", false); err != nil {
		t.Fatal(err)
	}
}
