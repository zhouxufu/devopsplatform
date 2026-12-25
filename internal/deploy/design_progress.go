package deploy

import (
	"fmt"
	"slices"
	"strings"

	"logplatform/pkg/deliverycontext"
)

func directStepOwners(items []designItem) map[string]string {
	// Only an unambiguous direct declaration can fill an omitted step.
	owners := map[string]string{}
	for _, step := range items {
		if step.Kind != "step" {
			continue
		}
		for _, id := range step.Related {
			if previous, seen := owners[id]; seen && previous != step.ID {
				owners[id] = ""
			} else {
				owners[id] = step.ID
			}
		}
	}
	return owners
}

// Step ownership is explicit. A reference to an application alone never proves
// that every change in that application implements this step.
func designGroups(items []designItem) (map[string][]designItem, []string) {
	index := map[string]designItem{}
	for _, item := range items {
		index[item.ID] = item
	}
	owners := directStepOwners(items)
	groups := map[string][]designItem{}
	var unassigned []string
	for _, item := range items {
		step := item.Step
		switch {
		case item.Kind == "step":
			step = item.ID
		case (item.Kind == "test" || item.Kind == "change") && step == "":
			step = owners[item.ID]
		case item.Kind == "field" && step == "":
			step = index[item.Table].Step
		case item.Kind == "config" && step == "" && len(item.Related) == 1:
			step = index[item.Related[0]].Step
		}
		if step == "" {
			unassigned = append(unassigned, item.ID)
			continue
		}
		groups[step] = append(groups[step], item)
	}
	return groups, unassigned
}

// Include referenced definitions without chasing cycles or depending on display order.
func stepFingerprints(items []designItem) map[string]string {
	groups, _ := designGroups(items)
	hashes := map[string]string{}
	for _, item := range items {
		item.Views = nil
		item.Order = 0
		hashes[item.ID] = digestJSON(item)
	}
	result := map[string]string{}
	for step, group := range groups {
		facts := map[string]string{}
		for _, item := range group {
			if item.Kind == "config" && strings.HasPrefix(item.Ref, "test-run:") {
				continue
			}
			facts[item.ID] = hashes[item.ID]
			for _, key := range append(slices.Clone(item.Related), item.Table, item.From, item.To) {
				if key != "" {
					facts[key] = hashes[key]
				}
			}
		}
		// A shared table may have no step of its own. Its fields and schema
		// declarations still participate in every referencing step's baseline.
		for _, item := range items {
			if item.Kind == "field" && facts[item.Table] != "" {
				facts[item.ID] = hashes[item.ID]
			}
			if item.Kind == "config" && strings.HasPrefix(item.Ref, "schema:") && facts[strings.TrimPrefix(item.Ref, "schema:")] != "" {
				facts[item.ID] = hashes[item.ID]
			}
		}
		result[step] = digestJSON(facts)
	}
	return result
}

