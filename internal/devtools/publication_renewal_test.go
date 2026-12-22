package devtools

import (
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
