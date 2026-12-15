package deploy

import (
	"context"
	"fmt"
	"testing"
)

func TestDevelopmentSessionPagesAndConcurrentEdits(t *testing.T) {
	s, _, loop, _ := workLoopFixture(t, "requirement")
	ctx := context.Background()
	save := func(n developmentNote, changes ...Change) error {
		return s.SaveWorkDelivery(0, &WorkDeliverySave{session: &n, Changes: changes}, "alice", false)
	}
	// These sessions sort before the single session with a pending draft.
	for i := 0; i < 21; i++ {
		if err := save(developmentNote{Ref: fmt.Sprintf("a%02d", i), Summary: "核对改动"}); err != nil {
			t.Fatal(err)
		}
	}
	note := developmentNote{Ref: "zz", Summary: "补充回归"}
	draft := &WorkDeliverySave{session: &note, Changes: []Change{{Kind: "manual", Service: "orders", Title: "补充回归步骤", Summary: "核对订单"}}}
	if err := s.SaveWorkDelivery(0, draft, "alice", false); err != nil {
		t.Fatal(err)
	}
	list := func(offset int, pending bool) []sessionView {
		t.Helper()
		v, err := s.listSessions(ctx, "alice", sessionFilter{Offset: offset, Pending: pending})
		if err != nil {
			t.Fatal(err)
		}
		return v["items"].([]sessionView)
	}
	if len(list(0, false)) != 20 || len(list(20, false)) != 2 || len(list(0, true)) != 1 || list(0, true)[0].Ref != "zz" {
		t.Fatal("incorrect paging")
	}
	c := s.GetChange(draft.Changes[0].ID)
	c.Title = "手动修订"
	if err := s.UpdateChange(c); err != nil {
		t.Fatal(err)
	}
	note.Revision = 1
	if save(note, draft.Changes[0]) == nil {
		t.Fatal("stale session overwrote manual edit")
	}
	a := sessionAttachment{Ref: "zz", Revision: 1, WorkItemID: loop.Grant.Spec.WorkItemID, IDs: []int64{c.ID}}
	if _, err := s.attachSession(ctx, "alice", a); err == nil {
		t.Fatal("stale draft accepted")
	}
	if err := s.SetChangeWorkItems(c.ID, []int64{a.WorkItemID}); err != nil {
		t.Fatal(err)
	}
	if len(list(0, true)) != 0 {
		t.Fatal("normal editor did not clear inbox")
	}
	match, err := s.listSessions(ctx, "alice", sessionFilter{WorkItemID: a.WorkItemID, Query: "补充"})
	if err != nil || match["total"] != 1 {
		t.Fatal("work item lookup must filter before paging", match, err)
	}
}

func TestDevelopmentSessionSelectiveAssociation(t *testing.T) {
	s, _, loop, _ := workLoopFixture(t, "requirement")
	ctx := context.Background()
	id := loop.Grant.Spec.WorkItemID
	note := developmentNote{Ref: "dev-1", Summary: "订单备注"}
	save := func(delta ...Change) {
		t.Helper()
		req := &WorkDeliverySave{session: &note, Changes: delta}
		if err := s.SaveWorkDelivery(0, req, "alice", false); err != nil {
			t.Fatal(err)
		}
		note.Revision++
	}
	read := func(f sessionFilter) sessionView {
		t.Helper()
		out, err := s.listSessions(ctx, "alice", f)
		if err != nil || out["total"] != 1 {
			t.Fatal(out, err)
		}
		return out["items"].([]sessionView)[0]
	}
	save(Change{Kind: "manual", Title: "A", Service: "orders"}, Change{Kind: "manual", Title: "B", Service: "orders"}, Change{Kind: "manual", Title: "C", Service: "orders"})
	first := read(sessionFilter{Pending: true})
	a := sessionAttachment{Ref: note.Ref, Revision: 1, WorkItemID: id}
	for _, c := range first.Changes {
		a.IDs = append(a.IDs, c.ID)
		a.Checks = append(a.Checks, sessionCheck{ID: c.ID, Fingerprint: c.Fingerprint})
	}
	// Work in a different window updates A and the editor changes B.
	save(Change{ID: a.IDs[0], Service: "orders", Kind: "manual", Title: "A2"})
	b := s.GetChange(a.IDs[1])
	b.Title = "B2"
	if err := s.UpdateChange(b); err != nil {
		t.Fatal(err)
	}
	invalid := a
	invalid.Checks = a.Checks[:1]
	if _, err := s.attachSession(ctx, "alice", invalid); err == nil {
		t.Fatal("accepted incomplete checks")
	}
	got, err := s.attachSession(ctx, "alice", a)
	if err != nil || len(got.IDs) != 1 || got.IDs[0] != a.IDs[2] || len(got.Skipped) != 2 || got.Revision != 3 {
		t.Fatal("wrong receipt", got, err)
	}
	again, err := s.attachSession(ctx, "alice", a)
	if err != nil || len(again.IDs) != 0 || len(again.Skipped) != 3 || again.Revision != 3 {
		t.Fatal("stale request changed records", again, err)
	}
	v := read(sessionFilter{WorkItemID: id})
	if len(v.Changes) != 1 || v.Changes[0].ID != a.IDs[2] || v.LastIDs != nil {
		t.Fatal("unrelated rows in work item view", v)
	}
	p := read(sessionFilter{Pending: true})
	if len(p.Changes) != 2 || !p.Changes[1].Changed || p.Changes[0].Changed {
		t.Fatal("incorrect stale flags", p)
	}
	reviewed := sessionAttachment{Ref: note.Ref, Revision: p.Revision, WorkItemID: id, IDs: []int64{b.ID}, Checks: []sessionCheck{{ID: b.ID, Fingerprint: p.Changes[1].Fingerprint}}}
	if got, err = s.attachSession(ctx, "alice", reviewed); err != nil || len(got.IDs) != 1 || got.IDs[0] != b.ID {
		t.Fatal("reviewed association failed", got, err)
	}
}
