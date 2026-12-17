package deploy

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDevelopmentSessionCapacity(t *testing.T) {
	s, _, _, _ := workLoopFixture(t, "requirement")
	checkSessionCapacity(t, s, 0)
}

func TestMySQLDevelopmentSessionCapacity(t *testing.T) {
	dsn := os.Getenv("DEVOPS_TEST_SESSION_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires an empty disposable MySQL schema")
	}
	// Start with the old table and a real revision, before the first OpenDatabase.
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE deploy_meta (meta_key VARCHAR(255) PRIMARY KEY, value TEXT) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`); err != nil {
		t.Fatal(err)
	}
	const old = `{"ref":"capacity","revision":10,"summary":"原会话","entries":{}}`
	key := sessionKey("alice", "capacity")
	if _, err := db.Exec("INSERT INTO deploy_meta(meta_key,value) VALUES(?,?)", key, old); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	open := func() *Store {
		s, err := OpenDatabase(dir, DatabaseConfig{Driver: "mysql", DSN: dsn})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	raw := func() string {
		var value string
		if err := db.QueryRow("SELECT value FROM deploy_meta WHERE meta_key=?", key).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	s := open()
	func() {
		defer s.Close()
		if raw() != old {
			t.Fatal("migration changed existing session")
		}
		checkSessionCapacity(t, s, 10)
	}()
	saved := raw()
	t.Logf("stored session: %d bytes", len(saved))
	if len(saved) <= 65535 {
		t.Fatal("fixture did not cross the old TEXT limit")
	}
	reopened := open()
	defer reopened.Close()
	if raw() != saved {
		t.Fatal("repeat migration changed session")
	}
}

func checkSessionCapacity(t *testing.T, s *Store, revision int64) {
	t.Helper()
	note := developmentNote{Ref: "capacity", Summary: "多仓库需求查漏", Revision: revision}
	save := func() error {
		return s.SaveWorkDelivery(0, &WorkDeliverySave{session: &note}, "alice", false)
	}
	var want []sessionFinding
	for i := 0; i < 500; i++ {
		f := sessionFinding{Key: fmt.Sprintf("scan-%03d", i), ScanID: fmt.Sprintf("%032x", i),
			Kind: "code", Service: "orders", State: "review", Label: "订单查询条件调整", Reason: "核对目标环境、需求独立分支及制品来源是否齐全，检查当前版本对应的表结构和调度依赖"}
		if i >= 267 {
			f.Label, f.Reason = strings.Repeat("变更", 50), strings.Repeat("核对来源", 40)
		}
		want = append(want, f)
	}
	start := 0
	for _, end := range []int{100, 200, 267, 367, 467, 500} {
		note.Findings = want[start:end]
		if err := save(); err != nil {
			t.Fatalf("saving through finding %d: %v", end, err)
		}
		note.Revision++
		start = end
	}
	note.Findings = []sessionFinding{want[0]}
	note.Findings[0].Reason = "复核后的完整说明"
	if err := save(); err != nil {
		t.Fatal(err)
	}
	want[0] = note.Findings[0]
	if save() == nil {
		t.Fatal("stale revision accepted")
	}
	note.Revision++
	note.Findings[0].Key = "one-too-many"
	if save() == nil {
		t.Fatal("accepted more than 500 findings")
	}
	res, err := s.listSessions(context.Background(), "alice", sessionFilter{Ref: note.Ref})
	if err != nil {
		t.Fatal(err)
	}
	rows := res["items"].([]sessionView)
	if len(rows) != 1 || rows[0].Revision != note.Revision || !slices.Equal(rows[0].Findings, want) {
		t.Fatal("findings truncated, duplicated or overwritten")
	}
}
