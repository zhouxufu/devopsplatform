package deploy

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Included in the existing preview digest. Only a new source revision can
// take over a failed, single-code publication. Same revision uses child retry.
type failedPublication struct {
	TaskID      string `json:"task_id"`
	Revision    int64  `json:"revision"`
	RunID       int64  `json:"run_id"`
	RunRevision int64  `json:"run_revision"`
	ReleaseID   int64  `json:"release_id"`
	ArtifactID  int64  `json:"artifact_id"`
	Commit      string `json:"source_commit"`
}

type publicationSource struct {
	key                     string
	service, branch, commit string
	targets                 []string
}

func singleCodeSource(g *ServiceDeploymentGrant) (publicationSource, bool) {
	c := g.Change
	if c == nil || len(c.Steps) != 1 || c.Steps[0].Kind != "deploy" {
		return publicationSource{}, false
	}
	spec := g.Spec
	src := publicationSource{service: spec.Service, branch: c.SourceBranch, commit: c.SourceCommit, targets: g.Targets}
	if b := c.Batch; b != nil {
		if len(b.Changes) != 1 || b.Changes[0].Kind != "code" || len(b.Applications) != 1 || b.Applications[0].Service != b.Changes[0].Service || len(b.Repositories) != 1 || len(b.Repositories[0].Sources) != 1 || b.RequiresReview {
			return publicationSource{}, false
		}
		ref := b.Repositories[0].Sources[0]
		spec.Service, spec.ChangeID = b.Changes[0].Service, b.Changes[0].ID
		src = publicationSource{service: spec.Service, branch: ref.Branch, commit: ref.Commit, targets: b.Applications[0].Targets}
	}
	src.key = changeDeploymentClaim(spec)
	return src, spec.ChangeID > 0 && src.service != "" && src.branch != "" && src.commit != "" && len(src.targets) > 0
}

