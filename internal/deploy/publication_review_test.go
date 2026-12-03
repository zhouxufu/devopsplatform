package deploy

import "testing"

func TestPublicationReviewAttributesBranchHeadToSelectedChanges(t *testing.T) {
	plan := &DeliveryPlan{Scope: &DeliveryScope{Changes: []Change{{ID: 77, Service: "house", Kind: "code"}, {ID: 78, Service: "bus", Kind: "code"}}}}
	repo := PreparedRepository{URL: "fixture", TargetBranch: "dev", Sources: []PreparedSource{
		{Branch: "feature/house", Commit: "house-v1", Changes: []int64{77}},
		{Branch: "feature/bus", Commit: "bus-v1", Changes: []int64{78}},
	}}
	previous := reviewPublication(plan, "policy", repo)
	repo.Sources[1].Commit = "bus-v2"
	after := reviewPublication(plan, "policy", repo)
	if previous.Context != after.Context || previous.Items[0].Digest != after.Items[0].Digest || previous.Items[1].Digest == after.Items[1].Digest || after.Items[1].Details[0].Content != "feature/bus · bus-v2" {
		t.Fatal("源分支推进应归到对应变更", after)
	}
	repo.TargetCommit = "new-shared-base"
	if reviewPublication(plan, "policy", repo).Context == after.Context {
		t.Fatal("公共目标基线必须单独核对")
	}
}

func TestPublicationReviewAttributesConfigDrift(t *testing.T) {
	plan := &DeliveryPlan{
		Scope: &DeliveryScope{Changes: []Change{
			{ID: 71, Kind: "code", Service: "house", Title: "服务"},
			{ID: 70, Kind: "nacos", Service: "house", Title: "配置"},
		}},
		NacosPlans: []*NacosExecutionPlan{{NodeID: "config", Configs: []NacosConfigPlan{{ChangeID: 70, DataID: "dev", AfterMD5: "old"}}}},
	}
	review := reviewPublication(plan, "policy")
	config := &plan.NacosPlans[0].Configs[0]
	config.BeforeEncrypted = "randomized"
	if next := reviewPublication(plan, "policy"); next.Items[1].Digest != review.Items[1].Digest {
		t.Fatal("重新加密相同基线导致重复确认")
	}
	config.AfterMD5 = "new"
	next := reviewPublication(plan, "policy")
	if next.Items[0].Digest != review.Items[0].Digest || next.Items[1].Digest == review.Items[1].Digest || next.Context != review.Context {
		t.Fatal("配置漂移应只影响 #70")
	}
	if reviewPublication(plan, "new policy").Context == next.Context {
		t.Fatal("公共策略变化应单独核对")
	}
}
