package deploy

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"logplatform/pkg/deliverycontext"
)

type preparationRefReadError struct{ error }

type preparationRetryRequest struct {
	Revision       int64  `json:"revision"`
	RetryDigest    string `json:"retry_preparation_digest"`
	ReviewedDigest string `json:"reviewed_retry_digest,omitempty"`
	ConfirmationID string `json:"confirmation_id,omitempty"`
}

type preparationRetryReview struct {
	TaskID              string `json:"task_id"`
	TaskRevision        int64  `json:"revision"`
	PreparationID       int64  `json:"preparation_id"`
	PreparationRevision int64  `json:"preparation_revision"`
	Service             string `json:"service"`
	Environment         string `json:"environment"`
	ChangeID            int64  `json:"change_id"`
	SourceBranch        string `json:"source_branch"`
	SourceCommit        string `json:"source_commit"`
	TargetBranch        string `json:"target_branch"`
	PreviousTarget      string `json:"previous_target_commit"`
	TargetCommit        string `json:"target_commit"`
	OriginalDigest      string `json:"retry_preparation_digest"`
	GrantDigest         string `json:"grant_digest"`
	Digest              string `json:"digest"`
}

func (s *Store) failedRefPreview(task *ServiceDeployment) (*DeliveryRun, *DeliveryStep) {
	grant := task.Grant.Change
	if task.State != "blocked" || task.Stage != "prepare" || task.LeaseUntil != 0 || task.PreparationID == 0 ||
		task.CodeID != "" || task.RunID != 0 || task.ArtifactID != 0 || task.ReleaseID != 0 || task.DeliveryID != 0 ||
		len(task.Artifacts) != 0 || len(task.Releases) != 0 || task.BuiltCommit != "" || task.BuiltArtifactDigest != "" ||
		grant == nil || grant.Batch != nil || task.Grant.Spec.ChangeID <= 0 {
		return nil, nil
	}
	run := s.deliveryRunLedger(task.PreparationID)
	if run == nil || run.Owner != task.Owner || run.Status != "failed" || run.Revision != task.ChildRevision+2 ||
		run.Plan.PreparationRequest == nil || run.Plan.Scope == nil || run.Plan.Environment.Name != task.Grant.Spec.Environment ||
		researchScopeDigest(run.Plan.Scope) != grant.ScopeDigest || digestJSON(run.Plan.Nodes) != digestJSON(grant.PreparationSteps) {
		return nil, nil
	}
	step, node := researchNextNode(run)
	if step == nil || node == nil || (node.Kind != "code-prepare" && node.Kind != "code-verify") ||
		step.Status != "failed" || step.Detail != task.Message || step.LeaseUntil != 0 {
		return nil, nil
	}
	// The former blanket PRE check ran before a code task, merge or build.
	// Match only that exact legacy failure; all lease, child and grant checks still apply.
	if step.Detail == legacyPreCommandFailure(task.Grant.Spec.Service) {
		sv := s.GetService(task.Grant.Spec.Service)
		if step.Kind != "code-prepare" || run.Plan.Environment.Protected || sv == nil ||
			!hasBuildPreCommand(sv) || checkPreparationPreCommand(sv, s.GetEnvironment(run.Plan.Environment.Name)) != nil ||
			checkRefRetryChildren(s.db, run.ID) != nil {
			return nil, nil
		}
	} else if !step.RefReadFailed && step.Detail != gitDiscoveryError("").Error() && step.Detail != "Git 操作超时或已取消" {
		return nil, nil
	}
	for _, other := range run.Steps {
		if other.NodeID != step.NodeID && other.Status != "pending" &&
			(other.Status != "success" || (other.Kind != "manual" && other.Kind != "approval")) {
			return nil, nil
		}
	}
	return run, step
}

func legacyPreCommandFailure(service string) string {
	return fmt.Sprintf("应用 %s 的前置命令可能改变源码，自动准备暂不支持", service)
}

