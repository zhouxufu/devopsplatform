package deploy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
)

func integrationSchema(identity, doc string) []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS api_document_protocols (snapshot_id BIGINT PRIMARY KEY, protocol VARCHAR(16) NOT NULL)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_layouts (application_id VARCHAR(191) NOT NULL, case_id BIGINT NOT NULL, owner VARCHAR(191) NOT NULL, workspace VARCHAR(191) NOT NULL, document %s NOT NULL, revision BIGINT NOT NULL, PRIMARY KEY(application_id,case_id,owner,workspace))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_lineage (snapshot_id BIGINT PRIMARY KEY, document %s NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_work_item_events (work_item_id BIGINT NOT NULL, snapshot_id BIGINT NOT NULL, document %s NOT NULL, PRIMARY KEY(work_item_id,snapshot_id))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_maintainer_maps (snapshot_id BIGINT PRIMARY KEY, document %s NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_change_contexts (snapshot_id BIGINT PRIMARY KEY, document %s NOT NULL)`, doc),
		`CREATE TABLE IF NOT EXISTS api_document_maintainers (snapshot_id BIGINT PRIMARY KEY, maintainer VARCHAR(191) NOT NULL)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS bug_evidence (id %s, work_item_id BIGINT NOT NULL, owner VARCHAR(191) NOT NULL, request_key VARCHAR(64) NOT NULL, request_digest VARCHAR(64) NOT NULL, reference_key VARCHAR(64) NOT NULL, kind VARCHAR(16) NOT NULL, document %s NOT NULL, created_at BIGINT NOT NULL, UNIQUE(owner,request_key), UNIQUE(work_item_id,owner,reference_key))`, identity, doc),
		`CREATE TABLE IF NOT EXISTS api_test_document_reviews (application_id VARCHAR(191) NOT NULL, case_id BIGINT NOT NULL, case_revision BIGINT NOT NULL, step_index BIGINT NOT NULL, snapshot_id BIGINT NOT NULL, actor VARCHAR(191) NOT NULL, reviewed_at BIGINT NOT NULL, note TEXT NOT NULL, PRIMARY KEY(application_id,case_id,case_revision,step_index,snapshot_id))`,
		`CREATE TABLE IF NOT EXISTS api_test_run_cases (run_id BIGINT NOT NULL, case_id BIGINT NOT NULL, PRIMARY KEY(run_id,case_id))`,
		`CREATE TABLE IF NOT EXISTS api_test_case_access (case_id BIGINT PRIMARY KEY, visibility VARCHAR(16) NOT NULL)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_suites (id %s, application_id VARCHAR(191) NOT NULL, owner VARCHAR(191) NOT NULL, visibility VARCHAR(16) NOT NULL, document %s NOT NULL, revision BIGINT NOT NULL, deleted BIGINT NOT NULL, updated_at BIGINT NOT NULL)`, identity, doc),
		`CREATE TABLE IF NOT EXISTS api_test_run_index (run_id BIGINT PRIMARY KEY, application_id VARCHAR(191) NOT NULL, owner VARCHAR(191) NOT NULL, source VARCHAR(16) NOT NULL, environment VARCHAR(191) NOT NULL, case_id BIGINT NOT NULL, suite_id BIGINT NOT NULL, name VARCHAR(200) NOT NULL)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_environment_clients (environment VARCHAR(191) NOT NULL, client_key VARCHAR(128) NOT NULL, document %s NOT NULL, revision BIGINT NOT NULL, PRIMARY KEY(environment,client_key))`, doc),
		`CREATE TABLE IF NOT EXISTS api_test_client_links (environment VARCHAR(191) NOT NULL, client_key VARCHAR(128) NOT NULL, application_id VARCHAR(191) NOT NULL, PRIMARY KEY(environment,client_key,application_id))`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_profiles (application_id VARCHAR(191) NOT NULL, environment VARCHAR(191) NOT NULL, document %s NOT NULL, revision BIGINT NOT NULL, PRIMARY KEY(application_id,environment))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_cases (id %s, application_id VARCHAR(191) NOT NULL, owner VARCHAR(191) NOT NULL, document %s NOT NULL, revision BIGINT NOT NULL, deleted BIGINT NOT NULL, updated_at BIGINT NOT NULL)`, identity, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_test_runs (id %s, application_id VARCHAR(191) NOT NULL, service VARCHAR(191) NOT NULL, owner VARCHAR(191) NOT NULL, request_key VARCHAR(64) NOT NULL, request_digest VARCHAR(64) NOT NULL, document %s NOT NULL, status VARCHAR(32) NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(application_id,owner,request_key))`, identity, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_sources (application_id VARCHAR(191) PRIMARY KEY, document %s NOT NULL, actor VARCHAR(191) NOT NULL, updated_at BIGINT NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_snapshots (id %s, application_id VARCHAR(191) NOT NULL, service VARCHAR(191) NOT NULL, run_id BIGINT NOT NULL, artifact_id BIGINT NOT NULL, artifact_digest VARCHAR(191) NOT NULL, commit_ref VARCHAR(191) NOT NULL, provider VARCHAR(191) NOT NULL, provider_version VARCHAR(191) NOT NULL, digest VARCHAR(80) NOT NULL, document %s NOT NULL, created_at BIGINT NOT NULL, UNIQUE(application_id,run_id,artifact_id,digest))`, identity, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_environment_sources (application_id VARCHAR(191) NOT NULL, environment VARCHAR(191) NOT NULL, document %s NOT NULL, actor VARCHAR(191) NOT NULL, updated_at BIGINT NOT NULL, PRIMARY KEY(application_id,environment))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS api_document_versions (id %s, application_id VARCHAR(191) NOT NULL, environment VARCHAR(191) NOT NULL, service VARCHAR(191) NOT NULL, run_id BIGINT NOT NULL, artifact_id BIGINT NOT NULL, artifact_digest VARCHAR(191) NOT NULL, commit_ref VARCHAR(191) NOT NULL, provider VARCHAR(191) NOT NULL, provider_version VARCHAR(191) NOT NULL, digest VARCHAR(80) NOT NULL, document %s NOT NULL, created_at BIGINT NOT NULL, baseline_id BIGINT NOT NULL, comparison %s NOT NULL, UNIQUE(application_id,environment,run_id,artifact_id,digest,baseline_id))`, identity, doc, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS workbench_queries (id %s, kind VARCHAR(32) NOT NULL, document %s NOT NULL, status VARCHAR(32) NOT NULL, owner VARCHAR(191) NOT NULL, revision BIGINT NOT NULL)`, identity, doc),
		`CREATE TABLE IF NOT EXISTS resource_applications (name VARCHAR(191) PRIMARY KEY)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS redis_execution_ledger (target_key VARCHAR(80) NOT NULL, change_id BIGINT NOT NULL, command_index BIGINT NOT NULL, run_id BIGINT NOT NULL, node_id VARCHAR(191) NOT NULL, status VARCHAR(32) NOT NULL, result %s NOT NULL, PRIMARY KEY(target_key,change_id,command_index))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS data_sync_tasks (id %s, document %s NOT NULL, owner VARCHAR(191) NOT NULL, revision BIGINT NOT NULL)`, identity, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS release_version_scope (release_version_id BIGINT PRIMARY KEY, document %s NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS change_payloads (change_id BIGINT PRIMARY KEY, document %s NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS issue_sync_state (connection VARCHAR(191) PRIMARY KEY, last_at BIGINT NOT NULL, status VARCHAR(32) NOT NULL, detail %s NOT NULL)`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS nacos_execution_ledger (target_key VARCHAR(80) NOT NULL, change_id BIGINT NOT NULL, run_id BIGINT NOT NULL, node_id VARCHAR(191) NOT NULL, status VARCHAR(32) NOT NULL, detail %s NOT NULL, PRIMARY KEY(target_key,change_id))`, doc),
		`CREATE TABLE IF NOT EXISTS external_work_items (connection VARCHAR(191) NOT NULL, kind VARCHAR(32) NOT NULL, external_id VARCHAR(191) NOT NULL, work_item_id BIGINT NOT NULL, PRIMARY KEY(connection,kind,external_id))`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS sql_execution_ledger (connection VARCHAR(191) NOT NULL, database_name VARCHAR(191) NOT NULL, change_id BIGINT NOT NULL, digest VARCHAR(80) NOT NULL, status VARCHAR(32) NOT NULL, run_id BIGINT NOT NULL, node_id VARCHAR(191) NOT NULL, detail %s NOT NULL, PRIMARY KEY(connection,database_name,change_id))`, doc),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS change_events (operation_id VARCHAR(32) PRIMARY KEY, actor VARCHAR(191) NOT NULL, service VARCHAR(191) NOT NULL, environment VARCHAR(191) NOT NULL, session_ref VARCHAR(120) NOT NULL, work_item_id BIGINT NOT NULL, change_id BIGINT UNIQUE, promoted_id BIGINT NOT NULL, digest VARCHAR(80) NOT NULL, status VARCHAR(32) NOT NULL, created_at BIGINT NOT NULL, started_at BIGINT NOT NULL, document %s NOT NULL, detail TEXT NOT NULL, separate_delivery BIGINT NOT NULL DEFAULT 0, ignored_by VARCHAR(191) NOT NULL DEFAULT '', ignore_reason VARCHAR(500) NOT NULL DEFAULT '')`, doc),
	}
}

