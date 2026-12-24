package deploy

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func selectSQLCatalogVersion(ctx context.Context, db *sql.DB, plan *SQLExecutionPlan) error {
 var supported int
 if err:=db.QueryRowContext(ctx,`SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA='information_schema' AND ((TABLE_NAME='TABLE_CONSTRAINTS' AND COLUMN_NAME='ENFORCED') OR (TABLE_NAME='CHECK_CONSTRAINTS' AND COLUMN_NAME='CHECK_CLAUSE'))`).Scan(&supported);err!=nil{return fmt.Errorf("核对目标库 CHECK 支持失败：%w",err)}
 if supported==2{plan.SchemaVersion=3;return nil}
 for _,statement:=range plan.Statements{
 if statement.definition!=nil && len(statement.definition.Checks)>0{return fmt.Errorf("目标库无法验证表 %s 的 CHECK 约束是否生效",statement.Table)}
 }
 return nil
}

func parseTableChecks(parts [][]ddlToken, table *sqlTable) error {
	anonymous := 0
	for _, part := range parts {
		name := ""
		if ddlWord(part[0], "constraint") {
			if len(part) < 4 || !ddlIdent(part[1]) || !ddlWord(part[2], "check") {
				return fmt.Errorf("仅支持命名 CHECK 约束")
			}
			name = strings.ToLower(part[1].value)
			part = part[2:]
		}
		if !ddlWord(part[0], "check") {
			continue
		}
		end, err := ddlGroup(part, 1)
		if err != nil || end != len(part)-1 || end < 3 {
			return fmt.Errorf("CHECK 需要完整且强制执行的条件")
		}
		if name == "" {
			anonymous++
			name = fmt.Sprintf("#%d", anonymous)
		}
		if table.Checks == nil {
			table.Checks = map[string]string{}
		}
		if _, exists := table.Checks[name]; exists {
			return fmt.Errorf("CHECK 名称重复 %s", name)
		}
		refs := []string{}
		signature, err := canonicalDDLExpression(ddlText(part[2:end]), &refs, true)
		if err != nil {
			return fmt.Errorf("CHECK %s：%w", name, err)
		}
		if len(refs) == 0 {
			return fmt.Errorf("CHECK 未引用本表字段")
		}
		for _, ref := range refs {
			found := false
			for column, definition := range table.Columns {
				if strings.EqualFold(column, ref) && !definition.AutoIncrement {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("CHECK 字段 %s 不存在或为自增列", ref)
			}
		}
		table.Checks[name] = signature
	}
	return nil
}
func readTableChecks(ctx context.Context, db sqlQueryer, database string, catalog sqlCatalog) error {
	rows, err := db.QueryContext(ctx, `SELECT tc.TABLE_NAME, tc.CONSTRAINT_NAME, tc.ENFORCED, cc.CHECK_CLAUSE FROM information_schema.TABLE_CONSTRAINTS tc JOIN information_schema.CHECK_CONSTRAINTS cc ON tc.CONSTRAINT_SCHEMA=cc.CONSTRAINT_SCHEMA AND tc.CONSTRAINT_NAME=cc.CONSTRAINT_NAME WHERE tc.TABLE_SCHEMA=? AND tc.CONSTRAINT_TYPE='CHECK'`, database)
	if err != nil {
		return fmt.Errorf("读取 CHECK 元数据失败：%w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tableName, name, enforced, expression string
		if err := rows.Scan(&tableName, &name, &enforced, &expression); err != nil {
			return err
		}
		table := catalog[tableName]
		if table == nil {
			continue
		}
		if table.Checks == nil {
			table.Checks = map[string]string{}
		}
		name = strings.ToLower(name)
		prefix := strings.ToLower(tableName) + "_chk_"
		if strings.HasPrefix(name, prefix) {
			name = "#" + strings.TrimPrefix(name, prefix)
		}
		signature, parseErr := canonicalDDLExpression(sqlCatalogGenerationSource(expression), nil, true)
		if parseErr != nil || enforced != "YES" {
			signature = "unverified:" + digestJSON([]string{enforced, expression})
		}
		table.Checks[name] = signature
	}
	return rows.Err()
}