func (task *ServiceDeployment) stoppedForBuild() bool {
	return task.State == "blocked" && task.CodeID != "" && task.PreparationID > 0 &&
		task.LeaseUntil == 0 && task.DeliveryID == 0 && task.ReleaseID == 0 && task.ArtifactID == 0 &&
		(task.Stage == "waiting_build_retry" || strings.HasPrefix(task.Message, "代码准备 failed："))
}

func (s *Store) canFollowBuildRetry(task *ServiceDeployment, preparation *CodePreparation) bool {
	now := time.Now().Unix()
	if !task.stoppedForBuild() || task.RunID <= 0 || task.Grant.Change == nil || (task.ExpiresAt > 0 && task.ExpiresAt <= now) ||
		preparation == nil || preparation.ID != task.CodeID || preparation.Owner != task.Owner ||
		(preparation.State != "ready" && (preparation.State != "building" || preparation.LeaseUntil <= now)) ||
		!task.Grant.Change.matchesCandidate(preparation, task.Grant.Spec, task.PreparationID) {
		return false
	}
	for _, build := range preparation.Builds {
		index := slices.Index(build.PreviousRunIDs, task.RunID)
		if index < 0 {
			continue
		}
		build.RunID, build.PreviousRunIDs = task.RunID, build.PreviousRunIDs[:index]
		run := s.preparationBuildAttempt(preparation, &build)
		return run != nil && run.Status == "failed" && run.ArtifactID == 0 && checkPreparationUnpublished(s.db, task.PreparationID) == nil
	}
	return false
}

type deploymentReceipt struct {
	FailedDeployment bool                     `json:"failed_deployment,omitempty"`
	PendingRecord    *pendingChangeRecord     `json:"pending_record,omitempty"`
	PollAfter        int                      `json:"poll_after_seconds,omitempty"`
	Context          *deliverycontext.Context `json:"delivery_context"`
	*ServiceDeployment
	Recovery           *attentionRecovery `json:"recovery,omitempty"`
	RetryDigest        string             `json:"retry_preparation_digest,omitempty"`
	FailedBuildService string             `json:"failed_build_service,omitempty"`
	PreviousBuilds     []int64            `json:"previous_build_ids,omitempty"`
	CanFollowBuild     bool               `json:"can_continue_after_build_retry,omitempty"`
}

func (s *Store) serviceDeploymentReceipt(task *ServiceDeployment) deploymentReceipt {
	receipt := s.deploymentDetails(task)
	receipt.Context = s.deploymentContext(&receipt)
	if receipt.Context.Decision.NextAction == "get_service_deployment" {
		receipt.PollAfter = 15
	}
	if receipt.PendingRecord != nil && ((receipt.PendingRecord.Check == nil && receipt.Context.Decision.NextAction != "wait_for_human") || (receipt.PendingRecord.Check != nil && receipt.Context.Decision.NextAction != "collect_readback")) {
		receipt.PendingRecord = nil
	}
	return receipt
}