func validateIntegrationConnection(c *ResourceConnection) error {
	if c.Kind == esKind {
		return validateESConnection(c)
	}
	if c.Kind == xxlJobKind {
		return validateXXLConnection(c)
	}
	if c.Kind == "redis" {
		return validateRedisConnection(c)
	}
	if c.Kind == "nacos" {
		return validateNacosConnection(c)
	}
	if c.Kind == "mysql" {
		host, port, err := net.SplitHostPort(c.Endpoint)
		portNumber, portErr := strconv.Atoi(port)
		if err != nil || strings.TrimSpace(host) == "" || strings.ContainsAny(host, " /@?#") || portErr != nil || portNumber < 1 || portNumber > 65535 {
			return fmt.Errorf("MySQL 地址请填写 host:port，例如 192.168.0.32:3306；不要填写带密码的 DSN")
		}
		if database := c.Config["database"]; database != "" && !sqlIdentifierRE.MatchString(database) {
			return fmt.Errorf("MySQL 数据库名称仅支持字母、数字、下划线，实例连接可不指定数据库")
		}
		if tls := c.Config["tls"]; tls != "" && tls != "true" && tls != "false" {
			return fmt.Errorf("MySQL TLS 仅支持 true（校验证书）或 false（内网明文）")
		}
	}
	if c.Kind == "zentao" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("禅道地址必须为 HTTP(S) 安装根地址，包含实际子路径，不包含账号、查询参数或 #")
		}
		if c.Config["api_mode"] != "" && c.Config["api_mode"] != "legacy" {
			return fmt.Errorf("本版适配禅道开源 16.0，API 模式为 legacy")
		}
		c.Config["api_mode"] = "legacy"
		if _, err := normalizeZentaoStatus(c.Config["bug_status"]); err != nil {
			return err
		}
		if minutes := c.Config["sync_minutes"]; minutes != "" {
			n, err := strconv.Atoi(minutes)
			if err != nil || n < 0 || n > 1440 {
				return fmt.Errorf("同步周期为 0（关闭）或 1–1440 分钟")
			}
		}
		ids, err := zentaoProductIDs(c)
		if strings.TrimSpace(c.Config["product_ids"]) != "" && err != nil {
			return fmt.Errorf("请填写产品 ID，多个用逗号分隔，最多 20 个")
		}
		if n, _ := strconv.Atoi(c.Config["sync_minutes"]); n > 0 && len(ids) == 0 {
			return fmt.Errorf("自动同步 Bug 需要填写产品 ID；仅同步用户时可留空并关闭自动同步")
		}
		if baseline := c.Config["baseline"]; baseline != "" {
			if _, err := time.Parse("2006-01-02", baseline); err != nil {
				return fmt.Errorf("日期基线格式为 YYYY-MM-DD")
			}
		}
	}
	return nil
}

