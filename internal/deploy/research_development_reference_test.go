package deploy

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

func TestDevelopmentReferenceConcurrentReadback(t *testing.T) {
	s, state := researchLiveFixture(t, 3)
	ctx := context.Background()
	state.rows[0]["status"] = "active"
	state.rows[1]["status"] = "active"
	state.rows[1]["product"] = "99"
	page, err := s.ResearchLivePage(ctx, "alice", researchLiveFilter{Connection: "issues", Product: 1, WorkItemFilter: WorkItemFilter{Query: "1", Page: 1, PageSize: 20}})
	if err != nil || len(page.Items) != 1 || page.Items[0].Registered || page.Items[0].ID != 0 {
		t.Fatal("read must not register", err)
	}
	link := page.Items[0].URL
	if link == "" {
		t.Fatal("missing source URL")
	}
	for _, input := range [][3]string{{"bug", "1", link + "-changed"}, {"bug", "2", link}, {"bug", "3", link}, {"bug", "01", link}, {"unknown", "1", link}} {
		if _, err = s.attachResearchItem(ctx, "alice", "issues", input[0], input[1], input[2]); err == nil {
			t.Fatal("unsafe automatic reference", input)
		}
	}
	count := func(want int) {
		t.Helper()
		for _, table := range []string{"work_items", "external_work_items"} {
			var n int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != want {
				t.Fatal(table, n, err)
			}
		}
	}
	count(0)
	var wg sync.WaitGroup
	const n = 8
	ids := make([]int64, n)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			item, err := s.attachResearchItem(ctx, fmt.Sprintf("user%d", i), "issues", "bug", "1", link)
			if err != nil || item == nil {
				t.Errorf("concurrent reference: %v", err)
				return
			}
			ids[i] = item.ID
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id <= 0 || id != ids[0] {
			t.Fatal(ids)
		}
	}
	count(1)
	first := s.GetWorkItem(ids[0])
	state.mu.Lock()
	state.rows[0]["title"] = "上游新标题"
	state.mu.Unlock()
	again, err := s.attachResearchItem(ctx, "bob", "issues", "bug", "1", link)
	if err != nil || again == nil || again.ID != first.ID || again.Title != first.Title || again.Owner != first.Owner {
		t.Fatal("repeat registration overwrote snapshot", err)
	}
	state.mu.Lock()
	state.rows[0]["deleted"] = "1"
	state.mu.Unlock()
	if _, err = s.attachResearchItem(ctx, "bob", "issues", "bug", "1", link); err == nil {
		t.Fatal("deleted source accepted")
	}
	count(1)
	t.Logf("%d concurrent registrations reused one reference #%d", n, first.ID)
}
