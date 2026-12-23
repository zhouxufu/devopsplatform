package deploy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesignLibrary(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mux := http.NewServeMux()
	registerWorkDesign(mux, s)
	type result struct {
		Items       []designSummary
		Total, Page int
	}
	read := func(actor, query string, status int) result {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/research/designs?"+query, nil)
		r.Header.Set("X-User", actor)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "private-body") {
			t.Fatalf("unexpected result %d %s", w.Code, w.Body.String())
		}
		var v result
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal("invalid list")
		}
		return v
	}
	read("", "", 403)
	read("local", "", 403)
	read("alice", "page=-1", 400)
	read("alice", "kind=task", 400)
	for i := 0; i < 22; i++ {
		item := &WorkItem{Owner: "alice", Kind: "requirement", Title: fmt.Sprintf("功能 %d", i)}
		if i == 0 {
			item.Title = "GIS_100%"
			item.Kind = "bug"
			item.ExternalID = "27126"
			item.Source = "tracker"
		}
		if err := s.CreateWorkItem(item); err != nil {
			t.Fatal(err)
		}
		if i == 21 {
			continue
		}
		versions := 1
		if i == 0 {
			versions = 2
		}
		for rev := 1; rev <= versions; rev++ {
			if _, err := s.db.Exec("INSERT INTO research_design_revisions(work_item_id,revision,actor,created_at,note,document) VALUES(?,?,?,?,?,?)", item.ID, rev, "alice", rev, "v"+fmt.Sprint(rev), "private-body"); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := read("bob", "", 200)
	if first.Total != 21 || len(first.Items) != 20 || first.Items[0].Note != "v2" || first.Items[0].Revision != 2 {
		t.Fatal(first)
	}
	next := read("bob", "page=2", 200)
	if next.Total != 21 || len(next.Items) != 1 || next.Items[0].Work >= first.Items[19].Work {
		t.Fatal(next)
	}
	for _, f := range []string{"kind=bug", "q=gis", "q=%25", "q=%23" + fmt.Sprint(first.Items[0].Work), "q=27126"} {
		if r := read("alice", f, 200); r.Total != 1 || r.Items[0].Kind != "bug" {
			t.Fatal(f, r)
		}
	}
	if read("alice", "available=true", 200).Total != 1 || read("bob", "available=true", 200).Total != 0 {
		t.Fatal("creation picker ownership")
	}
}