func openChangeMySQL(ctx context.Context, c *ResourceConnection) (*sql.DB, error) {
	if c == nil || c.Kind != "mysql" {
		return nil, fmt.Errorf("MySQL 连接不存在")
	}
	if err := validateIntegrationConnection(c); err != nil {
		return nil, err
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = c.Username, c.Password, "tcp", c.Endpoint, c.Config["database"]
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 10*time.Second, 30*time.Second, 30*time.Second
	cfg.MultiStatements, cfg.AllowAllFiles = false, false
	cfg.Params = map[string]string{"charset": "utf8mb4", "sql_mode": "'STRICT_ALL_TABLES'"}
	if c.Config["tls"] == "true" {
		cfg.TLSConfig = "true"
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("MySQL 连接配置无效")
	}
	db.SetMaxOpenConns(1)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("MySQL 连接或认证失败：%w", err)
	}
	return db, nil
}

func testIntegrationConnection(ctx context.Context, c *ResourceConnection) error {
	if c.Kind == esKind {
		data, _, err := esHTTP(ctx, c, "/", nil)
		if err != nil {
			return err
		}
		var info struct{ Version struct{ Number string } }
		if json.Unmarshal(data, &info) != nil || info.Version.Number == "" {
			return fmt.Errorf("ES 服务未返回版本信息")
		}
		return nil
	}
	if c.Kind == xxlJobKind {
		var result struct{ Version int }
		if err := xxlCall(ctx, c, "ping", map[string]any{}, &result); err != nil {
			return err
		}
		if result.Version != 1 {
			return fmt.Errorf("此 XXL-JOB 调度中心的接入接口版本不受支持")
		}
		return nil
	}
	if c.Kind == "redis" {
		client, err := newRedisClient(ctx, c)
		if err == nil {
			client.Close()
		}
		return err
	}
	if c.Kind == "nacos" {
		n, err := newNacosClient(ctx, c)
		if err != nil {
			return err
		}
		if c.Config["test_data_id"] != "" {
			group := c.Config["test_group"]
			if group == "" {
				group = "DEFAULT_GROUP"
			}
			_, err = n.read(ctx, c.Config["test_data_id"], group)
			return err
		}
		if c.Config["nacos_auth"] != "password" {
			return fmt.Errorf("Token 或无认证模式需指定测试 Data ID，以验证连接和读取权限")
		}
		return nil
	}
	if c.Kind == "mysql" {
		db, err := openChangeMySQL(ctx, c)
		if err != nil {
			return err
		}
		defer db.Close()
		if c.Config["database"] == "" {
			return nil
		}
		_, err = readSQLCatalog(ctx, db, c.Config["database"])
		return err
	}
	client, err := newZentaoLegacy(ctx, c)
	if err != nil {
		return err
	}
	// User-directory-only connections do not need a Bug product scope.
	if strings.TrimSpace(c.Config["product_ids"]) == "" {
		return nil
	}
	ids, err := zentaoProductIDs(c)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err = client.bugs(ctx, id, 1); err != nil {
			return err
		}
	}
	return nil
}

