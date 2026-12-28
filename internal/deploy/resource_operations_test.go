package deploy

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func boundFixture(t *testing.T, s *Store) func(string, boundOperation, int) map[string]any {
	t.Helper()
	mux := http.NewServeMux()
	registerBoundOperations(mux, s)
	return func(path string, op boundOperation, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(op)
		method := "POST"
		if strings.Contains(path, "?") {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/api/resources/"+path, bytes.NewReader(data))
		req.Header.Set("X-Role", "admin")
		req.Header.Set("X-User", "alice")
		if status != 403 {
			req.Header.Set("X-Work-Loop-Authority", "mcp")
			req.Header.Set("X-Work-Loop-Key-ID", "key")
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "hidden") {
			t.Fatalf("%s status=%d %s", path, w.Code, w.Body.String())
		}
		var result map[string]any
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Body.String())
		}
		return result
	}
}

func TestBoundJobOnce(t *testing.T) {
	var count atomic.Int32
	var changed atomic.Bool
	scheduler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/devops/v1/groups":
			out.Encode([]XXLJobGroup{{ID: 19, AppName: "orders-jobs"}})
		case "/devops/v1/task":
			task := XXLJobTask{ID: 15, GroupID: 19, Handler: "ordersJob", Revision: "v1", GlueType: "BEAN"}
			if changed.Load() {
				task.Revision = "v2"
			}
			out.Encode(task)
		case "/devops/v1/trigger":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			count.Add(1)
			if in["parameters"] == "timeout" {
				w.WriteHeader(503)
				return
			}
			if in["parameters"] != "VERIFY" || in["task_id"] != float64(15) {
				t.Error(in)
			}
			out.Encode([]string{"9007199254740999"})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer scheduler.Close()
	st, _, _ := xxlFixture(t, scheduler, "test")
	call := boundFixture(t, st)
	p := "VERIFY"
	op := boundOperation{Service: "orders", Environment: "prod", Alias: "jobs", Handler: "ordersJob", TaskID: 15, Parameters: &p, RequestID: "orders-20261225-01"}
	call("xxl-trigger/preview", op, 400)
	op.Environment = "test"
	call("xxl-trigger/preview", op, 403)
	op.Expected = call("xxl-trigger/preview", op, 200)["digest"].(string)
	changed.Store(true)
	call("xxl-trigger/execute", op, 409)
	changed.Store(false)
	p = "INIT"
	call("xxl-trigger/execute", op, 409)
	if count.Load() != 0 {
		t.Fatal("premature trigger")
	}
	p = "VERIFY"
	for range 2 {
		result := call("xxl-trigger/execute", op, 200)
		if result["run_ids"].([]any)[0] != "9007199254740999" || result["changes_schedule"] != false {
			t.Fatal(result)
		}
	}
	p = "timeout"
	op.RequestID += "B"
	op.Expected = call("xxl-trigger/preview", op, 200)["digest"].(string)
	for range 2 {
		call("xxl-trigger/execute", op, 409)
	}
	if count.Load() != 2 {
		t.Fatal(count.Load())
	}
}

