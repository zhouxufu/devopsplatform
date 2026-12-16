package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFrozenPreCommand(t *testing.T) {
	for _, tc := range []struct {
		pre string
		ok  bool
	}{
		{"export CACHE_READY=yes; mkdir -p \"$GRADLE_USER_HOME/init.d\"; echo repo > \"$GRADLE_USER_HOME/init.d/cache.gradle\"", true},
		{"export CACHE_READY=yes; echo edited > shared.txt", false},
		{"export CACHE_READY=yes; echo edited > shared.txt; git add shared.txt", false},
		{"export CACHE_READY=yes; touch extra.java", false},
		{"export CACHE_READY=yes; git -c user.name=test -c user.email=user@example.invalid commit --allow-empty -m moved", false},
	} {
		t.Run(tc.pre, func(t *testing.T) {
			g, _, commit := preparationRemote(t)
			cache := t.TempDir()
			cmd := exec.Command("bash", "../../steps/java-build/run.sh")
			cmd.Env = append(os.Environ(), "LP_WORKSPACE="+filepath.Join(g.dir, "repo"), "GRADLE_USER_HOME="+cache, "LP_FROZEN_COMMIT="+commit, "LP_PRE="+tc.pre, "LP_COMMAND=test \"$CACHE_READY\" = yes && touch \"$GRADLE_USER_HOME/compiled\"")
			out, err := cmd.CombinedOutput()
			_, stat := os.Stat(filepath.Join(cache, "compiled"))
			if (err == nil) != tc.ok || (stat == nil) != tc.ok {
				t.Fatalf("compile guard: %v %v %s", err, stat, out)
			}
		})
	}
}

func TestPreparationPreCommandPolicyAndTitle(t *testing.T) {
	sv := &Service{Name: "gis", GitURL: "https://example.invalid/repo.git", PreCmd: "export FOO=bar", Steps: []StepInst{{Step: "git-checkout"}, {Step: "java-build"}}}
	if checkPreparationPreCommand(sv, &Environment{Purpose: "development"}) != nil || checkPreparationPreCommand(sv, &Environment{Purpose: "production"}) == nil || checkPreparationPreCommand(sv, &Environment{Purpose: "test", Protected: true}) == nil {
		t.Fatal("environment policy")
	}
	sv.Steps = sv.Steps[1:]
	if checkPreparationPreCommand(sv, &Environment{Purpose: "test"}) == nil {
		t.Fatal("no checkout")
	}
	run := &DeliveryRun{}
	run.Plan.Scope = &DeliveryScope{Type: "changes", Changes: []Change{{ID: 92, Title: "地铁距离"}}}
	if deliverySubject(run, ResearchTask{Title: "SQL与Nacos"}).Title != "#92 地铁距离" {
		t.Fatal("misleading template")
	}
}

func TestFrozenPreCommandRetryScope(t *testing.T) {
	s, _, _ := deliveryFixture(t)
	sv := s.GetService("orders")
	sv.GitURL = "https://example.invalid/orders.git"
	sv.PreCmd = "export CACHE_READY=yes"
	sv.Steps = []StepInst{{Step: "git-checkout"}, {Step: "java-build"}}
	for _, tc := range []struct {
		scope   *buildReasonScope
		allowed bool
	}{
		{&buildReasonScope{Name: "test"}, true},
		{&buildReasonScope{Name: "test", Protected: true}, false},
		{&buildReasonScope{Name: "prod"}, false},
		{nil, false},
	} {
		run := &PipelineRun{Service: sv.Name, Actor: "alice"}
		if err := s.CreateRun(run); err != nil {
			t.Fatal(err)
		}
		if err := s.saveBuildSnapshot(run.ID, sv, nil, tc.scope); err != nil {
			t.Fatal(err)
		}
		s.FinishRun(run.ID, "failed")
		const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		if _, err := s.db.Exec("UPDATE build_run_snapshots SET commit_ref=? WHERE run_id=?", commit, run.ID); err != nil {
			t.Fatal(err)
		}
		restored, _, ref, err := s.buildReplay(run.ID)
		if (err == nil) != tc.allowed || tc.allowed && (restored.PreCmd != sv.PreCmd || ref != commit) {
			t.Fatalf("scope=%v replay=%v", tc.scope, err)
		}
	}
}