// The 16.0 provider uses documented legacy JSON sessions, not REST v1 tokens.
// Cookies and passwords are never included in URLs, logs or the public config.
type zentaoLegacy struct {
	queryMu         sync.Mutex
	root            string
	client          *http.Client
	pathInfo        bool
	authExpired     atomic.Bool
	authInvalidated func()
	// Native search setup only, never Bug results. Guarded by queryMu.
	searchProduct       int
	searchGroupItems    int
	searchInitializedAt time.Time
	searchDigest        string
	searchCompiledAt    time.Time
	// Display dictionaries only, scoped to this connection/identity session.
	// Guarded by queryMu; never cache Bug contents or configured overrides.
	resolutionDictionaries map[string]researchResolutionDictionary
}

// Only the anonymous, read-only session request may probe another route.
// Never retry login or permission failures with the password on another URL.
type zentaoRouteError struct{ message string }

func (e *zentaoRouteError) Error() string { return e.message }

func newZentaoLegacy(ctx context.Context, c *ResourceConnection) (*zentaoLegacy, error) {
	if err := validateIntegrationConnection(c); err != nil {
		return nil, err
	}
	if c.Username == "" || c.Password == "" {
		return nil, fmt.Errorf("请配置禅道专用同步账号和密码")
	}
	jar, _ := cookiejar.New(nil)
	z := &zentaoLegacy{root: strings.TrimRight(c.Endpoint, "/"), client: &http.Client{Jar: jar, Timeout: 15 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
	var session struct {
		SessionName string `json:"sessionName"`
		SessionID   string `json:"sessionID"`
	}
	err := z.call(ctx, "api", "getSessionID", nil, nil, &session)
	var routeErr *zentaoRouteError
	if errors.As(err, &routeErr) || (err == nil && (session.SessionName == "" || session.SessionID == "")) {
		z.pathInfo = true
		err = z.call(ctx, "api", "getSessionID", nil, nil, &session)
	}
	if err != nil {
		return nil, fmt.Errorf("获取禅道会话失败（已探测兼容路由）：%w", err)
	}
	if session.SessionName == "" || session.SessionID == "" {
		return nil, fmt.Errorf("禅道未返回 Session，请确认安装根地址与 legacy JSON 接口")
	}
	u, _ := url.Parse(z.root + "/index.php")
	jar.SetCookies(u, []*http.Cookie{{Name: session.SessionName, Value: session.SessionID, Path: "/"}})
	var logged struct {
		User struct {
			Account string `json:"account"`
		} `json:"user"`
	}
	if err := z.call(ctx, "user", "login", nil, url.Values{"account": {c.Username}, "password": {c.Password}}, &logged); err != nil {
		return nil, fmt.Errorf("禅道登录失败：%w", err)
	}
	if logged.User.Account != strings.TrimSpace(c.Username) {
		if logged.User.Account == "" {
			return nil, fmt.Errorf("禅道登录未返回认证结果（可能仍是登录表单），请检查代理是否正确转发 POST 与同源 Referer，以及禅道 CSRF 设置")
		}
		return nil, fmt.Errorf("禅道登录未返回匹配的已认证账号，请检查用户名、密码及账号状态")
	}
	return z, nil
}

func (z *zentaoLegacy) requestURL(module, method string, args url.Values) (string, error) {
	if module == "api" && method == "getModel" {
		if args.Get("moduleName") == "file" && args.Get("methodName") == "getById" {
			file := strings.TrimPrefix(args.Get("params"), "fileID=")
			id, err := strconv.ParseInt(file, 10, 64)
			if err != nil || id <= 0 || args.Get("params") != "fileID="+strconv.FormatInt(id, 10) || len(args) != 3 {
				return "", fmt.Errorf("附件元数据参数无效")
			}
			if z.pathInfo {
				return z.root + "/api-getmodel-file-getbyid-" + url.PathEscape(args.Get("params")) + ".json", nil
			}
		} else if err := validateBugListModelArgs(args); err != nil {
			return "", err
		}
		if z.pathInfo {
			return z.root + "/api-getmodel-bug-getbylist-" + url.PathEscape(args.Get("params")) + ".json", nil
		}
	}
	if !z.pathInfo {
		q := url.Values{"m": {module}, "f": {method}, "t": {"json"}}
		for k, v := range args {
			q[k] = v
		}
		return z.root + "/index.php?" + q.Encode(), nil
	}
	// PATHINFO parameters are positional, not named query parameters. Defaults
	// and order match the official zentaopms_16.0 controller signatures.
	var keys, defaults []string
	switch module + "/" + method {
	case "api/getSessionID", "user/login":
	case "search/buildQuery":
	case "search/buildForm":
		keys = []string{"module"}
		defaults = []string{"bug"}
	case "bug/view", "bug/resolve", "bug/activate", "bug/close", "bug/assignTo", "bug/edit":
		keys = []string{"bugID"}
		defaults = []string{"0"}
	case "story/view", "story/edit":
		keys = []string{"storyID"}
		defaults = []string{"0"}
	case "bug/browse":
		keys = []string{"productID", "branch", "browseType", "param", "orderBy", "recTotal", "recPerPage", "pageID"}
		defaults = []string{"0", "0", "all", "0", "id_asc", "0", "100", "1"}
	case "product/browse":
		keys = []string{"productID", "branch", "browseType", "param", "storyType", "orderBy", "recTotal", "recPerPage", "pageID"}
		defaults = []string{"0", "all", "all", "0", "story", "id_asc", "0", "100", "1"}
	case "company/browse":
		keys = []string{"browseType", "param", "type", "orderBy", "recTotal", "recPerPage", "pageID"}
		defaults = []string{"inside", "0", "bydept", "id_asc", "0", "100", "1"}
	default:
		return "", fmt.Errorf("不支持的禅道 PATHINFO 接口")
	}
	allowed := map[string]bool{}
	parts := []string{strings.ToLower(module), strings.ToLower(method)}
	for i, key := range keys {
		allowed[key] = true
		value := defaults[i]
		if args.Has(key) {
			value = args.Get(key)
		}
		if value == "" {
			return "", fmt.Errorf("禅道 PATHINFO 参数不能为空")
		}
		for _, r := range value {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				return "", fmt.Errorf("禅道 PATHINFO 参数格式无效")
			}
		}
		parts = append(parts, value)
	}
	for key := range args {
		if !allowed[key] {
			return "", fmt.Errorf("不支持的禅道 PATHINFO 参数")
		}
	}
	return z.root + "/" + strings.Join(parts, "-") + ".json", nil
}

func (z *zentaoLegacy) bugURL(id string) string {
	if z.pathInfo {
		return z.root + "/bug-view-" + url.PathEscape(id) + ".html"
	}
	return z.root + "/index.php?m=bug&f=view&bugID=" + url.QueryEscape(id)
}

func (z *zentaoLegacy) call(ctx context.Context, module, method string, args, form url.Values, out any) error {
	if z.authExpired.Load() {
		return &zentaoAuthenticationError{"来源会话已失效，请重新验证本人来源账号；未自动重试操作"}
	}
	address, err := z.requestURL(module, method, args)
	if err != nil {
		return err
	}
	httpMethod := http.MethodGet
	var body io.Reader
	if form != nil {
		httpMethod = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, httpMethod, address, body)
	if err != nil {
		return fmt.Errorf("禅道请求地址无效")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		// 16.0 filterCSRF clears POST without a same-origin Referer. Keep the
		// server protection enabled and never put the session/password in URLs.
		req.Header.Set("Referer", z.root+"/")
	}
	resp, err := z.client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接禅道服务")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || ((resp.StatusCode >= 300 && resp.StatusCode < 400) && zentaoLoginRedirect(resp.Header.Get("Location"))) {
		return z.expireAuthentication()
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == 404 || resp.StatusCode == 405 || (resp.StatusCode >= 300 && resp.StatusCode < 400) {
			return &zentaoRouteError{fmt.Sprintf("禅道 %s/%s 返回 HTTP %d，请检查安装路径或路由配置", module, method, resp.StatusCode)}
		}
		return fmt.Errorf("禅道接口返回 HTTP %d，请检查地址、权限或代理", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
	if err != nil || len(raw) > 4<<20 {
		return fmt.Errorf("禅道响应过大或读取失败")
	}
	var envelope struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
		User   json.RawMessage `json:"user"`
	}
	raw = []byte(strings.TrimPrefix(strings.TrimSpace(string(raw)), "\ufeff"))
	if module == "api" && method == "getModel" && !json.Valid(raw) && strings.Contains(string(raw), "apiGetModel") {
		return &zentaoModelDisabledError{}
	}
	// Legacy search responds with JS navigation. Do not follow that URL.
	if module == "search" && method == "buildQuery" && !json.Valid(raw) {
		if strings.Contains(strings.ToLower(string(raw)), "user-login") {
			return z.expireAuthentication()
		}
		if !strings.Contains(string(raw), "location") {
			return fmt.Errorf("来源搜索条件未被接受，请检查搜索权限")
		}
		return nil
	}
	if json.Unmarshal(raw, &envelope) != nil {
		if module != "user" && module != "api" && (strings.Contains(strings.ToLower(string(raw)), "user-login") || strings.Contains(string(raw), `id="loginForm"`)) {
			return z.expireAuthentication()
		}
		return &zentaoRouteError{fmt.Sprintf("禅道 %s/%s 未返回 JSON（可能是登录页、代理拦截页或路由不匹配）", module, method)}
	}
	// getByList returns status=fail with data=[] when all selected IDs have
	// disappeared. This is an empty live result, not cached data or an error.
	emptyBugList := module == "api" && method == "getModel" && envelope.Status == "fail" && (string(envelope.Data) == `"[]"` || string(envelope.Data) == `[]`)
	if envelope.Status != "success" && !emptyBugList {
		if module == "user" && method == "login" {
			return &zentaoAuthenticationError{"账号认证未通过，请检查用户名、密码、账号锁定或禁用状态；未自动重试登录"}
		}
		return fmt.Errorf("禅道接口拒绝请求，请检查账号权限和会话")
	}
	data := envelope.Data
	// ZenTao 16.0 user/login responds with {status:success,user:{...}},
	// whereas display() endpoints usually put JSON in the data envelope.
	if module == "user" && method == "login" && len(envelope.User) > 0 {
		data = raw
	}
	if len(data) > 0 && data[0] == '"' {
		var nested string
		if json.Unmarshal(data, &nested) != nil {
			return fmt.Errorf("禅道响应解析失败")
		}
		data = []byte(nested)
	}
	if len(data) == 0 || string(data) == "null" {
		data = []byte("{}")
	}
	if module != "user" && module != "api" {
		var redirect struct {
			Locate string `json:"locate"`
		}
		if json.Unmarshal(data, &redirect) == nil && zentaoLoginRedirect(redirect.Locate) {
			return z.expireAuthentication()
		}
	}
	if err = json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("禅道接口数据格式不兼容，请检查 16.0 JSON 接口")
	}
	return nil
}

