package deploy

import (
	"context"
	"encoding/json"
)

// Response-only. Scope is matched by real change IDs. Other evidence in a
// matching session is a reminder, never another release instruction.
type developmentReview struct {
	Missing     int  `json:"missing,omitempty"`
	Review      int  `json:"review,omitempty"`
	Unavailable bool `json:"unavailable,omitempty"`
}

func (s *Store) developmentReview(ctx context.Context, actor string, ids []int64) *developmentReview {
	if actor == "" || actor == "local" || len(ids) == 0 {
		return nil
	}
	selected := map[int64]bool{}
	for _, id := range ids {
		if id > 0 {
			selected[id] = true
		}
	}
	unavailable := &developmentReview{Unavailable: true}
	rows, err := s.db.Query("SELECT value FROM deploy_meta WHERE key LIKE ?", sessionPrefix(actor)+"%")
	if err != nil {
		return unavailable
	}
	var sessions []developmentSession
	for rows.Next() {
		var raw string
		var row developmentSession
		if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &row) != nil {
			rows.Close()
			return unavailable
		}
		if len(row.Findings) == 0 {
			continue
		}
		for id := range row.Entries {
			if selected[id] {
				row.SuggestedID = 0
				sessions = append(sessions, row)
				break
			}
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return unavailable
	}
	var hints developmentReview
	for _, row := range sessions {
		if ctx.Err() != nil {
			return unavailable
		}
		view, err := s.sessionView(ctx, actor, row)
		if err != nil {
			return unavailable
		}
		for _, c := range view.Changes {
			if selected[c.ID] {
				hints.Missing += view.Report.Missing
				hints.Review += view.Report.Review
				break
			}
		}
	}
	if hints.Missing+hints.Review == 0 {
		return nil
	}
	return &hints
}
func (s *Store) planDevelopmentReview(ctx context.Context, actor string, plan *DeliveryPlan) *developmentReview {
	var changes []Change
	if plan.Scope != nil {
		changes = plan.Scope.Changes
	} else if plan.Version != nil {
		changes = plan.Version.Changes
	}
	ids := make([]int64, 0, len(changes))
	for _, c := range changes {
		ids = append(ids, c.ID)
	}
	return s.developmentReview(ctx, actor, ids)
}
