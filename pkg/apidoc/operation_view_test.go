package apidoc

import (
	"strings"
	"testing"
)

func TestHTTPViewRecursiveAndCrossPathReferences(t *testing.T) {
	raw := `{"paths":{"/x":{"get":{"$ref":"#/components/schemas/a"}},"/other":{"get":{}}},"components":{"schemas":{"a":{"$ref":"#/components/schemas/b"},"b":{"$ref":"#/components/schemas/a"},"c":{}}}}`
	view, err := HTTPView([]byte(raw), "get /x")
	if err != nil || !strings.Contains(string(view), `"b":`) || strings.Contains(string(view), `"c":`) || strings.Contains(string(view), "/other") {
		t.Fatal(err, string(view))
	}
	missing, err := HTTPView([]byte(raw), "post /x")
	if err != nil || missing != nil {
		t.Fatal(err, string(missing))
	}
	cross := strings.Replace(raw, "#/components/schemas/a", "#/paths/~1other/get", 1)
	view, err = HTTPView([]byte(cross), "get /x")
	if err != nil || string(view) != cross {
		t.Fatal(err, string(view))
	}
}

func TestHTTPViewIndexIsReusable(t *testing.T) {
	raw := []byte(`{"security":[{"bearer":[]}],"paths":{"/x":{"get":{"schema":{"$ref":"#/components/schemas/first"}},"post":{"schema":{"$ref":"#/components/schemas/second"}}}},"components":{"securitySchemes":{"bearer":{"type":"http"}},"schemas":{"first":{"example":9223372036854775807},"second":{"example":1.234567890123456789}}}}`)
	idx, err := IndexHTTP(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"get /x", "post /x", "get /x"} {
		view, err := idx.View(op)
		text := string(view)
		if err != nil || !strings.Contains(text, `"securitySchemes":{"bearer":`) || strings.Contains(text, "9223372036854775807") != (op == "get /x") || strings.Contains(text, "1.234567890123456789") != (op == "post /x") {
			t.Fatal(op, err, text)
		}
	}
}
