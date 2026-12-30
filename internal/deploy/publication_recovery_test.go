package deploy

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReleaseArtifactSurvivesUpgrade(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "data")
	old := filepath.Join(root, "releases", "v1")
	if err = os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(data, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(data, filepath.Join(old, "runtime")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(old, "runtime", "deploy-data")
	s, err := OpenDatabase(dir, DatabaseConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b := NewBuilder(s, dir, nil)
	if b.artifactsDir != filepath.Join(data, "deploy-data", "artifacts") {
		t.Fatal(b.artifactsDir)
	}
	file := filepath.Join(b.artifactsDir, "sample.jar")
	if err = os.WriteFile(file, []byte("frozen"), 0600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "artifacts", "sample.jar")
	a, err := describeArtifact("orders", "rev", ArtifactJar, legacy, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RegisterArtifact(&a); err != nil || a.URI != file {
		t.Fatal(err, a)
	}
	if _, err = s.db.Exec("UPDATE artifacts SET uri=? WHERE id=?", legacy, a.ID); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	if got := s.GetArtifact(a.ID); got.URI != file || requireLocalArtifact(*got, ArtifactJar) != nil || s.Artifacts("orders", 1)[0].URI != file {
		t.Fatal(got)
	}
	if err = os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if requireLocalArtifact(*s.GetArtifact(a.ID), ArtifactJar) == nil {
		t.Fatal("digest drift")
	}
	for _, external := range []string{"/foreign/releases/v1/runtime/deploy-data/artifacts/sample.jar", filepath.Join(root, "releases", "v1", "other", "deploy-data", "artifacts", "sample.jar")} {
		a.URI = external
		if s.persistentArtifactURI(a) != external {
			t.Fatal("remapped foreign path")
		}
	}
}

func TestFailedPublicationRecovery(t *testing.T) {
	for _, scenario := range []string{"unknown", "missing-file", "same", "new", "success", "stale", "uncertain", "rolled-back", "wrong-owner", "atomic", "active"} {
		t.Run(scenario, func(t *testing.T) {
			s, m, request := deliveryFixture(t)
			file := filepath.Join(t.TempDir(), "build.jar")
			if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			digest, _, _ := artifactMetadata(file)
			if _, err := s.db.Exec("UPDATE artifacts SET uri=?,digest=?", file, digest); err != nil {
				t.Fatal(err)
			}
			v, err := s.CreateDeliveryRun(request, "alice", m)
			if err != nil {
				t.Fatal(err)
			}
			v, err = s.advanceDeliveryRun(v.ID, "alice", false, m, func(int64) {})
			if err != nil {
				t.Fatal(err)
			}
			release := v.Steps[0].ReleaseID
			artifact := v.Plan.Services[0].Artifact.ID
			first := &Deploy{Service: "orders", Host: "test-1", Environment: "test", ArtifactID: artifact, ArtifactDigest: digest, StartedAt: time.Now().Unix()}
			if err = s.CreateDeploy(first); err != nil {
				t.Fatal(err)
			}
			if err = s.FinishDeploy(first.ID, "rolled-back"); err != nil {
				t.Fatal(err)
			}
			if err = s.AttachReleaseDeploys(release, 1, []int64{first.ID}); err != nil {
				t.Fatal(err)
			}
			s.SetReleaseProgress(release, 1)
			s.SetReleaseStatus(release, "failed", "", true)
			fail := func() {
				t.Helper()
				v, err = s.advanceDeliveryRun(v.ID, "alice", false, m, func(int64) { t.Fatal("replayed") })
				if err != nil || v.Steps[0].Status != "failed" {
					t.Fatal(err, v.Steps)
				}
			}
			fail()
			retry := func() deliveryDeploymentRecoveryRequest {
				return deliveryDeploymentRecoveryRequest{NodeID: v.Steps[0].NodeID, Service: "orders", ReleaseID: v.Steps[0].ReleaseID, Revision: v.Revision, Digest: v.Digest, Confirm: true}
			}
			v, err = s.retryDeliveryDeployment(v, retry(), "alice", m, func(int64) {})
			if err != nil {
				t.Fatal(err)
			}
			current := v.Steps[0].ReleaseID
			if scenario == "success" {
				s.SetReleaseStatus(current, "success", "", true)
				s.observeRetriedRelease(v.ID, current)
				original := &ServiceDeployment{State: "blocked", Owner: "alice", ArtifactID: artifact, DeliveryID: v.ID, ReleaseID: release, Grant: ServiceDeploymentGrant{Spec: ServiceDeploymentSpec{Service: "orders", Environment: "test"}}}
				if got := s.deploymentDetails(original); got.State != "success" || got.ReleaseID != current || got.FailedDeployment {
					t.Fatal(got.State, got.ReleaseID)
				}
				return
			}
			s.SetReleaseStatus(current, "failed", "", true)
			s.observeRetriedRelease(v.ID, current)
			v = s.deliveryRunLedger(v.ID)
			if _, err = s.previewDeploymentRetry(v, retry()); err == nil {
				t.Fatal("missing instances alone accepted")
			}
			if scenario == "unknown" {
				return
			}
			s.Audit("alice", "fail", "release", fmt.Sprint(current), map[string]any{"error": "制品文件不可用: " + file})
			if scenario == "missing-file" {
				if err = os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if _, err = s.previewDeploymentRetry(v, retry()); err == nil {
					t.Fatal("missing artifact accepted")
				}
				return
			}
			preview, err := s.previewDeploymentRetry(v, retry())
			if err != nil || preview.Dispatch != "not_dispatched" || len(preview.Targets) != 1 {
				t.Fatal(err, preview)
			}
			spec := ServiceDeploymentSpec{ChangeID: 93, Service: "orders", Environment: "test", Mode: "change"}
			task := func(id, commit string) *ServiceDeployment {
				return &ServiceDeployment{ID: strings.Repeat(id, 32), Owner: "alice", Authority: "mcp", AuthorityKeyID: "key", State: "running", Grant: ServiceDeploymentGrant{Spec: spec, Digest: commit, Targets: []string{"test-1"}, Change: &changeDeploymentGrant{SourceBranch: "feature", SourceCommit: commit, Steps: []DeliveryNode{{Kind: "deploy", Service: "orders"}}}}}
			}
			original := task("a", "old")
			original.DeliveryID, original.ReleaseID, original.ArtifactID, original.State = v.ID, release, artifact, "blocked"
			if err = s.createChangeDeployment(original); err != nil {
				t.Fatal(err)
			}
			if receipt := s.deploymentDetails(original); receipt.ReleaseID != current || !receipt.FailedDeployment {
				t.Fatal("stale child", receipt.ReleaseID)
			}
			r := httptest.NewRequest("POST", "/", nil)
			r.Header.Set("X-User", "alice")
			r.Header.Set("X-Work-Loop-Authority", "mcp")
			r.Header.Set("X-Work-Loop-Key-ID", "key")
			next := task("b", "new")
			if scenario == "same" {
				next = task("b", "old")
			}
			if scenario == "wrong-owner" {
				r.Header.Set("X-User", "bob")
			}
			if scenario == "uncertain" {
				if _, err = s.db.Exec("UPDATE deploys SET status='timed_out' WHERE id=?", first.ID); err != nil {
					t.Fatal(err)
				}
			}
			err = s.bindFailedPublication(r, &next.Grant)
			if scenario == "uncertain" {
				if err == nil {
					t.Fatal("unknown previous attempt")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "same" {
				if next.Grant.originalTaskID != original.ID || next.Grant.Replaces != nil {
					t.Fatal("did not return original")
				}
				return
			}
			if scenario == "wrong-owner" {
				if next.Grant.Replaces != nil {
					t.Fatal("wrong owner")
				}
				return
			}
			if next.Grant.Replaces == nil || next.Grant.Replaces.ReleaseID != current || s.DeliveryRun(v.ID).Status != "running" {
				t.Fatal("invalid preview", v.Plan.Environment.Purpose, next.Grant.Replaces)
			}
			switch scenario {
			case "stale":
				if _, err = s.db.Exec("UPDATE delivery_runs SET revision=revision+1 WHERE id=?", v.ID); err != nil {
					t.Fatal(err)
				}
			case "active":
				if _, err = s.claimDeliveryControl(v.ID, "alice"); err != nil {
					t.Fatal(err)
				}
			case "atomic":
				next.ID = original.ID
			case "rolled-back":
				if _, err = s.db.Exec("UPDATE deploys SET status='rollback-failed' WHERE id=?", first.ID); err != nil {
					t.Fatal(err)
				}
			}
			err = s.createChangeDeployment(next)
			old, e := s.serviceDeployment(original.ID)
			if e != nil {
				t.Fatal(e)
			}
			if scenario != "new" {
				if err == nil || old.State != "blocked" || s.DeliveryRun(v.ID).Status != "running" {
					t.Fatal("partial replacement", err, old.Stage)
				}
				return
			}
			if err != nil || old.Stage != "superseded" || s.DeliveryRun(v.ID).Status != "failed" || s.DeliveryControl(v.ID).State != "stopped" {
				t.Fatal("not replaced", err, old.Stage)
			}
			if _, err = s.previewDeploymentRetry(s.DeliveryRun(v.ID), retry()); err == nil {
				t.Fatal("superseded release retryable")
			}
			var owner string
			if err = s.db.QueryRow("SELECT value FROM deploy_meta WHERE key=?", changeDeploymentClaim(spec)).Scan(&owner); err != nil || owner != next.ID {
				t.Fatal(err, owner)
			}
		})
	}
}