func (s *Store) deploymentDetails(task *ServiceDeployment) deploymentReceipt {
	failedDeployment := false
	// An application-only retry updates the execution ledger, even after
	// the original preparation grant expired. Follow its current child.
	if task.DeliveryID > 0 && !task.ReceiptUnknown {
		if v := s.deliveryRunLedger(task.DeliveryID); v != nil && v.Owner == task.Owner && v.Plan.Environment.Name == task.Grant.Spec.Environment && len(v.Steps) == 1 {
			step := v.Steps[0]
			if step.Kind == "deploy" && step.Service == task.Grant.Spec.Service && step.ReleaseID > 0 && v.Plan.PreparationRunID == task.PreparationID && len(v.Plan.Services) == 1 && v.Plan.Services[0].Artifact.ID == task.ArtifactID {
				failedDeployment = step.Status == "failed" && step.SupersededBy == "" && task.Stage != "superseded" && !v.Plan.Environment.Protected && (v.Plan.Environment.Purpose == "development" || v.Plan.Environment.Purpose == "test")
				current := *task
				current.ReleaseID = step.ReleaseID
				if v.Status == "success" {
					projectRecoveredTask(s.db, &current)
				}
				task = &current
			}
		}
	}
	receipt := deploymentReceipt{ServiceDeployment: task, FailedDeployment: failedDeployment}
	if task.ReceiptUnknown {
		return receipt
	}
	if task.State == "blocked" || task.State == "failed" {
		key := fmt.Sprintf("delivery:%d", task.PreparationID)
		if task.ReleaseID > 0 {
			key = fmt.Sprintf("release:%d", task.ReleaseID)
		}
		if target, err := s.attentionTarget(task.Owner, key); err == nil && target.CanIgnore {
			if task.ReleaseID > 0 {
				receipt.Recovery = s.taskRecovery(target)
			} else if target.ID == task.PreparationID && task.DeliveryID == 0 {
				receipt.Recovery = s.preparationRecovery(task)
			}
			if receipt.Recovery != nil {
				return receipt
			}
		}
	}
	if preparation, _ := s.failedRefPreview(task); preparation != nil {
		receipt.RetryDigest = task.Grant.Digest
	}
	if !task.stoppedForBuild() {
		return receipt
	}
	preparation := s.CodePreparation(task.CodeID)
	if preparation == nil || preparation.PreparationRunID != task.PreparationID || preparation.Owner != task.Owner || preparation.Request.Environment != task.Grant.Spec.Environment {
		return receipt
	}
	if preparation.State != "failed" {
		receipt.CanFollowBuild = s.canFollowBuildRetry(task, preparation)
		return receipt
	}
	build := preparation.failedBuild()
	if build == nil {
		return receipt
	}
	if run := s.preparationBuildAttempt(preparation, build); run != nil && run.Status == "failed" {
		view := *task
		view.RunID, view.Message = run.ID, run.buildFailureMessage()
		receipt.ServiceDeployment = &view
		receipt.FailedBuildService, receipt.PreviousBuilds = build.Service, build.PreviousRunIDs
	}
	return receipt
}

func publicationClaimOwner(tx *deployTx, key string) (string, error) {
	query := `SELECT value FROM deploy_meta WHERE key=?`
	if tx.dialect == "mysql" {
		query += " FOR UPDATE"
	}
	var owner string
	err := tx.QueryRow(query, key).Scan(&owner)
	return owner, err
}

func checkRefRetryChildren(db interface{ QueryRow(string, ...any) *sql.Row }, runID int64) error {
	if err := checkPreparationUnpublished(db, runID); err != nil {
		return err
	}
	var children int
	if err := db.QueryRow(`SELECT COUNT(*) FROM deploy_meta WHERE key LIKE 'code_preparation:%' AND json_extract(value,'$.preparation_run_id')=?`, runID).Scan(&children); err != nil {
		return err
	}
	if children != 0 {
		return fmt.Errorf("原准备单已有代码任务，请核对其回执")
	}
	return nil
}

func (s *Store) reviewPreparationRefs(r *http.Request, task *ServiceDeployment, req preparationRetryRequest, manager *ReleaseManager, run *DeliveryRun) (*preparationRetryReview, *ServiceDeploymentGrant, error) {
	if run == nil || req.Revision != task.Revision || req.RetryDigest == "" || task.Grant.Digest != req.RetryDigest {
		return nil, nil, fmt.Errorf("原任务没有可重试的只读分支预览，请核对原回执")
	}
	if err := s.checkResearchScope(run); err != nil {
		return nil, nil, err
	}
	if err := checkRefRetryChildren(s.db, run.ID); err != nil {
		return nil, nil, err
	}
	spec := task.Grant.Spec
	spec.PreparationID = run.ID
	fresh, err := s.previewChangeDeployment(r, manager, spec, run)
	if err != nil {
		return nil, nil, err
	}
	if fresh.Change == nil || fresh.Change.Batch != nil || fresh.Change.MarkReadyDraftDigest != "" {
		return nil, nil, fmt.Errorf("变更就绪状态或发布范围已改变")
	}
	fresh.Spec.PreparationID = task.Grant.Spec.PreparationID
	fresh.Change.MarkReadyDraftDigest = task.Grant.Change.MarkReadyDraftDigest
	newTarget := fresh.Change.TargetCommit
	fresh.Change.TargetCommit, fresh.Digest = task.Grant.Change.TargetCommit, ""
	if digestJSON(fresh) != req.RetryDigest {
		return nil, nil, fmt.Errorf("原任务的源提交、变更范围、流程或部署目标已变化，请核对原单差异")
	}
	fresh.Change.TargetCommit = newTarget
	fresh.Digest = digestJSON(fresh)
	review := &preparationRetryReview{
		TaskID: task.ID, TaskRevision: task.Revision, PreparationID: run.ID, PreparationRevision: run.Revision,
		Service: spec.Service, Environment: spec.Environment, ChangeID: spec.ChangeID, SourceBranch: fresh.Change.SourceBranch,
		SourceCommit: fresh.Change.SourceCommit, TargetBranch: fresh.Change.TargetBranch, PreviousTarget: task.Grant.Change.TargetCommit,
		TargetCommit: newTarget, OriginalDigest: req.RetryDigest, GrantDigest: fresh.Digest,
	}
	review.Digest = digestJSON(review)
	return review, fresh, nil
}

