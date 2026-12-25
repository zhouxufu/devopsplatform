package deploy

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"logplatform/pkg/deliverycontext"
)

type designAssociation struct {
	Ref     string `json:"ref"`
	Service string `json:"service"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	App     string `json:"app,omitempty"`
}
type handoffReference struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
}

type designEvidence struct {
	Development *developmentReview `json:"development_review,omitempty"`

	comparison    map[string]string
	environments  []string
	contracts     map[string]string
	boundTests    map[string]bool
	legacyReports map[int64]map[string]*apiTestRun
	legacyErr     error
	scenarios     map[string]*apiTestCase
	latest        map[int64]map[string]*apiTestRun
	unavailable   map[int64]bool
	releases      map[int64]designRelease
	baselines     map[int64]map[string]string
	Handoffs      []handoffReference `json:"handoffs,omitempty"`
	MoreHandoffs  bool               `json:"more_handoffs,omitempty"`
	reports       []deliverycontext.EvidenceRef
	Targets       []designTarget      `json:"targets,omitempty"`
	Live          map[string]any      `json:"live,omitempty"`
	Auto          []designAssociation `json:"auto,omitempty"`
	inventory     []designAssociation
	Checks        map[string]string                  `json:"checks,omitempty"`
	Delivery      map[string][]workChangeEnvironment `json:"delivery,omitempty"`
	Gaps          []designGap                        `json:"gaps,omitempty"`
	Changes       map[string]string                  `json:"changes"`
	Operations    map[string]int64                   `json:"operations"`
}

func designLinks(tx *deployTx, work int64, query url.Values) (*designEvidence, error) {
	result := &designEvidence{}
	if query.Get("links") == "true" || query.Get("changes") == "true" {
		rows, err := tx.Query("SELECT id,status,COALESCE(service,''),title,kind FROM changes WHERE id IN (SELECT change_id FROM work_item_changes WHERE work_item_id=?) AND "+deliveryChangeOnly+" ORDER BY id", work)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result.Changes = map[string]string{}
		for rows.Next() {
			var change int64
			var status string
			var entry designAssociation
			if err = rows.Scan(&change, &status, &entry.Service, &entry.Title, &entry.Kind); err != nil {
				return nil, err
			}
			entry.Ref = "change:" + strconv.FormatInt(change, 10)
			result.Changes[entry.Ref] = status
			result.inventory = append(result.inventory, entry)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	if query.Get("links") == "true" || len(query["api_env"]) > 0 {
		rows, err := tx.Query("SELECT v.id,v.service,v.environment,e.document FROM api_document_work_item_events e JOIN api_document_versions v ON v.id=e.snapshot_id WHERE e.work_item_id=? ORDER BY v.id", work)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result.Operations = map[string]int64{}
		for rows.Next() {
			var snapshot int64
			var app, env, raw string
			if err = rows.Scan(&snapshot, &app, &env, &raw); err != nil {
				return nil, err
			}
			if !designEnv(query, env) {
				continue
			}
			var events []DocumentEvent
			if err = json.Unmarshal([]byte(raw), &events); err != nil {
				return nil, err
			}
			for _, event := range events {
				if event.Operation != "" {
					result.Operations[fmt.Sprintf("api:%s:%s:%d:%s", app, env, snapshot, designOperation(event.Operation))] = snapshot
				}
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	// A handoff may span environments. Never expose cross-environment membership to a scoped key.
	if query.Get("links") == "true" || slices.Contains(query["api_env"], "*") {
		rows, err := tx.Query("SELECT id,revision FROM api_handoffs WHERE work_item_id=? ORDER BY id DESC LIMIT 101", work)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var ref handoffReference
			if err = rows.Scan(&ref.ID, &ref.Revision); err != nil {
				return nil, err
			}
			if len(result.Handoffs) == 100 {
				result.MoreHandoffs = true
				break
			}
			result.Handoffs = append(result.Handoffs, ref)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}
func designEnv(query url.Values, env string) bool {
	if query.Get("links") == "true" {
		return true
	}
	for _, allowed := range query["api_env"] {
		if allowed == "*" || allowed == env {
			return true
		}
	}
	return false
}
func designOperation(operation string) string {
	method, path, _ := strings.Cut(strings.TrimSpace(operation), " ")
	return strings.ToLower(method) + " " + path
}

// Only the current, permission-filtered view contributes facts. No receipt implies no verified coverage.
func designContext(doc *workDesign) *deliverycontext.Context {
	links := doc.Links
	if links == nil {
		return nil
	}
	c := &deliverycontext.Context{ProtocolVersion: deliverycontext.Version, TaskRef: fmt.Sprintf("work-item:%d", doc.Work), SourceType: "work_items", WorkItemIDs: []int64{doc.Work}, State: "observed", Decision: deliverycontext.Decision{Decision: "observe", NextAction: "inspect_original_receipt"}}
	if doc.Revision > 0 {
		c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("design:%d/v%d", doc.Work, doc.Revision), Kind: "design", State: "recorded", RecordedAt: doc.Time})
	}
	for _, h := range links.Handoffs {
		c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("handoff:%d/v%d", h.ID, h.Revision), Kind: "api_handoff", State: "recorded"})
	}
	snapshots := map[int64]string{}
	for ref, id := range links.Operations {
		parts := strings.SplitN(ref, ":", 5)
		if len(parts) == 5 {
			snapshots[id] = parts[2]
		}
	}
	ids := make([]int64, 0, len(snapshots))
	for id := range snapshots {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("api-document:%d", id), Kind: "api_document", State: "recorded", Environment: snapshots[id]})
	}
	for _, row := range links.inventory {
		id, err := strconv.ParseInt(strings.TrimPrefix(row.Ref, "change:"), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		c.ChangeIDs = append(c.ChangeIDs, id)
		c.Link("change", "change", id, links.Changes[row.Ref], row.Service)
		cells := slices.Clone(links.Delivery[row.Ref])
		sort.Slice(cells, func(i, j int) bool { return cells[i].Environment < cells[j].Environment })
		for _, cell := range cells {
			if cell.RunID <= 0 {
				continue
			}
			add := func(run int64, state string) {
				c.AddEvidence(deliverycontext.EvidenceRef{Ref: fmt.Sprintf("%s/delivery:%d", row.Ref, run), Kind: "change_delivery", Service: row.Service, Environment: cell.Environment, State: state, OperationID: fmt.Sprint(run)})
			}
			add(cell.RunID, cell.Status)
			if cell.CoveredBy > 0 && cell.CoveredBy != cell.RunID {
				add(cell.CoveredBy, "covered")
			}
			if cell.Status == "step_uncertain" {
				c.Decision.Reason = "存在待核对的原执行步骤"
			}
		}
	}
	c.Design = designProgress(doc)
	for _, report := range links.reports {
		c.AddEvidence(report)
	}
	return c
}
