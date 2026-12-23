package deploy

import "testing"

func TestWorkDesignGraphIntegrity(t *testing.T) {
	v := []designItem{
		{ID: "S", Kind: "step", Title: "绑定"},
		{ID: "A", Kind: "table", Title: "account"},
		{ID: "F", Kind: "field", Title: "id", Table: "A"},
		{ID: "B", Kind: "table", Title: "relation"},
		{ID: "G", Kind: "field", Title: "user_id", Table: "B", Step: "S"},
		{ID: "E", Kind: "edge", Title: "1:N", Views: []string{"er"}, From: "F", To: "G", Step: "S"},
	}
	out, changes, _, err := mergeDesign(nil, designPatch{Upsert: v})
	if err != nil || len(changes) != 6 || len(out) != 6 {
		t.Fatal(changes, err)
	}
	for _, p := range []designPatch{
		{Remove: []string{"G"}}, {Remove: []string{"S"}}, {Remove: []string{"B"}},
		{Remove: []string{"E", "E"}}, {Remove: []string{"E"}, Upsert: v[5:]},
		{Upsert: []designItem{{ID: "A", Kind: "api", Title: "x"}}},
		{Upsert: []designItem{{ID: "Z", Kind: "edge", Views: []string{"seq"}, Title: "x", From: "E", To: "S"}}},
		{Upsert: []designItem{{ID: "Z", Kind: "step", Views: []string{"bad"}, Title: "x"}}},
	} {
		if _, _, _, err = mergeDesign(out, p); err == nil {
			t.Fatalf("accepted inconsistent patch %+v", p)
		}
	}
	clean, _, _, err := mergeDesign(out, designPatch{Remove: []string{"B", "G", "E"}})
	if err != nil || len(clean) != 3 || out[5].ID != "E" {
		t.Fatal("atomic removal", err)
	}
}