func TestESMappingBoundOperation(t *testing.T) {
	var mu sync.Mutex
	var writes atomic.Int32
	props := map[string]any{}
	var collision, invalid, unknown atomic.Bool
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if user, pw, _ := r.BasicAuth(); user != "api" || pw != "hidden" {
			t.Error("missing auth")
		}
		out := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
		case "GET /orders_v1":
			if len(props) == 0 {
				w.WriteHeader(404)
				if !invalid.Load() {
					out.Encode(map[string]any{"error": map[string]string{"type": "index_not_found_exception", "index": "orders_v1"}})
				}
				return
			}
			out.Encode(map[string]any{"orders_v1": map[string]any{"aliases": map[string]any{"orders_read": map[string]any{"is_write_index": true, "filter": "hidden"}}, "mappings": map[string]any{"properties": props, "_meta": "hidden"}, "settings": map[string]any{"index": map[string]string{"uuid": "uuid1"}}}})
		case "GET /_alias/orders_read":
			if collision.Load() {
				out.Encode(map[string]any{"other": true})
				return
			}
			if len(props) == 0 {
				w.WriteHeader(404)
				out.Encode(map[string]any{"status": 404, "error": "alias [orders_read] missing"})
				return
			}
			out.Encode(map[string]any{"orders_v1": map[string]any{}})
		case "PUT /orders_v1", "PUT /orders_v1/_mapping":
			writes.Add(1)
			if unknown.Load() {
				w.WriteHeader(503)
				return
			}
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if r.URL.Path == "/orders_v1" {
				if body["aliases"] == nil || len(props) != 0 {
					t.Error("bad create")
				}
				body = body["mappings"].(map[string]any)
			}
			for k, v := range body["properties"].(map[string]any) {
				props[k] = v
			}
			out.Encode(map[string]bool{"acknowledged": true})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer es.Close()
	s, _, _ := deliveryFixture(t)
	conn := ResourceConnection{Name: "search-test", Kind: esKind, Endpoint: es.URL, Config: map[string]string{"environment": "test"}, Username: "api", Password: "hidden"}
	if err := s.UpsertConnection(conn); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareResourceConnectionConfiguration(resourceConnectionConfiguration{Name: "another", Kind: esKind, CredentialConnection: conn.Name, Revision: "missing"}, false); err == nil {
		t.Fatal("credential cloning")
	}
	migrated := conn
	migrated.Endpoint = "http://localhost:9999"
	migrated.Password = ""
	if err := s.UpsertConnection(migrated); err == nil {
		t.Fatal("credential forwarding")
	}
	b := ApplicationEnvironmentResource{Environment: "test", Connection: conn.Name, Alias: "search", Config: map[string]string{"index": "orders_v1", "index_alias": "orders_read"}}
	if err := s.SaveApplicationResources("orders", ApplicationResources{Requirements: []ApplicationResourceRequirement{{Alias: "search", Kind: esKind}}, Bindings: []ApplicationEnvironmentResource{b}}); err != nil {
		t.Fatal(err)
	}
	call := boundFixture(t, s)
	op := boundOperation{Service: "orders", Environment: "test", Alias: "search", Mode: "create", Fields: []esField{{"doc.name", "text", "standard"}, {"doc", "object", ""}}, RequestID: "search-20261225-01"}
	invalid.Store(true)
	call("es-mapping/preview", op, 409)
	invalid.Store(false)
	op.Expected = call("es-mapping/preview", op, 200)["digest"].(string)
	collision.Store(true)
	call("es-mapping/execute", op, 409)
	collision.Store(false)
	if writes.Load() != 0 {
		t.Fatal("premature ES write")
	}
	after := call("es-mapping/execute", op, 200)
	if after["exists"] != true || after["is_write_index"] != true || len(after["fields"].([]any)) != 2 {
		t.Fatal(after)
	}
	call("es-mapping/execute", op, 409)
	op.Mode = "add_fields"
	op.RequestID += "2"
	call("es-mapping/preview", op, 409)
	op.Fields = []esField{{"active", "boolean", ""}}
	op.Expected = call("es-mapping/preview", op, 200)["digest"].(string)
	call("es-mapping/execute", op, 200)
	read := call("es-mapping?service=orders&environment=test&alias=search", op, 200)
	if len(read["fields"].([]any)) != 3 || read["evidence_ref"] == after["evidence_ref"] {
		t.Fatal(read)
	}
	op.Fields = []esField{{"title", "keyword", ""}}
	op.RequestID += "3"
	op.Expected = call("es-mapping/preview", op, 200)["digest"].(string)
	unknown.Store(true)
	for range 2 {
		call("es-mapping/execute", op, 409)
	}
	if writes.Load() != 3 {
		t.Fatal(writes.Load())
	}
	for _, bad := range []string{"*", "_all", "../other", "other,orders", "orders_read"} {
		b.Config["index"] = bad
		if validateESBinding(&conn, b) == nil {
			t.Fatal(bad)
		}
	}
}
