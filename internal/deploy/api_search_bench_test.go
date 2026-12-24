package deploy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func BenchmarkDocumentPages(bench *testing.B) {
	store, err := Open(bench.TempDir())
	if err != nil {
		bench.Fatal(err)
	}
	defer store.Close()
	if err = store.UpsertService(Service{Name: "orders", ArtifactType: "jar", BuildTool: "maven"}); err != nil {
		bench.Fatal(err)
	}
	var raw strings.Builder
	raw.WriteString(`{"openapi":"3.0.3","info":{"title":"orders","version":"1"},"paths":{`)
	for index := 0; index < 4800; index++ {
		if index > 0 {
			raw.WriteString(",")
		}
		fmt.Fprintf(&raw, `"/orders/%d":{"get":{"summary":"查订单 %d","tags":["订单"],"responses":{"200":{"description":"ok"}}}}`, index, index)
	}
	raw.WriteString("}}")
	if _, err = store.recordAPIDocument(store.GetService("orders"), APIDocumentSnapshot{Provider: "fixture"}, []byte(raw.String())); err != nil {
		bench.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDocumentSearchRoute(mux, store, deliveryJSON, func(_ http.ResponseWriter, status int, reason any) { bench.Fatal(status, reason) })
	readPage := func(page int) {
		writer := httptest.NewRecorder()
		mux.ServeHTTP(writer, httptest.NewRequest("GET", fmt.Sprintf("/api/api-documents/search?page=%d", page), nil))
		if !strings.Contains(writer.Body.String(), `"total":4800`) {
			bench.Fatal(writer.Code)
		}
	}
	readPage(1)
	bench.ReportAllocs()
	bench.ResetTimer()
	for index := 0; index < bench.N; index++ {
		readPage(index%200 + 1)
	}
}
