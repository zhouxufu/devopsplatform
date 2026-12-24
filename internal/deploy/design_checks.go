package deploy

import (
	"fmt"
	"logplatform/pkg/apidoc"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func contractIndex(raw []byte) map[string]string {
	entities, err := apidoc.DocumentEntities(raw)
	if err != nil {
		return nil
	}
	byOperation := map[string][]string{}
	for key, entity := range entities {
		operation := designOperation(entity.Operation)
		byOperation[operation] = append(byOperation[operation], key+":"+entity.Digest)
	}
	result := map[string]string{}
	for op, fields := range byOperation {
		slices.Sort(fields)
		result[op] = digestJSON(fields)
	}
	return result
}
func (store *Store) designContract(ref string, query url.Values, cache map[int64]map[string]string) string {
	parts := strings.SplitN(ref, ":", 5)
	if len(parts) != 5 || parts[0] != "api" {
		return "未绑定接口快照"
	}
	if !designEnv(query, parts[2]) {
		return ""
	}
	snapshot, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || snapshot < 1 {
		return "快照编号无效"
	}
	service := store.GetService(parts[1])
	if service == nil {
		return "应用不可用"
	}
	var latest int64
	if store.db.QueryRow("SELECT MAX(next.id) FROM api_document_versions base JOIN api_document_versions next ON base.application_id=next.application_id AND base.environment=next.environment LEFT JOIN api_document_protocols original ON original.snapshot_id=base.id LEFT JOIN api_document_protocols candidate ON candidate.snapshot_id=next.id WHERE COALESCE(original.protocol,'http')=COALESCE(candidate.protocol,'http') AND base.id=? AND base.application_id=? AND base.environment=?", snapshot, service.ApplicationID, parts[2]).Scan(&latest) != nil {
		return "未核实快照"
	}
	for _, version := range []int64{snapshot, latest} {
		if _, ok := cache[version]; ok {
			continue
		}
		if len(cache) >= 24 {
			return "请单独核对快照"
		}
		doc, readErr := store.apiDocumentSnapshot(service.ApplicationID, version)
		if readErr != nil {
			return "快照不可用"
		}
		cache[version] = contractIndex(doc.Document)
		if cache[version] == nil && snapshot == latest && operationExists(doc.Document, designOperation(parts[4])) {
			return fmt.Sprintf("#%d · 当前快照已核实操作", snapshot)
		}
	}
	op := designOperation(parts[4])
	if snapshot == latest && cache[snapshot] == nil {
		doc, readErr := store.apiDocumentSnapshot(service.ApplicationID, snapshot)
		if readErr == nil && operationExists(doc.Document, op) {
			return fmt.Sprintf("#%d · 当前快照已核实操作", snapshot)
		}
	}
	if cache[snapshot][op] == "" || cache[latest] == nil {
		return "未核实接口定义"
	}
	state := "契约一致"
	if cache[latest][op] == "" {
		state = "最新快照未找到操作"
	} else if cache[snapshot][op] != cache[latest][op] {
		state = "契约已变化"
	}
	return fmt.Sprintf("#%d → #%d · %s", snapshot, latest, state)
}
func checkSchema(text string, sqlByRef map[string]string) string {
	header, body, ok := strings.Cut(text, "```sql")
	if !ok {
		return "无建表快照"
	}
	ddl, _, ok := strings.Cut(body, "```")
	if !ok || strings.TrimSpace(ddl) == "" {
		return "建表快照不完整"
	}
	_, number, linked := strings.Cut(header, "SQL 变更 #")
	if !linked {
		return "结构快照 · 未连接实时库"
	}
	source := sqlByRef["change:"+strings.TrimSpace(number)]
	if source == "" {
		return "未找到关联 SQL"
	}
	if strings.Contains(strings.ReplaceAll(source, "\r\n", "\n"), strings.TrimSpace(strings.ReplaceAll(ddl, "\r\n", "\n"))) {
		return "建表语句与登记 SQL 一致"
	}
	return "登记 SQL 与建表快照需核对"
}
func (store *Store) checkDesign(doc *workDesign, actor string, admin bool, query url.Values) {
	links := doc.Links
	links.Checks = map[string]string{}
	cache := map[int64]map[string]string{}
	sqlByRef := map[string]string{}
	all := query.Get("links") == "true"
	if links.Changes != nil {
		content, err := store.WorkDelivery(doc.Work)
		if err == nil {
			for _, change := range content.Changes {
				if change.SQL != nil {
					sqlByRef[fmt.Sprintf("change:%d", change.ID)] = change.SQL.Content
				}
			}
			if all || len(query["delivery_env"]) > 0 {
				matrix, matrixErr := store.workEnvironmentMatrix(doc.Work, content.Changes, actor, admin)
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
			if strings.HasPrefix(item.Ref, "schema:") && links.Changes != nil {
				links.Checks[strings.TrimPrefix(item.Ref, "schema:")] = checkSchema(item.Text, sqlByRef)
			}
		case "api":
			if links.Operations != nil {
				links.Checks[item.ID] = store.designContract(item.Ref, query, cache)
			}
		case "test":
			if all || query.Get("cases") == "true" {
				links.Checks[item.ID] = "设计场景 · 未绑定用例"
				if strings.HasPrefix(item.Ref, "scenario:") {
					id, parseErr := strconv.ParseInt(strings.TrimPrefix(item.Ref, "scenario:"), 10, 64)
					var app string
					links.Checks[item.ID] = "用例不可核实"
					if parseErr == nil && id > 0 && store.db.QueryRow("SELECT application_id FROM api_test_cases WHERE id=? AND deleted=0", id).Scan(&app) == nil {
						scenario, caseErr := store.apiTestCase(app, actor, id)
						if caseErr == nil && scenario.Scope == "scenario" {
							links.Checks[item.ID] = fmt.Sprintf("场景用例 #%d · 修订 %d", id, scenario.Revision) + store.designRegression(doc.Items, scenario, app, actor, query)
						}
					}
				}
			}
		}
	}
}
