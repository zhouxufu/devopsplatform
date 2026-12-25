package deploy

import (
	"fmt"
	"logplatform/pkg/apidoc"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func (store *Store) designContract(ref string, query url.Values, wanted map[string]bool, cache map[int64]map[string]string) (string, string) {
	parts := strings.SplitN(ref, ":", 5)
	if len(parts) != 5 || parts[0] != "api" {
		return "未绑定接口快照", "unverified"
	}
	if !designEnv(query, parts[2]) {
		return "", "unverified"
	}
	snapshot, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || snapshot < 1 {
		return "快照编号无效", "unverified"
	}
	service := store.GetService(parts[1])
	if service == nil {
		return "应用不可用", "unverified"
	}
	var latest int64
	if store.db.QueryRow("SELECT MAX(next.id) FROM api_document_versions base JOIN api_document_versions next ON base.application_id=next.application_id AND base.environment=next.environment LEFT JOIN api_document_protocols original ON original.snapshot_id=base.id LEFT JOIN api_document_protocols candidate ON candidate.snapshot_id=next.id WHERE COALESCE(original.protocol,'http')=COALESCE(candidate.protocol,'http') AND base.id=? AND base.application_id=? AND base.environment=?", snapshot, service.ApplicationID, parts[2]).Scan(&latest) != nil {
		return "未核实快照", "unverified"
	}
	for _, version := range []int64{snapshot, latest} {
		if _, ok := cache[version]; ok {
			continue
		}
		if len(cache) >= 24 {
			return "请单独核对快照", "unverified"
		}
		doc, readErr := store.apiDocumentSnapshot(service.ApplicationID, version)
		if readErr != nil {
			return "快照不可用", "unverified"
		}
		cache[version] = apidoc.DesignContracts(doc.Document, wanted)
		if cache[version] == nil && snapshot == latest && operationExists(doc.Document, designOperation(parts[4])) {
			return fmt.Sprintf("#%d · 当前快照已核实操作", snapshot), "passed"
		}
	}
	op := designOperation(parts[4])
	if snapshot == latest && cache[snapshot] == nil {
		doc, readErr := store.apiDocumentSnapshot(service.ApplicationID, snapshot)
		if readErr == nil && operationExists(doc.Document, op) {
			return fmt.Sprintf("#%d · 当前快照已核实操作", snapshot), "passed"
		}
	}
	if cache[snapshot][op] == "" || cache[latest] == nil {
		return "未核实接口定义", "unverified"
	}
	status := "passed"
	state := "契约一致"
	if cache[latest][op] == "" {
		status = "stale"
		state = "最新快照未找到操作"
	} else if cache[snapshot][op] != cache[latest][op] {
		status = "stale"
		state = "契约已变化"
	}
	return fmt.Sprintf("#%d → #%d · %s", snapshot, latest, state), status
}
func schemaCheck(text string, sqlByRef map[string]string) (string, string) {
	header, body, ok := strings.Cut(text, "```sql")
	if !ok {
		return "无建表快照", "unverified"
	}
	ddl, _, ok := strings.Cut(body, "```")
	if !ok || strings.TrimSpace(ddl) == "" {
		return "建表快照不完整", "unverified"
	}
	_, number, linked := strings.Cut(header, "SQL 变更 #")
	if !linked {
		return "结构快照 · 未连接实时库", "unverified"
	}
	source := sqlByRef["change:"+strings.TrimSpace(number)]
	if source == "" {
		return "未找到关联 SQL", "unverified"
	}
	if strings.Contains(strings.ReplaceAll(source, "\r\n", "\n"), strings.TrimSpace(strings.ReplaceAll(ddl, "\r\n", "\n"))) {
		return "建表语句与登记 SQL 一致", "passed"
	}
	return "登记 SQL 与建表快照需核对", "stale"
}
func (store *Store) checkDesign(doc *workDesign, actor string, admin bool, query url.Values) {
	links := doc.Links
	links.Checks = map[string]string{}
	links.contracts = map[string]string{}
	links.boundTests = map[string]bool{}
	links.scenarios = map[string]*apiTestCase{}
	links.latest = map[int64]map[string]*apiTestRun{}
	links.unavailable = map[int64]bool{}
	wanted := map[string]bool{}
	for _, node := range doc.Items {
		if parts := strings.SplitN(node.Ref, ":", 5); node.Kind == "api" && len(parts) == 5 {
			wanted[designOperation(parts[4])] = true
		}
	}
	cache := map[int64]map[string]string{}
	sqlByRef := map[string]string{}
	all := query.Get("links") == "true"
	if all || len(query["delivery_env"]) > 0 || len(query["test_env"]) > 0 {
		for _, env := range store.Environments() {
			if all || slices.Contains(query["delivery_env"], "*") || slices.Contains(query["delivery_env"], env.Name) || canReadDesignReport(query, env.Name) {
				links.environments = append(links.environments, env.Name)
			}
		}
	}
	if links.Changes != nil {
		content, err := store.WorkDelivery(doc.Work)
		if err == nil {
			for _, change := range content.Changes {
				if change.SQL != nil {
					sqlByRef[fmt.Sprintf("change:%d", change.ID)] = change.SQL.Content
				}
			}
			if all || len(query["delivery_env"]) > 0 {
				links.releases = map[int64]designRelease{}
				matrix, matrixErr := store.readWorkMatrix(doc.Work, content.Changes, actor, admin, links.releases)
				if matrixErr == nil {
					links.Delivery = map[string][]workChangeEnvironment{}
					for _, row := range matrix {
						for _, cell := range row.Cells {
							if all || slices.Contains(query["delivery_env"], cell.Environment) || slices.Contains(query["delivery_env"], "*") {
								key := fmt.Sprintf("change:%d", row.ID)
								links.Delivery[key] = append(links.Delivery[key], cell)
							}
						}
					}
				}
			}
		}
	}
	for _, item := range doc.Items {
		switch item.Kind {
		case "config":
			if strings.HasPrefix(item.Ref, "schema:") {
				key := strings.TrimPrefix(item.Ref, "schema:")
				links.contracts[key] = "unverified"
				if links.Changes != nil {
					links.Checks[key], links.contracts[key] = schemaCheck(item.Text, sqlByRef)
				}
				links.contracts[item.ID] = links.contracts[key]
			}
		case "api":
			links.contracts[item.ID] = "unverified"
			if links.Operations != nil {
				links.Checks[item.ID], links.contracts[item.ID] = store.designContract(item.Ref, query, wanted, cache)
			}
		case "test":
			links.boundTests[item.ID] = strings.HasPrefix(item.Ref, "scenario:")
			if all || query.Get("cases") == "true" {
				links.Checks[item.ID] = "设计场景 · 未绑定用例"
				if strings.HasPrefix(item.Ref, "scenario:") {
					id, parseErr := strconv.ParseInt(strings.TrimPrefix(item.Ref, "scenario:"), 10, 64)
					var app string
					links.Checks[item.ID] = "用例不可核实"
					if parseErr == nil && id > 0 && store.db.QueryRow("SELECT application_id FROM api_test_cases WHERE id=? AND deleted=0", id).Scan(&app) == nil {
						scenario, caseErr := store.apiTestCase(app, actor, id)
						if caseErr == nil && scenario.Scope == "scenario" && (scenario.DocumentOrigin == nil || scenario.DocumentOrigin.WorkItemID == 0 || scenario.DocumentOrigin.WorkItemID == doc.Work) {
							links.scenarios[item.ID] = scenario
							links.Checks[item.ID] = fmt.Sprintf("场景用例 #%d · 修订 %d", id, scenario.Revision) + store.designRegression(doc, scenario, app, actor, query)
						}
					}
				}
			}
		}
	}
}
