package deploy

import (
	"fmt"
	"slices"
)

type publicationDraft struct {
	Service string `json:"service"`
	Digest  string `json:"digest"`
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
	if req.SourceType != "changes" {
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
			drafts[change.ID] = publicationDraft{Service: change.Service, Digest: digestJSON(change)}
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
	for _, id := range ids {
		draft := drafts[id]
		_, err := s.maintainChangeTx(tx, id, changeMaintenanceRequest{Service: draft.Service, Digest: draft.Digest, Action: "ready", Reason: reason}, actor, save)
		if err != nil {
			return fmt.Errorf("变更 #%d（%s）：%w", id, draft.Service, err)
		}
	}
	return nil
}

func (req *DeliveryRequest) resourceReady(change *Change, workbench string) bool {
	return change != nil && (change.Status == ChangeReady || req.readyDrafts.matches(change) || req.previewDrafts && workbench != "" && change.Status == ChangeDraft)
}
