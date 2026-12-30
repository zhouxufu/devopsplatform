package deploy

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestDeploymentAdmissionFence(t *testing.T) {
	s, _, _ := deliveryFixture(t)
	task := func(n int) *ServiceDeployment {
		return &ServiceDeployment{ID: fmt.Sprintf("%032x", n), Owner: "alice", Authority: "mcp", AuthorityKeyID: "key", State: "running", Grant: ServiceDeploymentGrant{Digest: fmt.Sprintf("grant-%d", n), Spec: ServiceDeploymentSpec{Service: "orders", Environment: "test"}}}
	}
	a := task(1)
	proof, err := s.reconcileAdmission(a)
	if err != nil || proof.State != "not_submitted" {
		t.Fatal(proof, err)
	}
	if err := s.saveServiceDeployment(a); err == nil {
		t.Fatal("late submission accepted")
	}
	if _, err := s.serviceDeployment(a.ID); err == nil {
		t.Fatal("false task exists")
	}
	a = task(2)
	if err = s.saveServiceDeployment(a); err != nil {
		t.Fatal(err)
	}
	proof, err = s.reconcileAdmission(a)
	if err != nil || proof.State != "accepted" || proof.TaskID != a.ID {
		t.Fatal(err, proof)
	}
	for _, field := range []string{"key", "owner", "digest", "env"} {
		other := *a
		switch field {
		case "key":
			other.AuthorityKeyID = "other"
		case "owner":
			other.Owner = "other"
		case "digest":
			other.Grant.Digest = "other"
		case "env":
			other.Grant.Spec.Environment = "other"
		}
		if _, err := s.reconcileAdmission(&other); err == nil {
			t.Fatal("ignored identity", field)
		}
	}
	// Existing grants may have returned the task associated with a different ID.
	prior := *a
	prior.ID = task(3).ID
	if got, err := s.reconcileAdmission(&prior); err != nil || got.TaskID != a.ID {
		t.Fatal(got, err)
	}
	// Pre-upgrade requests have no receipt marker.
	old := task(4)
	raw, _ := json.Marshal(old)
	if _, err = s.db.Exec("INSERT INTO deploy_meta(key,value) VALUES(?,?)", "service_deployment:"+old.ID, string(raw)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.reconcileAdmission(old); err != nil || got.TaskID != old.ID {
		t.Fatal(got, err)
	}
	for i := 10; i < 24; i++ {
		req, submit := task(i), task(i)
		var wg sync.WaitGroup
		wg.Add(2)
		var writeErr, readErr error
		var result *admissionReceipt
		go func() { defer wg.Done(); writeErr = s.saveServiceDeployment(submit) }()
		go func() { defer wg.Done(); result, readErr = s.reconcileAdmission(req) }()
		wg.Wait()
		if readErr != nil {
			result, readErr = s.reconcileAdmission(req)
		}
		if readErr != nil || (result.State == "accepted") != (writeErr == nil) {
			t.Fatal(i, readErr, writeErr, result)
		}
	}
	// A delayed joint grant must roll back the claim as well as draft readiness.
	late := task(25)
	late.Grant.Spec.ChangeID = 142
	late.Grant.Change = &changeDeploymentGrant{Batch: &publicationScope{Changes: []publicationChange{{ID: 142, Service: "orders"}, {ID: 143, Service: "orders"}}}}
	if got, err := s.reconcileAdmission(late); err != nil || got.State != "not_submitted" {
		t.Fatal(err, got)
	}
	if err := s.createChangeDeployment(late); err == nil {
		t.Fatal("late joint grant accepted")
	}
	var count int
	if err = s.db.QueryRow("SELECT COUNT(*) FROM deploy_meta WHERE key LIKE 'change_deployment_claim:%'").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	for _, target := range []string{"test", "prod"} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"environment":%q,"digest":"x"}`, target)))
		r.SetPathValue("id", task(26).ID)
		r.Header.Set("X-User", "alice")
		r.Header.Set("X-Work-Loop-Key-ID", "key")
		r.Header.Set("X-Work-Loop-Authority", "mcp")
		w := httptest.NewRecorder()
		s.reconcileDeploymentRequest(w, r)
		if (w.Code == 200) != (target == "test") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
