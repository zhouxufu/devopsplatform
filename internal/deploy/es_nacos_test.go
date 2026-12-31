package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestESSourceConnection(t *testing.T) {
	b := ApplicationEnvironmentResource{Environment: "dev", Config: map[string]string{"data_id": "easy-es.yaml"}}
	for _, raw := range []string{"easy-es:\n  address: es:9200\n  schema: https", "spring:\n  elasticsearch:\n    uris: [https://es:9200]"} {
		c, e := nacosESConnection(raw, b)
		if e != nil || c.Endpoint != "https://es:9200" {
			t.Fatal(e)
		}
	}
	for _, bad := range []string{"http://127.0.0.1:9200", "http://user:pass@es", "es:9200,other:9200", "es/_cat", "169.254.169.254", "es:9200?query", "http://localhost:9200", "${es}"} {
		if _, err := nacosESConnection("easy-es:\n  address: '"+bad+"'\n", b); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := nacosESConnection("easy-es:\n  address: es:9200\n  username: api\n", b); err == nil {
		t.Fatal("partial auth")
	}
}
func TestESSourceDiscoveryAndBinding(t *testing.T) {
	st, _, _ := deliveryFixture(t)
	var calls atomic.Int32
	var drift, rotate, multi, created atomic.Bool
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		u, p, _ := r.BasicAuth()
		if r.Method != "GET" || u != "reader" || p != "hidden" && !rotate.Load() || rotate.Load() && p != "rotated" {
			t.Error("wrong credentials or method")
		}
		switch r.URL.Path {
		case "/fresh_v1":
			if created.Load() {
				fmt.Fprint(w, `{"fresh_v1":{"settings":{"index":{"uuid":"fresh-id"}},"aliases":{"fresh_read":{"is_write_index":true}}}}`)
				return
			}
			http.Error(w, `{"error":{"type":"index_not_found_exception","index":"fresh_v1"}}`, 404)
		case "/_alias/fresh_read":
			if created.Load() {
				fmt.Fprint(w, `{"fresh_v1":{}}`)
				return
			}
			http.Error(w, `{"status":404,"error":"alias [fresh_read] missing"}`, 404)
		case "/pool_read", "/pool_v1", "/_alias/pool_read":
			if multi.Load() {
				fmt.Fprint(w, `{"one":{},"two":{}}`)
				return
			}
			fmt.Fprint(w, `{"pool_v1":{"settings":{"index":{"uuid":"abc"}},"aliases":{"pool_read":{"is_write_index":true}},"mappings":{"properties":{"demands":{"type":"nested"}}}}}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer es.Close()
	st.esSourceTransport = &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "es.test:9200" {
			t.Errorf("unreviewed destination %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, es.Listener.Addr().String())
	}}
	nacos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("dataId") != "easy-es.yaml" || r.URL.Query().Get("group") != "COMMON_GROUP" || r.Method != "GET" {
			t.Error("wrong Nacos scope")
		}
		host, pw := "es.test", "hidden"
		if drift.Load() {
			host = "other.test"
		}
		if rotate.Load() {
			pw = "rotated"
		}
		fmt.Fprintf(w, "easy-es:\n  schema: http\n  address: %s:9200\n  username: reader\n  password: %s\n  global-config:\n    db-config:\n      index-prefix: tenant_\n", host, pw)
	}))
	defer nacos.Close()
	if err := st.UpsertConnection(ResourceConnection{Name: "nacos-test", Kind: "nacos", Endpoint: nacos.URL, Config: map[string]string{"nacos_auth": "none"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveApplicationResources("orders", ApplicationResources{CompositionVersion: 2, NacosConfigs: []ApplicationNacosConfig{{Environment: "test", Alias: "nacos_easy_es", Connection: "nacos-test", DataID: "easy-es.yaml", Group: "COMMON_GROUP"}}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerResourceDiscoveryRoutes(mux, st)
	registerResourcePatchRoutes(mux, st)
	registerBoundOperations(mux, st)
	call := func(path string, body any, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		method := "POST"
		if body == nil {
			method = "GET"
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("X-Role", "admin")
		req.Header.Set("X-User", "alice")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		for _, secret := range []string{"es.test", "hidden", "reader", "rotated"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("leaked config")
			}
		}
		var v map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	const base = "/api/services/orders/resources/"
	discover := func(env string) map[string]any {
		return call(base+"discover", map[string]any{"environments": []string{env}, "es_target": "pool_read"}, 200)["items"].([]any)[0].(map[string]any)
	}
	if discover("prod")["applyable"] != false || calls.Load() != 0 {
		t.Fatal("protected environment")
	}
	fresh := call(base+"discover", map[string]any{"environments": []string{"test"}, "es_target": "fresh_read", "es_index": "fresh_v1"}, 200)["items"].([]any)[0].(map[string]any)
	if fresh["applyable"] != true || fresh["binding"].(map[string]any)["config"].(map[string]any)["index"] != "fresh_v1" {
		t.Fatal(fresh)
	}
	freshPatch := map[string]any{"environment": "test", "revision": st.ApplicationResources("orders").Revision, "requirements": []any{fresh["requirement"]}, "bindings": []any{fresh["binding"]}}
	frozenFresh := call(base+"bindings/preview", freshPatch, 200)["request"]
	created.Store(true)
	call(base+"bindings", frozenFresh, 409)
	created.Store(false)
	cfg := fresh["binding"].(map[string]any)["config"].(map[string]any)
	delete(cfg, "discovered_missing")
	call(base+"bindings/preview", freshPatch, 409)
	call(base+"bindings", frozenFresh, 200)
	const freshPath = "/api/resources/es-mapping?service=orders&environment=test&alias=fresh_read"
	if v := call(freshPath, nil, 200); v["exists"] != false || v["index"] != "fresh_v1" {
		t.Fatal(v)
	}
	created.Store(true)
	if v := call(freshPath, nil, 200); v["exists"] != true || v["alias_bound"] != true {
		t.Fatal(v)
	}
	if item := call(base+"discover", map[string]any{"environments": []string{"test"}, "es_target": "fresh_read", "es_index": "fresh_v1"}, 200)["items"].([]any)[0].(map[string]any); item["state"] != "bound" {
		t.Fatal(item)
	}
	multi.Store(true)
	if discover("test")["applyable"] != false {
		t.Fatal("ambiguous alias")
	}
	multi.Store(false)
	item := discover("test")
	if item["applyable"] != true {
		t.Fatal(item)
	}
	binding := item["binding"].(map[string]any)
	patch := map[string]any{"environment": "test", "revision": st.ApplicationResources("orders").Revision, "requirements": []any{item["requirement"]}, "bindings": []any{binding}}
	frozen := call(base+"bindings/preview", patch, 200)["request"]
	drift.Store(true)
	n := calls.Load()
	call(base+"bindings", frozen, 409)
	if calls.Load() != n {
		t.Fatal("sent credentials to changed host")
	}
	drift.Store(false)
	call(base+"bindings", frozen, 200)
	if discover("test")["state"] != "bound" {
		t.Fatal("should reuse existing binding")
	}
	rotate.Store(true)
	const read = "/api/resources/es-mapping?service=orders&environment=test&alias=pool_read"
	if v := call(read, nil, 200); v["is_write_index"] != true || v["index"] != "pool_v1" {
		t.Fatal(v)
	}
	if _, err := st.nacosBinding("orders", "test", "pool_read"); err == nil {
		t.Fatal("cross-kind binding")
	}
	drift.Store(true)
	call(read, nil, 400)
}