func designProgress(doc *workDesign) *deliverycontext.DesignProgress {
	if doc.Revision < 1 || len(doc.Items) == 0 {
		return nil
	}
	links := doc.Links
	groups, unassigned := designGroups(doc.Items)
	progress := &deliverycontext.DesignProgress{Revision: doc.Revision, ItemCount: len(doc.Items), Unassigned: unassigned, Steps: []deliverycontext.DesignStep{}}
	envSet := map[string]bool{}
	for _, env := range links.environments {
		envSet[env] = true
	}
	for _, cells := range links.Delivery {
		for _, cell := range cells {
			envSet[cell.Environment] = true
		}
	}
	for _, reports := range links.latest {
		for env := range reports {
			envSet[env] = true
		}
	}
	var environments []string
	for env := range envSet {
		environments = append(environments, env)
	}
	slices.Sort(environments)
	for _, env := range environments {
		progress.Environments = append(progress.Environments, deliverycontext.DesignSummary{Environment: env})
	}
	codeServices := map[string]string{}
	for _, change := range links.inventory {
		if change.Kind == "code" {
			codeServices[change.Ref] = change.Service
		}
	}
	assigned := map[string]bool{}
	for _, item := range doc.Items {
		if item.Kind != "step" {
			continue
		}
		step := deliverycontext.DesignStep{ID: item.ID, Development: "unbound"}
		for _, node := range groups[item.ID] {
			step.Items = append(step.Items, node.ID)
			switch node.Kind {
			case "change":
				if !slices.Contains(step.Changes, node.Ref) {
					step.Changes = append(step.Changes, node.Ref)
				}
				assigned[node.Ref] = true
			case "test":
				step.Tests = append(step.Tests, node.ID)
				if node.Ref == "" {
					step.MissingScenarios = append(step.MissingScenarios, node.ID)
				}
			}
		}
		if len(step.Changes) > 0 {
			step.Development = "ready"
		}
		for _, ref := range step.Changes {
			if links.Changes[ref] == ChangeDraft {
				step.Development = "draft"
			} else if links.Changes[ref] != ChangeReady {
				step.Development = "unverified"
				break
			}
		}
		for i, env := range environments {
			cell := stepProgress(doc, step, env, codeServices)
			step.Environments = append(step.Environments, cell)
			summary := &progress.Environments[i]
			if cell.Delivery == "covered" {
				summary.Delivered++
			}
			if cell.Decision.Decision == "verified" {
				summary.Verified++
			} else {
				summary.Pending = append(summary.Pending, step.ID)
			}
		}
		progress.Steps = append(progress.Steps, step)
	}
	for ref := range links.Changes {
		if !assigned[ref] {
			progress.UnmappedChanges = append(progress.UnmappedChanges, ref)
		}
	}
	slices.Sort(progress.UnmappedChanges)
	bindingOptions(doc, progress)
	if links.comparison != nil {
		current := links.baselines[doc.Revision]
		for _, step := range progress.Steps {
			if links.comparison[step.ID] != current[step.ID] {
				progress.AffectedSteps = append(progress.AffectedSteps, step.ID)
				progress.RegressionItems = append(progress.RegressionItems, step.Tests...)
			}
		}
		for id := range links.comparison {
			if _, ok := current[id]; !ok {
				progress.AffectedSteps = append(progress.AffectedSteps, id)
			}
		}
		slices.Sort(progress.AffectedSteps)
		slices.Sort(progress.RegressionItems)
	}
	return progress
}

