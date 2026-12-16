package deploy

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func verifyOriginalRefRetry(t *testing.T, store *Store, mux *http.ServeMux, request *http.Request, task *ServiceDeployment, git func(...string) string, bare, work string, rebase bool) {
	t.Helper()
	path := "/api/service-deployments/" + task.ID + "/advance"
	advance := func() {
		t.Helper()
		if err := loopCall(mux, request, path, map[string]any{"revision": task.Revision}, task); err != nil {
			t.Fatal(err)
		}
	}
	advance()
	advance()
	prepID := task.PreparationID
	scope := store.deliveryRunLedger(prepID).Steps[0]
	if scope.Status != "success" || len(scope.Reviews) != 1 {
		t.Fatal("expected original scope signature", scope)
	}
	t.Run("repository unavailable", func(t *testing.T) {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		advance()
	})
	run, failed := store.failedRefPreview(task)
	if failed == nil || !failed.RefReadFailed || run.ID != prepID || task.CodeID != "" {
		t.Fatal("read failure was not classified before a write", task.State, task.Message)
	}
	if origin, retry := store.researchOrigin(run); origin != "mcp" || !retry {
		t.Fatalf("origin=%q retry=%v", origin, retry)
	}
	failed.RefReadFailed = false
	t.Run("old pre-command failure without child", func(t *testing.T) {
		original := store.GetService(task.Grant.Spec.Service)
		sv := *original
		sv.PreCmd = "export CACHE_READY=yes"
		sv.Steps = []StepInst{{Step: "git-checkout"}, {Step: "java-build"}}
		if err := store.UpsertService(sv); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := store.UpsertService(*original); err != nil {
				t.Fatal(err)
			}
		}()
		candidate := *task
		candidate.Message = legacyPreCommandFailure(sv.Name)
		old := failed.Detail
		failed.Detail = candidate.Message
		defer func() { failed.Detail = old }()
		raw, _ := json.Marshal(run.Steps)
		if _, err := store.db.Exec("UPDATE delivery_runs SET execution=? WHERE id=?", string(raw), run.ID); err != nil {
			t.Fatal(err)
		}
		if restored, _ := store.failedRefPreview(&candidate); restored == nil || restored.ID != prepID {
			t.Fatal("legacy PRE not recoverable")
		}
		candidate.RunID = 123
		if restored, _ := store.failedRefPreview(&candidate); restored != nil {
			t.Fatal("replayed a build")
		}
	})
	execution, _ := json.Marshal(run.Steps)
	if _, err := store.db.Exec(`UPDATE delivery_runs SET execution=? WHERE id=? AND revision=?`, string(execution), run.ID, run.Revision); err != nil {
		t.Fatal(err)
	}
	stored, err := store.serviceDeployment(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.ExpiresAt = time.Now().Add(-time.Hour).Unix()
	if err := store.saveServiceDeployment(stored); err != nil {
		t.Fatal(err)
	}
	*task = *stored
	advance()
	if task.State != "blocked" {
		t.Fatal("ordinary background advance retried a failed read")
	}
	retry := map[string]any{"revision": task.Revision, "retry_preparation_digest": task.Grant.Digest}
	other := request.Clone(request.Context())
	other.Header.Set("X-Work-Loop-Key-ID", "different")
	if err := loopCall(mux, other, path, retry, nil); err == nil {
		t.Fatal("foreign key resumed the original task")
	}
	if err := loopCall(mux, request, path, map[string]any{"revision": task.Revision, "retry_preparation_digest": "wrong"}, nil); err == nil {
		t.Fatal("wrong digest accepted")
	}
	grant := task.Grant.Change
	git("--git-dir="+bare, "update-ref", "refs/heads/"+grant.SourceBranch, grant.TargetCommit)
	if err := loopCall(mux, request, path, retry, nil); err == nil {
		t.Fatal("source changed after authorization")
	}
	git("--git-dir="+bare, "update-ref", "refs/heads/"+grant.SourceBranch, grant.SourceCommit)
	auditAction := "retry-preparation-refs"
	var accepted preparationRetryReview
	if rebase {
		changed := ServiceDeploymentSpec{Mode: "change", Environment: task.Grant.Spec.Environment, Delivery: &DeliveryRequest{
			Environment: task.Grant.Spec.Environment, SourceType: "changes", SourceChangeIDs: []int64{task.Grant.Spec.ChangeID},
			ExecutionMode: dependencyExecution, CodeModes: map[string]string{task.Grant.Spec.Service: "merge"},
		}}
		var original struct {
			OriginalID string `json:"original_task_id"`
		}
		if err := loopCall(mux, request, "/api/service-deployments/preview", changed, &original); err != nil || original.OriginalID != task.ID {
			t.Fatal("publish_delivery did not return original blocked task", err, original)
		}
		changed.Delivery.CodeModes[task.Grant.Spec.Service] = "direct"
		if err := loopCall(mux, request, "/api/service-deployments/preview", changed, nil); err == nil {
			t.Fatal("explicit direct mode silently replaced with merge")
		}
		previewPath := "/api/service-deployments/" + task.ID + "/preparation-retry-preview"
		git("-C", work, "checkout", grant.TargetBranch)
		moveTarget := func() {
			git("-C", work, "-c", "user.email=fixture@example.test", "-c", "user.name=Fixture", "commit", "--allow-empty", "-m", "parallel integration")
			git("-C", work, "push", bare, grant.TargetBranch)
		}
		moveTarget()
		if err := loopCall(mux, request, path, retry, nil); err == nil {
			t.Fatal("changed target should require its own difference")
		}
		if err := loopCall(mux, request, previewPath, retry, &accepted); err != nil || accepted.PreviousTarget != grant.TargetCommit || accepted.TargetCommit == accepted.PreviousTarget || accepted.PreparationID != prepID {
			t.Fatal("review did not identify original preparation and changed target", err, accepted)
		}
		retry["reviewed_retry_digest"], retry["confirmation_id"] = accepted.Digest, strings.Repeat("d", 32)
		moveTarget()
		if err := loopCall(mux, request, path, retry, nil); err == nil {
			t.Fatal("accepted an expired target")
		}
		if err := loopCall(mux, request, previewPath, retry, &accepted); err != nil {
			t.Fatal(err)
		}
		retry["reviewed_retry_digest"] = accepted.Digest
		if err := loopCall(mux, other, path, retry, nil); err == nil {
			t.Fatal("foreign key applied an approved change")
		}
		child := &CodePreparation{ID: strings.Repeat("e", 32), Owner: task.Owner, PreparationRunID: prepID, State: "preview"}
		if err := store.saveCodePreparation(child); err != nil {
			t.Fatal(err)
		}
		if err := loopCall(mux, request, path, retry, nil); err == nil {
			t.Fatal("ignored child receipt after review")
		}
		if _, err := store.db.Exec(`DELETE FROM deploy_meta WHERE key=?`, "code_preparation:"+child.ID); err != nil {
			t.Fatal(err)
		}
		auditAction = "reauthorize-preparation-baseline"
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- loopCall(mux, request, path, retry, nil) }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("expected one accepted retry", first, second)
	}
	stored, err = store.serviceDeployment(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	*task = *stored
	run = store.deliveryRunLedger(prepID)
	if task.State != "running" || task.PreparationID != prepID || task.ExpiresAt <= time.Now().Unix() ||
		len(run.Steps) != 2 || digestJSON(scope) != digestJSON(run.Steps[0]) || run.Steps[1].Status != "pending" || len(store.DeliveryRuns()) != 1 {
		t.Fatal("original preparation or signature lost", task, run.Steps)
	}
	var count int
	var detail string
	if err := store.db.QueryRow(`SELECT COUNT(*),MAX(detail) FROM audit_events WHERE action=?`, auditAction).Scan(&count, &detail); err != nil || count != 1 || !strings.Contains(detail, failed.Detail) {
		t.Fatal("original failure receipt lost", count, err)
	}
	if rebase && (task.Grant.Change.TargetCommit != accepted.TargetCommit || !strings.Contains(detail, accepted.PreviousTarget) ||
		!strings.Contains(detail, accepted.TargetCommit) || !strings.Contains(detail, retry["confirmation_id"].(string))) {
		t.Fatal("new and previous authorizations could not be traced")
	}
}
