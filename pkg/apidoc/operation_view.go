package apidoc

import (
	"bytes"
	"encoding/json"
	"strings"
)

// HTTPViewIndex keeps the paths and component definitions of an immutable
// snapshot as raw JSON. Each projection only decodes its own dependency tree.
type HTTPViewIndex struct {
	raw        []byte
	root       map[string]json.RawMessage
	paths      map[string]json.RawMessage
	components map[string]map[string]json.RawMessage
	security   json.RawMessage
	cost       int
}

// IndexHTTP takes ownership of raw. The caller must not mutate it.
func IndexHTTP(raw []byte) (*HTTPViewIndex, error) {
	idx := &HTTPViewIndex{raw: raw}
	if err := json.Unmarshal(raw, &idx.root); err != nil {
		return nil, err
	}
	if paths := idx.root["paths"]; paths != nil {
		if err := json.Unmarshal(paths, &idx.paths); err != nil {
			return nil, err
		}
		delete(idx.root, "paths")
	}
	idx.cost = 2*len(raw) + 128*(len(idx.root)+len(idx.paths))
	if c := idx.root["components"]; c != nil {
		var groups map[string]json.RawMessage
		if json.Unmarshal(c, &groups) == nil && groups != nil {
			idx.components = make(map[string]map[string]json.RawMessage)
			idx.security = groups["securitySchemes"]
			delete(groups, "securitySchemes")
			for k, g := range groups {
				var entries map[string]json.RawMessage
				if json.Unmarshal(g, &entries) == nil && entries != nil {
					idx.components[k] = entries
					idx.cost += 128 * (1 + len(entries))
				}
			}
			delete(idx.root, "components")
		}
	}
	return idx, nil
}

// EstimatedBytes accounts for the source, raw fragments, and map overhead.
func (idx *HTTPViewIndex) EstimatedBytes() int { return idx.cost }

func decodeFragment(raw []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(dst)
}

func HTTPView(raw []byte, operation string) ([]byte, error) {
	idx, err := IndexHTTP(raw)
	if err != nil {
		return nil, err
	}
	return idx.View(operation)
}

// View projects an already validated snapshot. Missing operations (including
// endpoints absent in a baseline) have no document. Never edit a projection.
func (idx *HTTPViewIndex) View(operation string) ([]byte, error) {
	method, path, ok := strings.Cut(operation, " ")
	if !ok || !httpMethod(method) || idx.paths[path] == nil {
		return nil, nil
	}
	var item map[string]any
	if err := decodeFragment(idx.paths[path], &item); err != nil {
		return nil, err
	}
	if _, exists := item[method]; !exists {
		return nil, nil
	}
	root := make(map[string]any, len(idx.root)+2)
	for k, b := range idx.root {
		var value any
		if err := decodeFragment(b, &value); err != nil {
			return nil, err
		}
		root[k] = value
	}
	for key := range item {
		if key != method && httpMethod(key) {
			delete(item, key)
		}
	}
	root["paths"] = map[string]any{path: item}
	components := idx.components
	kept := map[string]any{}
	if components != nil {
		root["components"] = kept
		// Security requirements use scheme names instead of explicit $refs.
		if idx.security != nil {
			var schemes any
			if err := decodeFragment(idx.security, &schemes); err != nil {
				return nil, err
			}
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
				return bytes.Clone(idx.raw), nil
			}
			if parts[1] != "components" {
				continue
			}
			group, name := unescapePointerPart(parts[2]), unescapePointerPart(parts[3])
			fragment, ok := components[group][name]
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
			var entry any
			if err := decodeFragment(fragment, &entry); err != nil {
				return nil, err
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
