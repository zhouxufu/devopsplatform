package deploy

import (
	"testing"
)

func TestWorkPublicationSelectedDrafts(t *testing.T) {
	store, _ := apiTestingFixture(t)
	work := &WorkItem{Kind: "requirement", Title: "手动核对", Owner: "alice"}
	if err := store.CreateWorkItem(work); err != nil {
		t.Fatal(err)
	}
	add := func(owner string) int64 {
		change := &Change{Kind: "manual", Service: "orders", Title: "核对索引", Summary: "核对已存在的索引", Owner: owner, RiskLevel: "low", RollbackPlan: "不修改"}
		if err := store.CreateChange(change); err != nil {
			t.Fatal(err)
		}
		if err := store.SetChangeWorkItems(change.ID, []int64{work.ID}); err != nil {
			t.Fatal(err)
		}
		return change.ID
	}
	own, other := add("alice"), add("bob")
	base := DeliveryRequest{SourceType: "work_items", WorkItemIDs: []int64{work.ID}, SelectedChangeIDs: []int64{own}, Environment: "test", StrategyKind: "standard"}
	for _, scenario := range []string{"other", "implicit", "protected", "independent", "prepared"} {
		request := base
		switch scenario {
		case "other":
			request.SelectedChangeIDs = []int64{own, other}
		case "implicit":
			request.SelectedChangeIDs = nil
		case "protected":
			request.Environment = "prod"
		case "independent":
			request = DeliveryRequest{Environment: "test", StrategyKind: "standard", SourceType: "changes", SourceChangeIDs: []int64{own}}
		case "prepared":
			request.PreparationRunID = 9
		}
		if err := store.previewPublicationDrafts(&request, "alice"); err == nil || len(request.readyDrafts) > 0 {
			t.Fatal(scenario)
		}
	}
	if err := store.previewPublicationDrafts(&base, "alice"); err != nil {
		t.Fatal(err)
	}
	if len(base.readyDrafts) != 1 || base.readyDrafts[own].WorkItemID != work.ID || store.GetChange(own).Status != ChangeDraft {
		t.Fatal("错误的预览范围或提前就绪")
	}
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = store.applyPublicationReadiness(tx, base.readyDrafts, "alice", "test", true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if store.GetChange(own).Status != ChangeReady || store.GetChange(other).Status != ChangeDraft {
		t.Fatal("意外改变未选范围")
	}
}
