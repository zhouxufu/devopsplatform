package deploy

import (
	"fmt"
	"slices"
)

type publicationReviewItem struct {
	ID        int64                   `json:"id"`
	Service   string                  `json:"service,omitempty"`
	Kind      string                  `json:"kind"`
	Title     string                  `json:"title"`
	Summary   string                  `json:"summary,omitempty"`
	Digest    string                  `json:"digest"`
	MarkReady bool                    `json:"mark_ready,omitempty"`
	Details   []publicationDifference `json:"details,omitempty"`
}

type publicationReview struct {
	Context string                  `json:"context"`
	Items   []publicationReviewItem `json:"items"`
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
	for _, job := range plan.XXLJobPlans {
		add(job.ChangeID, job.NodeID, job)
	}
	for _, stage := range plan.SQLPlans {
		stageDigest := digestJSON(stage)
		for _, id := range stage.ChangeIDs {
			add(id, stage.NodeID, stageDigest)
		}
	}
	for _, stage := range plan.Checklist {
		for _, item := range stage.Items {
			add(item.ID, stage.NodeID, item)
		}
	}
	common.ResourceTargets, common.NacosPlans, common.RedisPlans = nil, nil, nil
	common.XXLJobPlans, common.SQLPlans, common.Checklist = nil, nil, nil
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
				Digest: digestJSON([]any{change, parts[change.ID]}), Details: details[change.ID], MarkReady: markReady,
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