type zentaoBug struct {
	Severity       sourceCode  `json:"severity"`
	Priority       sourceCode  `json:"pri"`
	Resolution     sourceCode  `json:"resolution"`
	ID             json.Number `json:"id"`
	Title          string      `json:"title"`
	Status         string      `json:"status"`
	Steps          string      `json:"steps"`
	LastEditedDate string      `json:"lastEditedDate"`
	ClosedDate     string      `json:"closedDate"`
	AssignedTo     string      `json:"assignedTo"`
	OpenedBy       string      `json:"openedBy"`
	ResolvedBy     string      `json:"resolvedBy"`
	ClosedBy       string      `json:"closedBy"`
}
type zentaoBugPage struct {
	Bugs    json.RawMessage `json:"bugs"`
	OrderBy string          `json:"orderBy"`
}

func (z *zentaoLegacy) bugs(ctx context.Context, product, page int) ([]zentaoBug, error) {
	rows, _, err := z.bugPage(ctx, product, page, "all", "id_asc")
	return rows, err
}

func (z *zentaoLegacy) bugPage(ctx context.Context, product, page int, browseType, orderBy string) ([]zentaoBug, string, error) {
	var v zentaoBugPage
	err := z.call(ctx, "bug", "browse", url.Values{"productID": {strconv.Itoa(product)}, "browseType": {browseType}, "orderBy": {orderBy}, "recPerPage": {"100"}, "pageID": {strconv.Itoa(page)}}, nil, &v)
	if err != nil {
		return nil, "", fmt.Errorf("读取禅道产品 %d 的 Bug 列表失败（请检查产品访问及 Bug 列表权限）：%w", product, err)
	}
	if len(v.Bugs) == 0 || string(v.Bugs) == "null" {
		return nil, "", fmt.Errorf("禅道 Bug 列表缺少 bugs 字段，请检查权限或接口参数")
	}
	decode := func(raw json.RawMessage, out any) error {
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		return d.Decode(out)
	}
	var rows []zentaoBug
	if decode(v.Bugs, &rows) != nil {
		var indexed map[string]zentaoBug
		if decode(v.Bugs, &indexed) != nil {
			return nil, "", fmt.Errorf("禅道 Bug 列表格式不兼容")
		}
		for _, bug := range indexed {
			rows = append(rows, bug)
		}
	}
	return rows, v.OrderBy, nil
}

