package apitest

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type RunParameter struct {
	Name       string `json:"name"`
	Configured bool   `json:"configured"`
}

func ValidateRunParameters(fields []RunParameter, values map[string]string) error {
	count := 0
	for _, field := range fields {
		value, supplied := values[field.Name]
		if !supplied {
			if !field.Configured {
				return fmt.Errorf("请填写本次参数 %s", field.Name)
			}
			continue
		}
		if strings.TrimSpace(value) == "" || len(value) > 4096 || strings.Contains(value, "{{") {
			return fmt.Errorf("本次参数 %s 无效", field.Name)
		}
		count++
	}
	if count != len(values) {
		return fmt.Errorf("包含不可覆盖的本次参数")
	}
	return nil
}

// RunInputReferences marks ordinary payload variables that can be supplied for
// one run. A protected use of the same variable takes precedence.
func RunInputReferences(r Request, a Auth) map[string]bool {
	refs := map[string]bool{}
	add := func(text string, editable bool) {
		for _, match := range variable.FindAllStringSubmatch(text, -1) {
			name := match[1]
			old, seen := refs[name]
			refs[name] = (!seen || old) && editable && !credentialField(name) && !strings.HasSuffix(strings.ToLower(name), "auth")
		}
	}
	var walk func(any, bool)
	walk = func(value any, editable bool) {
		switch item := value.(type) {
		case string:
			add(item, editable)
		case []any:
			for _, child := range item {
				walk(child, editable)
			}
		case map[string]any:
			for key, child := range item {
				add(key, false)
				walk(child, editable && !credentialField(key))
			}
		}
	}
	var body any
	if json.Unmarshal([]byte(r.Body), &body) == nil {
		walk(body, true)
	} else {
		add(r.Body, false)
	}
	for _, field := range r.Form {
		add(field.Value, !credentialField(field.Name))
	}
	path, query, _ := strings.Cut(r.Path, "?")
	add(path, false)
	for _, pair := range strings.Split(query, "&") {
		key, value, _ := strings.Cut(pair, "=")
		decoded, err := url.QueryUnescape(key)
		add(key, false)
		add(value, err == nil && !credentialField(decoded))
	}
	for _, value := range r.Headers {
		add(value, false)
	}
	for _, check := range r.Assertions {
		add(check.Path, false)
		add(check.Expected, false)
		add(check.Event, false)
	}
	if a.Mode == "bearer" && a.TokenVariable != "" {
		refs[a.TokenVariable] = false
	}
	if a.Mode == "login" {
		add(a.Path, false)
		add(a.Body, false)
		if a.BodyType == "form" {
			form, _ := url.ParseQuery(a.Body)
			for _, values := range form {
				for _, value := range values {
					add(value, false)
				}
			}
		}
		for _, value := range a.Headers {
			add(value, false)
		}
	}
	return refs
}
