package deploy

import (
	"fmt"
	"slices"
	"strings"
)

func schemaDelta(expected, actual *sqlTable) string {
	var changes []string
	for name, column := range expected.Columns {
		current, exists := actual.Columns[name]
		if !exists {
			changes = append(changes, "缺列 "+name)
			continue
		}
		if current.Comment != column.Comment {
			changes = append(changes, "列注释 "+name)
			current.Comment = column.Comment
		}
		if digestJSON(current) != digestJSON(column) {
			changes = append(changes, "列定义 "+name)
		}
	}
	for name := range actual.Columns {
		if _, ok := expected.Columns[name]; !ok {
			changes = append(changes, "目标额外列 "+name)
		}
	}
	for name, index := range expected.Indexes {
		if other, ok := actual.Indexes[name]; !ok || digestJSON(index) != digestJSON(other) {
			changes = append(changes, "索引定义 "+name)
		}
	}
	for name := range actual.Indexes {
		if _, ok := expected.Indexes[name]; !ok {
			changes = append(changes, "目标额外索引 "+name)
		}
	}
	if digestJSON(expected.Checks) != digestJSON(actual.Checks) {
		changes = append(changes, "CHECK 约束")
	}
	if !slices.Equal(expected.Order, actual.Order) {
		changes = append(changes, "列顺序")
	}
	if expected.Engine != actual.Engine || expected.Collation != actual.Collation || expected.Comment != actual.Comment {
		changes = append(changes, "表属性")
	}
	slices.Sort(changes)
	if len(changes) > 8 {
		changes = append(changes[:8], fmt.Sprintf("另 %d 项", len(changes)-8))
	}
	if len(changes) == 0 {
		return "结构摘要"
	}
	return strings.Join(changes, "、")
}

func independentCreateChecks(catalog sqlCatalog, statements []SQLStatement) planIssues {
	if len(statements) == 0 {
		return nil
	}
	names := map[string]bool{}
	for _, statement := range statements {
		if statement.Action != "create-table" || names[statement.Table] {
			return nil
		}
		names[statement.Table] = true
	}
	var checks planIssues
	blocked := false
	for index, statement := range statements {
		check := planIssue{Phase: "sql", ChangeID: statement.ChangeID, Code: "SQL_CREATE_REQUIRED", State: "passed", Message: fmt.Sprintf("第 %d 条 %s 尚需建表", index+1, statement.Table)}
		if catalog[statement.Table] != nil {
			if err := applySQLSchema(catalog, &statement); err != nil {
				blocked = true
				check.State = "blocked"
				check.Code = "SQL_SCHEMA_DRIFT"
				check.Message = fmt.Sprintf("第 %d 条预检失败：%v", index+1, err)
			} else {
				check.Code = "SQL_SCHEMA_MATCH"
				check.Message = fmt.Sprintf("第 %d 条 %s 结构一致，可跳过", index+1, statement.Table)
			}
		}
		checks = append(checks, check)
	}
	if !blocked {
		return nil
	}
	return checks
}
