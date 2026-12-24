package deploy

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestSQLCheckCompatibility(test *testing.T) {
	script := "CREATE TABLE events (id int, tag varchar(25) CHARACTER SET ASCII COLLATE ASCII_BIN, data JSON, hash BINARY(32), token VARBINARY(20), CHECK ((tag IS NOT NULL AND CHAR_LENGTH(TRIM(tag)) > 0) OR id <> 5))"
	operations, err := parseChangeSQL(script)
	if err != nil {
		test.Fatal(err)
	}
	def := operations[0].definition
	if len(def.Checks) != 1 || def.Columns["tag"].Collation != "ascii_bin" || def.Columns["hash"].Type != "binary(32)" || def.Columns["data"].Type != "json" {
		test.Fatal(def)
	}
	for _, bad := range []string{"CHECK(missing>0)", "CHECK(id>0) NOT ENFORCED", "CHECK(id>0) junk", "CHECK(length(other.id)>1)", "CHECK(rand()>0)", "CHECK(id = (SELECT 1))", "CHECK(id>0) , CONSTRAINT fk FOREIGN KEY (id) REFERENCES other(id)", "CHECK(id>0 AND @x = 1)", "bad varchar(8) CHARACTER SET ascii COLLATE utf8mb4_bin", "bad varchar(8) CHARACTER SET utf8mb4 COLLATE ascii_bin", "bad binary(8) COLLATE ascii_bin"} {
		if _, err := parseChangeSQL("CREATE TABLE events (id int," + bad + ")"); err == nil {
			test.Errorf("unexpected acceptance: %s", bad)
		}
	}
}
func TestSQLMySQLCheckDrift(test *testing.T) {
	_, _, db, table := sqlTargetFixture(test)
	statement := fmt.Sprintf("CREATE TABLE %s (id int, tag varchar(50) CHARACTER SET ascii COLLATE ascii_bin, doc JSON, hash BINARY(32), CHECK (id >= 1 AND (tag IS NULL OR CHAR_LENGTH(TRIM(tag)) > 0))) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4", table)
	if _, err := db.Exec(statement); err != nil {
		test.Fatal(err)
	}
	catalog, err := readSQLCatalogVersion(context.Background(), db, "delivery_qa", 3)
	if err != nil {
		test.Fatal(err)
	}
	for _, sqlText := range []string{statement, strings.Replace(statement, "id >= 1", "id >= 2", 1), strings.Replace(statement, "ascii_bin", "ascii_general_ci", 1)} {
		ops, err := parseChangeSQL(sqlText)
		if err != nil {
			test.Fatal(err)
		}
		err = applySQLSchema(catalog, &ops[0])
		if sqlText == statement && (err != nil || !ops[0].Skip) || sqlText != statement && err == nil {
			test.Fatalf("unexpected comparison: %s %v", sqlText, err)
		}
	}
	legacy, err := readSQLCatalogVersion(context.Background(), db, "delivery_qa", 2)
	if err != nil || len(legacy[table].Checks) != 0 {
		test.Fatal("legacy changed", err)
	}
}
