package deploy

import (
	"context"
	"net/http"
	"slices"
	"time"
)

type sqlWorkHint struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// A hint is never used as authorization or silently written back.
func (s *Store) sqlSessionSuggestions(ctx context.Context, actor string, events []*changeEvent) map[string]sqlWorkHint {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out := map[string]sqlWorkHint{}
	seen := map[string]bool{}
	cache := map[int64]sqlWorkHint{}
	for _, e := range events {
		if e.SessionRef == "" || e.Actor != actor || e.WorkItemID != 0 || seen[e.SessionRef] || ctx.Err() != nil {
			continue
		}
		seen[e.SessionRef] = true
		var id int64
		err := s.db.QueryRow(`SELECT MIN(work_item_id) FROM change_events WHERE `+s.changeEventMatch("actor")+` AND `+s.changeEventMatch("session_ref")+` AND work_item_id>0 AND status='success' AND ignored_by='' HAVING COUNT(DISTINCT work_item_id)=1`, actor, e.SessionRef).Scan(&id)
		if err != nil || id <= 0 {
			continue
		}
		if _, ok := cache[id]; !ok {
			cache[id] = sqlWorkHint{}
			item := s.GetWorkItem(id)
			if item != nil && item.Status != WorkItemClosed && item.ExternalStatus != "closed" && s.canReadResearchItem(ctx, actor, item) == nil {
				cache[id] = sqlWorkHint{id, item.Title}
			}
		}
		if cache[id].ID > 0 {
			out[e.SessionRef] = cache[id]
		}
	}
	return out
}

type sqlReviewHint struct {
	WorkItemID  int64 `json:"work_item_id"`
	Pending     int   `json:"pending"`
	Uncertain   int   `json:"uncertain"`
	Unavailable bool  `json:"unavailable,omitempty"`
}

// Response-only advisory. Never append candidates to frozen execution scope.
func (s *Store) pendingSQLReview(r *http.Request, req DeliveryRequest, scope *DeliveryScope) []sqlReviewHint {
	actor := deliveryActor(r)
	if actor == "" || actor == "local" {
		return nil
	}
	unavailable := []sqlReviewHint{{Unavailable: true}}
	var ids []int64
	if scope != nil {
		for _, w := range scope.WorkItems {
			ids = append(ids, w.ID)
		}
		if scope.Type == "changes" {
			for _, c := range scope.Changes {
				for _, w := range c.WorkItems {
					ids = append(ids, w.ID)
				}
			}
		}
	} else if req.VersionID > 0 {
		if version := s.GetReleaseVersion(req.VersionID); version != nil {
			for _, w := range version.WorkItems {
				ids = append(ids, w.ID)
			}
		} else {
			return unavailable
		}
	} else if req.SourceType == "changes" {
		source := req.SourceChangeIDs
		if len(source) == 0 {
			source = req.SelectedChangeIDs
		}
		if len(source) > 0 {
			args := make([]any, len(source))
			for i, id := range source {
				args[i] = id
			}
			rows, err := s.db.Query(`SELECT DISTINCT work_item_id FROM work_item_changes WHERE change_id IN (`+placeholders(len(args))+`)`, args...)
			if err != nil {
				return unavailable
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return unavailable
				}
				ids = append(ids, id)
			}
			rows.Close()
			if rows.Err() != nil {
				return unavailable
			}
		}
	} else {
		ids = slices.Clone(req.WorkItemIDs)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT work_item_id,SUM(CASE WHEN status='success' THEN 1 ELSE 0 END),SUM(CASE WHEN status<>'success' THEN 1 ELSE 0 END)
		FROM change_events WHERE work_item_id IN (`+placeholders(len(ids))+`) AND promoted_id=0 AND ignored_by='' AND status IN ('success','partial','uncertain','running')
		GROUP BY work_item_id ORDER BY work_item_id`, args...)
	if err != nil {
		return unavailable
	}
	var hints []sqlReviewHint
	for rows.Next() {
		var hint sqlReviewHint
		if err := rows.Scan(&hint.WorkItemID, &hint.Pending, &hint.Uncertain); err != nil {
			rows.Close()
			return unavailable
		}
		hints = append(hints, hint)
	}
	rows.Close()
	if rows.Err() != nil {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var visible []sqlReviewHint
	for _, hint := range hints {
		if ctx.Err() != nil || s.changeEventWorkItem(ctx, hint.WorkItemID, actor, false) != nil {
			return append(visible, unavailable...)
		}
		visible = append(visible, hint)
	}
	return visible
}
