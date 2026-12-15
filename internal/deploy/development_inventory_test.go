package deploy

import (
	"context"
	"testing"
)

func TestDevelopmentInventoryReconcileAndRollback(t *testing.T) {
	s, _, _, _ := workLoopFixture(t, "requirement")
	find := sessionFinding{Key: "task", Kind: "manual", Service: "orders", Label: "核对回填", State: "needed", Reason: "需要准备说明"}
	note := developmentNote{Ref: "task-1", Summary: "核对订单", Findings: []sessionFinding{find}}
	save := func(items ...Change) error {
		return s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note, Changes: items}, "alice", false)
	}
	read := func() sessionView {
		res, err := s.listSessions(context.Background(), "alice", sessionFilter{Ref: note.Ref})
		if err != nil {
			t.Fatal(err)
		}
		return res["items"].([]sessionView)[0]
	}
	if err := save(); err != nil || read().Report.Missing != 1 {
		t.Fatal(err)
	}
	note.Revision = 1
	draft := Change{Kind: "manual", Service: "orders", Title: "核对历史订单", Summary: "检查订单备注"}
	note.Findings[0].State = "registered"
	note.Findings[0].DraftIndex = 1
	if err := save(draft); err != nil {
		t.Fatal(err)
	}
	v := read()
	if v.Report.Registered != 1 || len(v.Changes) != 1 || v.Findings[0].ChangeID != v.Changes[0].ID || v.Findings[0].DraftIndex != 0 {
		t.Fatal(v)
	}
	note.Revision = 2
	n := len(s.Changes("", "orders", "", 100))
	if save(draft) == nil || len(s.Changes("", "orders", "", 100)) != n || read().Revision != 2 {
		t.Fatal("duplicate backfill persisted")
	}
	note.Findings[0].State = "withdrawn"
	note.Findings[0].DraftIndex = 0
	if err := save(); err != nil || read().Report.Review != 1 || len(read().Changes) != 1 {
		t.Fatal("withdrawal hid live draft", err)
	}
	note.Revision = 3
	ids := []int64{v.Changes[0].ID}
	if hint := s.developmentReview(context.Background(), "alice", ids); hint == nil || hint.Review != 1 {
		t.Fatal("missing advisory", hint)
	}
	if s.developmentReview(context.Background(), "bob", ids) != nil || s.developmentReview(context.Background(), "alice", []int64{99999}) != nil {
		t.Fatal("unrelated advisory")
	}
	note.Findings[0].State = "registered"
	note.Findings[0].ChangeID = v.Changes[0].ID
	if err := save(); err != nil || read().Report.Registered != 1 {
		t.Fatal(err)
	}
	note.Revision = 4
	if s.developmentReview(context.Background(), "alice", ids) != nil {
		t.Fatal("reconciled evidence still warned")
	}
	note.Findings[0].Kind = "code"
	if save() == nil {
		t.Fatal("kind changed")
	}
	note.Findings = []sessionFinding{find, find}
	if save() == nil {
		t.Fatal("duplicate key")
	}
}
