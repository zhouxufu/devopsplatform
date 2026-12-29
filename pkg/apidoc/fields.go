package apidoc

import (
	"fmt"
	"sort"
	"strings"
)

// DocumentField identifies one parameter/schema field in an operation, with an
// actual JSON pointer for field-level requirement annotations. No examples or
// remote references are traversed. Shared schemas retain their source pointer.
type DocumentField struct {
	Operation string `json:"operation"`
	In        string `json:"in"`
	Status    string `json:"status,omitempty"`
	Media     string `json:"media,omitempty"`
	Name      string `json:"name"`
	FieldPath string `json:"field_path"`
	Pointer   string `json:"pointer"`
}

func (f DocumentField) Key() string {
	return f.Operation + "\x00" + f.In + "\x00" + f.Status + "\x00" + f.Media + "\x00" + f.FieldPath
}
func AddedDocumentFields(before, after []byte) ([]DocumentField, error) {
	return AddedOperationFields(before, after, "")
}
func AddedOperationFields(before, after []byte, operation string) ([]DocumentField, error) {
	a, b, changed, err := fieldDelta(before, after, operation)
	if err != nil {
		return nil, err
	}
	previous, err := a.fields(changed)
	if err != nil {
		return nil, err
	}
	current, err := b.fields(changed)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, f := range previous {
		seen[f.Key()] = true
	}
	added := []DocumentField{}
	for _, f := range current {
		if !seen[f.Key()] {
			added = append(added, f)
		}
	}
	return added, nil
}
func DocumentFields(raw []byte) ([]DocumentField, error) {
	root, ops, err := decodeDocument(raw)
	if err != nil {
		return nil, err
	}
	return (fieldDocument{root, ops}).fields(nil)
}
func (d fieldDocument) fields(selected map[string]bool) ([]DocumentField, error) {
	root, ops := d.root, d.ops
	out := []DocumentField{}
	var cost, steps int
	var first int
	seenFields := map[string]bool{}
	add := func(f DocumentField) error {
		if seenFields[f.Key()] {
			return nil
		}
		cost += 192 + len(f.Operation) + len(f.Pointer) + len(f.Name) + len(f.FieldPath) + len(f.Media) + len(f.Status)
		if len(out)-first >= 20000 {
			return fmt.Errorf("接口 %s 超过 20000 个字段，无法完整分析，请保留需求关联并核对结构", f.Operation)
		}
		if cost > 24<<20 {
			return fmt.Errorf("本次字段展开超过 24 MiB，请保留需求关联并按独立接口拆分修订（%s）", f.Operation)
		}
		seenFields[f.Key()] = true
		out = append(out, f)
		return nil
	}
	object := func(v any) map[string]any { m, _ := v.(map[string]any); return m }
	resolved := map[string]map[string]any{}
	resolve := func(v any, pointer string) (map[string]any, string) {
		m := object(v)
		seen := map[string]bool{}
		for i := 0; i < 32; i++ {
			ref, _ := m["$ref"].(string)
			if !strings.HasPrefix(ref, "#/") || seen[ref] {
				break
			}
			seen[ref] = true
			value, ok := resolved[ref]
			if !ok {
				rawValue, exists := localPointer(root, ref)
				value = object(rawValue)
				ok = exists
				if exists {
					resolved[ref] = value
				}
			}
			if !ok {
				break
			}
			merged := map[string]any{}
			for k, v := range value {
				merged[k] = v
			}
			for k, v := range m {
				if k != "$ref" {
					merged[k] = v
				}
			}
			m = merged
			pointer = ref
		}
		return m, pointer
	}
	var walk func(any, string, string, DocumentField, map[string]bool, int) error
	walk = func(schema any, pointer, prefix string, base DocumentField, refs map[string]bool, depth int) error {
		steps++
		if depth > 32 || steps > 250000 {
			return fmt.Errorf("接口 %s 引用深度或展开工作量超限", base.Operation)
		}
		original := object(schema)
		ref, _ := original["$ref"].(string)
		if ref != "" && refs[ref] {
			return nil
		}
		next := map[string]bool{}
		for k, v := range refs {
			next[k] = v
		}
		if ref != "" {
			next[ref] = true
		}
		s, p := resolve(schema, pointer)
		if items, ok := s["items"]; ok {
			if err := walk(items, p+"/items", prefix, base, next, depth+1); err != nil {
				return err
			}
		}
		properties := object(s["properties"])
		for name, value := range properties {
			f := base
			f.Name = prefix + name
			f.FieldPath = base.FieldPath + "/" + pointerPart(name)
			f.Pointer = p + "/properties/" + pointerPart(name)
			if err := add(f); err != nil {
				return err
			}
			if err := walk(value, f.Pointer, f.Name+".", f, next, depth+1); err != nil {
				return err
			}
		}
		for _, key := range []string{"allOf", "oneOf", "anyOf"} {
			if variants, ok := s[key].([]any); ok {
				for i, v := range variants {
					if err := walk(v, fmt.Sprintf("%s/%s/%d", p, key, i), prefix, base, next, depth+1); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	paths := object(root["paths"])
	for opIndex, op := range ops {
		if selected != nil && !selected[op.ID] {
			continue
		}
		first = len(out)
		clear(seenFields)
		if op.Protocol == "dubbo" {
			methods, _ := root["methods"].([]any)
			if opIndex >= len(methods) {
				return nil, fmt.Errorf("Dubbo 方法索引不一致")
			}
			method := object(methods[opIndex])
			parameters, _ := method["parameters"].([]any)
			for i, value := range parameters {
				param := object(value)
				name, _ := param["name"].(string)
				f := DocumentField{Operation: op.ID, In: "argument", Name: name, FieldPath: fmt.Sprintf("/%d", i), Pointer: fmt.Sprintf("#/methods/%d/parameters/%d", opIndex, i)}
				if err := add(f); err != nil {
					return nil, err
				}
				if err := walk(param["schema"], f.Pointer+"/schema", name+".", f, map[string]bool{}, 0); err != nil {
					return nil, err
				}
			}
			f := DocumentField{Operation: op.ID, In: "return", Name: "result", Pointer: fmt.Sprintf("#/methods/%d/returns", opIndex)}
			if err := walk(object(method["returns"])["schema"], f.Pointer+"/schema", "", f, map[string]bool{}, 0); err != nil {
				return nil, err
			}
			continue
		}
		item := object(paths[op.Path])
		def := object(item[strings.ToLower(op.Method)])
		base := DocumentField{Operation: op.ID}
		opPointer := "#/paths/" + pointerPart(op.Path) + "/" + strings.ToLower(op.Method)
		// Operation parameters override path parameters by name + location.
		params := map[string]DocumentField{}
		schemas := map[string]any{}
		for _, scope := range []struct {
			value   map[string]any
			pointer string
		}{{item, "#/paths/" + pointerPart(op.Path)}, {def, opPointer}} {
			values, _ := scope.value["parameters"].([]any)
			for i, value := range values {
				p, pointer := resolve(value, fmt.Sprintf("%s/parameters/%d", scope.pointer, i))
				name, _ := p["name"].(string)
				in, _ := p["in"].(string)
				if name == "" || in == "" {
					continue
				}
				f := base
				f.Name = name
				f.FieldPath = "/" + pointerPart(name)
				f.In = in
				f.Pointer = pointer
				key := in + "\x00" + name
				params[key] = f
				schemas[key] = p["schema"]
			}
		}
		for key, f := range params {
			if err := add(f); err != nil {
				return nil, err
			}
			if err := walk(schemas[key], f.Pointer+"/schema", f.Name+".", f, map[string]bool{}, 0); err != nil {
				return nil, err
			}
		}
		body, bp := resolve(def["requestBody"], opPointer+"/requestBody")
		for media, value := range object(body["content"]) {
			f := base
			f.In = "body"
			f.Media = media
			if err := walk(object(value)["schema"], bp+"/content/"+pointerPart(media)+"/schema", "", f, map[string]bool{}, 0); err != nil {
				return nil, err
			}
		}
		for status, value := range object(def["responses"]) {
			response, rp := resolve(value, opPointer+"/responses/"+pointerPart(status))
			for media, content := range object(response["content"]) {
				f := base
				f.In = "response"
				f.Status = status
				f.Media = media
				if err := walk(object(content)["schema"], rp+"/content/"+pointerPart(media)+"/schema", "", f, map[string]bool{}, 0); err != nil {
					return nil, err
				}
			}
		}
	}
	// Stabilize metadata and previews independently of Go map traversal order.
	sortDocumentFields(out)
	return out, nil
}
func sortDocumentFields(fields []DocumentField) {
	// Keep the JSON serializer stable without coupling identity to array position.
	sort.Slice(fields, func(i, j int) bool { return fields[i].Key() < fields[j].Key() })
}
