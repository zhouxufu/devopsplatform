package deploy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPublicationScopePeople(t *testing.T) {
	s, _, _ := deliveryFixture(t)
	var hits atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(503) }))
	defer remote.Close()
	if err := s.UpsertConnection(ResourceConnection{Name: "zentao", Kind: "zentao", Endpoint: remote.URL, Username: "sync", Password: "sync-secret", Config: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Research-Identities", fmt.Sprintf(`[{"source":%q,"external_id":"1","username":"alice"}]`, researchSourceIdentity(remote.URL)))
	scope := &DeliveryScope{WorkItems: []WorkItem{{Source: "manual", Owner: "alice"}}}
	if _, _, err := s.researchPeopleForScope(r.Context(), r, scope); err == nil {
		t.Fatal("missing platform directory")
	}
	r.Header.Set("X-Reviewer-Directory", `["alice"]`)
	if _, enabled, err := s.researchPeopleForScope(r.Context(), r, scope); err != nil || len(enabled) != 1 || hits.Load() != 0 {
		t.Fatal(err, enabled, hits.Load())
	}
	scope.WorkItems[0].Source = "zentao:zentao"
	if _, _, err := s.researchPeopleForScope(r.Context(), r, scope); err == nil || hits.Load() == 0 {
		t.Fatal("source validation skipped", err)
	}
}