func normalizeZentaoStatus(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "closed"
	}
	switch value {
	case "closed", "active", "resolved", "unclosed", "all":
		return value, nil
	default:
		return "", fmt.Errorf("Bug 状态仅支持已关闭、激活、已解决、未关闭或全部")
	}
}

func zentaoStatusMatches(selected, actual string) bool {
	return selected == "all" || actual == selected || (selected == "unclosed" && (actual == "active" || actual == "resolved"))
}

// Scan each date independently: an old close date may still have a recent
// edit, and vice versa. A server-confirmed descending order permits an early
// boundary stop; if order metadata is absent, scan normally (never skip data).
func (z *zentaoLegacy) filteredBugs(ctx context.Context, ids []int, baseline, status string) (map[string]zentaoBug, error) {
	result := map[string]zentaoBug{}
	browseType := map[string]string{"active": "unresolved", "resolved": "toclosed", "unclosed": "unclosed"}[status]
	if browseType == "" {
		browseType = "all"
	} // 16.0 has no native "closed" browse type.
	fields := []string{"id"}
	if baseline != "" {
		fields = []string{"lastEditedDate", "closedDate"}
	}
	for _, product := range ids {
		for _, field := range fields {
			seen := map[string]bool{}
			previousMin := ""
			for page := 1; page <= 101; page++ {
				rows, reportedOrder, err := z.bugPage(ctx, product, page, browseType, field+"_desc")
				if err != nil {
					return nil, err
				}
				if page == 101 && len(rows) > 0 {
					return nil, fmt.Errorf("产品 %d 的历史扫描超过 10000 条（不是日期范围内命中数）；请填写更近日期。若禅道未返回倒序信息，需检查接口排序；本次未保存部分结果", product)
				}
				pageMin, pageMax, datesValid := "", "", true
				for _, bug := range rows {
					id := string(bug.ID)
					if n, e := strconv.ParseInt(id, 10, 64); e != nil || n < 1 || bug.Title == "" {
						return nil, fmt.Errorf("禅道返回无效 Bug ID 或标题")
					}
					if seen[id] {
						return nil, fmt.Errorf("禅道分页重复，请检查 pageID 参数；未保存本次结果")
					}
					seen[id] = true
					if zentaoStatusMatches(status, bug.Status) && (baseline == "" || bug.LastEditedDate >= baseline || bug.ClosedDate >= baseline) {
						result[id] = bug
					}
					if baseline != "" {
						date := bug.LastEditedDate
						if field == "closedDate" {
							date = bug.ClosedDate
						}
						if date == "" || strings.HasPrefix(date, "0000-00-00") {
							date = "0000-00-00"
						} else if len(date) < 10 {
							datesValid = false
						} else if _, e := time.Parse("2006-01-02", date[:10]); e != nil {
							datesValid = false
						}
						if pageMin == "" || date < pageMin {
							pageMin = date
						}
						if date > pageMax {
							pageMax = date
						}
					}
				}
				if baseline != "" && reportedOrder == field+"_desc" && datesValid {
					if previousMin != "" && pageMax > previousMin {
						return nil, fmt.Errorf("禅道返回的日期倒序分页不稳定，请重试；未保存部分结果")
					}
					if len(rows) == 0 || pageMax < baseline {
						break
					}
					previousMin = pageMin
				} else {
					previousMin = ""
				}
				if len(rows) < 100 {
					break
				}
			}
		}
	}
	return result, nil
}