func stepProgress(doc *workDesign, step deliverycontext.DesignStep, env string, codeServices map[string]string) deliverycontext.DesignEnvironment {
	links := doc.Links
	cell := deliverycontext.DesignEnvironment{Environment: env, Delivery: "covered", Verification: "passed"}
	if len(step.Changes) == 0 {
		cell.Delivery = "unbound"
	}
	if len(step.Tests) == 0 {
		cell.Verification = "unbound"
	}
	refs := []string{fmt.Sprintf("design:%d/v%d", doc.Work, doc.Revision)}
	artifacts := map[string]Artifact{}
	var ended int64
	for _, ref := range step.Changes {
		if links.Changes[ref] != "" {
			refs = append(refs, ref)
		}
		status := "unverified"
		for _, release := range links.Delivery[ref] {
			if release.Environment != env {
				continue
			}
			status = release.Status
			if release.RunID > 0 {
				refs = append(refs, fmt.Sprintf("%s/delivery:%d", ref, release.RunID))
			}
			if status != "covered" {
				break
			}
			frozen := links.releases[release.RunID]
			before := links.baselines[frozen.revision][step.ID]
			switch {
			case frozen.revision == 0 || links.baselines[frozen.revision] == nil:
				status = "unverified"
			case before == "" || before != links.baselines[doc.Revision][step.ID]:
				status = "stale"
			case frozen.ended <= 0:
				status = "unverified"
			}
			ended = max(ended, frozen.ended)
			if service, ok := codeServices[ref]; ok {
				artifact := frozen.artifacts[service]
				if prior, ok := artifacts[service]; ok && (prior.ID != artifact.ID || prior.Digest != artifact.Digest) {
					status = "conflict"
				}
				if artifact.ID <= 0 || artifact.Digest == "" {
					status = "unverified"
				}
				artifacts[service] = artifact
			}
			break
		}
		cell.Delivery = leastCertain(cell.Delivery, status)
	}
	for _, id := range step.Tests {
		scenario := links.scenarios[id]
		if scenario == nil && links.boundTests[id] {
			cell.Verification = leastCertain(cell.Verification, "unverified")
			continue
		}
		if scenario == nil {
			cell.Verification = leastCertain(cell.Verification, "unbound")
			continue
		}
		report := links.latest[scenario.ID][env]
		if report != nil {
			refs = append(refs, fmt.Sprintf("api-test:%d", report.ID))
		}
		status := scenarioEvidence(doc.Work, scenario, report, env, ended, artifacts)
		if links.unavailable[scenario.ID] {
			status = "unknown"
		}
		cell.Verification = leastCertain(cell.Verification, status)
	}
	if cell.Verification == "passed" && cell.Delivery != "covered" {
		cell.Verification = "unverified"
	}
	if cell.Delivery == "stale" {
		cell.Verification = leastCertain(cell.Verification, "stale")
	}
	for _, id := range step.Items {
		if state := links.contracts[id]; state != "" {
			cell.Verification = leastCertain(cell.Verification, state)
		}
	}
	decision := deliverycontext.Decision{Decision: "observe", NextAction: "inspect_original_receipt", EvidenceRefs: refs}
	switch {
	case cell.Delivery == "step_uncertain" || cell.Verification == "unknown" || cell.Delivery == "conflict":
		decision.Decision = "uncertain"
		decision.NextAction = "read_original_receipt"
	case step.Development == "unbound" || step.Development == "unverified":
		decision.NextAction = "link_change"
	case step.Development == "draft":
		decision.NextAction = "review_change"
	case cell.Delivery == "stale" || cell.Verification == "stale":
		decision.NextAction = "review_design_delta"
	case cell.Delivery != "covered":
		decision.NextAction = "inspect_original_receipt"
	case cell.Verification == "unbound":
		decision.NextAction = "link_scenario"
	case cell.Verification != "passed":
		decision.NextAction = "review_test_evidence"
	default:
		decision.Decision = "verified"
		decision.NextAction = "none"
	}
	cell.Decision = decision
	return cell
}

func leastCertain(current, next string) string {
	rank := func(state string) int {
		switch state {
		case "step_uncertain", "unknown", "conflict":
			return 5
		case "failed", "step_failed", "blocked":
			return 4
		case "stale", "changed", "target_mismatch":
			return 3
		case "covered", "passed":
			return 0
		default:
			return 2
		}
	}
	if rank(next) > rank(current) {
		return next
	}
	return current
}

func scenarioEvidence(work int64, c *apiTestCase, r *apiTestRun, env string, ended int64, artifacts map[string]Artifact) string {
	if r == nil {
		return "no_receipt"
	}
	if r.Status == "uncertain" || r.Status == "unknown" || r.Result.OutcomeUnknown {
		return "unknown"
	}
	if r.CaseID != c.ID || r.CaseRevision != c.Revision || r.Environment != env || r.BugID != 0 && r.BugID != work {
		return "stale"
	}
	switch r.Status {
	case "failed", "canceled", "running", "queued":
		return r.Status
	case "success":
	default:
		return "unknown"
	}
	if ended == 0 || r.StartedAt <= ended || r.EndedAt < r.StartedAt {
		return "unverified"
	}
	for service, artifact := range artifacts {
		found := false
		for _, target := range r.Targets {
			if target.Service != service {
				continue
			}
			if target.Environment != env || target.Target.ArtifactID != artifact.ID || target.Target.ArtifactDigest != artifact.Digest {
				return "target_mismatch"
			}
			found = true
		}
		if !found {
			return "target_mismatch"
		}
	}
	if len(artifacts) == 0 {
		return "unverified"
	}
	return "passed"
}
