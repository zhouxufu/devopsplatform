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
	if run.Plan.PreparationRequest != nil || run.Plan.Template.Workbench == "research" {
		return ""
	}
	plan := run.Plan
	if plan.Scope == nil && plan.Version != nil {
		plan.Scope = &DeliveryScope{Changes: plan.Version.Changes}
	}
	if plan.Scope == nil {
		return ""
	}
	for _, frozen := range plan.Scope.Changes {
		if frozen.ID != current.ID {
			continue
		}
		if deliveryWorkProof(frozen) != proof || current.Status != ChangeReady {
			return "changed"
		}
		var planned, completed, skipped, exempt int
		for _, node := range releaseChecklist(&plan) {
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
						successfulSteps++
					case "skipped":
						skippedSteps++
					case "failed":
						return "step_failed"
					case "uncertain", "timed_out":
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
	return ""
}

func (s *Store) workChangeEnvironments(workID int64, current Change, actor string, admin bool) ([]workChangeEnvironment, error) {
	items := []workChangeEnvironment{}
	index := map[string]int{}
	add := func(env Environment) int {
		if pos, ok := index[env.Name]; ok {
			return pos
		}
		label := env.DisplayName
		if label == "" {
			label = env.Name
		}
		pos := len(items)
		items = append(items, workChangeEnvironment{Environment: env.Name, Label: label, Status: "no_receipt"})
		index[env.Name] = pos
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
	proof := deliveryWorkProof(current)
	for rows.Next() {
		run, err := scanDeliveryRun(rows)
		if err != nil {
			return nil, err
		}
		if !admin && !researchRunVisible(run, actor) {
			continue
		}
		if pos, found := index[run.Plan.Environment.Name]; found && items[pos].CoveredBy != 0 {
			continue
		}
		status := workChangeSnapshotStatus(run, current, proof)
		if status == "" {
			continue
		}
		pos := add(run.Plan.Environment)
		item := &items[pos]
		if item.RunID == 0 {
			item.Status, item.RunStatus, item.RunID = status, run.Status, run.ID
		}
		if status == "covered" {
			item.CoveredBy = run.ID
		}
	}
	return items, rows.Err()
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
