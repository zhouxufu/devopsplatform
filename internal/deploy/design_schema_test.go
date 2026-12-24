package deploy

import "testing"

func TestDesignAutoScope(t *testing.T) {
	items := []designItem{{ID: "app", Kind: "app", Ref: "shop"}, {ID: "known", Kind: "change", Ref: "change:1"}}
	links := designEvidence{Changes: map[string]string{"change:1": "ready", "change:2": "draft"}, inventory: []designAssociation{{Service: "shop", Ref: "change:1"}, {Service: "shop", Ref: "change:2"}}}
	gaps := links.reconcile(28, items, map[string]bool{"change:1": true})
	if len(links.Auto) != 1 || links.Auto[0].App != "app" || len(gaps) != 1 || gaps[0].State != "excluded" {
		t.Fatal(links.Auto, gaps)
	}
	gaps = links.reconcile(28, append(items, designItem{ID: "second", Kind: "app", Ref: "shop"}), nil)
	if len(links.Auto) != 0 || len(gaps) != 1 || gaps[0].State != "outside_design" {
		t.Fatal(links.Auto, gaps)
	}
}
func TestDesignSchemaBindings(t *testing.T) {
	target := designTarget{"shop", "test", "orders"}
	changes := []Change{{ID: 96, Service: "shop", SQL: &SQLChange{ResourceAlias: "orders"}}, {ID: 97, Service: "shop", SQL: &SQLChange{ResourceAlias: "other"}}}
	items := []designItem{{Kind: "table", ID: "demo", Ref: "demo"}, {Kind: "config", Ref: "schema:demo", Text: "```sql\nCREATE TABLE demo(id BIGINT);\n```"}}
	tables, missing := designSchemaTables(items, changes, target, "")
	if len(tables) > 0 || missing["demo"] == "" {
		t.Fatal("ambiguous target")
	}
	items[1].Text = "目标结构 · SQL 变更 #96\n" + items[1].Text
	tables, missing = designSchemaTables(items, changes, target, "demo")
	if len(tables) != 1 || len(missing) > 0 {
		t.Fatal(tables, missing)
	}
	target.Alias = "other"
	tables, _ = designSchemaTables(items, changes, target, "demo")
	if len(tables) != 0 {
		t.Fatal("crossed database binding")
	}
}
func TestDesignSchemaMetadata(t *testing.T) {
	ddl := "```sql\nCREATE TABLE demo (id bigint NOT NULL, note varchar(30) DEFAULT 'abc', PRIMARY KEY(id));\n```"
	expect, ok := designDDL(ddl, "demo")
	if !ok || len(expect.Columns) != 2 || *expect.Columns[1].Default != "abc" || len(expect.Indexes) != 1 || expect.Indexes[0].Name != "PRIMARY" {
		t.Fatal(expect)
	}
	if _, valid := designDDL(ddl, "other"); valid {
		t.Fatal("name mismatch")
	}
	diff := designSchemaDiff(expect, map[string]any{"exists": true, "differences": []string{"column_missing:note"}, "columns": []any{map[string]any{"name": "other"}}, "indexes": []any{}})
	if len(diff) != 2 || diff[1] != "column_extra:other" {
		t.Fatal(diff)
	}
}
