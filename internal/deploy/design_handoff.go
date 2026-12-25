package deploy

import (
	"encoding/json"
	"fmt"
	"logplatform/pkg/apidoc"
	"logplatform/pkg/deliverycontext"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func designDelta(tx *deployTx, doc *workDesign, base int64) []string {
	var raw string
	var previous []designItem
	if base < 1 || base > doc.Revision || tx.QueryRow("SELECT document FROM research_design_revisions WHERE work_item_id=? AND revision=?", doc.Work, base).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &previous) != nil {
		doc.Warnings = append(doc.Warnings, "交接基线不可用，请回读历史版本")
		return nil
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
func (store *Store) designRegression(doc *workDesign, scenario *apiTestCase, app, actor string, query url.Values) string {
	items := doc.Items
	for _, item := range items {
		if item.Kind != "config" || !strings.HasPrefix(item.Ref, "test-run:") || len(item.Related) != 1 {
			continue
		}
		for _, target := range items {
			if target.Kind != "test" || target.ID != item.Related[0] || target.Ref != fmt.Sprintf("scenario:%d", scenario.ID) {
				continue
			}
			id, err := strconv.ParseInt(strings.TrimPrefix(item.Ref, "test-run:"), 10, 64)
			if err != nil || id < 1 {
				continue
			}
			manager := apiTestManager{st: store}
			receipt, err := manager.load(app, actor, id)
			if err != nil || !receipt.Scenario || receipt.CaseID != scenario.ID || receipt.CaseRevision != scenario.Revision {
				continue
			}
			if query.Get("links") != "true" && !slices.Contains(query["test_env"], receipt.Environment) && !slices.Contains(query["test_env"], "*") {
				continue
			}
			doc.Links.reports = append(doc.Links.reports, deliverycontext.EvidenceRef{Ref: fmt.Sprintf("api-test:%d", id), Kind: "api_test_run", Environment: receipt.Environment, OperationID: fmt.Sprint(id), State: receipt.Status})
			return fmt.Sprintf(" · %s 回归 #%d · %s", receipt.Environment, id, receipt.Status)
		}
	}
	return " · 未核实当前修订回执"
}
