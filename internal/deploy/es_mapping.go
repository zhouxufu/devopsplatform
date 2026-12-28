package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const esKind = "elasticsearch"

var esIndexName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,126}$`)
var esFieldName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,127}$`)

func validateESConnection(c *ResourceConnection) error {
	u, err := url.Parse(c.Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || len(c.Config) != 1 || c.Config["environment"] == "" {
		return fmt.Errorf("Elasticsearch 需指定所属环境和不带凭据的 HTTP(S) 根地址")
	}
	return nil
}

func validateESBinding(c *ResourceConnection, b ApplicationEnvironmentResource) error {
	if c == nil || c.Kind != esKind || c.Config["environment"] != b.Environment || !esIndexName.MatchString(b.Config["index"]) {
		return fmt.Errorf("请绑定同环境 Elasticsearch 连接和准确物理索引名")
	}
	for k, v := range b.Config {
		if k != "index" && (k != "index_alias" || v != "" && (!esIndexName.MatchString(v) || v == b.Config["index"])) {
			return fmt.Errorf("仅支持物理索引及一个不同的精确别名")
		}
	}
	return nil
}

type esField struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Analyzer string `json:"analyzer,omitempty"`
}
type esProperty struct {
	Type       string                 `json:"type,omitempty"`
	Analyzer   string                 `json:"analyzer,omitempty"`
	Properties map[string]*esProperty `json:"properties,omitempty"`
	Fields     map[string]*esProperty `json:"fields,omitempty"`
}
type esSnapshot struct {
	uuid       string
	Index      string    `json:"index"`
	Alias      string    `json:"index_alias,omitempty"`
	Exists     bool      `json:"exists"`
	AliasBound bool      `json:"alias_bound"`
	WriteIndex bool      `json:"is_write_index"`
	Fields     []esField `json:"fields"`
	Ref        string    `json:"evidence_ref"`
}

func esHTTP(ctx context.Context, c *ResourceConnection, path string, payload any) ([]byte, int, error) {
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(data)
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.Endpoint, "/")+path, body)
	if err != nil {
		return nil, 0, fmt.Errorf("ES 请求地址无效")
	}
	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Transport: c.esSourceTransport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("ES 连接失败，若已派发请先核对原索引")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return nil, res.StatusCode, fmt.Errorf("ES 回执不完整或过大")
	}
	if res.StatusCode != 200 {
		return data, res.StatusCode, fmt.Errorf("ES 返回 HTTP %d", res.StatusCode)
	}
	return data, res.StatusCode, nil
}