func (s *Store) retryPreparationRefs(r *http.Request, task *ServiceDeployment, req preparationRetryRequest, manager *ReleaseManager) error {
	run, step := s.failedRefPreview(task)
	review, fresh, err := s.reviewPreparationRefs(r, task, req, manager, run)
	if err != nil {
		return err
	}
	changed := review.PreviousTarget != review.TargetCommit
	if (changed || req.ReviewedDigest != "") && (req.ReviewedDigest != review.Digest || !attachmentIDRE.MatchString(req.ConfirmationID)) {
		return fmt.Errorf("准备单 #%d 的目标分支 %s 基线有变化，请核对原单的最新差异", run.ID, review.TargetBranch)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner, err := publicationClaimOwner(tx, changeDeploymentClaim(task.Grant.Spec))
	if err != nil || owner != task.ID {
		return fmt.Errorf("原发布任务的变更归属已变化")
	}
	if err := checkRefRetryChildren(tx, run.ID); err != nil {
		return err
	}
	auditAction := "retry-preparation-refs"
	evidence := map[string]any{"task_id": task.ID, "grant_digest": req.RetryDigest, "failed_step": *step, "preparation_revision": run.Revision, "task_revision": task.Revision, "previous_expiry": task.ExpiresAt}
	if changed {
		auditAction = "reauthorize-preparation-baseline"
		evidence["previous_grant"], evidence["review"], evidence["confirmation_id"] = task.Grant, review, req.ConfirmationID
		task.Grant = *fresh
	}
	now := time.Now()
	detail, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	step.Status, step.Detail, step.RefReadFailed, step.StartedAt, step.EndedAt = "pending", "", false, 0, 0
	researchNextState(run)
	execution, err := json.Marshal(run.Steps)
	if err != nil {
		return err
	}
	updated, err := tx.Exec(`UPDATE delivery_runs SET status=?,execution=?,revision=revision+1 WHERE id=? AND revision=? AND status='failed'`, run.Status, string(execution), run.ID, run.Revision)
	if err != nil {
		return err
	}
	if count, err := updated.RowsAffected(); err != nil || count != 1 {
		return ErrRunConflict
	}
	if task.Attempt > 0 {
		task.Attempt++
	}
	task.State, task.Stage, task.Message = "running", "prepare", "已恢复原准备单，等待重新读取冻结分支"
	task.Revision++
	task.UpdatedAt, task.ExpiresAt = now.Unix(), now.Add(time.Hour).Unix()
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	updated, err = tx.Exec(`UPDATE deploy_meta SET value=? WHERE key=? AND value=?`, string(raw), "service_deployment:"+task.ID, task.raw)
	if err != nil {
		return err
	}
	if count, err := updated.RowsAffected(); err != nil || count != 1 {
		return ErrRunConflict
	}
	if _, err = tx.Exec(`INSERT INTO audit_events(actor,action,resource_type,resource_id,detail,created_at) VALUES(?,?,?,?,?,?)`, task.Owner, auditAction, "delivery-run", fmt.Sprint(run.ID), string(detail), now.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}
