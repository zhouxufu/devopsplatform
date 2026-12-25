package deploy

import (
	"encoding/json"
	"fmt"
	"logplatform/pkg/apidoc"
	"logplatform/pkg/deliverycontext"
	"net/url"
	"reflect"
	"slices"
)

func designDelta(tx *deployTx, doc *workDesign, base int64) []string {
	var raw string
	var previous []designItem
	if base < 1 || base > doc.Revision || tx.QueryRow("SELECT document FROM research_design_revisions WHERE work_item_id=? AND revision=?", doc.Work, base).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &previous) != nil {
		doc.Warnings = append(doc.Warnings, "交接基线不可用，请回读历史版本")
		return nil
	}
	if doc.Links != nil {
		doc.Links.comparison = stepFingerprints(previous)
	}
	index := map[string]designItem{}
	for _, item := range previous {
		index[item.ID] = item
	}
	var changed []string
	for _, item := range doc.Items {
		if !reflect.DeepEqual(index[item.ID], item) {
			changed = append(changed, item.ID)
		}
		delete(index, item.ID)
	}
	for id := range index {
		changed = append(changed, id)
	}
	slices.Sort(changed)
	return changed
}
func operationExists(raw []byte, operation string) bool {
	_, operations, _, err := apidoc.Parse(raw)
	if err != nil {
		return false
	}
	for _, candidate := range operations {
		if designOperation(candidate.ID) == operation {
			return true
		}
	}
	return false
}

// Only a run belonging to this viewer and case can contribute evidence. A newer
// failed, running or superseded attempt always shadows older successes.
func (store *Store) designRegression(doc *workDesign, scenario *apiTestCase, app, actor string, query url.Values) string {
	links := doc.Links
	if _, seen := links.latest[scenario.ID]; !seen {
		latest, err := store.latestDesignReports(doc, scenario, app, actor, query)
		links.latest[scenario.ID] = latest
		if err != nil {
			links.unavailable[scenario.ID] = true
			return " · 回执待核对"
		}
		var envs []string
		for env := range latest {
			envs = append(envs, env)
		}
		slices.Sort(envs)
		for _, env := range envs {
			r := latest[env]
			state := r.Status
			if r.Result.OutcomeUnknown {
				state = "unknown"
			} else if r.CaseRevision != scenario.Revision {
				state = "stale"
			}
			links.reports = append(links.reports, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("api-test:%d", r.ID), Kind: "api_test_run", Environment: env, OperationID: fmt.Sprint(r.ID), State: state, RecordedAt: r.EndedAt, Summary: fmt.Sprintf("场景 #%d · 修订 %d", scenario.ID, r.CaseRevision)})
		}
	}
	if links.unavailable[scenario.ID] {
		return " · 回执待核对"
	}
	if len(links.latest[scenario.ID]) == 0 {
		return " · 未核实当前修订回执"
	}
	return fmt.Sprintf(" · %d 个环境有回执", len(links.latest[scenario.ID]))
}

func canReadDesignReport(q url.Values, env string) bool {
	return q.Get("links") == "true" || slices.Contains(q["test_env"], "*") || slices.Contains(q["test_env"], env)
}

func reportBelongsToWork(r *apiTestRun, work int64) bool {
	return (r.BugID == 0 || r.BugID == work) && (r.DocumentOrigin == nil || r.DocumentOrigin.WorkItemID == 0 || r.DocumentOrigin.WorkItemID == work)
}

func reportFacts(r *apiTestRun) *apiTestRun {
	facts := &apiTestRun{ID: r.ID, CaseID: r.CaseID, CaseRevision: r.CaseRevision, Environment: r.Environment, Status: r.Status, StartedAt: r.StartedAt, EndedAt: r.EndedAt, Targets: r.Targets, BugID: r.BugID}
	facts.DocumentOrigin = r.DocumentOrigin
	facts.Result.OutcomeUnknown = r.Result.OutcomeUnknown
	return facts
}

// Older reports and writes interrupted before indexRun are still authoritative.
// Scan the viewer's unindexed scenario reports once per request, without backfilling on GET.
func (s *Store) readLegacyDesignReports(work int64, links *designEvidence, app, actor string, q url.Values) error {
	links.legacyReports = map[int64]map[string]*apiTestRun{}
	rows, err := s.db.Query(`SELECT r.id FROM api_test_runs r LEFT JOIN api_test_run_index i ON i.run_id=r.id WHERE r.application_id=? AND r.owner=? AND i.run_id IS NULL ORDER BY r.id DESC LIMIT 101`, app, actor)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if len(ids) > 100 {
		return fmt.Errorf("待核对的未索引回执过多")
	}
	manager := apiTestManager{st: s}
	for _, id := range ids {
		r, err := manager.load(app, actor, id)
		if err != nil || r.Owner != actor {
			return fmt.Errorf("旧回执身份待核对")
		}
		if !r.Scenario || !reportBelongsToWork(r, work) || !canReadDesignReport(q, r.Environment) {
			continue
		}
		if links.legacyReports[r.CaseID] == nil {
			links.legacyReports[r.CaseID] = map[string]*apiTestRun{}
		}
		if links.legacyReports[r.CaseID][r.Environment] == nil {
			links.legacyReports[r.CaseID][r.Environment] = reportFacts(r)
		}
	}
	return nil
}

func (s *Store) latestDesignReports(doc *workDesign, scenario *apiTestCase, app, actor string, q url.Values) (map[string]*apiTestRun, error) {
	links := doc.Links
	if links.legacyReports == nil {
		links.legacyErr = s.readLegacyDesignReports(doc.Work, links, app, actor, q)
	}
	if links.legacyErr != nil {
		return nil, links.legacyErr
	}
	rows, err := s.db.Query(`SELECT i.environment,MAX(i.run_id) FROM api_test_run_index i JOIN api_test_runs r ON r.id=i.run_id WHERE i.owner=? AND r.owner=? AND i.application_id=? AND r.application_id=? AND i.case_id=? GROUP BY i.environment`, actor, actor, app, app, scenario.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]int64{}
	for rows.Next() {
		var env string
		var id int64
		if err := rows.Scan(&env, &id); err != nil {
			return nil, err
		}
		if canReadDesignReport(q, env) {
			ids[env] = id
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	latest := map[string]*apiTestRun{}
	manager := apiTestManager{st: s}
	for env, r := range links.legacyReports[scenario.ID] {
		latest[env] = r
	}
	// Work identity is in the encrypted report. Only skip a newer run when
	// it explicitly belongs to a different work item. Cap decryption per case.
	remaining := 100
	for env, id := range ids {
		for id > 0 && (latest[env] == nil || latest[env].ID < id) {
			if remaining == 0 {
				return nil, fmt.Errorf("待核对的跨工作项回执过多")
			}
			remaining--
			r, err := manager.load(app, actor, id)
			if err != nil || !r.Scenario || r.CaseID != scenario.ID || r.Environment != env || r.Owner != actor {
				return nil, fmt.Errorf("场景回执身份待核对")
			}
			if reportBelongsToWork(r, doc.Work) {
				latest[env] = reportFacts(r)
				break
			}
			err = s.db.QueryRow(`SELECT COALESCE(MAX(run_id),0) FROM api_test_run_index WHERE owner=? AND application_id=? AND case_id=? AND environment=? AND run_id<?`, actor, app, scenario.ID, env, id).Scan(&id)
			if err != nil {
				return nil, err
			}
		}
	}
	return latest, nil
}