func zentaoProductIDs(c *ResourceConnection) ([]int, error) {
	ids := []int{}
	seen := map[int]bool{}
	for _, raw := range strings.Split(c.Config["product_ids"], ",") {
		id, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || id < 1 {
			return nil, fmt.Errorf("产品 ID 必须为正整数")
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) > 20 {
		return nil, fmt.Errorf("最多同步 20 个产品")
	}
	return ids, nil
}

type IssueSyncState struct {
	Connection string `json:"connection"`
	LastAt     int64  `json:"last_at"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
}

var issueSyncLocks sync.Map

func (s *Store) issueSyncStates() []IssueSyncState {
	out := []IssueSyncState{}
	rows, err := s.db.Query(`SELECT connection,last_at,status,detail FROM issue_sync_state ORDER BY connection`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v IssueSyncState
		if rows.Scan(&v.Connection, &v.LastAt, &v.Status, &v.Detail) == nil {
			out = append(out, v)
		}
	}
	return out
}

func (s *Store) syncZentao(ctx context.Context, name, baseline, actor string, statusOverride ...string) (state IssueSyncState, err error) {
	key := s.dataDir + "\x00" + name
	if _, loaded := issueSyncLocks.LoadOrStore(key, true); loaded {
		return state, fmt.Errorf("该禅道连接正在同步")
	}
	defer issueSyncLocks.Delete(key)
	c := s.GetConnection(name)
	if c == nil || c.Kind != "zentao" {
		return state, fmt.Errorf("禅道连接不存在")
	}
	if baseline == "" {
		baseline = c.Config["baseline"]
	}
	if baseline != "" {
		if _, err = time.Parse("2006-01-02", baseline); err != nil {
			return state, fmt.Errorf("日期基线格式为 YYYY-MM-DD")
		}
	}
	selectedStatus := c.Config["bug_status"]
	if len(statusOverride) > 0 && strings.TrimSpace(statusOverride[0]) != "" {
		selectedStatus = statusOverride[0]
	}
	selectedStatus, err = normalizeZentaoStatus(selectedStatus)
	if err != nil {
		return state, err
	}
	state = IssueSyncState{Connection: name, LastAt: time.Now().Unix(), Status: "failed"}
	defer func() {
		if err != nil {
			state.Detail = err.Error()
		}
		_, saveErr := s.db.Exec(`INSERT INTO issue_sync_state(connection,last_at,status,detail) VALUES(?,?,?,?) ON CONFLICT(connection) DO UPDATE SET last_at=excluded.last_at,status=excluded.status,detail=excluded.detail`, state.Connection, state.LastAt, state.Status, state.Detail)
		if err == nil {
			err = saveErr
		}
		s.Audit(actor, "sync", "zentao", name, map[string]any{"status": state.Status, "detail": state.Detail})
	}()
	z, err := s.connectionZentao(ctx, c)
	if err != nil {
		return state, err
	}
	ids, err := zentaoProductIDs(c)
	if err != nil {
		return state, fmt.Errorf("同步 Bug 前请在禅道连接中填写有效产品 ID")
	}
	// Fetch first, then persist in one transaction: a failed page cannot advance
	// the successful sync baseline or leave a partly refreshed issue pool.
	bugs, err := z.filteredBugs(ctx, ids, baseline, selectedStatus)
	if err != nil {
		return state, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return state, err
	}
	defer tx.Rollback()
	for id, bug := range bugs {
		var itemID int64
		e := tx.QueryRow(`SELECT work_item_id FROM external_work_items WHERE connection=? AND kind='bug' AND external_id=?`, name, id).Scan(&itemID)
		if e != nil && e != sql.ErrNoRows {
			return state, e
		}
		status := WorkItemOpen
		if bug.Status == "closed" {
			status = WorkItemClosed
		}
		link := z.bugURL(id)
		if e == sql.ErrNoRows {
			r, e := tx.Exec(`INSERT INTO work_items(source,external_id,kind,title,url,external_status,description,status,owner,created_at,updated_at,assigned_to,opened_by,resolved_by,closed_by) VALUES(?,?,'bug',?,?,?,?,?,?,?,?,?,?,?,?)`, "zentao:"+name, id, bug.Title, link, bug.Status, bug.Steps, status, actor, state.LastAt, state.LastAt, strings.TrimSpace(bug.AssignedTo), strings.TrimSpace(bug.OpenedBy), strings.TrimSpace(bug.ResolvedBy), strings.TrimSpace(bug.ClosedBy))
			if e != nil {
				return state, e
			}
			itemID, _ = r.LastInsertId()
			if _, e = tx.Exec(`INSERT INTO external_work_items(connection,kind,external_id,work_item_id) VALUES(?,'bug',?,?)`, name, id, itemID); e != nil {
				return state, e
			}
		} else {
			if _, e = tx.Exec(`UPDATE work_items SET title=?,url=?,external_status=?,description=?,status=?,updated_at=?,assigned_to=?,opened_by=?,resolved_by=?,closed_by=? WHERE id=?`, bug.Title, link, bug.Status, bug.Steps, status, state.LastAt, strings.TrimSpace(bug.AssignedTo), strings.TrimSpace(bug.OpenedBy), strings.TrimSpace(bug.ResolvedBy), strings.TrimSpace(bug.ClosedBy), itemID); e != nil {
				return state, e
			}
		}
		if err = saveIssueFields(tx, itemID, issueFields(c, string(bug.Severity), string(bug.Priority), string(bug.Resolution), bug.ClosedDate)); err != nil {
			return state, err
		}
	}
	if err = tx.Commit(); err != nil {
		return state, err
	}
	statusLabel := map[string]string{"closed": "已关闭", "active": "激活", "resolved": "已解决", "unclosed": "未关闭", "all": "全部状态"}[selectedStatus]
	baselineLabel := baseline
	if baselineLabel == "" {
		baselineLabel = "全部历史"
	}
	state.Status, state.Detail = "success", fmt.Sprintf("已更新 %d 个 Bug（状态：%s，日期基线：%s）；关闭状态与上线状态分别管理", len(bugs), statusLabel, baselineLabel)
	return state, nil
}

func registerIntegrationRoutes(mux *http.ServeMux, s *Store) {
	registerRedisRoutes(mux, s)
	registerNacosRoutes(mux, s)
	registerDataSyncRoutes(mux, s)
	registerIssueUserRoutes(mux, s)
	mux.HandleFunc("GET /api/sql-executions", func(w http.ResponseWriter, r *http.Request) { writeIntegrationJSON(w, s.SQLLedger(), nil) })
	mux.HandleFunc("GET /api/work-item-sources", func(w http.ResponseWriter, r *http.Request) {
		writeIntegrationJSON(w, workItemSourceCapabilities(), nil)
	})
	states := func(w http.ResponseWriter, r *http.Request) { writeIntegrationJSON(w, s.issueSyncStates(), nil) }
	mux.HandleFunc("GET /api/work-item-sync", states)
	mux.HandleFunc("GET /api/issue-sync", states) // Compatibility for existing clients.
	syncItems := func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Baseline string `json:"baseline"`
			Status   string `json:"status"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); e != nil {
			writeIntegrationJSON(w, nil, fmt.Errorf("同步参数无效"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		actor := strings.TrimSpace(r.Header.Get("X-User"))
		if actor == "" {
			actor = "local"
		}
		state, err := s.syncWorkItems(ctx, r.PathValue("name"), req.Baseline, actor, req.Status)
		writeIntegrationJSON(w, state, err)
	}
	mux.HandleFunc("POST /api/work-item-sync/{name}", syncItems)
	mux.HandleFunc("POST /api/issue-sync/{name}", syncItems)
	mux.HandleFunc("POST /api/changes/{id}/sql-preview", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Environment string `json:"environment"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); e != nil {
			writeIntegrationJSON(w, nil, fmt.Errorf("预检参数无效"))
			return
		}
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		plan, err := s.prepareSQLNode(ctx, "preview", []int64{id}, req.Environment)
		writeIntegrationJSON(w, plan, err)
	})
}
func writeIntegrationJSON(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(value)
}

// Scheduled sync is read-only externally. Failed syncs retain the old issue pool.
func (s *Store) syncDueIssues(now time.Time) {
	last := map[string]int64{}
	for _, v := range s.issueSyncStates() {
		last[v.Connection] = v.LastAt
	}
	for _, public := range s.Connections() {
		if public.Kind == "zentao" {
			continue
		} // Live list; never repopulate old snapshots.
		minutes, _ := strconv.Atoi(public.Config["sync_minutes"])
		if _, supported := workItemSources[public.Kind]; !supported || minutes < 1 || now.Unix()-last[public.Name] < int64(minutes*60) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		_, _ = s.syncWorkItems(ctx, public.Name, "", "scheduler", "")
		cancel()
	}
}