// Never expose source documents, settings, alias filters, _meta or raw error bodies.
func (s *Store) readES(ctx context.Context, c *ResourceConnection, b ApplicationEnvironmentResource) (esSnapshot, error) {
	v := esSnapshot{Index: b.Config["index"], Alias: b.Config["index_alias"], Fields: []esField{}}
	if err := validateESBinding(c, b); err != nil {
		return v, err
	}
	data, status, err := esHTTP(ctx, c, "/"+v.Index+"?filter_path=*.settings.index.uuid,*.aliases,*.mappings.properties,error.type,error.index", nil)
	if err != nil {
		var failure struct{ Error struct{ Type, Index string } }
		if status != 404 || json.Unmarshal(data, &failure) != nil || failure.Error.Type != "index_not_found_exception" || failure.Error.Index != v.Index {
			return v, err
		}
	}
	var canonical any
	if json.Unmarshal(data, &canonical) != nil {
		return v, fmt.Errorf("ES 映射响应无效")
	}
	if status == 200 {
		var result map[string]struct {
			Settings struct {
				Index struct {
					UUID string `json:"uuid"`
				} `json:"index"`
			} `json:"settings"`
			Aliases map[string]struct {
				Write bool `json:"is_write_index"`
			} `json:"aliases"`
			Mappings esProperty `json:"mappings"`
		}
		if json.Unmarshal(data, &result) != nil || len(result) != 1 || result[v.Index].Settings.Index.UUID == "" {
			return v, fmt.Errorf("未读到唯一物理索引和 UUID，请核对绑定")
		}
		index := result[v.Index]
		v.Exists = true
		v.uuid = index.Settings.Index.UUID
		target, ok := index.Aliases[v.Alias]
		v.AliasBound, v.WriteIndex = ok, target.Write
		var collect func(string, map[string]*esProperty, int) error
		collect = func(prefix string, props map[string]*esProperty, depth int) error {
			for name, p := range props {
				if p == nil || depth > 24 || len(v.Fields) >= 4096 {
					return fmt.Errorf("映射过大或无法完整读取")
				}
				typ := p.Type
				if typ == "" && p.Properties != nil {
					typ = "object"
				}
				path := prefix + name
				v.Fields = append(v.Fields, esField{path, typ, p.Analyzer})
				if err := collect(path+".", p.Properties, depth+1); err != nil {
					return err
				}
				if err := collect(path+".", p.Fields, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if err := collect("", index.Mappings.Properties, 0); err != nil {
			return v, err
		}
		slices.SortFunc(v.Fields, func(a, b esField) int { return strings.Compare(a.Path, b.Path) })
	}
	if v.Alias != "" {
		raw, code, e := esHTTP(ctx, c, "/_alias/"+v.Alias, nil)
		if e != nil && code != 404 {
			return v, e
		}
		if code == 200 {
			var indexes map[string]json.RawMessage
			if json.Unmarshal(raw, &indexes) != nil || len(indexes) != 1 || indexes[v.Index] == nil || !v.AliasBound {
				return v, fmt.Errorf("别名并非唯一指向绑定索引，请核对")
			}
		} else {
			var missing struct {
				Error  string
				Status int
			}
			if v.AliasBound || json.Unmarshal(raw, &missing) != nil || missing.Status != 404 || missing.Error != "alias ["+v.Alias+"] missing" {
				return v, fmt.Errorf("别名读取不一致")
			}
		}
	}
	v.Ref = "es-" + s.privateResourceDigest([]any{s.connectionCheckFingerprint(c), b, canonical, v})
	return v, nil
}

func esAdditions(snapshot esSnapshot, mode string, fields []esField) (map[string]*esProperty, error) {
	if mode != "create" && mode != "add_fields" || (mode == "create") == snapshot.Exists || len(fields) == 0 || len(fields) > 256 {
		return nil, fmt.Errorf("创建只允许缺失索引，新增字段只允许已有索引，每次 1–256 个字段")
	}
	if snapshot.Exists && snapshot.Alias != "" && !snapshot.AliasBound {
		return nil, fmt.Errorf("绑定别名未指向该索引")
	}
	old := map[string]bool{}
	for _, f := range snapshot.Fields {
		root, _, _ := strings.Cut(f.Path, ".")
		old[root] = true
	}
	props := map[string]*esProperty{}
	ordered := slices.Clone(fields)
	slices.SortFunc(ordered, func(a, b esField) int { return strings.Compare(a.Path, b.Path) })
	for _, field := range ordered {
		parts := strings.Split(field.Path, ".")
		if len(parts) > 12 || old[parts[0]] {
			return nil, fmt.Errorf("不能覆盖已有字段或修改已有对象")
		}
		switch field.Type {
		case "keyword", "text", "byte", "short", "integer", "long", "float", "double", "boolean", "date", "object", "nested", "geo_point", "ip":
		default:
			return nil, fmt.Errorf("不支持的字段类型")
		}
		if field.Analyzer != "" && (field.Type != "text" || !esFieldName.MatchString(field.Analyzer)) {
			return nil, fmt.Errorf("仅 text 字段支持明确分词器")
		}
		dst := props
		for i, key := range parts {
			if !esFieldName.MatchString(key) {
				return nil, fmt.Errorf("映射路径无效")
			}
			if i == len(parts)-1 {
				if dst[key] != nil {
					return nil, fmt.Errorf("映射字段重复")
				}
				dst[key] = &esProperty{Type: field.Type, Analyzer: field.Analyzer}
				break
			}
			parent := dst[key]
			if parent == nil || (parent.Type != "object" && parent.Type != "nested") {
				return nil, fmt.Errorf("父字段须明确声明为 object 或 nested")
			}
			if parent.Properties == nil {
				parent.Properties = map[string]*esProperty{}
			}
			dst = parent.Properties
		}
	}
	return props, nil
}

func (s *Store) esTarget(ctx context.Context, service, env, alias string) (*ResourceConnection, ApplicationEnvironmentResource, error) {
	resources := s.ApplicationResources(service)
	if resources.Error == "" && s.hasResourceApplication(service) && s.GetEnvironment(env) != nil {
		for _, b := range resources.Bindings {
			if b.Alias == alias && b.Environment == env {
				return s.resolveES(ctx, service, resources, b)
			}
		}
	}
	return nil, ApplicationEnvironmentResource{}, fmt.Errorf("未绑定当前应用和环境的 Elasticsearch 资源")
}
