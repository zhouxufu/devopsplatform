package deploy

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"logplatform/pkg/deliverycontext"
)

func (s *Store) currentDesignRevision(work int64) (int64, error) {
	var revision int64
	if err := s.db.QueryRow("SELECT COALESCE(MAX(revision),0) FROM research_design_revisions WHERE work_item_id=?", work).Scan(&revision); err != nil {
		return 0, fmt.Errorf("核对设计修订失败")
	}
	return revision, nil
}

// These revision IDs travel with the signed plan and immutable execution history.
func (s *Store) designBaselines(scope *DeliveryScope) (map[int64]int64, error) {
	if scope == nil {
		return nil, nil
	}
	seen := map[int64]bool{}
	add := func(items []WorkItem) {
		for _, w := range items {
			if w.ID > 0 {
				seen[w.ID] = true
			}
		}
	}
	add(scope.WorkItems)
	for _, c := range scope.Changes {
		add(c.WorkItems)
	}
	args := make([]any, 0, len(seen))
	for id := range seen {
		args = append(args, id)
	}
	revisions := map[int64]int64{}
	for len(args) > 0 {
		n := min(len(args), 500)
		rows, err := s.db.Query("SELECT work_item_id,MAX(revision) FROM research_design_revisions WHERE work_item_id IN (?"+strings.Repeat(",?", n-1)+") GROUP BY work_item_id", args[:n]...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, rev int64
			if err := rows.Scan(&id, &rev); err != nil {
				rows.Close()
				return nil, err
			}
			revisions[id] = rev
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		args = args[n:]
	}
	if len(revisions) == 0 {
		return nil, nil
	}
	return revisions, nil
}

func designReferences(plan *DeliveryPlan) []deliverycontext.EvidenceRef {
	ids := make([]int64, 0, len(plan.DesignRevisions))
	for id := range plan.DesignRevisions {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var refs []deliverycontext.EvidenceRef
	for _, id := range ids {
		refs = append(refs, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("design:%d/v%d", id, plan.DesignRevisions[id]), Kind: "design", State: "frozen"})
	}
	return refs
}

type designRelease struct {
	revision  int64
	ended     int64
	artifacts map[string]Artifact
}

func releaseFacts(run *DeliveryRun, work int64) designRelease {
	result := designRelease{revision: run.Plan.DesignRevisions[work], artifacts: map[string]Artifact{}}
	for _, step := range run.Steps {
		result.ended = max(result.ended, step.EndedAt)
	}
	for _, app := range run.Plan.Services {
		result.artifacts[app.Service] = Artifact{ID: app.Artifact.ID, Digest: app.Artifact.Digest}
	}
	return result
}

func (s *Store) loadDesignBaselines(doc *workDesign) {
	links := doc.Links
	links.baselines = map[int64]map[string]string{doc.Revision: stepFingerprints(doc.Items)}
	seen := map[int64]bool{}
	var revisions []int64
	for _, cells := range links.Delivery {
		for _, cell := range cells {
			rev := links.releases[cell.RunID].revision
			if rev > 0 && rev < doc.Revision && !seen[rev] {
				seen[rev] = true
				revisions = append(revisions, rev)
			}
		}
	}
	slices.Sort(revisions)
	slices.Reverse(revisions)
	// Bound the cost of historical reads even if every change has a distinct baseline.
	for _, rev := range revisions[:min(len(revisions), 32)] {
		if items, err := s.readDesignRevision(doc.Work, rev); err == nil {
			links.baselines[rev] = stepFingerprints(items)
		}
	}
}

func (s *Store) readDesignRevision(work, revision int64) ([]designItem, error) {
	var raw string
	var items []designItem
	if revision == 0 {
		return nil, nil
	}
	if err := s.db.QueryRow("SELECT document FROM research_design_revisions WHERE work_item_id=? AND revision=?", work, revision).Scan(&raw); err != nil || json.Unmarshal([]byte(raw), &items) != nil {
		return nil, fmt.Errorf("无法核对设计 v%d", revision)
	}
	return items, nil
}

// Reuse the same per-step decisions as the design page. Presentation-only
// edits and attaching original receipts do not require a new iteration.
func (s *Store) checkLoopDesign(t *WorkLoop) error {
	it := t.current()
	work := t.Grant.Spec.WorkItemID
	latest, err := s.currentDesignRevision(work)
	if err != nil {
		return err
	}
	if latest == 0 && it.DesignRevision == 0 {
		return nil
	}
	items, err := s.readDesignRevision(work, latest)
	if err != nil {
		return err
	}
	fingerprints := stepFingerprints(items)
	run := s.DeliveryRun(it.DeliveryID)
	if run == nil {
		return fmt.Errorf("本轮执行单不可用，请核对原回执")
	}
	for _, rev := range []int64{it.DesignRevision, run.Plan.DesignRevisions[work]} {
		if rev == latest {
			continue
		}
		before, err := s.readDesignRevision(work, rev)
		if err != nil {
			return err
		}
		if !maps.Equal(stepFingerprints(before), fingerprints) {
			return fmt.Errorf("设计基线已由 v%d 更新至 v%d，请在原跟进任务核对变化和回归范围", rev, latest)
		}
	}
	if len(fingerprints) == 0 {
		return nil
	}
	env := t.Grant.Spec.Environment
	query := url.Values{"changes": {"true"}, "delivery_env": {env}, "cases": {"true"}, "test_env": {env}, "api_env": {env}}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	links, err := designLinks(tx, work, query)
	tx.Rollback()
	if err != nil {
		return err
	}
	doc := workDesign{Work: work, designMeta: designMeta{Revision: latest}, Items: items, Links: links}
	s.checkDesign(&doc, t.Owner, false, query)
	s.loadDesignBaselines(&doc)
	for _, step := range designProgress(&doc).Steps {
		// Only explicit implementation and regression bindings declare a gate.
		if len(step.Changes) == 0 && len(step.Tests) == 0 {
			continue
		}
		if len(step.Environments) != 1 || step.Environments[0].Environment != env || step.Environments[0].Decision.Decision != "verified" {
			return fmt.Errorf("设计 v%d 步骤 %s 在 %s 的交付或场景回执待核对", latest, step.ID, env)
		}
	}
	current, err := s.currentDesignRevision(work)
	if err != nil || current != latest {
		return fmt.Errorf("核对期间设计已更新，请刷新原任务")
	}
	return nil
}
