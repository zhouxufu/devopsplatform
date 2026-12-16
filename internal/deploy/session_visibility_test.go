package deploy

import (
	"context"
	"testing"
)

func TestSessionIgnorePrivateReversibleAndResumable(t *testing.T) {
	s, _, _, _ := workLoopFixture(t, "requirement")
	note := developmentNote{Ref: "sample", Summary: "地铁距离", Findings: []sessionFinding{
		{Key: "schema", Kind: "mysql", Label: "结果表", State: "excluded", Reason: "已在开发库执行新增结果表，开发发布不重复建表。"},
		{Key: "cache", Kind: "redis", Label: "现有连接", State: "excluded", Reason: "复用已有连接，不执行命令"},
	}}
	save := &WorkDeliverySave{session: &note, Changes: []Change{{Kind: "manual", Service: "orders", Title: "核对距离", Summary: "人工核对"}}}
	if err := s.SaveWorkDelivery(0, save, "alice", false); err != nil {
		t.Fatal(err)
	}
	list := func(f sessionFilter) []sessionView {
		data, err := s.listSessions(context.Background(), "alice", f)
		if err != nil {
			t.Fatal(err)
		}
		return data["items"].([]sessionView)
	}
	if err := s.setSessionIgnored("bob", note.Ref, 1, true); err == nil {
		t.Fatal("wrong user")
	}
	for _, flag := range []bool{true, true, false, true} {
		if err := s.setSessionIgnored("alice", note.Ref, 1, flag); err != nil {
			t.Fatal(err)
		}
		if (len(list(sessionFilter{Pending: true})) == 0) != flag || len(list(sessionFilter{Ignored: flag, Query: "地铁"})) != 1 {
			t.Fatal("visibility filter")
		}
		view := list(sessionFilter{Ref: note.Ref})[0]
		if view.Ignored != flag || view.Revision != 1 || view.Report.Review != 1 || view.Report.Excluded != 1 || view.Changes[0].ID != save.Changes[0].ID {
			t.Fatal(view)
		}
	}
	note.Revision = 1
	note.Findings = nil
	if err := s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note}, "alice", false); err != nil {
		t.Fatal(err)
	}
	if len(list(sessionFilter{})) != 1 || len(list(sessionFilter{Ignored: true})) != 0 || s.setSessionIgnored("alice", note.Ref, 1, true) == nil {
		t.Fatal("late ignore hid new content")
	}
}

func TestPendingLocalDDLWithoutDraft(t *testing.T) {
	s, _, _, _ := workLoopFixture(t, "requirement")
	note := developmentNote{Ref: "ddl", Summary: "迁移", Findings: []sessionFinding{{Key: "add", Kind: "mysql", Label: "新列", State: "excluded", Reason: "测试库已执行 ALTER TABLE"}}}
	if err := s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note}, "alice", false); err != nil {
		t.Fatal(err)
	}
	data, err := s.listSessions(context.Background(), "alice", sessionFilter{Pending: true})
	if err != nil || data["total"] != 1 {
		t.Fatal(err, data)
	}
	note.Revision = 1
	note.Findings[0].AllTargetsChecked = true
	note.Findings[0].Reason = "测试库已执行 ALTER TABLE，其他目标已有相同列，均有结构回执"
	if err := s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note}, "alice", false); err != nil {
		t.Fatal(err)
	}
	data, err = s.listSessions(context.Background(), "alice", sessionFilter{Pending: true})
	if err != nil || data["total"] != 0 {
		t.Fatal("review still pending", err, data)
	}
}
