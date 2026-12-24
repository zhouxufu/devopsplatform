package deploy

import (
	"fmt"
	"slices"
)

type publicationDraft struct {
	WorkItemID int64  `json:"work_item_id,omitempty"`
	Service    string `json:"service"`
	Digest     string `json:"digest"`
}

type publicationDrafts map[int64]publicationDraft

func (drafts publicationDrafts) matches(change *Change) bool {
	if change == nil || change.Status != ChangeDraft {
		return false
	}
	draft, exists := drafts[change.ID]
	return exists && draft.Service == change.Service && draft.Digest == digestJSON(change)
}

func (s *Store) previewPublicationDrafts(req *DeliveryRequest, actor string) error {
	linked := req.SourceType == "work_items" || req.SourceType == "" && len(req.WorkItemIDs) > 0
	if !linked && req.SourceType != "changes" {
		return nil
	}
	template, err := s.deliveryStrategyTemplate(*req)
	if err != nil {
		return err
	}
	scope, _, err := s.resolveDeliveryScope(*req, template)
	if err != nil {
		return err
	}
	drafts := publicationDrafts{}
	for _, change := range scope.Changes {
		if change.Status == ChangeDraft {
			draft := publicationDraft{Service: change.Service, Digest: digestJSON(change)}
			if linked {
				if len(req.SelectedChangeIDs) == 0 {
					return fmt.Errorf("请在 selected_change_ids 明确选择本次工作项变更，草稿随发布校验，无需单独就绪")
				}
				for _, work := range change.WorkItems {
					if slices.Contains(req.WorkItemIDs, work.ID) && (change.DeliveryOwnership == nil || change.DeliveryOwnership.OriginWorkItemID == work.ID) {
						draft.WorkItemID = work.ID
						break
					}
				}
				if draft.WorkItemID == 0 {
					return fmt.Errorf("变更 #%d 请在原始工作项发布", change.ID)
				}
			}
			drafts[change.ID] = draft
		}
	}
	if len(drafts) == 0 {
		return nil
	}
	env := s.GetEnvironment(req.Environment)
	if env == nil || env.Protected || (env.Purpose != "development" && env.Purpose != "test") {
		return fmt.Errorf("发布时就绪草稿仅适用于非受保护的开发或测试环境")
	}
	if req.PreparationRunID != 0 || req.CodePreparationID != "" {
		return fmt.Errorf("已准备的范围包含草稿，请核对原准备单")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.applyPublicationReadiness(tx, drafts, actor, req.Reason, false); err != nil {
		return err
	}
	req.readyDrafts = drafts
	return nil
}

func (s *Store) applyPublicationReadiness(tx *deployTx, drafts publicationDrafts, actor, reason string, save bool) error {
	ids := make([]int64, 0, len(drafts))
	for id := range drafts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var issues planIssues
	for _, id := range ids {
		draft := drafts[id]
		_, err := s.maintainChangeTx(tx, id, changeMaintenanceRequest{publicationWorkID: draft.WorkItemID, Service: draft.Service, Digest: draft.Digest, Action: "ready", Reason: reason}, actor, save)
		if err != nil {
			if save {
				return fmt.Errorf("变更 #%d（%s）：%w", id, draft.Service, err)
			}
			issues.add("scope", "DRAFT_INVALID", id, fmt.Sprintf("变更 #%d（%s）：%v", id, draft.Service, err))
		}
	}
	if len(issues) > 0 {
		return issues
	}
	return nil
}

func (req *DeliveryRequest) resourceReady(change *Change, workbench string) bool {
	return change != nil && (change.Status == ChangeReady || req.readyDrafts.matches(change) || req.previewDrafts && workbench != "" && change.Status == ChangeDraft)
}
