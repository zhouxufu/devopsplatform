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

func TestCreateCompatibilityPreservesPhysicalSchema(t *testing.T) {
	parse := func(definition string) SQLStatement {
		t.Helper()
		ops, err := parseChangeSQL("CREATE TABLE items (" + definition + ") ENGINE=InnoDB COLLATE=utf8mb4_general_ci")
		if err != nil {
			t.Fatal(err)
		}
		return ops[0]
	}
	want := parse("id BIGINT NOT NULL, value INT NULL, PRIMARY KEY (id), KEY idx (value)")
	for _, test := range []struct {
		name, definition string
		compatible       bool
	}{
		{"legacy", "id BIGINT NOT NULL, group_id BIGINT NULL, value INT NULL, PRIMARY KEY(id), KEY idx(value), KEY legacy_idx(group_id)", true},
		{"comment", "id BIGINT NOT NULL COMMENT 'private', value INT NULL, PRIMARY KEY(id), KEY idx(value)", true},
		{"required", "id BIGINT NOT NULL, extra INT NOT NULL, value INT NULL, PRIMARY KEY(id), KEY idx(value)", false},
		{"default", "id BIGINT NOT NULL, extra INT DEFAULT 1, value INT NULL, PRIMARY KEY(id), KEY idx(value)", false},
		{"unique", "id BIGINT NOT NULL, value INT NULL, PRIMARY KEY(id), KEY idx(value), UNIQUE KEY extra(value)", false},
		{"missing", "id BIGINT NOT NULL, PRIMARY KEY(id)", false},
		{"type", "id BIGINT NOT NULL, value BIGINT NULL, PRIMARY KEY(id), KEY idx(value)", false},
		{"reordered", "value INT NULL, id BIGINT NOT NULL, PRIMARY KEY(id), KEY idx(value)", false},
		{"check", "id BIGINT NOT NULL, value INT NULL, PRIMARY KEY(id), KEY idx(value), CHECK(value > 0)", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			actual := parse(test.definition).definition
			before := digestJSON(actual)
			stmt := want
			err := applySQLSchema(sqlCatalog{"items": actual}, &stmt)
			if (err == nil) != test.compatible || stmt.Skip != test.compatible || stmt.Compatible != test.compatible || strings.Contains(stmt.Reason, "private") || digestJSON(actual) != before {
				t.Fatal(err, stmt.Reason)
			}
		})
	}
}
