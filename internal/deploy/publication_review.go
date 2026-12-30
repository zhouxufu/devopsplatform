package deploy

import (
	"fmt"
	"slices"
)

type publicationReviewItem struct {
	ID            int64                   `json:"id"`
	Service       string                  `json:"service,omitempty"`
	Kind          string                  `json:"kind"`
	Title         string                  `json:"title"`
	Summary       string                  `json:"summary,omitempty"`
	Digest        string                  `json:"digest"`
	MarkReady     bool                    `json:"mark_ready,omitempty"`
	Details       []publicationDifference `json:"details,omitempty"`
	Prerequisites []int64                 `json:"prerequisites,omitempty"`
}

type publicationReview struct {
	Context string                  `json:"context"`
	Items   []publicationReviewItem `json:"items"`
}

// Only the comparison ignores the release note. The actual preflight signature,
// approval snapshot and idempotency check still bind the full submitted request.
func deliveryExecutionReview(req DeliveryRequest, plan *DeliveryPlan, secrets map[string]string) (*publicationReview, string) {
	req.Reason = ""
	execution := *plan
	execution.Reason = ""
	execution.RequestDigest = deliveryRequestDigest(req)
	return reviewPublication(&execution, []any{execution.RequestDigest, secrets}), deliveryPreflightHash(req, &execution, secrets)
}

func reviewPublication(plan *DeliveryPlan, shared any, repositories ...PreparedRepository) *publicationReview {
	common := *plan
	common.PreflightToken, common.PreflightExpires = "", 0
	common.ReadyOnConfirm = nil
	parts := make(map[int64][]any)
	add := func(id int64, node string, value any) {
		parts[id] = append(parts[id], []any{node, value})
	}
	common.Nodes = slices.Clone(plan.Nodes)
	for index, node := range common.Nodes {
		if node.Kind == "manual" && len(node.ChangeIDs) == 1 {
			add(node.ChangeIDs[0], node.ID, []string{node.Name, node.Instructions})
			common.Nodes[index].Name, common.Nodes[index].Instructions = "", ""
		}
	}
	for _, target := range plan.ResourceTargets {
		add(target.ChangeID, target.NodeID, target)
	}
	for _, stage := range publicNacosPlans(plan.NacosPlans) {
		for _, config := range stage.Configs {
			add(config.ChangeID, stage.NodeID, config)
		}
	}
	for _, stage := range plan.RedisPlans {
		for _, change := range stage.Changes {
			add(change.ChangeID, stage.NodeID, change)
		}
	}
	for _, es := range plan.ESPlans {
		add(es.ChangeID, es.NodeID, es)
	}
	common.ESPlans = nil
	for _, job := range plan.XXLJobPlans {
		add(job.ChangeID, job.NodeID, job)
	}
	// Group independent SQL by change, retaining destination, order and schema as
	// shared conditions. A changed statement must not invalidate its siblings.
	common.SQLPlans = slices.Clone(plan.SQLPlans)
	for i, stage := range plan.SQLPlans {
		base := *stage
		for _, statement := range stage.Statements {
			add(statement.ChangeID, stage.NodeID, statement)
		}
		for _, selection := range stage.ScriptSelections {
			add(selection.ChangeID, stage.NodeID, selection)
		}
		for _, receipt := range stage.Applied {
			add(receipt.ChangeID, stage.NodeID, receipt)
		}
		base.Statements, base.ScriptSelections, base.Applied = nil, nil, nil
		if len(stage.ChangeDigests) == len(stage.ChangeIDs) {
			for n, id := range stage.ChangeIDs {
				add(id, stage.NodeID, stage.ChangeDigests[n])
			}
			base.ChangeDigests = nil
		}
		common.SQLPlans[i] = &base
	}
	for _, stage := range plan.Checklist {
		for _, item := range stage.Items {
			add(item.ID, stage.NodeID, item)
		}
	}
	common.ResourceTargets, common.NacosPlans, common.RedisPlans = nil, nil, nil
	common.XXLJobPlans, common.Checklist = nil, nil
	details := make(map[int64][]publicationDifference)
	if len(repositories) > 0 {
		targets := slices.Clone(repositories)
		for index, repo := range repositories {
			targets[index].Sources = nil
			for _, source := range repo.Sources {
				for _, id := range source.Changes {
					add(id, "source_commit", []string{repo.URL, source.Branch, source.Commit})
					details[id] = append(details[id], publicationDifference{ChangeID: id, Target: repo.TargetBranch, Content: source.Branch + " · " + source.Commit})
				}
			}
		}
		shared = []any{shared, targets}
	}
	for _, detail := range publicationDifferences(plan) {
		details[detail.ChangeID] = append(details[detail.ChangeID], detail)
	}
	review := &publicationReview{}
	if plan.Scope != nil {
		scope := *plan.Scope
		scope.Changes, scope.Digest, scope.SourceDigest = nil, "", ""
		scope.PrerequisiteReceipts = nil
		common.Scope = &scope
		for _, change := range plan.Scope.Changes {
			for _, dep := range change.Prerequisites {
				if receipt, ok := plan.Scope.PrerequisiteReceipts[dep.ChangeID]; ok {
					add(change.ID, "prerequisite", receipt)
					details[change.ID] = append(details[change.ID], publicationDifference{ChangeID: change.ID, Target: plan.Environment.Name, Content: fmt.Sprintf("前置变更 #%d 已交付，执行单 #%d，应用发布单 #%d", dep.ChangeID, receipt.RunID, receipt.ReleaseID)})
				}
			}
			readiness, markReady := plan.ReadyOnConfirm[change.ID]
			if markReady {
				add(change.ID, "readiness", readiness.Digest)
			}
			if change.Reference != "" && (change.Kind == "code" || change.Kind == "manual") {
				details[change.ID] = append(details[change.ID], publicationDifference{Target: change.Service, ChangeID: change.ID, Content: change.Reference})
			}
			review.Items = append(review.Items, publicationReviewItem{
				ID: change.ID, Service: change.Service, Kind: change.Kind, Title: change.Title, Summary: change.Summary,
				Digest: digestJSON([]any{change, parts[change.ID]}), Details: details[change.ID], MarkReady: markReady, Prerequisites: prerequisiteIDs(change),
			})
			delete(parts, change.ID)
		}
	}
	if common.Version != nil {
		version := *common.Version
		version.Changes = nil
		common.Version = &version
	}
	review.Context = digestJSON([]any{common, shared, parts})
	return review
}

func prerequisiteIDs(change Change) []int64 {
	ids := make([]int64, 0, len(change.Prerequisites))
	for _, prerequisite := range change.Prerequisites {
		ids = append(ids, prerequisite.ChangeID)
	}
	slices.Sort(ids)
	return ids
}