func (s *Store) bindFailedPublication(r *http.Request, g *ServiceDeploymentGrant) error {
	src, ok := singleCodeSource(g)
	if !ok || g.Spec.PreparationID != 0 {
		return nil
	}
	var id string
	err := s.db.QueryRow("SELECT value FROM deploy_meta WHERE key=?", src.key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	prior, err := s.serviceDeployment(id)
	if err != nil {
		return err
	}
	if prior.DeliveryID == 0 || (prior.State != "blocked" && prior.State != "running" && prior.State != "failed") || prior.Owner != deliveryActor(r) || prior.Authority != r.Header.Get("X-Work-Loop-Authority") || prior.AuthorityKeyID != r.Header.Get("X-Work-Loop-Key-ID") {
		return nil
	}
	old, ok := singleCodeSource(&prior.Grant)
	if !ok || old.key != src.key || old.branch != src.branch || !slices.Equal(old.targets, src.targets) || prior.LeaseUntil != 0 || prior.ReceiptUnknown {
		return nil
	}
	v := s.deliveryRunLedger(prior.DeliveryID)
	if v == nil || v.Owner != prior.Owner || v.Plan.PreparationRunID != prior.PreparationID || v.Plan.Environment.Name != g.Spec.Environment || v.Plan.Environment.Protected || (v.Plan.Environment.Purpose != "test" && v.Plan.Environment.Purpose != "development") || len(v.Steps) != 1 || len(v.Plan.Services) != 1 || v.Plan.Services[0].Artifact.ID != prior.ArtifactID || (v.Status != "running" && v.Status != "failed") {
		return nil
	}
	step := v.Steps[0]
	if step.SupersededBy != "" || step.Kind != "deploy" || step.Service != src.service || step.Status != "failed" || step.ReleaseID <= 0 || step.ManualRecovery != nil {
		return nil
	}
	if src.commit == old.commit && (g.Spec.Service == prior.Grant.Spec.Service || g.Spec.Service == "" && g.Change.Request.SourceType == "changes" && prior.Grant.Spec.ChangeID > 0) {
		*g = prior.Grant
		g.originalTaskID = prior.ID
		return nil
	}
	if src.commit == old.commit {
		return fmt.Errorf("同一提交已有执行单 #%d，请直接预检原发布单 #%d 的重试范围", v.ID, step.ReleaseID)
	}
	env := s.GetEnvironment(g.Spec.Environment)
	if env == nil || env.Protected || env.Purpose != v.Plan.Environment.Purpose {
		return nil
	}
	if control := s.DeliveryControl(v.ID); control.State != "idle" && control.State != "paused" {
		return fmt.Errorf("原执行单 #%d 已停止或协调器尚未暂停，请核实原单", v.ID)
	}
	if err := checkFailedAttempts(s.db, v); err != nil {
		return err
	}
	g.Replaces = &failedPublication{prior.ID, prior.Revision, v.ID, v.Revision, step.ReleaseID, prior.ArtifactID, old.commit}
	g.Digest = digestJSON([]any{g.Digest, g.Replaces})
	return nil
}

type publicationReader interface{ QueryRow(string, ...any) *sql.Row }

// A child retry can finish after the original coordinator grant expired.
// Only a matching successful execution AND child can clear that stale block.
func projectRecoveredTask(db publicationReader, t *ServiceDeployment) {
	if t.State != "blocked" || t.DeliveryID <= 0 || t.LeaseUntil != 0 || t.ReceiptUnknown || t.ArtifactID <= 0 {
		return
	}
	v, err := scanDeliveryRun(db.QueryRow(deliveryRunSelect+" WHERE id=?", t.DeliveryID))
	if err != nil || v.Status != "success" || v.Owner != t.Owner || v.Plan.PreparationRunID != t.PreparationID || v.Plan.Environment.Name != t.Grant.Spec.Environment || len(v.Steps) != 1 || len(v.Plan.Services) != 1 || v.Plan.Services[0].Artifact.ID != t.ArtifactID {
		return
	}
	step := v.Steps[0]
	if step.Kind != "deploy" || step.Status != "success" || step.Service != t.Grant.Spec.Service || len(step.PreviousReleaseIDs) == 0 || step.ManualRecovery != nil {
		return
	}
	o, err := scanRelease(db.QueryRow(releaseSelect+" WHERE id=?", step.ReleaseID))
	if err == nil && o.Status == "success" && o.Service == step.Service && o.Environment == v.Plan.Environment.Name && o.ArtifactID == t.ArtifactID && o.Actor == t.Owner {
		t.ReleaseID, t.State, t.Stage, t.Message = o.ID, "success", "complete", "原应用重试已成功，交付已完成"
	}
}

// Every attempt must be accounted for, including earlier application retries.
// Never infer rollback from a failed order, an empty list or a stale task status.
func checkFailedAttempts(db publicationReader, v *DeliveryRun) error {
	st := v.Steps[0]
	app := v.Plan.Services[0]
	blocked := fmt.Errorf("执行单 #%d 尚有未核实的实例或在途操作，请通过原单核对", v.ID)
	var active int
	if err := db.QueryRow(`SELECT COUNT(*) FROM deploys WHERE service=? AND environment=? AND status IN ('running','waiting_next_batch','needs_review')`, st.Service, v.Plan.Environment.Name).Scan(&active); err != nil || active != 0 {
		return blocked
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM release_orders WHERE service=? AND environment=? AND id>?`, st.Service, v.Plan.Environment.Name, st.ReleaseID).Scan(&active); err != nil || active != 0 {
		return blocked
	}
	for _, rid := range append(slices.Clone(st.PreviousReleaseIDs), st.ReleaseID) {
		o, err := scanRelease(db.QueryRow(releaseSelect+" WHERE id=?", rid))
		if err != nil || o.Status != "failed" || o.Service != st.Service || o.Environment != v.Plan.Environment.Name || o.ArtifactID != app.Artifact.ID || o.Succeeded != 0 || o.RollbackFailed != 0 || !slices.Equal(o.Hosts, app.Target.ExecutionTargets()) {
			return blocked
		}
		if provenUndispatched(db, &o) {
			continue
		}
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM release_order_deploys WHERE release_id=?", rid).Scan(&n); err != nil || n == 0 || n != o.NextIndex || n > len(o.Hosts) {
			return blocked
		}
		for _, host := range o.Hosts[:n] {
			var matches int
			if err := db.QueryRow(`SELECT COUNT(*) FROM release_order_deploys rd JOIN deploys d ON d.id=rd.deploy_id WHERE rd.release_id=? AND d.service=? AND d.environment=? AND d.host=? AND d.artifact_id=? AND d.artifact_digest=? AND d.status='rolled-back'`, rid, o.Service, o.Environment, host, o.ArtifactID, app.Artifact.Digest).Scan(&matches); err != nil || matches != 1 {
				return blocked
			}
		}
	}
	return nil
}

// Retire the old execution and transfer its claim in the same transaction
// as the new grant. A racing retry must lose the same execution revision CAS.
func retireFailedPublication(tx *deployTx, prior, next *ServiceDeployment, raw string) error {
	p := next.Grant.Replaces
	if p.TaskID != prior.ID || p.Revision != prior.Revision || p.RunID != prior.DeliveryID || prior.Owner != next.Owner || prior.Authority != next.Authority || prior.AuthorityKeyID != next.AuthorityKeyID || prior.LeaseUntil != 0 || prior.ReceiptUnknown {
		return ErrRunConflict
	}
	src, ok := singleCodeSource(&prior.Grant)
	if !ok {
		return ErrRunConflict
	}
	if err := lockReleaseTarget(tx, src.service, next.Grant.Spec.Environment); err != nil {
		return err
	}
	v, err := scanDeliveryRun(tx.QueryRow(deliveryRunSelect+" WHERE id=?", p.RunID))
	if err != nil || v.Revision != p.RunRevision || len(v.Steps) != 1 || v.Steps[0].ReleaseID != p.ReleaseID || len(v.Plan.Services) != 1 {
		return ErrRunConflict
	}
	if err := checkFailedAttempts(tx, v); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO delivery_controls(run_id,state,actor,lease,lease_until,message) VALUES(?,'idle','','',0,'')`, p.RunID); err != nil {
		return err
	}
	now := time.Now().Unix()
	prior.State, prior.Stage, prior.Message = "failed", "superseded", "原发布失败，已由新提交接替："+next.ID
	prior.ReleaseID = p.ReleaseID
	prior.UpdatedAt = now
	prior.Revision++
	body, err := json.Marshal(prior)
	if err != nil {
		return err
	}
	update := func(query string, args ...any) error {
		res, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrRunConflict
		}
		return nil
	}
	if err = update(`UPDATE delivery_controls SET state='stopped',actor=?,lease_until=0,message=? WHERE run_id=? AND state IN ('paused','idle') AND lease_until<=?`, next.Owner, "操作人终止后续编排；"+prior.Message, p.RunID, now); err != nil {
		return err
	}
	v.Steps[0].SupersededBy = next.ID
	execution, err := json.Marshal(v.Steps)
	if err != nil {
		return err
	}
	if err = update(`UPDATE delivery_runs SET status='failed',execution=?,revision=revision+1 WHERE id=? AND revision=? AND status IN ('running','failed')`, string(execution), p.RunID, p.RunRevision); err != nil {
		return err
	}
	if err = update("UPDATE deploy_meta SET value=? WHERE key=? AND value=?", string(body), "service_deployment:"+prior.ID, raw); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"previous_task_id": prior.ID, "task_id": next.ID, "release_id": p.ReleaseID, "digest": next.Grant.Digest})
	_, err = tx.Exec(`INSERT INTO audit_events(actor,action,resource_type,resource_id,detail,created_at) VALUES(?,'supersede-failed-publication','delivery-run',?,?,?)`, next.Owner, fmt.Sprint(p.RunID), string(detail), now)
	return err
}
