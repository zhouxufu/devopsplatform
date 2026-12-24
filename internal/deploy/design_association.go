package deploy

func (links *designEvidence) reconcile(work int64, items []designItem, selected map[string]bool) []designGap {
	gaps := designGaps(work, items, links.Changes, selected)
	links.Auto = nil
	if len(items) == 0 {
		return gaps
	}
	apps := map[string][]string{}
	explicit := map[string]bool{}
	for _, item := range items {
		switch item.Kind {
		case "app":
			if item.Ref != "" {
				apps[item.Ref] = append(apps[item.Ref], item.ID)
			}
		case "change":
			explicit[item.Ref] = true
		}
	}
	inferred := map[string]bool{}
	for _, entry := range links.inventory {
		if explicit[entry.Ref] || len(apps[entry.Service]) != 1 {
			continue
		}
		entry.App = apps[entry.Service][0]
		links.Auto = append(links.Auto, entry)
		inferred[entry.Ref] = true
	}
	result := gaps[:0]
	for _, gap := range gaps {
		if gap.State != "outside_design" || !inferred[gap.Ref] {
			result = append(result, gap)
		}
	}
	for _, entry := range links.Auto {
		state := ""
		if selected != nil && !selected[entry.Ref] {
			state = "excluded"
		} else if links.Changes[entry.Ref] == "draft" {
			state = "draft"
		}
		if state != "" {
			result = append(result, designGap{Work: work, Ref: entry.Ref, State: state})
		}
	}
	return result
}
