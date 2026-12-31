package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Only the Nacos adapter uses this transport. Check the resolved IP on the
// actual dial, including DNS results. Do not forward credentials via a proxy.
var derivedESTransport = &http.Transport{DialContext: (&net.Dialer{Control: func(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsGlobalUnicast() {
		return fmt.Errorf("ES 地址不可用")
	}
	return nil
}}).DialContext, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}

// The binding stores a reference, never a copy of the endpoint or credentials.
// An exact Nacos source must already belong to this application and environment.
func esSource(resources ApplicationResources, env, alias string) (ApplicationEnvironmentResource, error) {
	kinds := map[string]string{}
	for _, r := range resources.Requirements {
		kinds[r.Alias] = r.Kind
	}
	var found []ApplicationEnvironmentResource
	for _, b := range resources.Bindings {
		if b.Environment != env || kinds[b.Alias] != "nacos" || b.Config["group"] == "" || b.Config["data_id"] == "" {
			continue
		}
		if alias != "" {
			if b.Alias != alias {
				continue
			}
		} else {
			name, _, _ := strings.Cut(strings.ToLower(b.Config["data_id"]), ".")
			switch name {
			case "easy-es", "elasticsearch", "es", "easy-es-" + env, "elasticsearch-" + env:
			default:
				continue
			}
		}
		found = append(found, b)
	}
	if resources.Error != "" || len(found) != 1 {
		return ApplicationEnvironmentResource{}, fmt.Errorf("未找到唯一的 ES 配置，请指定当前环境已绑定的 Nacos 资源别名")
	}
	return found[0], nil
}

