package deploy

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestUnpackDocument(t *testing.T) {
	original := []byte(`{"example":9223372036854775807,"title":"订单"}`)
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint32(len(original)))
	z := zlib.NewWriter(&buf)
	z.Write(original)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	valid := buf.Bytes()
	for _, v := range [][]byte{valid, append(bytes.Clone(valid), '.')} {
		if b, e := unpackDocument(v); e != nil || !bytes.Equal(b, original) {
			t.Fatal(e, string(b))
		}
	}
	wrongSize := bytes.Clone(valid)
	wrongSize[0]++
	truncated := bytes.Clone(valid)
	truncated[0]--
	for _, v := range [][]byte{nil, valid[:4], valid[:len(valid)-2], wrongSize, truncated, {255, 255, 255, 255, 1}} {
		if b, e := unpackDocument(v); e == nil || b != nil {
			t.Fatal("accepted corrupt compressed data")
		}
	}
}

func TestDocumentDetailCacheSharesLoadsAndRetries(t *testing.T) {
	var c documentDetailCache
	k := detailKey{app: "orders", environment: "test", id: 8, digest: "a", part: detailContract}
	ctx := context.Background()
	failure := errors.New("read failed")
	if _, err := c.get(ctx, k, func() (*detailPart, error) { return nil, failure }); err != failure {
		t.Fatal(err)
	}
	ready, release := make(chan struct{}), make(chan struct{})
	var loads atomic.Int32
	var wg sync.WaitGroup
	load := func() (*detailPart, error) {
		if loads.Add(1) == 1 {
			close(ready)
		}
		<-release
		return &detailPart{cost: detailCacheLimit/2 + 1}, nil
	}
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.get(ctx, k, load); err != nil {
				t.Error(err)
			}
		}()
	}
	<-ready
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.get(canceled, k, load); err != context.Canceled {
		t.Error(err)
	}
	close(release)
	wg.Wait()
	if loads.Load() != 1 {
		t.Fatal(loads.Load())
	}
	other := k
	other.digest = "b"
	c.get(ctx, other, load)
	c.get(ctx, k, load)
	if loads.Load() != 3 || len(c.entries) != 1 || c.size > detailCacheLimit || len(c.loading) > 0 {
		t.Fatal("bad eviction or leaked load")
	}
	other.id++
	c.get(ctx, other, func() (*detailPart, error) { return &detailPart{cost: detailCacheLimit + 1}, nil })
	if len(c.entries) != 1 || c.entries[k] == nil {
		t.Fatal("oversized part displaced cache")
	}
}

func TestDocumentDetailConcurrentOperationsAndRevision(t *testing.T) {
	st, h := apiTestingFixture(t)
	sv := st.GetService("orders")
	save := func(version string) int64 {
		doc := fmt.Sprintf(`{"openapi":"3.0.3","info":{"title":"Orders","version":%q},"paths":{"/shared":{"get":{"summary":%q,"responses":{"200":{"description":"ok"}}},"post":{"summary":"create","responses":{"200":{"description":"ok"}}}}}}`, version, version)
		id, err := st.recordAPIDocument(sv, APIDocumentSnapshot{Environment: "test", DefaultMaintainer: "alice"}, []byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	save("v1")
	current := save("v2")
	check := func(id int64, method, summary string, latest bool) {
		op := method + " /shared"
		path := fmt.Sprintf("/api/api-documents/%d?view=operation&service=orders&environment=test&field_operation=%s", id, url.QueryEscape(op))
		w := documentReportRequest(h, "GET", path, "alice", "member", nil)
		var v struct {
			ID         int64
			Operations []struct{ ID, Summary, Maintainer string }
			Lineage    DocumentLineage
			Updates    struct {
				Current    bool `json:"is_current"`
				Operations map[string]DocumentOperationUpdate
			} `json:"update_info"`
			Error string `json:"field_additions_error"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Error != "" || v.ID != id || len(v.Operations) != 1 || v.Operations[0].ID != op || v.Operations[0].Summary != summary || v.Operations[0].Maintainer != "alice" || len(v.Updates.Operations) != 1 || v.Updates.Current != latest || v.Updates.Operations[op].SnapshotID == 0 || len(v.Lineage.Origins) == 0 {
			t.Errorf("invalid %s result %d %.300s", op, w.Code, w.Body.String())
			return
		}
		for _, origin := range v.Lineage.Origins {
			if origin.Operation != op {
				t.Error("mixed operation lineage")
			}
		}
		for _, ev := range v.Lineage.Events {
			if ev.Operation != op {
				t.Error("mixed operation events")
			}
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); check(current, "get", "v2", true) }()
		go func() { defer wg.Done(); check(current, "post", "create", true) }()
	}
	wg.Wait()
	next := save("v3")
	check(current, "get", "v2", false)
	check(next, "get", "v3", true)
	if _, err := st.db.Exec("UPDATE api_document_versions SET baseline_id=? WHERE id=?", next+100, next); err != nil {
		t.Fatal(err)
	}
	w := documentReportRequest(h, "GET", fmt.Sprintf("/api/api-documents/%d?view=operation&service=orders&environment=test&field_operation=get%%20/shared", next), "alice", "member", nil)
	var warning struct {
		Error string `json:"field_additions_error"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &warning) != nil || warning.Error == "" || !strings.Contains(w.Body.String(), "v3") {
		t.Fatal("cached response hid missing baseline")
	}
}
