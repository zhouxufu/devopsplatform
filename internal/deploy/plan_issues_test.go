package deploy

import (
	"strings"
	"testing"
)

func TestCompileMixedScopeAndStableIssues(t *testing.T) {
	scope := &DeliveryScope{}
	add := func(id int64, kind, service string, prior ...int64) {
		change := Change{ID: id, Kind: kind, Service: service, Title: kind}
		for _, dep := range prior {
			change.Prerequisites = append(change.Prerequisites, ChangePrerequisite{ChangeID: dep, Reason: "fixture"})
		}
		if kind == xxlJobKind {
			change.XXLJob = &XXLJobChange{Action: "create"}
		}
		scope.Changes = append(scope.Changes, change)
	}
	add(94, "code", "app", 96, 120, 117)
	add(95, "code", "jobs", 96, 120, 117)
	add(96, "mysql", "app")
	add(117, "manual", "app")
	add(118, "manual", "app")
	add(119, "manual", "jobs", 94, 95, 117)
	add(120, "manual", "app")
	for _, id := range []int64{121, 122, 123} {
		add(id, xxlJobKind, "jobs", 95)
	}
	base := []DeliveryNode{{ID: "cfg", Kind: "nacos"}, {ID: "sql", Kind: "mysql"}, {ID: "app", Kind: "deploy"}}
	var expected string
	for attempt := 0; attempt < 100; attempt++ {
		_, err := orderChangeNodes(includeManualRecords(append([]DeliveryNode{}, base...), scope), scope, true)
		if err == nil || strings.Count(err.Error(), "没有对应的执行步骤") != 3 || attempt > 0 && expected != err.Error() {
			t.Fatalf("unexpected diagnostic: %v", err)
		}
		expected = err.Error()
	}
	nodes, err := compileDeliveryNodes(DeliveryRequest{ExecutionMode: dependencyExecution}, &DeliveryTemplate{Nodes: base}, scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = orderChangeNodes(nodes, scope, false); err != nil {
		t.Fatal(err)
	}
	writes := 0
	for _, node := range nodes {
		if node.Kind == xxlJobKind {
			writes++
		}
	}
	if writes != 3 {
		t.Fatal(writes)
	}
	if len(nodes) != 11 {
		t.Fatal(nodes)
	}
}