func nacosESConnection(raw string, b ApplicationEnvironmentResource) (*ResourceConnection, error) {
	format := "yaml"
	if strings.HasSuffix(b.Config["data_id"], ".properties") {
		format = "properties"
	}
	doc, err := resourceDiscoveryDocument(raw, format)
	if err != nil {
		return nil, fmt.Errorf("ES 来源配置格式无效")
	}
	p := map[string]string{}
	flattenResourceProperties(doc, "", p)
	root := "easy-es."
	addr := strings.TrimSpace(p[root+"address"])
	spring := "spring.elasticsearch."
	uris := p[spring+"uris"]
	if xs, ok := resourcePath(doc, "spring", "elasticsearch", "uris").([]any); ok {
		if len(xs) != 1 {
			return nil, fmt.Errorf("ES 地址不唯一")
		}
		uris = resourceString(xs[0])
	}
	if addr != "" && uris != "" {
		return nil, fmt.Errorf("存在多套 ES 连接，需核对目标")
	}
	if uris != "" {
		addr = strings.TrimSpace(uris)
		root = spring
	}
	if addr == "" || strings.ContainsAny(addr, ",;@?#$\\ \r\n\t") || strings.EqualFold(p[root+"enable"], "false") {
		return nil, fmt.Errorf("ES 配置未启用、地址缺失或不唯一")
	}
	scheme := strings.ToLower(strings.TrimSpace(p[root+"schema"]))
	if !strings.Contains(addr, "://") {
		if scheme == "" {
			scheme = "http"
		}
		addr = scheme + "://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil || scheme != "" && scheme != u.Scheme || strings.EqualFold(u.Hostname(), "localhost") {
		return nil, fmt.Errorf("ES 地址或协议无效")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && !ip.IsGlobalUnicast() {
		return nil, fmt.Errorf("ES 地址不可用")
	}
	c := &ResourceConnection{Name: b.Connection, Kind: esKind, Endpoint: strings.TrimSuffix(addr, "/"), Username: p[root+"username"], Password: p[root+"password"], Config: map[string]string{"environment": b.Environment}}
	if (c.Username == "") != (c.Password == "") || springProperty.MatchString(c.Username+c.Password) || strings.HasPrefix(c.Password, "ENC(") {
		return nil, fmt.Errorf("当前 ES 认证配置不完整或需要外部解析")
	}
	if err := validateESConnection(c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) loadESSource(ctx context.Context, b ApplicationEnvironmentResource) (*ResourceConnection, error) {
	n := s.GetConnection(b.Connection)
	if n == nil || n.Kind != "nacos" {
		return nil, fmt.Errorf("Nacos 连接不存在")
	}
	client, err := newNacosClient(ctx, n)
	if err != nil {
		return nil, fmt.Errorf("Nacos 连接不可用")
	}
	raw, err := client.read(ctx, b.Config["data_id"], b.Config["group"])
	if err != nil {
		return nil, fmt.Errorf("无法读取已绑定的 ES 配置")
	}
	c, err := nacosESConnection(raw, b)
	if err != nil {
		return nil, err
	}
	c.esSourceTransport = s.esSourceTransport
	if c.esSourceTransport == nil {
		c.esSourceTransport = derivedESTransport
	}
	return c, nil
}

// Pin the target and source. A password rotation alone needs no new binding.
// The operation digest additionally pins the active credentials at preview.
func (s *Store) esSourceDigest(service string, b, source ApplicationEnvironmentResource, c *ResourceConnection) string {
	n := s.GetConnection(source.Connection)
	if n == nil {
		return ""
	}
	parts := []any{"nacos-es-v1", n.Endpoint, n.Config["namespace"], service, b.Environment, b.Alias, b.Connection, b.Config["index"], b.Config["index_alias"], source.Alias, source.Config["data_id"], source.Config["group"], c.Endpoint}
	// Keep existing references stable. Only explicit first-use discovery can
	// authorize binding a missing target. The marker never authorizes a PUT.
	if b.Config["discovered_missing"] == "true" {
		parts = append(parts, "discovered-missing")
	}
	return s.privateResourceDigest(parts)
}
func (s *Store) resolveES(ctx context.Context, service string, resources ApplicationResources, b ApplicationEnvironmentResource) (*ResourceConnection, ApplicationEnvironmentResource, error) {
	if b.Config["nacos_alias"] == "" {
		c := s.GetConnection(b.Connection)
		return c, b, validateESBinding(c, b)
	}
	source, err := esSource(resources, b.Environment, b.Config["nacos_alias"])
	if err != nil || source.Connection != b.Connection {
		return nil, b, fmt.Errorf("ES 来源与原应用绑定不一致")
	}
	c, err := s.loadESSource(ctx, source)
	if err != nil {
		return nil, b, err
	}
	if b.Config["source_digest"] == "" || b.Config["source_digest"] != s.esSourceDigest(service, b, source, c) {
		return nil, b, fmt.Errorf("ES 来源或目标已变更，请重新识别")
	}
	b.Config = map[string]string{"index": b.Config["index"], "index_alias": b.Config["index_alias"]}
	return c, b, validateESBinding(c, b)
}
func validESReference(resources ApplicationResources, b ApplicationEnvironmentResource) bool {
	if b.Config["nacos_alias"] == "" || len(b.Config["source_digest"]) != 64 {
		return false
	}
	source, err := esSource(resources, b.Environment, b.Config["nacos_alias"])
	if err != nil || source.Connection != b.Connection {
		return false
	}
	for k := range b.Config {
		switch k {
		case "index", "index_alias", "nacos_alias", "source_digest":
		case "discovered_missing":
			if b.Config[k] != "true" {
				return false
			}
		default:
			return false
		}
	}
	index, alias := b.Config["index"], b.Config["index_alias"]
	return esIndexName.MatchString(index) && (alias == "" || esIndexName.MatchString(alias) && alias != index)
}

func (s *Store) discoverES(ctx context.Context, service string, req resourceDiscoveryRequest) (resourceDiscoveryResult, error) {
	out := resourceDiscoveryResult{Source: "应用已绑定的 Nacos 配置", Items: []resourceCandidate{}, Warnings: []string{}}
	target := req.ESTarget
	if req.ESIndex != "" && !esIndexName.MatchString(req.ESIndex) || !esIndexName.MatchString(target) || !validResourceName(target) {
		return out, fmt.Errorf("请填写精确的 ES 索引或别名，不能使用通配符")
	}
	resources := s.ApplicationResources(service)
	for _, env := range req.Environments {
		item := resourceCandidate{Kind: esKind, Alias: target, Environment: env, Supported: true, Source: out.Source, State: "needs_scope", ID: digestJSON([]string{service, env, target})}
		err := s.matchES(ctx, service, env, req.ESSource, req.ESIndex, resources, &item)
		if err != nil {
			item.Message = err.Error()
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (s *Store) matchES(ctx context.Context, service, env, sourceAlias, expectedIndex string, resources ApplicationResources, item *resourceCandidate) error {
	if !s.allowsBoundResourceWrite(service, env) {
		return fmt.Errorf("仅支持非保护开发或测试环境的 ES 自动绑定")
	}
	source, err := esSource(resources, env, sourceAlias)
	if err != nil {
		return err
	}
	item.Connection, item.DataID, item.Group = source.Connection, source.Config["data_id"], source.Config["group"]
	c, err := s.loadESSource(ctx, source)
	if err != nil {
		return err
	}
	target := item.Alias
	// Resolve only the supplied name. Never enumerate all cluster aliases or
	// automatically try a different index when a business alias is absent.
	cfg := map[string]string{}
	if expectedIndex == "" {
		raw, status, err := esHTTP(ctx, c, "/"+target+"?filter_path=*.settings.index.uuid,*.aliases."+target, nil)
		if err != nil {
			if status == 404 {
				return fmt.Errorf("目标索引或别名尚未找到，未创建资源")
			}
			return err
		}
		var matches map[string]json.RawMessage
		if json.Unmarshal(raw, &matches) != nil || len(matches) != 1 {
			return fmt.Errorf("目标必须唯一对应一个物理索引")
		}
		for index := range matches {
			cfg["index"] = index
			if index != target {
				cfg["index_alias"] = target
			}
		}
	} else {
		// In a fresh environment the logical alias cannot reveal the physical name.
		cfg["index"] = expectedIndex
		if target != expectedIndex {
			cfg["index_alias"] = target
		}
	}
	b := ApplicationEnvironmentResource{Service: service, Alias: target, Environment: env, Connection: source.Connection, Config: cfg}
	mapping, err := s.readES(ctx, c, b)
	if err != nil {
		return err
	}
	if !mapping.Exists && expectedIndex == "" || mapping.Exists && mapping.Alias != "" && !mapping.AliasBound {
		return fmt.Errorf("索引或别名未能回读")
	}
	cfg["nacos_alias"] = source.Alias
	if !mapping.Exists {
		cfg["discovered_missing"] = "true"
	}
	cfg["source_digest"] = s.esSourceDigest(service, b, source, c)
	if cfg["source_digest"] == "" {
		return fmt.Errorf("Nacos 来源已变化")
	}
	for _, r := range resources.Requirements {
		if r.Alias == target && r.Kind != esKind {
			return fmt.Errorf("逻辑别名已由其他资源使用")
		}
	}
	for _, old := range resources.Bindings {
		if old.Alias == target && old.Environment == env {
			if old.Config["index"] == cfg["index"] && old.Config["index_alias"] == cfg["index_alias"] && old.Config["nacos_alias"] == source.Alias && old.Connection == source.Connection && old.Config["source_digest"] == s.esSourceDigest(service, old, source, c) {
				item.State = "bound"
				item.Message = "已绑定，当前映射可读取"
				if !mapping.Exists {
					item.Message = "已绑定明确目标，物理索引尚未创建"
				}
				return nil
			}
			return fmt.Errorf("已存在不同绑定，不覆盖原目标")
		}
	}
	item.Applyable = true
	item.State = "matched"
	item.Binding = &b
	item.Requirement = &ApplicationResourceRequirement{Service: service, Kind: esKind, Alias: target, Description: "复用 Nacos 中的 Elasticsearch 配置"}
	item.Message = "已核对物理索引 " + mapping.Index + "，沿用 Nacos 认证"
	if !mapping.Exists {
		item.Message = "物理索引 " + mapping.Index + " 尚未创建，仅绑定明确目标，随 ES 变更交付"
	}
	return nil
}
