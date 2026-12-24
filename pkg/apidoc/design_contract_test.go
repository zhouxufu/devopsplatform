package apidoc

import (
	"strings"
	"testing"
)

func TestDesignContractReferences(t *testing.T) {
	raw := `{"openapi":"3.0.1","info":{"title":"demo","version":"1"},"paths":{"/pay":{"post":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pay"}}}}}}},"/other":{"get":{"responses":{"200":{"description":"ok"}}}}},"components":{"schemas":{"Pay":{"type":"string"}}}}`
	wanted := map[string]bool{"post /pay": true}
	first := DesignContracts([]byte(raw), wanted)
	second := DesignContracts([]byte(strings.Replace(raw, "string", "integer", 1)), wanted)
	if len(first) != 1 || first["post /pay"] == second["post /pay"] {
		t.Fatal(first, second)
	}
}
