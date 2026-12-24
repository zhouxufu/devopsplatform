package deploy

import "testing"

func TestDesignScopeDiff(t *testing.T) {
	items := []designItem{{ID: "code", Kind: "change", Ref: "change:94"}, {ID: "sql", Kind: "change", Ref: "change:96"}, {ID: "other", Kind: "change", Ref: "change:97"}}
	changes := map[string]string{"change:94": "draft", "change:95": "ready", "change:96": "ready"}
	gaps := designGaps(28, items, changes, map[string]bool{"change:94": true, "change:95": true})
	if len(gaps) != 4 || gaps[0].State != "draft" || gaps[1].State != "outside_design" || gaps[2].State != "excluded" || gaps[3].State != "not_linked" {
		t.Fatal(gaps)
	}
	if len(designGaps(28, nil, changes, nil)) != 0 || len(designGaps(28, items, nil, nil)) != 0 {
		t.Fatal("no design or no permission")
	}
}
