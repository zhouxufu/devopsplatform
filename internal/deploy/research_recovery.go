package deploy

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type attentionRecovery struct {
	ReleaseID     int64  `json:"release_id"`
	ReleaseNumber int64  `json:"release_number,omitempty"`
	ArtifactID    int64  `json:"artifact_id"`
	At            int64  `json:"at"`
	Basis         string `json:"basis"`
	Summary       string `json:"summary"`
}

func (store *Store) recoveryEnvironment(name string) bool {
	env := store.GetEnvironment(name)
	return env != nil && !env.Protected && (env.Purpose == "development" || env.Purpose == "test")
}

func (store *Store) confirmedTargets(order *ReleaseOrder, targets []string, successful bool) bool {
	if order == nil || order.Target.Protected || order.Target.ScriptTarget() || order.Target.ManualTarget() || order.Target.ManagedTarget() || order.RollbackFailed != 0 || order.EndedAt <= 0 || len(targets) == 0 || len(targets) != order.Total || len(order.Hosts) != len(targets) || order.ArtifactID <= 0 {
		return false
	}
	if successful && (order.Status != "success" || order.Succeeded != order.Total || order.Failed != 0) {
		return false
	}
	if !successful && (order.Status != "failed" || order.Failed == 0) {
		return false
	}
	pending := map[string]bool{}
	for _, host := range targets {
		if host == "" || pending[host] || !slices.Contains(order.Hosts, host) {
			return false
		}
		pending[host] = true
	}
	if len(order.DeployIDs) != len(pending) {
		return false
	}
	artifact := store.GetArtifact(order.ArtifactID)
	if artifact == nil || artifact.Service != order.Service || artifact.Digest == "" {
		return false
	}
	failures := 0
	for _, id := range order.DeployIDs {
		receipt := store.GetDeploy(id)
		if !researchDeploySettled(receipt) || !pending[receipt.Host] || receipt.Service != order.Service || receipt.Environment != order.Environment || receipt.ArtifactID != artifact.ID || receipt.ArtifactDigest != artifact.Digest || receipt.EndedAt <= 0 {
			return false
		}
		if receipt.Status == "failed" {
			failures++
		} else if receipt.Status != "success" {
			return false
		}
		delete(pending, receipt.Host)
	}
	return failures == order.Failed
}

func (store *Store) recoveryCandidates(owner, service, environment string, after, artifactID int64) []int64 {
	if owner == "" || service == "" || after <= 0 || !store.recoveryEnvironment(environment) {
		return nil
	}
	query := `SELECT id FROM release_orders WHERE actor=? AND service=? AND environment=? AND status='success' AND started_at>=?`
	args := []any{owner, service, environment, after}
	if artifactID > 0 {
		query += " AND artifact_id=?"
		args = append(args, artifactID)
	}
	rows, err := store.db.Query(query+" ORDER BY started_at,id", args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) != nil {
			return nil
		}
		ids = append(ids, id)
	}
	if rows.Err() != nil {
		return nil
	}
	return ids
}

func recoveredBy(order *ReleaseOrder, basis, reason string) *attentionRecovery {
	return &attentionRecovery{ReleaseID: order.ID, ReleaseNumber: order.Number, ArtifactID: order.ArtifactID, At: order.EndedAt, Basis: basis, Summary: fmt.Sprintf("已自动恢复 · %s · 发布单 %s（制品 #%d）全部 %d 个目标成功", reason, order.DisplayLabel(), order.ArtifactID, order.Total)}
}

func (store *Store) releaseRecovery(old *ReleaseOrder) *attentionRecovery {
	if old == nil || old.Status != "failed" || !store.confirmedTargets(old, old.Hosts, false) {
		return nil
	}
	for _, id := range store.recoveryCandidates(old.Actor, old.Service, old.Environment, old.EndedAt, old.ArtifactID) {
		order := store.GetReleaseOrder(id)
		if order != nil && order.ID > old.ID && order.Actor == old.Actor && order.Service == old.Service && order.Environment == old.Environment && order.Target.TargetType == old.Target.TargetType && order.Target.RemoteDir == old.Target.RemoteDir && store.confirmedTargets(order, old.Hosts, true) {
			return recoveredBy(order, "same_artifact", "同制品、同目标重新发布")
		}
	}
	return nil
}

