package deploy

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type designGap struct {
	Work  int64  `json:"work_item_id"`
	Item  string `json:"item,omitempty"`
	Ref   string `json:"ref,omitempty"`
	State string `json:"state"`
}

func designGaps(work int64, items []designItem, registered map[string]string, selected map[string]bool) []designGap {
	if registered == nil {
		return nil
	}
	var gaps []designGap
	seen := map[string]bool{}
	for _, item := range items {
		if item.Kind != "change" {
			continue
		}
		state := ""
		ref := item.Ref
		seen[ref] = true
		switch {
		case !strings.HasPrefix(ref, "change:"):
			state = "unbound"
		case registered[ref] == "":
			state = "not_linked"
		case selected != nil && !selected[ref]:
			state = "excluded"
		case registered[ref] == "draft":
			state = "draft"
		}
		if state != "" {
			gaps = append(gaps, designGap{work, item.ID, ref, state})
		}
	}
	if len(seen) > 0 {
		for ref := range registered {
			if !seen[ref] && (selected == nil || selected[ref]) {
				gaps = append(gaps, designGap{work, "", ref, "outside_design"})
			}
		}
	}
	slices.SortFunc(gaps, func(left, right designGap) int { return strings.Compare(left.Ref, right.Ref) })
	return gaps
}
func (store *Store) designScopeReview(scope *DeliveryScope) []designGap {
	if scope == nil {
		return nil
	}
	selected := map[string]bool{}
	works := map[int64]bool{}
	for _, work := range scope.WorkItems {
		works[work.ID] = true
	}
	for _, change := range scope.Changes {
		selected["change:"+strconv.FormatInt(change.ID, 10)] = true
		for _, work := range change.WorkItems {
			works[work.ID] = true
		}
	}
	if len(works) == 0 {
		return nil
	}
	tx, err := store.db.Begin()
	if err != nil {
		return []designGap{{State: "unknown"}}
	}
	defer tx.Rollback()
	var result []designGap
	for work := range works {
		var raw string
		err = tx.QueryRow("SELECT document FROM research_design_revisions WHERE work_item_id=? ORDER BY revision DESC LIMIT 1", work).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		var items []designItem
		if err != nil || json.Unmarshal([]byte(raw), &items) != nil {
			result = append(result, designGap{Work: work, State: "unknown"})
			continue
		}
		links, err := designLinks(tx, work, url.Values{"changes": {"true"}})
		if err != nil {
			result = append(result, designGap{Work: work, State: "unknown"})
			continue
		}
		result = append(result, designGaps(work, items, links.Changes, selected)...)
	}
	return result
}
