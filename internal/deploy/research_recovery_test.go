package deploy

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRecoveryAttentionProof(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(store.UpsertEnvironment(Environment{Name: "dev", DisplayName: "开发", Purpose: "development"}))
	artifact := Artifact{Service: "orders", Kind: "jar", Version: "v1", URI: "/fixture/orders.jar", Digest: "sha256:" + strings.Repeat("1", 64)}
	check(store.RegisterArtifact(&artifact))
	release := func(status, host string, at int64) *ReleaseOrder {
		order := &ReleaseOrder{Service: "orders", Actor: "alice", Status: status, Environment: "dev", ArtifactID: artifact.ID, Version: "v1", Hosts: []string{host}, Strategy: "all", Target: ServiceEnvironment{TargetType: "ssh-jar"}}
		check(store.CreateReleaseOrder(order))
		receipt := &Deploy{Service: "orders", Host: host, Environment: "dev", Actor: "alice", ArtifactID: artifact.ID, ArtifactDigest: artifact.Digest}
		check(store.CreateDeploy(receipt))
		check(store.FinishDeploy(receipt.ID, status))
		_, err := store.db.Exec("INSERT INTO release_order_deploys(release_id,deploy_id,batch_no) VALUES(?,?,1)", order.ID, receipt.ID)
		check(err)
		failed := 0
		if status == "failed" {
			failed = 1
		}
		_, err = store.db.Exec("UPDATE release_orders SET status=?,started_at=?,ended_at=?,failed=?,succeeded=?,total=1 WHERE id=?", status, at, at+1, failed, 1-failed, order.ID)
		check(err)
		return store.GetReleaseOrder(order.ID)
	}
	now := time.Now().Unix() - 100
	old := release("failed", "node-a", now)
	release("success", "node-b", now+3)
	if store.releaseRecovery(old) != nil {
		t.Fatal("wrong host")
	}
	later := release("success", "node-a", now+5)
	if proof := store.releaseRecovery(old); proof == nil || proof.ReleaseID != later.ID {
		t.Fatalf("no proof: %+v", proof)
	}
	active := func() int {
		raw, err := store.unresolvedResearchExceptions("alice")
		check(err)
		items, err := store.attentionTasks("alice", "todo", raw)
		check(err)
		return len(items)
	}
	if active() != 0 {
		t.Fatal("resolved exception still actionable")
	}
	archived, err := store.attentionDeliveries("alice", "archived")
	check(err)
	found := false
	for _, item := range archived {
		if item.ID == fmt.Sprint("release:", old.ID) && item.Recovery != nil && item.Status == "failed" {
			found = true
		}
	}
	if !found || store.GetReleaseOrder(old.ID).Status != "failed" {
		t.Fatal("original failure must remain in history")
	}
	newer := release("failed", "node-a", now+10)
	if active() != 1 || store.releaseRecovery(newer) != nil {
		t.Fatal("new failure hidden")
	}
	_, err = store.db.Exec("UPDATE deploys SET status='uncertain' WHERE id=?", old.DeployIDs[0])
	check(err)
	if active() != 2 {
		t.Fatal("unknown write hidden")
	}
	_, err = store.db.Exec("UPDATE deploys SET status='failed' WHERE id=?", old.DeployIDs[0])
	check(err)
	check(store.UpsertEnvironment(Environment{Name: "dev", DisplayName: "开发", Purpose: "development", Protected: true, Approvers: "reviewer"}))
	if active() != 2 {
		t.Fatal("protected failure hidden")
	}
}
func TestHomeRecoveryVisibility(t *testing.T) {
	for _, kind := range []string{"exception", "code-conflict"} {
		task := ResearchTask{Kind: kind, AttentionState: "active"}
		if !homeNeedsAction(task) {
			t.Fatal("duplicate todo")
		}
		task.Recovering = true
		if homeNeedsAction(task) {
			t.Fatal("active recovery hidden")
		}
	}
}
