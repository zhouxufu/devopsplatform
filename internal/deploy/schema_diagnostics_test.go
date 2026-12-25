package deploy

import (
	"strings"
	"testing"
)

func TestIndependentCreateDiagnostics(test *testing.T) {
	expected := &sqlTable{Columns: map[string]sqlColumn{"id": {Type: "bigint"}}, Collation: "utf8mb4_general_ci"}
	actual := &sqlTable{Columns: map[string]sqlColumn{"id": {Type: "bigint", Comment: "private"}, "other": {}}, Collation: "utf8mb4_general_ci"}
	catalog := sqlCatalog{"first": actual, "ok": expected, "last": actual}
	original := digestJSON(catalog)
	var statements []SQLStatement
	for _, name := range []string{"first", "ok", "new_table", "last"} {
		statements = append(statements, SQLStatement{ChangeID: 96, Table: name, Action: "create-table", definition: expected})
	}
	checks := independentCreateChecks(catalog, statements)
	if len(checks) != 4 || checks[1].Code != "SQL_SCHEMA_MATCH" || checks[2].Code != "SQL_CREATE_REQUIRED" || checks[3].State != "blocked" || checks[0].ChangeID != 96 || strings.Contains(checks.Error(), "private") || !strings.Contains(checks.Error(), "列注释 id") || digestJSON(catalog) != original || statements[1].Skip {
		test.Fatal(checks)
	}
	if one := independentCreateChecks(catalog, statements[:1]); len(one) != 1 || one[0].Code != "SQL_SCHEMA_DRIFT" {
		test.Fatal(one)
	}
	if independentCreateChecks(catalog, append(statements, statements[0])) != nil {
		test.Fatal("dependent statements")
	}
}
