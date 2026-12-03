package deploy

import (
	"database/sql"
	"errors"
	"slices"
)

type prerequisiteReceipt struct {
	RunID          int64  `json:"run_id"`
	ReleaseID      int64  `json:"release_id"`
	ArtifactID     int64  `json:"artifact_id"`
	ArtifactDigest string `json:"artifact_digest"`
	ChangeDigest   string `json:"change_digest"`
}

func (s *Store) externalPrerequisiteReceipts(scope *DeliveryScope, environment string) (map[int64]prerequisiteReceipt, error) {
	selected := make(map[int64]bool, len(scope.Changes))
	applications := map[string]bool{}
	dependencies := map[int64]bool{}
	for _, change := range scope.Changes {
		selected[change.ID] = true
		if change.Kind == "code" || change.Kind == "artifact" {
			applications[change.Service] = true
		}
		for _, dependency := range change.Prerequisites {
			dependencies[dependency.ChangeID] = true
		}
	}
	var receipts map[int64]prerequisiteReceipt
	for id := range dependencies {
		if selected[id] {
			continue
		}
		change := s.GetChange(id)
		if change == nil || change.Status != ChangeReady || change.Kind != "code" || applications[change.Service] {
			continue
		}
		receipt, err := s.deployedCodePrerequisite(*change, environment)
		if err != nil {
			return nil, err
		}
		if receipt != nil {
			if receipts == nil {
				receipts = map[int64]prerequisiteReceipt{}
			}
			receipts[id] = *receipt
		}
	}
	return receipts, nil
}

func (s *Store) deployedCodePrerequisite(change Change, environment string) (*prerequisiteReceipt, error) {
	latest, err := scanRelease(s.db.QueryRow(releaseSelect+` WHERE service=? AND environment=? AND status NOT IN ('rejected','pending_approval') ORDER BY id DESC LIMIT 1`, change.Service, environment))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if latest.Status != "success" || latest.Target.ManualTarget() || latest.Total == 0 || latest.Succeeded != latest.Total || latest.Failed != 0 || latest.RollbackFailed != 0 {
		return nil, nil
	}
	if latest.Target.ScriptTarget() {
		ids := s.ReleaseDeployIDs(latest.ID)
		if len(ids) != 1 {
			return nil, nil
		}
		result := s.scriptResult(ids[0])
		if result == nil || result.Status != "success" || result.ReconciledBy != "" {
			return nil, nil
		}
	}
	artifact := s.GetArtifact(latest.ArtifactID)
	if artifact == nil || artifact.Service != change.Service || artifact.Digest == "" || artifact.Source != "pipeline-run" {
		return nil, nil
	}
	stepMatch := `EXISTS (SELECT 1 FROM json_each(dr.execution) step WHERE json_extract(step.value,'$.release_id')=ro.id)`
	changeMatch := `EXISTS (SELECT 1 FROM json_each(COALESCE(json_extract(dr.plan,'$.scope.changes'),json_extract(dr.plan,'$.version.changes'))) item WHERE json_extract(item.value,'$.id')=?)`
	if s.Driver() == "mysql" {
		stepMatch = `JSON_CONTAINS(dr.execution, JSON_OBJECT('release_id',ro.id))`
		changeMatch = `JSON_CONTAINS(COALESCE(JSON_EXTRACT(dr.plan,'$.scope.changes'),JSON_EXTRACT(dr.plan,'$.version.changes')), JSON_OBJECT('id',CAST(? AS SIGNED)))`
	}
	rows, err := s.db.Query(`SELECT dr.id,ro.id FROM release_orders ro JOIN delivery_runs dr ON `+stepMatch+` WHERE ro.service=? AND ro.environment=? AND ro.artifact_id=? AND ro.status='success' AND dr.status='success' AND `+changeMatch+` ORDER BY dr.id DESC,ro.id DESC`, change.Service, environment, artifact.ID, change.ID)
	if err != nil {
		return nil, err
	}
	type link struct{ run, release int64 }
	var candidates []link
	for rows.Next() {
		var candidate link
		if err := rows.Scan(&candidate.run, &candidate.release); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	proof := deliveryWorkProof(change)
	for _, candidate := range candidates {
		run := s.deliveryRunLedger(candidate.run)
		if run == nil || run.Plan.Environment.Name != environment || workChangeSnapshotStatus(run, change, proof) != "covered" {
			continue
		}
		matchedStep := slices.ContainsFunc(run.Steps, func(step DeliveryStep) bool {
			node := nodeByID(run.Plan.Nodes, step.NodeID)
			return node != nil && changeNodeMatches(*node, change) && step.Kind == "deploy" && step.Service == change.Service && step.ReleaseID == candidate.release && step.Status == "success" && step.ManualRecovery == nil
		})
		matchedArtifact := slices.ContainsFunc(run.Plan.Services, func(app DeliveryService) bool {
			return app.Service == change.Service && app.Artifact.ID == artifact.ID && app.Artifact.Digest == artifact.Digest && !app.Target.ManualTarget()
		})
		if matchedStep && matchedArtifact && preparedCodeIncludes(s.CodePreparation(run.Plan.CodePreparationID), change, artifact, environment) {
			return &prerequisiteReceipt{RunID: run.ID, ReleaseID: candidate.release, ArtifactID: artifact.ID, ArtifactDigest: artifact.Digest, ChangeDigest: proof}, nil
		}
	}
	return nil, nil
}

func preparedCodeIncludes(preparation *CodePreparation, change Change, artifact *Artifact, environment string) bool {
	if preparation == nil || preparation.State != "ready" || preparation.Request.Environment != environment {
		return false
	}
	for _, build := range preparation.Builds {
		if build.Status != "success" || build.Service != change.Service || build.RunID != artifact.SourceID || build.ArtifactID != artifact.ID || build.ArtifactDigest != artifact.Digest || !fullBuildCommit.MatchString(build.Commit) {
			continue
		}
		for _, repo := range preparation.Repositories {
			if repo.ResultCommit != build.Commit || !slices.Contains(repo.Services, change.Service) {
				continue
			}
			for _, source := range repo.Sources {
				if source.Branch == change.Reference && fullBuildCommit.MatchString(source.Commit) && slices.Contains(source.Changes, change.ID) {
					return true
				}
			}
		}
	}
	return false
}
