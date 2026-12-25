package apidoc

import (
	"encoding/json"
	"fmt"
	"testing"
)

func sharedFieldsDocument(operations, columns int) (map[string]any, map[string]any, map[string]any) {
	properties := map[string]any{}
	for index := 0; index < columns; index++ {
		properties[fmt.Sprint("key", index)] = map[string]any{"type": "string"}
	}
	paths := map[string]any{}
	doc := map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "review", "version": "1"}, "paths": paths, "components": map[string]any{"schemas": map[string]any{"Shared": map[string]any{"type": "object", "properties": properties}}}}
	response := map[string]any{"description": "OK", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Shared"}}}}
	for index := 0; index < operations; index++ {
		paths[fmt.Sprint("/path", index)] = map[string]any{"get": map[string]any{"responses": map[string]any{"200": response}}}
	}
	return doc, paths, properties
}
func TestSharedSchemaBudget(t *testing.T) {
	doc, paths, properties := sharedFieldsDocument(200, 100)
	before, _ := json.Marshal(doc)
	fields, err := DocumentFields(before)
	if err != nil || len(fields) != 20000 {
		t.Fatal(len(fields), err)
	}
	paths["/tiny"] = map[string]any{"get": map[string]any{"parameters": []any{map[string]any{"name": "single", "in": "query", "schema": map[string]any{"type": "string"}}}, "responses": map[string]any{"204": map[string]any{"description": "OK"}}}}
	after, _ := json.Marshal(doc)
	added, err := AddedDocumentFields(before, after)
	if err != nil || len(added) != 1 {
		t.Fatal(len(added), err)
	}
	single, err := AddedOperationFields(before, after, added[0].Operation)
	if err != nil || len(single) != 1 || single[0].Name != "single" {
		t.Fatal(single, err)
	}
	properties["nested"] = map[string]any{"type": "integer"}
	changed, _ := json.Marshal(doc)
	delta, err := AddedOperationFields(after, changed, fields[0].Operation)
	if err != nil || len(delta) != 1 || delta[0].Name != "nested" {
		t.Fatal(len(delta), err)
	}
}

func TestOperationFieldBudgetBoundary(t *testing.T) {
	doc, _, props := sharedFieldsDocument(1, 20000)
	raw, _ := json.Marshal(doc)
	fields, err := DocumentFields(raw)
	if err != nil || len(fields) != 20000 {
		t.Fatal(len(fields), err)
	}
	props["oneMore"] = map[string]any{"type": "integer"}
	raw, _ = json.Marshal(doc)
	if partial, err := DocumentFields(raw); err == nil || len(partial) > 0 {
		t.Fatal("field budget returned a partial document", len(partial))
	}
}
func TestSharedSchemaThousandOperations(t *testing.T) {
	doc, _, props := sharedFieldsDocument(1001, 32)
	before, _ := json.Marshal(doc)
	props["added"] = map[string]any{"type": "integer"}
	after, _ := json.Marshal(doc)
	fields, err := AddedOperationFields(before, after, "get /path1000")
	if err != nil || len(fields) != 1 || fields[0].Name != "added" {
		t.Fatal(len(fields), err)
	}
}

func BenchmarkSharedSchemaDiff(b *testing.B) {
	doc, _, props := sharedFieldsDocument(200, 100)
	before, _ := json.Marshal(doc)
	props["oneMore"] = map[string]any{"type": "integer"}
	after, _ := json.Marshal(doc)
	for _, op := range []string{"", "get /path0"} {
		b.Run(map[bool]string{true: "document", false: "operation"}[op == ""], func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				delta, err := AddedOperationFields(before, after, op)
				if err != nil || len(delta) == 0 {
					b.Fatal(len(delta), err)
				}
			}
		})
	}
}
