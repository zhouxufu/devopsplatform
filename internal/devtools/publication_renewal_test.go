package devtools

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestPublicationRenewalKeepsUncertainAndRejectsOtherTools(t *testing.T) {
	store, err := OpenTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tok := workflowToken(t, store)
	tok.Scopes = []string{"delivery:execute"}
	a := PlatformAction{ID: "original", Owner: tok.Owner, TokenID: tok.ID, Tool: "deploy_service", Scope: "delivery:execute", State: "uncertain", ExpiresAt: 1, Path: "/api/service-deployments", Baseline: "expected", Query: url.Values{"environment": {"test"}}, Preview: map[string]any{"digest": "a"}, Body: map[string]any{"spec": map[string]any{"service": "orders"}}}
	if err := store.addAction(a); err != nil {
		t.Fatal(err)
	}
	next := a
	next.ID, next.State = "new", "preview"
	got, err := store.storeAction(next)
	if err != nil || got.ID != "original" || got.State != "uncertain" {
		t.Fatal("discarded uncertain release", err)
	}
	if _, claimed, err := store.claimAction(tok, a.ID); err != nil || claimed {
		t.Fatal("replayed uncertain release", err)
	}
	next.Tool = "advance_delivery"
	if err := store.addAction(next); err != nil {
		t.Fatal(err)
	}
	if _, claimed, err := store.claimAction(tok, next.ID); err == nil || claimed {
		t.Fatal("unrelated confirmation renewed")
	}
}

func TestPublicationChangesDecisionIncludesAffectedAndReusedIDs(t *testing.T) {
	before := map[string]any{"context": "same", "items": []any{map[string]any{"id": "1", "digest": "a", "prerequisites": []any{}}, map[string]any{"id": "2", "digest": "b", "prerequisites": []any{map[string]any{"change_id": "1"}}}, map[string]any{"id": "3", "digest": "c", "prerequisites": []any{map[string]any{"change_id": "2"}}}}}
	after := map[string]any{"context": "same", "items": []any{map[string]any{"id": "1", "digest": "changed", "prerequisites": []any{}}, map[string]any{"id": "2", "digest": "b", "prerequisites": []any{map[string]any{"change_id": "1"}}}, map[string]any{"id": "3", "digest": "c", "prerequisites": []any{map[string]any{"change_id": "2"}}}}}
	delta := publicationChanges(before, after)
	decision := mapValue(delta["decision"])
	if stringArg(decision, "decision") != "requires_delta" {
		t.Fatalf("unexpected decision: %#v", decision)
	}
	for key, expected := range map[string][]int64{"changed_ids": {1}, "affected_ids": {1, 2, 3}, "reused_ids": {}} {
		encoded, err := json.Marshal(decision[key])
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		if err = json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(expected) {
			t.Fatalf("%s: got %v want %v", key, got, expected)
		}
		for index := range got {
			if got[index] != expected[index] {
				t.Fatalf("%s: got %v want %v", key, got, expected)
			}
		}
	}
}
