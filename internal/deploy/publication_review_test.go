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

func TestPublicationReviewRenewalBindsExecutionNotNote(t *testing.T) {
	req := DeliveryRequest{Environment: "test", Reason: "旧说明"}
	p := &DeliveryPlan{Reason: req.Reason, RequestDigest: deliveryRequestDigest(req), PreflightToken: "old", PreflightExpires: 1}
	r, d := deliveryExecutionReview(req, p, nil)
	original := deliveryPreflightHash(req, p, nil)
	req.Reason = "补充说明"
	p.Reason, p.RequestDigest, p.PreflightToken, p.PreflightExpires = req.Reason, deliveryRequestDigest(req), "fresh", 999
	next, digest := deliveryExecutionReview(req, p, nil)
	if d != digest || r.Context != next.Context || original == deliveryPreflightHash(req, p, nil) {
		t.Fatal("说明只影响提交凭证，不能使执行核对失效")
	}
	if _, other := deliveryExecutionReview(req, p, map[string]string{"target": "new"}); other == d {
		t.Fatal("目标变化未撤销原核对")
	}
	req.Environment = "prod"
	if _, other := deliveryExecutionReview(req, p, nil); other == d {
		t.Fatal("环境变化未撤销原核对")
	}
}

func TestPublicationReviewSQLOnlyChangedItem(t *testing.T) {
	sql := &SQLExecutionPlan{NodeID: "sql", ChangeIDs: []int64{7, 8}, ChangeDigests: []string{"a", "b"}, Statements: []SQLStatement{{ChangeID: 7}, {ChangeID: 8}}}
	plan := &DeliveryPlan{Scope: &DeliveryScope{Changes: []Change{{ID: 7, Kind: "mysql"}, {ID: 8, Kind: "mysql"}}}, SQLPlans: []*SQLExecutionPlan{sql}}
	before := reviewPublication(plan, nil)
	sql.Statements[1].DataDigest = "other"
	sql.ChangeDigests[1] = "updated"
	after := reviewPublication(plan, nil)
	if before.Context != after.Context || before.Items[0].Digest != after.Items[0].Digest || before.Items[1].Digest == after.Items[1].Digest {
		t.Fatal("仅第二条 SQL 发生变化")
	}
	sql.DestinationDigest = "other"
	if reviewPublication(plan, nil).Context == after.Context {
		t.Fatal("目标库是共享条件")
	}
}
