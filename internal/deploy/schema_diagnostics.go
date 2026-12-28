package deploy

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Compare a projection only. The physical schema, including comments and
// compatible extensions, remains in the digest for execution-time drift checks.
func compatibleCreate(expected, actual *sqlTable) bool {
	projected := *actual
	projected.Comment = expected.Comment
	projected.Columns = maps.Clone(actual.Columns)
	projected.Indexes = maps.Clone(actual.Indexes)
	projected.Order = slices.Clone(actual.Order)
	for name, col := range actual.Columns {
		if want, found := expected.Columns[name]; found {
			col.Comment = want.Comment
			projected.Columns[name] = col
			continue
		}
		if !col.Nullable || col.Default != nil || col.AutoIncrement || col.Generation != "" || col.Extra != "" {
			return false
		}
		delete(projected.Columns, name)
	}
	projected.Order = slices.DeleteFunc(projected.Order, func(name string) bool {
		_, declared := expected.Columns[name]
		return !declared
	})
	for name, index := range actual.Indexes {
		if want, found := expected.Indexes[name]; found {
			index.Comment = want.Comment
			projected.Indexes[name] = index
			continue
		}
		if index.Unique || name == "PRIMARY" || len(index.Columns) == 0 {
			return false
		}
		for _, field := range index.Columns {
			if _, known := actual.Columns[field]; !known {
				return false // Includes unsupported prefix, expression and non-BTREE keys.
			}
		}
		delete(projected.Indexes, name)
	}
	return digestJSON(expected) == digestJSON(&projected)
}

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
		other, ok := actual.Indexes[name]
		if ok && other.Comment != index.Comment {
			changes = append(changes, "索引注释 "+name)
			other.Comment = index.Comment
		}
		if !ok || digestJSON(index) != digestJSON(other) {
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
	if expected.Comment != actual.Comment {
		changes = append(changes, "表注释")
	}
	if expected.Engine != actual.Engine || expected.Collation != actual.Collation {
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
			} else if statement.Compatible {
				check.Code = "SQL_SCHEMA_COMPATIBLE"
				check.Message = fmt.Sprintf("第 %d 条 %s %s", index+1, statement.Table, statement.Reason)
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
