package apidoc

import (
	"bytes"
	"encoding/json"
	"strings"
)

// HTTPView projects an already validated, immutable snapshot for reading.
// A missing operation (including a new endpoint absent in its baseline) has
// no document. Never use the result as an edit source or snapshot digest.
func HTTPView(raw []byte, operation string) ([]byte, error) {
	method, path, ok := strings.Cut(operation, " ")
	if !ok || !httpMethod(method) {
		return nil, nil
	}
	var root map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	paths, _ := root["paths"].(map[string]any)
	item, _ := paths[path].(map[string]any)
	if _, exists := item[method]; !exists {
		return nil, nil
	}
	for key := range item {
		if key != method && httpMethod(key) {
			delete(item, key)
		}
	}
	root["paths"] = map[string]any{path: item}
	components, _ := root["components"].(map[string]any)
	kept := map[string]any{}
	if components != nil {
		root["components"] = kept
		// Security requirements use scheme names instead of explicit $refs.
		if schemes, exists := components["securitySchemes"]; exists {
			kept["securitySchemes"] = schemes
		}
	}
	pending := map[string]bool{}
	refsIn(root, pending)
	for len(pending) > 0 {
		batch := pending
		pending = map[string]bool{}
		for ref := range batch {
			parts := strings.SplitN(ref, "/", 5)
			// Unusual path-to-path or whole-group pointers need the original tree.
			if parts[1] == "paths" || parts[1] == "components" && len(parts) < 4 {
				return raw, nil
			}
			if parts[1] != "components" {
				continue
			}
			group, name := unescapePointerPart(parts[2]), unescapePointerPart(parts[3])
			entries, _ := components[group].(map[string]any)
			entry, ok := entries[name]
			if !ok {
				continue
			}
			selected, _ := kept[group].(map[string]any)
			if selected == nil {
				selected = map[string]any{}
				kept[group] = selected
			}
			if _, exists := selected[name]; exists {
				continue
			}
			selected[name] = entry
			refsIn(entry, pending)
		}
	}
	return json.Marshal(root)
}

func httpMethod(s string) bool {
	switch s {
	case "get", "put", "post", "delete", "options", "head", "patch", "trace":
		return true
	}
	return false
}

func unescapePointerPart(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
}
