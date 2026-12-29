package deploy

import (
	"encoding/json"
	"fmt"
	"logplatform/pkg/apidoc"
	"net/url"
	"strings"
	"testing"
)

func TestDocumentOperationView(t *testing.T) {
	st, h := apiTestingFixture(t)
	sv := st.GetService("orders")
	save := func(doc, owner string) int64 {
		id, e := st.recordAPIDocument(sv, APIDocumentSnapshot{Environment: "test", DefaultMaintainer: owner}, []byte(doc))
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	raw := `{"openapi":"3.1.0","info":{"title":"Orders","version":"1"},"servers":[{"url":"https://example.org"}],"paths":{
 "/orders":{"parameters":[{"$ref":"#/components/parameters/Q"}],"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/A~1B~0"}}}}}},"post":{"responses":{"201":{"description":"unrelated"}}}},
 "/other":{"get":{"responses":{"200":{"description":"unrelated"}}}}
 },"components":{"parameters":{"Q":{"name":"id","in":"query","schema":{"type":"integer"}}},"schemas":{
 "A/B~":{"type":"object","properties":{"child":{"$ref":"#/components/schemas/Node"}}},
 "Node":{"type":"object","properties":{"id":{"type":"integer","example":9223372036854775807}}},
 "Unused":{"type":"string"}}}}`
	save(raw, "alice")
	id := save(strings.Replace(raw, `"child":`, `"price":{"type":"integer"},"child":`, 1), "bob")
	path := fmt.Sprintf("/api/api-documents/%d?service=orders&environment=test&field_operation=get%%20/orders", id)
	get := func(path string, code int) string {
		w := documentReportRequest(h, "GET", path, "alice", "member", nil)
		if w.Code != code {
			t.Fatal(path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	get(path+"&view=source", 403)
	source := documentReportRequest(h, "GET", path+"&view=source", "alice", "admin", nil)
	var original struct {
		Text string `json:"document_text"`
	}
	if source.Code != 200 || json.Unmarshal(source.Body.Bytes(), &original) != nil || !strings.Contains(original.Text, "unrelated") || !strings.Contains(original.Text, "9223372036854775807") {
		t.Fatal(source.Code, source.Body)
	}
	full := get(path, 200)
	if !strings.Contains(full, "unrelated") || !strings.Contains(full, "Unused") {
		t.Fatal("legacy full snapshot truncated")
	}
	view := get(path+"&view=operation", 200)
	var v struct {
		Partial    bool
		Operations []apidoc.Operation
		Document   json.RawMessage
		Digest     string
		Lineage    DocumentLineage
		Updates    struct {
			Operations map[string]DocumentOperationUpdate
		} `json:"update_info"`
		Added []DocumentFieldAddition `json:"field_additions"`
	}
	if err := json.Unmarshal([]byte(view), &v); err != nil {
		t.Fatal(err)
	}
	if !v.Partial || len(v.Operations) != 1 || v.Operations[0].Maintainer != "alice" || len(v.Updates.Operations) != 1 || len(v.Added) != 1 || v.Added[0].Name != "price" || len(v.Lineage.Origins) == 0 || !strings.Contains(full, v.Digest) || v.Digest == "" {
		t.Fatal(view)
	}
	for _, str := range []string{"9223372036854775807", "https://example.org", `"name":"id"`, "A/B~"} {
		if !strings.Contains(string(v.Document), str) {
			t.Fatal(str, view)
		}
	}
	for _, str := range []string{"unrelated", "Unused", "get /other", "post /orders"} {
		if strings.Contains(view, str) {
			t.Fatal(str, view)
		}
	}
	get(strings.Replace(path, "test", "prod", 1)+"&view=operation", 404)
	get(strings.Replace(path, "orders&", "other&", 1)+"&view=operation", 404)
	get(strings.Replace(path, "/orders", "/missing", 1)+"&view=operation", 404)
	get(strings.Split(path, "&field_operation")[0]+"&view=operation", 400)
	rpc := strings.Replace(dubboDocumentFixture, `"methods":[`, `"methods":[{"interface":"example.Other","method":"find","returns":{"java_type":"void"}},`, 1)
	rpcID := save(rpc, "alice")
	_, ops, _, err := apidoc.Parse([]byte(rpc))
	if err != nil {
		t.Fatal(err)
	}
	result := get(fmt.Sprintf("/api/api-documents/%d?service=orders&environment=test&view=operation&field_operation=%s", rpcID, url.QueryEscape(ops[1].ID)), 200)
	if strings.Contains(result, "example.Other") || !strings.Contains(result, ops[1].ID) || !strings.Contains(result, "example.HouseService") {
		t.Fatal(result)
	}
}
