package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeliveryBacklogProgress(t *testing.T) {
	// Only the first line in the first batch is already visible. A partial
	// response must not resend it or retire the whole batch.
	var mu sync.Mutex
	keys := map[string]bool{"already": true, "confirmed": true, "replay": true}
	inserts, lines := 0, 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/select/logsql/query":
			if r.FormValue("start") == "" || r.FormValue("end") == "" {
				t.Error("unbounded verification")
			}
			for k := range keys {
				if strings.Contains(r.FormValue("query"), vlQuote(k)) {
					json.NewEncoder(w).Encode(map[string]string{"event_key": k})
				}
			}
		case "/insert/jsonline":
			inserts++
			sc := bufio.NewScanner(r.Body)
			for sc.Scan() {
				var item struct {
					Key string `json:"event_key"`
				}
				if err := json.Unmarshal(sc.Bytes(), &item); err != nil {
					t.Error(err)
				}
				if keys[item.Key] {
					t.Error("replayed a visible event", item.Key)
				}
				lines++
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	o := DefaultStorageOptions()
	o.URL = backend.URL
	o.Token = ""
	s, err := OpenVictoriaLogs(t.TempDir(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Own the scheduler to make all turns deterministic.
	s.deliveryMu.Lock()
	defer s.deliveryMu.Unlock()
	for _, q := range []string{firstDelivery, confirmDelivery, replayDelivery} {
		var a []any
		if q != firstDelivery {
			a = []any{1}
		}
		rows, err := s.db.Query("EXPLAIN QUERY PLAN "+q, a...)
		if err != nil {
			t.Fatal(err)
		}
		var plan string
		for rows.Next() {
			var i, j, k int
			var line string
			if err := rows.Scan(&i, &j, &k, &line); err != nil {
				t.Fatal(err)
			}
			plan += line
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		if strings.Contains(plan, "TEMP B-TREE") || !strings.Contains(plan, "SEARCH log_batches USING INDEX") {
			t.Fatalf("%s: %s", q, plan)
		}
	}
	old := time.Now().Add(-2 * time.Hour).UnixMilli()
	add := func(id string, sent, checked, visible int64) {
		ev := []queuedLog{{Key: id, Event: logFixtureEvent(id)}}
		if id == "fresh-0" {
			ev = append(ev, queuedLog{Key: "already", Event: logFixtureEvent("already")})
		}
		packed, err := compressLogs(ev)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec("INSERT INTO log_batches(id,source_hash,payload,created_at,sent_at,checked_at,visible_at) VALUES(?, '',?,?,?,?,?)", id, packed, old, sent, checked, visible); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 85; i++ {
		add(fmt.Sprintf("fresh-%d", i), 0, 0, 0)
	}
	add("confirmed", old, old, 0)
	add("replay", old, old, old)
	s.deliveryTurn = 0
	for i := 0; i < 3; i++ {
		ok, err := s.deliverTurn()
		if !ok || err != nil {
			t.Fatalf("turn %d: %v %v", i, ok, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if inserts != 1 || lines != 64 {
		t.Fatalf("inserts=%d lines=%d", inserts, lines)
	}
	var n, unsent, pending int
	if err = s.db.QueryRow("SELECT count(*),sum(sent_at=0),sum(visible_at=0) FROM log_batches").Scan(&n, &unsent, &pending); err != nil {
		t.Fatal(err)
	}
	if n != 85 || unsent != 21 || pending != 85 {
		t.Fatalf("retained=%d unsent=%d pending=%d", n, unsent, pending)
	}
}