func (store *Store) directMerge(service, head, source, base string) bool {
	if !fullBuildCommit.MatchString(head) || !fullBuildCommit.MatchString(source) || !fullBuildCommit.MatchString(base) || filepath.Base(service) != service || service == "." || service == ".." {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "cat-file", "commit", head)
	cmd.Dir = filepath.Join(store.dataDir, "workspace", service)
	cmd.Env = []string{"GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	data, err := cmd.Output()
	if err != nil {
		return false
	}
	lines := strings.SplitN(string(data), "\n", 5)
	return len(lines) >= 4 && lines[1] == "parent "+base && lines[2] == "parent "+source && !strings.HasPrefix(lines[3], "parent ")
}

func (store *Store) preparationRecovery(task *ServiceDeployment) *attentionRecovery {
	if task == nil || task.State != "blocked" || task.PreparationID <= 0 || task.DeliveryID != 0 || task.ReleaseID != 0 || task.LeaseUntil > time.Now().Unix() || (task.Authority != "mcp" && task.Authority != "page") {
		return nil
	}
	spec, change := task.Grant.Spec, task.Grant.Change
	if spec.Mode != "change" || spec.ChangeID <= 0 || change == nil || change.Batch != nil || len(change.Request.SourceChangeIDs) != 1 || change.Request.SourceChangeIDs[0] != spec.ChangeID || len(change.Steps) != 1 || change.Steps[0].Kind != "deploy" || !fullBuildCommit.MatchString(change.SourceCommit) {
		return nil
	}
	preparedCommit := ""
	if task.CodeID != "" {
		preparation := store.CodePreparation(task.CodeID)
		if preparation == nil || preparation.Owner != task.Owner || preparation.PreparationRunID != task.PreparationID || preparation.State != "failed" || preparation.LeaseUntil > time.Now().Unix() {
			return nil
		}
		failed := preparation.failedBuild()
		if failed == nil || failed.Service != spec.Service || !fullBuildCommit.MatchString(failed.Commit) {
			return nil
		}
		preparedCommit = failed.Commit
		run := store.preparationBuildAttempt(preparation, failed)
		if run == nil || run.Status != "failed" {
			return nil
		}
	} else if failed, _ := store.failedRefPreview(task); failed == nil {
		return nil
	}
	for _, id := range store.recoveryCandidates(task.Owner, spec.Service, spec.Environment, task.UpdatedAt, 0) {
		order := store.GetReleaseOrder(id)
		if order == nil || order.Actor != task.Owner || order.Service != spec.Service || order.Environment != spec.Environment || order.Target.TargetType != task.Grant.TargetType || !store.confirmedTargets(order, task.Grant.Targets, true) {
			continue
		}
		artifact := store.GetArtifact(order.ArtifactID)
		if artifact == nil || artifact.Source != "pipeline-run" || artifact.SourceID <= 0 {
			continue
		}
		run := store.GetRun(artifact.SourceID)
		if run == nil || run.Actor != task.Owner || run.Service != spec.Service || run.Status != "success" || run.ArtifactID != artifact.ID || run.ArtifactDigest != artifact.Digest || run.EndedAt > order.StartedAt || run.EndedAt <= 0 {
			continue
		}
		commit := store.buildCommit(run.ID)
		if !fullBuildCommit.MatchString(commit) {
			continue
		}
		if task.CodeID != "" {
			if preparedCommit == commit {
				return recoveredBy(order, "prepared_commit", "原准备提交重新构建并发布")
			}
		} else if commit == change.SourceCommit || store.directMerge(spec.Service, commit, change.SourceCommit, change.TargetCommit) {
			return recoveredBy(order, "source_commit", "原变更提交已由后续构建发布")
		}
	}
	return nil
}

func (store *Store) taskRecovery(target attentionTarget) *attentionRecovery {
	if !target.CanIgnore || !target.ReasonOptional {
		return nil
	}
	if target.Kind == "release" {
		return store.releaseRecovery(store.GetReleaseOrder(target.ID))
	}
	if target.Kind != "delivery" {
		return nil
	}
	run := store.deliveryRunLedger(target.ID)
	if run == nil || run.Plan.PreparationRequest == nil || run.Plan.Environment.Protected || run.Plan.Scope == nil || len(run.Plan.Scope.Changes) != 1 {
		return nil
	}
	for _, step := range run.Steps {
		for _, review := range step.Reviews {
			id, ok := strings.CutPrefix(review.Comment, "整次发布授权 ")
			if !ok || !review.Approved || review.Actor != run.Owner {
				continue
			}
			task, err := store.serviceDeployment(id)
			if err == nil && task.ID == id && task.Owner == run.Owner && task.PreparationID == run.ID && task.Grant.Spec.Environment == run.Plan.Environment.Name && task.Grant.Spec.ChangeID == run.Plan.Scope.Changes[0].ID {
				return store.preparationRecovery(task)
			}
		}
	}
	return nil
}
func (store *Store) recoveryInProgress(runID int64, owner string) bool {
	run := store.deliveryRunLedger(runID)
	if run == nil || run.Owner != owner || run.Plan.Environment.Protected || !store.recoveryEnvironment(run.Plan.Environment.Name) {
		return false
	}
	for _, step := range run.Steps {
		for _, review := range step.Reviews {
			id, ok := strings.CutPrefix(review.Comment, "整次发布授权 ")
			if ok && review.Approved && review.Actor == owner {
				task, err := store.serviceDeployment(id)
				now := time.Now().Unix()
				if err == nil && task.ID == id && task.PreparationID == runID && task.Owner == owner && task.State == "running" && task.LeaseUntil > now && task.ExpiresAt > now {
					return true
				}
			}
		}
	}
	return false
}

func homeNeedsAction(task ResearchTask) bool {
	return (task.Kind == "exception" || task.Kind == "code-conflict") && task.AttentionState == "active" && !task.Recovering
}

func (store *Store) projectRecovery(item *ResearchTask, target attentionTarget) bool {
	if item.AttentionState != "active" || item.AttentionRevision > 0 || item.WorkLoopID != "" || (item.Kind != "exception" && item.Kind != "code-conflict") {
		return false
	}
	if target.Kind == "delivery" && item.CodeIssue == "build" && store.recoveryInProgress(target.ID, item.Owner) {
		item.Stage, item.NextAction = "正在自动恢复", "原任务已接续，等待新的执行回执"
		item.Recovering = true
		item.CanIgnore = false
		return true
	}
	proof := store.taskRecovery(target)
	if proof == nil {
		return false
	}
	item.Recovery = proof
	item.AttentionState = "archived"
	item.Stage = "已自动恢复"
	item.NextAction = proof.Summary
	item.UpdatedAt = proof.At
	item.CanIgnore, item.CanArchive, item.CanRestore = false, false, false
	item.Assignees = nil
	return true
}
