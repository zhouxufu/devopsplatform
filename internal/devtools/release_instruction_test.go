package devtools

import (
	"net/url"
	"testing"
)

func TestReleaseInstructionBindsWholeScopeAndExplicitResourceWrites(t *testing.T) {
	action := PlatformAction{Tool: "publish_delivery", Path: "/api/delivery/publications", Query: url.Values{"environment": {"dev"}}, Baseline: "frozen", Preview: map[string]any{"plan": map[string]any{"publication_review": map[string]any{"items": []any{
		map[string]any{"id": 78, "kind": "code", "service": "api"},
		map[string]any{"id": 77, "kind": "nacos", "service": "web"},
	}}}}}
	approved := map[string]any{"environment": "dev", "digest": "frozen", "services": []string{"web", "api"}, "change_ids": []int64{78, 77}, "resource_change_ids": []int64{77}}
	if err := validateReleaseInstruction(action, approved); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{"environment": "other", "release_all": true, "change_ids": []int64{78}, "services": []string{"web"}, "resource_change_ids": []int64{}, "digest": "replaced"} {
		test := mapValue(cloneJSON(approved))
		test[key] = value
		if err := validateReleaseInstruction(action, test); err == nil {
			t.Errorf("accepted instruction with changed %s", key)
		}
	}
	action.Tool = "report_changes"
	if err := validateReleaseInstruction(action, approved); err == nil {
		t.Fatal("registration must keep its own consent")
	}
	action.Tool = "publish_delivery"
	action.Preview["difference"] = map[string]any{"unchanged_count": 1}
	if err := validateReleaseInstruction(action, approved); err == nil {
		t.Fatal("old consent applied to a replacement preview")
	}
}
