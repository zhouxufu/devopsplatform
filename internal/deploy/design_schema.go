package deploy

import (
	"fmt"
	"github.com/xwb1989/sqlparser"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type designTarget struct {
	Service     string `json:"service"`
	Environment string `json:"environment"`
	Alias       string `json:"alias"`
}

var trailingDesignCheck = regexp.MustCompile("(?is),[[:space:]]*CHECK[[:space:]]*\\(.*?\\)[[:space:]]*\\)[[:space:]]*ENGINE=")
var designStatusName = regexp.MustCompile("(?i)(^|[[:space:],(])(status)([[:space:],)])")

func designDDL(text, table string) (schemaTableExpectation, bool) {
	var empty schemaTableExpectation
	_, body, ok := strings.Cut(text, "```sql")
	if !ok {
		return empty, false
	}
	ddl, _, ok := strings.Cut(body, "```")
	if !ok {
		return empty, false
	}
	ddl = trailingDesignCheck.ReplaceAllString(ddl, ") ENGINE=")
	stmt, err := sqlparser.ParseStrictDDL(strings.TrimSpace(ddl))
	if err != nil {
		stmt, err = sqlparser.ParseStrictDDL(strings.TrimSpace(designStatusName.ReplaceAllString(ddl, "$1`$2`$3")))
	}
	if err != nil {
		return empty, false
	}
	create, valid := stmt.(*sqlparser.DDL)
	if !valid || create.Action != "create" || create.TableSpec == nil || !create.NewName.Qualifier.IsEmpty() || create.NewName.Name.String() != table {
		return empty, false
	}
	expect := schemaTableExpectation{Name: table}
	for _, field := range create.TableSpec.Columns {
		kind := field.Type
		nullable := !bool(kind.NotNull)
		column := schemaColumnExpectation{Name: field.Name.String(), Type: kind.DescribeType(), Nullable: &nullable}
		noDefault := kind.Default == nil || kind.Default.Type == sqlparser.ValArg && strings.EqualFold(string(kind.Default.Val), "null")
		column.DefaultIsNull = &noDefault
		if !noDefault {
			value := string(kind.Default.Val)
			column.Default = &value
		}
		expect.Columns = append(expect.Columns, column)
	}
	for _, key := range create.TableSpec.Indexes {
		unique := key.Info.Unique || key.Info.Primary
		idx := schemaIndexExpectation{Name: key.Info.Name.String(), Unique: &unique}
		if key.Info.Primary {
			idx.Name = "PRIMARY"
		}
		for _, part := range key.Columns {
			if part.Length != nil {
				return empty, false
			}
			idx.Columns = append(idx.Columns, part.Column.String())
		}
		expect.Indexes = append(expect.Indexes, idx)
	}
	return expect, len(expect.Columns) > 0
}
func schemaTargets(store *Store, changes []Change) []designTarget {
	var targets []designTarget
	seen := map[string]bool{}
	for _, change := range changes {
		if change.SQL == nil || change.Service == "" || seen[change.Service+":"+change.SQL.ResourceAlias] {
			continue
		}
		seen[change.Service+":"+change.SQL.ResourceAlias] = true
		resources := store.ApplicationResources(change.Service)
		for _, binding := range resources.Bindings {
			if binding.Alias != change.SQL.ResourceAlias {
				continue
			}
			env := store.GetEnvironment(binding.Environment)
			if env == nil || env.Protected || (env.Purpose != "development" && env.Purpose != "test") {
				continue
			}
			target := designTarget{change.Service, env.Name, binding.Alias}
			if !slices.Contains(targets, target) {
				targets = append(targets, target)
			}
		}
	}
	return targets
}
func designSchemaTables(items []designItem, changes []Change, target designTarget, only string) ([]schemaTableExpectation, map[string]string) {
	names := map[string]string{}
	sources := map[string]bool{}
	unique := map[string]bool{}
	for _, change := range changes {
		if change.SQL != nil {
			unique[change.Service+":"+change.SQL.ResourceAlias] = true
			if change.Service == target.Service && change.SQL.ResourceAlias == target.Alias {
				sources[fmt.Sprintf("%d", change.ID)] = true
			}
		}
	}
	for _, node := range items {
		if node.Kind == "table" {
			names[node.ID] = node.Ref
			if node.Ref == "" {
				names[node.ID] = node.Title
			}
		}
	}
	problems := map[string]string{}
	var tables []schemaTableExpectation
	for _, node := range items {
		if node.Kind != "config" || !strings.HasPrefix(node.Ref, "schema:") {
			continue
		}
		id := strings.TrimPrefix(node.Ref, "schema:")
		table := names[id]
		if table == "" || only != "" && only != id {
			continue
		}
		header, _, _ := strings.Cut(node.Text, "```")
		_, number, linked := strings.Cut(header, "SQL 变更 #")
		if linked && !sources[strings.TrimSpace(number)] || !linked && len(unique) != 1 {
			problems[table] = "资源归属不明确"
			continue
		}
		expect, ok := designDDL(node.Text, table)
		if !ok || validateInspection(resourceInspectionRequest{Tables: []schemaTableExpectation{expect}}, "mysql") != nil {
			problems[table] = "建表定义无法完整核对"
			continue
		}
		if trailingDesignCheck.MatchString(node.Text) {
			problems[table] = "CHECK 约束未比对"
		}
		tables = append(tables, expect)
	}
	return tables, problems
}
func designSchemaDiff(table schemaTableExpectation, actual map[string]any) []string {
	differences := actual["differences"].([]string)
	if actual["exists"] != true {
		return differences
	}
	for _, kind := range []string{"column", "index"} {
		expected := map[string]bool{}
		if kind == "column" {
			for _, column := range table.Columns {
				expected[column.Name] = true
			}
		} else {
			for _, index := range table.Indexes {
				expected[index.Name] = true
			}
		}
		for _, value := range actual[map[string]string{"column": "columns", "index": "indexes"}[kind]].([]any) {
			name := value.(map[string]any)["name"].(string)
			if !expected[name] {
				differences = append(differences, kind+"_extra:"+name)
			}
		}
	}
	return differences
}
func (store *Store) liveDesign(request *http.Request, doc *workDesign, query url.Values, actor string) error {
	content, err := store.WorkDelivery(doc.Work)
	if err != nil {
		return fmt.Errorf("无法读取关联变更")
	}
	targets := schemaTargets(store, content.Changes)
	if query.Get("links") == "true" {
		doc.Links.Targets = targets
	}
	if query.Get("schema_env") == "" {
		return nil
	}
	target := designTarget{query.Get("schema_service"), query.Get("schema_env"), query.Get("schema_alias")}
	if !slices.Contains(targets, target) {
		return fmt.Errorf("请选择本需求 SQL 对应的开发或测试环境绑定")
	}
	tables, problems := designSchemaTables(doc.Items, content.Changes, target, query.Get("item"))
	if len(tables) > 20 {
		return fmt.Errorf("一次最多核对 20 张表，请传 item 指定表节点")
	}
	if len(tables) == 0 && len(problems) == 0 {
		return fmt.Errorf("未找到设计表快照")
	}
	live := map[string]any{"target": target, "unverified": problems, "differences": map[string][]string{}}
	doc.Links.Live = live
	if len(tables) == 0 {
		return nil
	}
	result, err := store.inspectResource(request.Context(), target.Service, "mysql", resourceInspectionRequest{Environment: target.Environment, Alias: target.Alias, Tables: tables})
	if err != nil {
		return err
	}
	store.Audit(actor, "inspect-schema-check", "application-resources", target.Service, map[string]any{"environment": target.Environment, "alias": target.Alias, "work_item": strconv.FormatInt(doc.Work, 10), "status": result["status"]})
	live["checked_at"] = result["checked_at"]
	live["binding_digest"] = result["binding_digest"]
	diff := map[string][]string{}
	for pos, value := range result["tables"].([]any) {
		diff[tables[pos].Name] = designSchemaDiff(tables[pos], value.(map[string]any))
	}
	live["differences"] = diff
	return nil
}
