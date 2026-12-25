package deploy

import (
	"net/http"
	"strconv"
)

type workChangeEnvironment struct {
	Environment string `json:"environment"`
	Label       string `json:"label"`
	Status      string `json:"status"`
	RunStatus   string `json:"run_status,omitempty"`
	RunID       int64  `json:"run_id,omitempty"`
	CoveredBy   int64  `json:"covered_by,omitempty"`
}

func workChangeSnapshotStatus(run *DeliveryRun, current Change, proof string) string {
	var result string
	visitWorkChanges(run, func(frozen Change, nodes []ReleaseChecklistStep) {
		if current.ID == frozen.ID {
			result = workStepStatus(run, current, frozen, proof, nodes)
		}
	})
	return result
}

// Expand a run once even when dozens of changes share it.
func visitWorkChanges(run *DeliveryRun, visit func(Change, []ReleaseChecklistStep)) {
	if run.Plan.PreparationRequest != nil || run.Plan.Template.Workbench == "research" {
		return
	}
	plan := run.Plan
	if plan.Scope == nil && plan.Version != nil {
		plan.Scope = &DeliveryScope{Changes: plan.Version.Changes}
	}
	if plan.Scope == nil {
		return
	}

	nodes := releaseChecklist(&plan)
	for _, frozen := range plan.Scope.Changes {
		visit(frozen, nodes)
	}
}

func workStepStatus(run *DeliveryRun, current, frozen Change, proof string, nodes []ReleaseChecklistStep) string {
	if deliveryWorkProof(frozen) != proof || current.Status != ChangeReady {
		return "changed"
	}
	var planned, completed, skipped, exempt int
	manual := false
	for _, node := range nodes {
		for _, item := range node.Items {
			if item.ID != current.ID {
				continue
			}
			planned++
			switch item.Status {
			case "skipped":
				skipped++
				continue
			case "not_applicable":
				exempt++
				continue
			case "blocked":
				return "blocked"
			}
			var matchedSteps, successfulSteps, skippedSteps int
			for _, step := range run.Steps {
				if step.NodeID != node.NodeID || (step.Service != "" && current.Service != "" && step.Service != current.Service) {
					continue
				}
				matchedSteps++
				switch step.Status {
				case "success":
					if step.ManualRecovery != nil {
						manual = true
					} else {
						successfulSteps++
					}
				case "manual_done":
					manual = true
				case "skipped":
					skippedSteps++
				case "failed":
					return "step_failed"
				case "uncertain", "timed_out", "needs_review", "interrupted":
					return "step_uncertain"
				}
			}
			if matchedSteps > 0 && matchedSteps == successfulSteps {
				completed++
			} else if matchedSteps > 0 && matchedSteps == skippedSteps {
				skipped++
			}
		}
	}
	switch {
	case planned == 0:
		return "snapshot_only"
	case manual:
		return "manual_evidence"
	case exempt == planned:
		return "not_applicable"
	case skipped+exempt == planned:
		return "skipped"
	case completed == planned && run.Status == "success":
		return "covered"
	case completed == planned:
		return "steps_succeeded"
	case completed > 0:
		return "partial_steps"
	}
	return "snapshot_only"
}

type matrixChange struct {
	ID      int64                   `json:"id"`
	Service string                  `json:"service"`
	Title   string                  `json:"title"`
	Kind    string                  `json:"kind"`
	Cells   []workChangeEnvironment `json:"cells"`
}

func (s *Store) workChangeEnvironments(workID int64, current Change, actor string, admin bool) ([]workChangeEnvironment, error) {
	m, err := s.workEnvironmentMatrix(workID, []Change{current}, actor, admin)
	if err != nil {
		return nil, err
	}
	return m[0].Cells, nil
}

func (s *Store) workEnvironmentMatrix(workID int64, changes []Change, actor string, admin bool) ([]matrixChange, error) {
	return s.readWorkMatrix(workID, changes, actor, admin, nil)
}

func (s *Store) readWorkMatrix(workID int64, changes []Change, actor string, admin bool, releases map[int64]designRelease) ([]matrixChange, error) {
	result := make([]matrixChange, len(changes))
	if len(changes) == 0 {
		return result, nil
	}
	positions := map[int64]int{}
	proofs := make([]string, len(changes))
	for i, c := range changes {
		positions[c.ID] = i
		proofs[i] = deliveryWorkProof(c)
		result[i] = matrixChange{ID: c.ID, Service: c.Service, Title: c.Title, Kind: c.Kind, Cells: []workChangeEnvironment{}}
	}
	index := map[string]int{}
	add := func(env Environment) int {
		if pos, ok := index[env.Name]; ok {
			return pos
		}
		label := env.DisplayName
		if label == "" {
			label = env.Name
		}
		pos := len(index)
		index[env.Name] = pos
		for i := range result {
			result[i].Cells = append(result[i].Cells, workChangeEnvironment{Environment: env.Name, Label: label, Status: "no_receipt"})
		}
		return pos
	}
	for _, env := range s.Environments() {
		add(env)
	}
	rows, err := s.db.Query(deliveryRunSelect+" WHERE "+workDeliveryRecordClause(s.Driver())+" ORDER BY id DESC", workID, workID, workID, workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		run, err := scanDeliveryRun(rows)
		if err != nil {
			return nil, err
		}
		if !admin && !researchRunVisible(run, actor) {
			continue
		}

		visitWorkChanges(run, func(frozen Change, nodes []ReleaseChecklistStep) {
			i, ok := positions[frozen.ID]
			if !ok {
				return
			}
			pos := add(run.Plan.Environment)
			item := &result[i].Cells[pos]
			if item.CoveredBy != 0 {
				return
			}
			status := workStepStatus(run, changes[i], frozen, proofs[i], nodes)
			if item.RunID == 0 {
				item.Status, item.RunStatus, item.RunID = status, run.Status, run.ID
				if releases != nil {
					if _, ok := releases[run.ID]; !ok {
						releases[run.ID] = releaseFacts(run, workID)
					}
				}
			}
			if status == "covered" {
				item.CoveredBy = run.ID
			}
		})
	}
	return result, rows.Err()
}

func (s *Store) serveWorkEnvironmentMatrix(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	actor := deliveryActor(r)
	if err != nil || id <= 0 || s.canReadResearchItem(r.Context(), actor, s.GetWorkItem(id)) != nil {
		deliveryWriteError(w, 404, "工作项不可用")
		return
	}
	content, err := s.WorkDelivery(id)
	if err != nil {
		deliveryWriteError(w, 500, "读取变更清单失败")
		return
	}
	matrix, err := s.workEnvironmentMatrix(id, content.Changes, actor, r.Header.Get("X-Role") == "admin")
	if err != nil {
		deliveryWriteError(w, 500, "读取环境回执失败")
		return
	}
	deliveryJSON(w, map[string]any{"work_item_id": id, "changes": matrix})
}

func (s *Store) serveWorkChangeEnvironments(w http.ResponseWriter, r *http.Request) {
	workID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	changeID, _ := strconv.ParseInt(r.PathValue("change"), 10, 64)
	current := s.GetChange(changeID)
	if current != nil && current.Status != "archived" {
		for _, item := range current.WorkItems {
			if item.ID == workID {
				rows, err := s.workChangeEnvironments(workID, *current, deliveryActor(r), r.Header.Get("X-Role") == "admin")
				if err != nil {
					deliveryWriteError(w, 500, err)
					return
				}
				deliveryJSON(w, rows)
				return
			}
		}
	}
	deliveryWriteError(w, http.StatusNotFound, "当前工作项中没有这条变更")
}
