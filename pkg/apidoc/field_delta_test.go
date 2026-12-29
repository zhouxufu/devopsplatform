package apidoc

import (
	"encoding/json"
	"testing"
)

func TestFieldDeltaSharedRefsBeyondPreviewAndInheritedParameters(t *testing.T) {
	doc, paths, props := sharedFieldsDocument(510, 1)
	components := doc["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	schemas["Inner"] = schemas["Shared"]
	schemas["Shared"] = map[string]any{"$ref": "#/components/schemas/Inner"}
	before, _ := json.Marshal(doc)
	props["owner"] = map[string]any{"type": "integer"}
	paths["/path0"].(map[string]any)["parameters"] = []any{map[string]any{"in": "query", "name": "user", "schema": map[string]any{"type": "string"}}}
	delete(paths, "/path10")
	after, _ := json.Marshal(doc)
	diff, err := Compare(before, after)
	if err != nil || !diff.Truncated {
		t.Fatal("fixture must exceed presentation cap", err)
	}
	added, err := AddedDocumentFields(before, after)
	if err != nil || len(added) != 510 {
		t.Fatal(len(added), err)
	}
	prev, next, err := ChangedDocumentEntities(before, after)
	if err != nil || prev["operation:get /path10"].Kind != "operation" || next["operation:get /path10"].Kind != "" {
		t.Fatal("removed operation", err)
	}
	for _, raw := range []struct {
		doc    []byte
		subset map[string]Entity
	}{{before, prev}, {after, next}} {
		all, err := DocumentEntities(raw.doc)
		if err != nil || len(all) != len(raw.subset) {
			t.Fatal(len(all), len(raw.subset), err)
		}
		for key, item := range all {
			if item.Digest != raw.subset[key].Digest {
				t.Fatal(key)
			}
		}
	}
}

func TestFieldDeltaUnrelatedOperationOverBudget(t *testing.T) {
	doc, paths, _ := sharedFieldsDocument(1, 20001)
	before, _ := json.Marshal(doc)
	paths["/tiny"] = map[string]any{"get": map[string]any{"responses": map[string]any{"204": map[string]any{"description": "OK"}}}}
	after, _ := json.Marshal(doc)
	if _, _, err := ChangedDocumentEntities(before, after); err != nil {
		t.Fatal(err)
	}
	paths["/path0"].(map[string]any)["get"].(map[string]any)["summary"] = "changed"
	over, _ := json.Marshal(doc)
	if partial, err := AddedDocumentFields(after, over); err == nil || len(partial) != 0 {
		t.Fatal("affected oversized operation must remain blocked")
	}
}
