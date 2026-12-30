package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Persist before sending any write. An interrupted/uncertain request is never
// automatically replayed, even across a process restart or concurrent calls.
type PlatformAction struct {
	UncertainTestDigest string         `json:"uncertain_test_digest,omitempty"`
	PriorUncertainID    string         `json:"prior_uncertain_id,omitempty"`
	ConsentSource       string         `json:"consent_source,omitempty"`
	TestingScenario     bool           `json:"testing_scenario,omitempty"`
	TestingServices     []string       `json:"testing_services,omitempty"`
	Preview             map[string]any `json:"preview,omitempty"`
	ConfirmationReason  string         `json:"confirmation_reason,omitempty"`
	ID                  string         `json:"confirmation_id"`
	TokenID             string         `json:"token_id"`
	Owner               string         `json:"owner"`
	Tool                string         `json:"tool"`
	Scope               string         `json:"scope"`
	State               string         `json:"state"`
	ExpiresAt           int64          `json:"expires_at"`
	Method              string         `json:"method"`
	Path                string         `json:"path"`
	Query               url.Values     `json:"query,omitempty"`
	Body                map[string]any `json:"body"`
	BaselinePath        string         `json:"baseline_path"`
	BaselineQuery       url.Values     `json:"baseline_query,omitempty"`
	BaselineService     string         `json:"baseline_service,omitempty"`
	BaselineField       string         `json:"baseline_field,omitempty"`
	Baseline            string         `json:"baseline"`
	Result              any            `json:"result,omitempty"`
	Error               string         `json:"error,omitempty"`
}

const bugCloseAtSource = "请由测试人员在禅道验收通过后关闭 Bug，DevOps 会读取来源状态"

func validBugAction(a string) bool {
	switch a {
	case "resolve", "activate", "assignTo", "comment":
		return true
	}
	return false
}
func (s *ToolService) actionBaseline(ctx context.Context, t *AccessToken, a *PlatformAction) (string, error) {
	if a.Tool == "retry_delivery_deployment" {
		p, err := s.deploymentRetry(ctx, t, map[string]any{"run_id": a.Preview["run_id"], "environment": a.Query.Get("environment"), "release_id": a.Body["release_id"]}, nil)
		if err != nil {
			return "", err
		}
		return stringArg(p, "retry_digest"), nil
	}
	if a.Tool == "sync_api_handoff" {
		p, err := s.previewHandoff(ctx, t, a.Body)
		if err != nil {
			return "", err
		}
		return stringArg(p, "digest"), nil
	}
	if boundOperationPath(a.Tool) != "" {
		v, err := s.platformRequest(ctx, t, "POST", a.BaselinePath, nil, a.Body)
		if err != nil {
			return "", err
		}
		return stringArg(mapValue(v), "digest"), nil
	}
	if a.Tool == "save_api_test_case" && a.Path == apiTestCaseBatchPath {
		_, digest, err := s.previewTestCaseBatch(ctx, t, a)
		return digest, err
	}
	if a.Tool == "mark_independent_changes_ready" {
		result, err := s.platformRequest(ctx, t, "POST", a.Path+"/preview", nil, a.Body)
		if err != nil {
			return "", err
		}
		return stringArg(mapValue(result), "digest"), nil
	}
	if a.Tool == "deploy_service" || a.Tool == "publish_delivery" && a.Path == "/api/service-deployments" {
		v, e := s.platformRequest(ctx, t, "POST", "/api/service-deployments/preview", nil, a.Body["spec"])
		if e != nil {
			return "", e
		}
		return fingerprint(mapValue(v)["digest"]), nil
	}
	if a.Tool == "reauthorize_work_loop" {
		v, e := s.platformRequest(ctx, t, "POST", a.Path+"/preview", nil, map[string]any{"revision": a.Body["revision"], "spec": a.Body["spec"]})
		if e != nil {
			return "", e
		}
		return fingerprint(mapValue(v)["digest"]), nil
	}
	if a.Tool == "create_work_loop" || a.Tool == "create_change_tracking" {
		v, e := s.platformRequest(ctx, t, "POST", "/api/work-loops/preview", nil, a.Body["spec"])
		if e != nil {
			return "", e
		}
		return fingerprint(mapValue(v)["digest"]), nil
	}
	v, e := s.platformRequest(ctx, t, "GET", a.BaselinePath, a.BaselineQuery, nil)
	if e != nil {
		return "", e
	}
	if a.Tool == "save_api_test_case" && a.Method == "POST" && (a.Path == "/api/api-testing/cases" || a.Path == "/api/api-testing/scenario-cases") {
		v, e = newCaseBaseline(t, a, v)
		if e != nil {
			return "", e
		}
	}
	if a.BaselineService != "" {
		rows, _ := v.([]any)
		found := false
		for _, r := range rows {
			if stringArg(mapValue(r), "name") == a.BaselineService {
				v = r
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("应用不存在")
		}
	}
	if a.Tool == "trigger_build" && a.Query.Get("environment") != "" {
		policy := mapValue(v)
		binding := mapValue(policy["workflow_binding"])
		if stringArg(policy, "service") != stringArg(a.Body, "service") || stringArg(policy, "environment") != a.Query.Get("environment") || binding["protected"] == true || stringArg(binding, "purpose") == "production" {
			return "", fmt.Errorf("构建环境身份或保护策略已变化，请重新核对")
		}
	}
	if a.BaselineField != "" {
		v = mapValue(v)[a.BaselineField]
		if v == nil || v == "" {
			return "", fmt.Errorf("上游未返回编辑基线摘要")
		}
	}
	return fingerprint(v), nil
}
func (s *ToolService) prepareAction(ctx context.Context, t *AccessToken, name string, args map[string]any) (any, error) {
	if s.actions == nil {
		return nil, fmt.Errorf("操作确认存储不可用")
	}
	tool, _ := s.tool(name)
	a := PlatformAction{Tool: name, Scope: tool.Scope, Owner: t.Owner, TokenID: t.ID, State: "preview", Method: "POST", ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), Body: map[string]any{}}
	buf := make([]byte, 16)
	if _, e := rand.Read(buf); e != nil {
		return nil, e
	}
	a.ID = hex.EncodeToString(buf)
	switch name {
	case "mark_independent_changes_ready":
		a.Path = "/api/changes/readiness"
		a.Query = url.Values{"service": {stringArg(args, "service")}}
		a.Body = mapValue(cloneJSON(args))
		result, err := s.platformRequest(ctx, t, "POST", a.Path+"/preview", nil, a.Body)
		if err != nil {
			return nil, err
		}
		a.Preview = mapValue(result)
		a.Baseline = stringArg(a.Preview, "digest")
		if a.Baseline == "" {
			return nil, fmt.Errorf("未返回待就绪变更摘要")
		}
		a.Body["digest"] = a.Baseline
	case "deploy_service":
		if err := s.prepareServiceDeployment(ctx, t, args, &a); err != nil {
			return nil, err
		}
	case "reauthorize_work_loop":
		if err := s.prepareWorkLoopReauthorization(ctx, t, args, &a); err != nil {
			return nil, err
		}
	case "create_work_loop", "create_change_tracking":
		if err := s.prepareWorkLoop(ctx, t, args, &a); err != nil {
			return nil, err
		}
	case "create_delivery_run", "publish_delivery", "advance_delivery", "retry_delivery_deployment", "start_code_preparation", "resume_code_preparation", "retry_prepared_builds", "confirm_delivery_scope", "record_delivery_manual_step", "mark_work_item_changes_ready":
		if err := s.prepareDeliveryAction(ctx, t, name, args, &a); err != nil {
			return nil, err
		}
	case "maintain_change":
		if err := globalWorkScope(t); err != nil && stringArg(args, "action") != "ready" {
			return nil, err
		}
		cid, err := positiveID(args, "change_id")
		if err != nil {
			return nil, err
		}
		service := stringArg(args, "service")
		a.Path = "/api/changes/" + cid + "/maintenance"
		a.BaselinePath = a.Path
		a.BaselineQuery = url.Values{"service": {service}}
		a.BaselineField = "digest"
		body := mapValue(cloneJSON(args))
		delete(body, "change_id")
		preview, err := s.platformRequest(ctx, t, "POST", a.Path+"/preview", nil, body)
		if err != nil {
			return nil, err
		}
		a.Preview = mapValue(preview)
		a.Body = mapValue(a.Preview["request"])
		if a.Body == nil || a.Body["digest"] != args["digest"] {
			return nil, fmt.Errorf("未返回原摘要冻结的维护请求")
		}
		a.Baseline = fingerprint(args["digest"])
		a.Query = url.Values{"service": {service}}
	case "trigger_xxl_job_once", "apply_es_mapping", "configure_application_resources", "configure_resource_connection":
		if err := s.prepareResourceAction(ctx, t, name, args, &a); err != nil {
			return nil, err
		}
	case "configure_api_testing", "verify_api_authentication", "execute_api_test", "save_api_test_case", "save_api_test_layout", "save_api_test_suite", "stop_api_test_run":
		if err := s.prepareTestingAction(ctx, t, name, args, &a); err != nil {
			return nil, err
		}
		if bugID := intArg(args, "bug_id", 0); name == "execute_api_test" && bugID > 0 {
			bug, err := s.regressionBug(ctx, t, bugID)
			if err != nil {
				return nil, err
			}
			a.Preview["regression_bug"] = bug
			a.Body["bug_id"] = bugID
		}
	case "sync_api_handoff":
		p, err := s.previewHandoff(ctx, t, args)
		if err != nil {
			return nil, err
		}
		if p["state"] == "empty" || p["state"] == "unchanged" {
			return p, nil
		}
		if p["state"] != "create" && p["state"] != "update" {
			return nil, fmt.Errorf("清单预览状态无效")
		}
		a.Path = handoffPath + "/sync"
		a.Query = url.Values{"service": {stringArg(args, "service")}, "environment": {stringArg(args, "environment")}}
		a.Preview = p
		a.Baseline = stringArg(p, "digest")
		a.Body = mapValue(cloneJSON(args))
		a.Body["expected_digest"] = a.Baseline
	case "report_api_document", "patch_api_document":
		var preview any
		var err error
		if name == "patch_api_document" {
			preview, err = s.prepareDocumentPatch(ctx, t, args, &a)
		} else {
			preview, err = s.prepareDocumentReport(ctx, t, args, &a)
		}
		if err != nil {
			return nil, err
		}
		doc := mapValue(preview)
		a.Preview = map[string]any{"maintainer_changes": doc["maintainer_changes"], "summary": doc["summary"], "truncated": doc["truncated"]}
		stored, err := s.actions.storeAction(a)
		if err != nil {
			return nil, err
		}
		if stored.State != "preview" {
			return s.actions.actionStatus(t, stored.ID)
		}
		result := map[string]any{"confirmation_id": stored.ID, "tool": name, "state": "preview", "expires_at": stored.ExpiresAt, "actor": stored.Owner, "preview": preview, "warning": "尚未入库。请核对应用、环境、差异及重复状态。"}
		attachPreviewContext(stored, result)
		return describeInstruction(stored, result), nil
	case "attach_source_work_item":
		if e := globalWorkScope(t); e != nil {
			return nil, e
		}
		id := stringArg(args, "external_id")
		for _, r := range id {
			if r < '0' || r > '9' {
				return nil, fmt.Errorf("来源 Bug 编号必须是数字")
			}
		}
		a.Path = "/api/research/work-items/attach"
		a.Body = map[string]any{"connection": stringArg(args, "connection"), "external_id": id, "kind": stringArg(args, "kind")}
		a.BaselinePath = "/api/research/work-items/sources"
	case "change_work_item_state":
		if e := globalWorkScope(t); e != nil {
			return nil, e
		}
		id, e := positiveID(args, "work_item_id")
		if e != nil {
			return nil, e
		}
		action := stringArg(args, "action")
		if action == "close" {
			return nil, fmt.Errorf("%s", bugCloseAtSource)
		}
		if !validBugAction(action) {
			return nil, fmt.Errorf("不支持的 Bug 操作")
		}
		a.Path = "/api/research/work-items/" + id + "/actions"
		a.BaselinePath = "/api/research/work-items/" + id + "/action-options"
		a.BaselineQuery = url.Values{"action": {action}}
		a.BaselineField = "digest"
		v, e := s.platformRequest(ctx, t, "GET", a.BaselinePath, a.BaselineQuery, nil)
		if e != nil {
			return nil, e
		}
		digest := stringArg(mapValue(v), "digest")
		if digest == "" {
			return nil, fmt.Errorf("来源未提供摘要，不能安全回写")
		}
		a.Baseline = fingerprint(digest)
		for k, v := range args {
			if k != "work_item_id" {
				a.Body[k] = v
			}
		}
		a.Body["operation_id"] = a.ID
		a.Body["expected_digest"] = digest
	case "add_work_item_changes", "report_changes":
		var rows []any
		digest := ""
		_, associated := args["work_item_id"]
		if name == "add_work_item_changes" || associated {
			if e := globalWorkScope(t); e != nil {
				return nil, e
			}
			id, e := positiveID(args, "work_item_id")
			if e != nil {
				return nil, e
			}
			a.Method = "PUT"
			a.Path = "/api/work-items/" + id + "/delivery-content"
			a.BaselinePath = a.Path
			a.BaselineField = "digest"
			v, e := s.platformRequest(ctx, t, "GET", a.BaselinePath, nil, nil)
			if e != nil {
				return nil, e
			}
			current := mapValue(v)
			digest = stringArg(current, "digest")
			if digest == "" {
				return nil, fmt.Errorf("交付草稿缺少摘要")
			}
			a.Baseline = fingerprint(digest)
			a.Preview, e = s.changeWorkItemPreview(ctx, t, id)
			if e != nil {
				return nil, e
			}
			// Omitted items are preserved by SaveWorkDelivery. Resubmitting them
			// would incorrectly edit ready items or another contributor's draft.
		} else {
			a.Path = "/api/changes/batch"
			a.BaselinePath = "/api/services"
			a.BaselineService = stringArg(args, "service")
		}
		newRows, _ := args["changes"].([]any)
		if len(newRows) < 1 || len(newRows) > 50 {
			return nil, fmt.Errorf("一次登记 1–50 项变更")
		}
		allowed := map[string]bool{"kind": true, "title": true, "service": true, "reference": true, "summary": true, "risk_level": true, "rollback_plan": true, "sql": true, "nacos": true, "redis": true, "delivery_ownership": true}
		allowed["prerequisites"] = true
		allowed["xxl_job"] = true
		allowed["elasticsearch"] = true
		for _, r := range newRows {
			c := mapValue(cloneJSON(r))
			if len(c) == 0 || stringArg(c, "title") == "" {
				return nil, fmt.Errorf("变更标题必填")
			}
			for k := range c {
				if !allowed[k] {
					return nil, fmt.Errorf("新增变更不允许字段 %s", k)
				}
			}
			if err := validateChangeShape(changeDraftSchema(), c, "changes"); err != nil {
				return nil, err
			}
			if name == "report_changes" {
				service := stringArg(args, "service")
				if actual := stringArg(c, "service"); actual != "" && actual != service {
					return nil, fmt.Errorf("变更应用与本次上报应用不一致")
				}
				c["service"] = service
			}
			switch stringArg(c, "kind") {
			case "code", "artifact", "mysql", "nacos", "redis", "manual", "elasticsearch", "xxl_job":
			default:
				return nil, fmt.Errorf("变更类型无效")
			}
			if service := stringArg(c, "service"); service != "" {
				if e := t.Allows(service, ""); e != nil {
					return nil, e
				}
			}
			c["status"] = "draft"
			if a.Method == "PUT" {
				if c["delivery_ownership"] == nil {
					c["delivery_ownership"] = map[string]any{"mode": "draft"}
				}
			} else if c["delivery_ownership"] != nil {
				return nil, fmt.Errorf("独立变更不能指定交付归属，请先关联工作项")
			}
			rows = append(rows, c)
		}
		a.Body = map[string]any{"changes": rows}
		if name == "report_changes" {
			if a.Preview == nil {
				a.Preview = map[string]any{"association": "独立草稿"}
			}
			a.Preview["service"] = stringArg(args, "service")
			a.Preview["count"] = len(rows)
			a.Preview["result_status"] = "draft"
		}
		if digest != "" {
			a.Body["digest"] = digest
		}
		if raw, err := json.Marshal(a.Body); err != nil || len(raw) > 2<<20 {
			return nil, fmt.Errorf("批量变更内容不能超过 2 MiB")
		}
	case "trigger_build":
		service, branch := stringArg(args, "service"), stringArg(args, "branch")
		if e := t.Allows(service, ""); e != nil {
			return nil, e
		}
		if strings.ContainsAny(branch, "\r\n\x00") || strings.HasPrefix(branch, "-") || len(branch) > 255 {
			return nil, fmt.Errorf("构建分支无效")
		}
		a.Path = "/api/pipeline/runs"
		a.Body = map[string]any{"service": service, "branch": branch, "auto_deploy": false}
		a.BaselinePath = "/api/services"
		a.BaselineService = service
		if environment := stringArg(args, "environment"); environment != "" {
			a.Query = url.Values{"service": {service}, "environment": {environment}}
			policy, err := s.platformRequest(ctx, t, "GET", "/api/services/"+url.PathEscape(service)+"/environments/"+url.PathEscape(environment)+"/code-policy", nil, nil)
			if err != nil {
				return nil, err
			}
			p := mapValue(policy)
			binding := mapValue(p["workflow_binding"])
			if binding["protected"] == true || stringArg(binding, "purpose") == "production" {
				return nil, fmt.Errorf("MCP构建仅支持非受保护开发/测试环境")
			}
			if stringArg(p, "service") != service || stringArg(p, "environment") != environment || stringArg(p, "policy_digest") == "" {
				return nil, fmt.Errorf("未返回准确环境的构建契约")
			}
			code := mapValue(p["code_policy"])
			target := stringArg(code, "target_branch")
			if p["requires_scope_resolution"] == true || strings.Contains(target, "{") {
				return nil, fmt.Errorf("环境分支依赖交付范围，请使用统一交付代码准备")
			}
			if target != "" && branch != target {
				return nil, fmt.Errorf("环境目标分支为 %s；需求源不能代替环境构建目标，请使用统一交付代码准备", target)
			}
			a.Body["build_environment"] = environment
			a.Preview = map[string]any{"environment_policy": p, "merges_requirement_sources": false}
			a.BaselinePath = "/api/services/" + url.PathEscape(service) + "/environments/" + url.PathEscape(environment) + "/code-policy"
			a.BaselineService = ""
			a.BaselineField = "policy_digest"
			a.Baseline = fingerprint(p["policy_digest"])
		}
	default:
		return nil, fmt.Errorf("不支持的写操作")
	}
	if a.Path == "/api/service-deployments" {
		if id := stringArg(a.Preview, "original_task_id"); id != "" {
			return s.callServiceDeployment(ctx, t, "get_service_deployment", map[string]any{"task_id": id})
		}
	}
	if a.Baseline == "" {
		var e error
		a.Baseline, e = s.actionBaseline(ctx, t, &a)
		if e != nil {
			return nil, e
		}
	}
	stored, e := s.actions.storeAction(a)
	if e != nil {
		return nil, e
	}
	if stored.State == "uncertain" && s.reconcilePublication(ctx, t, stored.ID) {
		receipt, err := s.actions.actionStatus(t, stored.ID)
		if err != nil || mapValue(receipt)["state"] != "not_submitted" {
			return receipt, err
		}
		stored, e = s.actions.storeAction(a)
		if e != nil {
			return nil, e
		}
	}
	a = stored
	if a.State != "preview" {
		return s.actions.actionStatus(t, a.ID)
	}
	if a.Preview["difference"] != nil {
		return publicationConfirmation(a), nil
	}
	service := a.Query.Get("service")
	if name == "report_changes" {
		service = stringArg(a.Preview, "service")
	}
	result := map[string]any{"confirmation_id": a.ID, "tool": name, "state": "preview", "expires_at": a.ExpiresAt, "actor": a.Owner, "request": a.Body, "preview": a.Preview, "service": service, "environment": a.Query.Get("environment"), "warning": "尚未执行。请向用户展示此操作与目标，明确同意后调用 confirm_platform_action；不自动重放未知结果。"}
	attachPreviewContext(a, result)
	return describePublication(a, describeInstruction(a, result)), nil
}
func (s *TokenStore) addAction(a PlatformAction) error {
	_, err := s.storeAction(a)
	return err
}
func (s *TokenStore) storeAction(a PlatformAction) (PlatformAction, error) {
	a.Body = mapValue(cloneJSON(a.Body))
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []PlatformAction{}
	// A test request carries the confirmation ID as the upstream request ID.
	// Share it between concurrent previews so a second window cannot turn a
	// missing response into a second invocation. A completed run may be
	// intentionally rerun with a new preview.
	// Reuse only an identical pending operation. A completed write can be a new request.
	runDigest := ""
	// Creates with identical content may express different intent. Only reuse
	// previews for immutable documents or updates to a known resource.
	reusable := a.Tool == "sync_api_handoff" || a.Tool == "configure_application_resources" && isNewESReference(a) || boundOperationPath(a.Tool) != "" || a.Method == "PUT" || a.Tool == "report_api_document" || a.Tool == "patch_api_document" || a.Tool == "maintain_change"
	if a.Tool == "execute_api_test" || a.Tool == "retry_delivery_deployment" || (reusable && operationInstruction(a) != "") {
		runDigest = operationReviewDigest(a)
	}
	now := time.Now().Unix()
	active := 0
	// Keep the latest 100 dormant release intents separately from the active
	// limit. Never evict an unresolved write to make room for a new preview.
	keepFrom, dormant := 0, 0
	for i := len(s.data.Actions) - 1; i >= 0; i-- {
		old := s.data.Actions[i]
		if old.ExpiresAt <= now && old.renewablePublication() && old.State != "executing" && old.State != "uncertain" {
			dormant++
			if dormant > 100 {
				keepFrom = i + 1
				break
			}
		}
	}
	for index, old := range s.data.Actions {
		if old.ExpiresAt <= now && !old.renewablePublication() && old.State == "uncertain" {
			// Expiring the preview must not discard an unresolved write.
			// Keep only the identifying receipt, never the input samples.
			digest := old.UncertainTestDigest
			if digest == "" {
				digest = operationReviewDigest(old)
			}
			if a.Tool == old.Tool && operationReviewDigest(a) == digest && old.TokenID == a.TokenID && old.Owner == a.Owner {
				a.PriorUncertainID = old.ID
			}
			rows = append(rows, PlatformAction{ID: old.ID, TokenID: old.TokenID, Owner: old.Owner, Tool: old.Tool, State: old.State, ExpiresAt: old.ExpiresAt, UncertainTestDigest: digest})
			continue
		}
		if old.Tool == a.Tool && old.TokenID == a.TokenID && old.Owner == a.Owner && (old.State == "executing" || old.State == "uncertain") && operationReviewDigest(a) == operationReviewDigest(old) {
			return old, nil
		}
		live := old.ExpiresAt > now || old.State == "executing"
		if live || old.renewablePublication() && (old.State == "uncertain" || index >= keepFrom) {
			if runDigest != "" && old.Tool == a.Tool && old.TokenID == a.TokenID && old.Owner == a.Owner &&
				(old.State == "preview" || old.State == "executing" || old.State == "uncertain") && operationReviewDigest(old) == runDigest {
				authorized := operationInstruction(old) != "" || a.Tool == "retry_delivery_deployment" && releaseInstructionScope(old) != nil
				if a.Tool == "execute_api_test" || authorized && fingerprint(old.Preview) == fingerprint(a.Preview) {
					return old, nil
				}
			}
			if a.Tool == "advance_service_deployment" && old.Tool == a.Tool && old.State != "superseded" && old.State != "stale" && old.Owner == a.Owner && old.TokenID == a.TokenID && old.Path == a.Path && old.Baseline == a.Baseline {
				return old, nil
			}
			if a.renewablePublication() && (old.State == "preview" || old.State == "executing" || old.State == "uncertain") && old.Tool == a.Tool && old.Path == a.Path && old.TokenID == a.TokenID && old.Owner == a.Owner && old.Baseline == a.Baseline && old.Query.Encode() == a.Query.Encode() {
				return old, nil
			}
			rows = append(rows, old)
			if live {
				active++
			}
		}
	}
	if active >= 100 {
		return a, fmt.Errorf("待确认操作过多，请先处理已有操作")
	}
	original := s.data.Actions
	s.data.Actions = append(rows, a)
	if err := s.saveLocked(); err != nil {
		s.data.Actions = original
		return a, err
	}
	return a, nil
}
func (s *TokenStore) actionStatus(t *AccessToken, id string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Actions {
		if a.ID == id && a.TokenID == t.ID && a.Owner == t.Owner {
			if a.State == "superseded" {
				for _, replacement := range s.data.Actions {
					if replacement.ID == stringArg(mapValue(a.Result), "confirmation_id") && replacement.Owner == a.Owner && replacement.TokenID == a.TokenID && replacement.State == "preview" {
						if replacement.Tool == "deploy_service" || replacement.Tool == "publish_delivery" {
							if err := releasePreviewAccess(t, replacement); err != nil {
								return nil, err
							}
						}
						return map[string]any{"confirmation_id": a.ID, "state": a.State, "result": publicationConfirmation(replacement)}, nil
					}
				}
			}
			receipt := map[string]any{"confirmation_id": a.ID, "tool": a.Tool, "state": a.State, "expires_at": a.ExpiresAt, "result": a.Result, "error": a.Error, "reason": a.ConfirmationReason, "consent_source": a.ConsentSource, "message": "executing / uncertain 表示须先核对平台记录，不得重新发送写入；Bug 操作可使用同 ID 查询来源回写记录。"}
			if a.State == "preview" && (a.Tool == "deploy_service" || a.Tool == "publish_delivery") {
				if err := releasePreviewAccess(t, a); err != nil {
					return nil, err
				}
				receipt["preview"] = a.Preview
				receipt["environment"] = a.Query.Get("environment")
				if a.Preview["difference"] != nil {
					return publicationConfirmation(a), nil
				}
			}
			attachActionContext(t, a, receipt)
			if a.State == "not_submitted" || mapValue(a.Result)["admission"] == "success" {
				if err := releasePreviewAccess(t, a); err != nil {
					return nil, err
				}
				describeAdmission(a, receipt)
				return receipt, nil
			}
			if a.State == "uncertain" && a.Path == "/api/service-deployments" && strings.Contains(a.Error, "不能另起流程") {
				review := publicationReviewRows(publicationActionReview(a))
				if len(review) == 1 {
					for changeID, change := range review {
						if changeID > 0 && stringArg(change, "service") != "" {
							receipt["next_action"] = map[string]any{"tool": "get_service_deployment", "arguments": map[string]any{"change_id": changeID, "service": change["service"], "environment": a.Query.Get("environment"), "preview_preparation_retry": true}}
							receipt["message"] = "原准备单占用此变更。请按此入口只读核对原任务、失败回执和最新基线；用户已同意同一差异时从原单接续。"
						}
					}
				}
			}
			return describePublication(a, receipt), nil
		}
	}
	return nil, fmt.Errorf("本令牌没有此操作")
}

// Inspect only the identity-bound frozen target, before claiming a write.
func (s *TokenStore) confirmationEnvironment(t *AccessToken, id string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Actions {
		if a.ID == id && a.TokenID == t.ID && a.Owner == t.Owner {
			return a.Query.Get("environment"), a.Body["confirm_protected"] == true, nil
		}
	}
	return "", false, fmt.Errorf("本令牌没有此操作")
}

func (s *TokenStore) claimAction(t *AccessToken, id string, reason ...string) (PlatformAction, bool, error) {
	return s.claimAuthorizedAction(t, id, nil, reason...)
}

func (s *TokenStore) claimAuthorizedAction(t *AccessToken, id string, instruction any, reason ...string) (PlatformAction, bool, error) {
	return s.claimWithInstruction(t, id, instruction, nil, reason...)
}
func (s *TokenStore) claimWithInstruction(t *AccessToken, id string, instruction, operation any, reason ...string) (PlatformAction, bool, error) {
	if instruction != nil && operation != nil {
		return PlatformAction{}, false, fmt.Errorf("发布和普通操作的授权不可混用")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Actions {
		a := &s.data.Actions[i]
		if a.ID != id || a.TokenID != t.ID || a.Owner != t.Owner {
			continue
		}
		if !t.HasScope(a.Scope) {
			return *a, false, fmt.Errorf("令牌没有此写操作权限")
		}
		if a.State != "preview" {
			return *a, false, nil
		}
		if a.ExpiresAt <= time.Now().Unix() && !a.renewablePublication() {
			return *a, false, fmt.Errorf("确认已过期，请重新预览")
		}
		if instruction != nil {
			if err := validateReleaseInstruction(*a, instruction); err != nil {
				return *a, false, err
			}
			a.ConsentSource = "explicit_release_instruction"
		}
		if operation != nil {
			if err := validateOperationInstruction(*a, operation); err != nil {
				return *a, false, err
			}
			a.ConsentSource = "explicit_operation_instruction"
		}
		a.State = "executing"
		if len(reason) > 0 {
			a.ConfirmationReason = truncate(scrubString(reason[0]), 2000)
		}
		if e := s.saveLocked(); e != nil {
			a.State = "preview"
			a.ConsentSource, a.ConfirmationReason = "", ""
			return *a, false, e
		}
		return *a, true, nil
	}
	return PlatformAction{}, false, fmt.Errorf("本令牌没有此操作")
}
func (s *TokenStore) finishAction(id, state string, result any, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Actions {
		a := &s.data.Actions[i]
		if a.ID == id {
			a.State = state
			a.Result = result
			if err != nil {
				a.Error = truncate(scrubString(err.Error()), 500)
			}
			if a.PriorUncertainID != "" && (state == "success" || state == "uncertain") {
				// A separately confirmed run supersedes the old automatic-replay
				// guard. A stale preview does not resolve the previous uncertainty.
				for j, old := range s.data.Actions {
					if old.ID == a.PriorUncertainID && old.Owner == a.Owner && old.TokenID == a.TokenID && old.UncertainTestDigest != "" {
						s.data.Actions = append(s.data.Actions[:j], s.data.Actions[j+1:]...)
						break
					}
				}
			}
			return s.saveLocked()
		}
	}
	return fmt.Errorf("操作不存在")
}
func (s *ToolService) checkConfirmationEnvironment(ctx context.Context, t *AccessToken, env string, releaseInstruction bool) error {
	value, err := s.platformRequest(ctx, t, "GET", "/api/environments", nil, nil)
	if err != nil {
		return err
	}
	rows, _ := value.([]any)
	for _, v := range rows {
		row := mapValue(v)
		if stringArg(row, "name") == env && row["protected"] == false {
			if releaseInstruction && row["purpose"] != "development" && row["purpose"] != "test" {
				return fmt.Errorf("原指令仅适用于明确的非受保护开发/测试环境")
			}
			return nil
		}
	}
	return fmt.Errorf("受保护或无法核实的环境须填写操作原因")
}
func (s *ToolService) confirmAction(ctx context.Context, t *AccessToken, args map[string]any) (any, error) {
	if s.actions == nil {
		return nil, fmt.Errorf("确认存储不可用")
	}
	if args["confirm"] != true {
		return nil, fmt.Errorf("请明确确认这份操作预览")
	}
	id := stringArg(args, "confirmation_id")
	instruction, operation := args["release_instruction"], args["operation_instruction"]
	if stringArg(args, "reason") == "" || instruction != nil || operation != nil {
		env, protected, err := s.actions.confirmationEnvironment(t, id)
		if err != nil {
			return nil, err
		}
		if protected {
			return nil, fmt.Errorf("受保护环境须填写操作原因")
		}
		if env != "" {
			if err := s.checkConfirmationEnvironment(ctx, t, env, instruction != nil || operation != nil); err != nil {
				return nil, err
			}
		}
	}
	a, claimed, e := s.actions.claimWithInstruction(t, id, instruction, operation, stringArg(args, "reason"))
	if e != nil {
		return nil, e
	}
	if !claimed {
		return s.publicationStatus(ctx, t, id)
	}
	// Consent was validated and durably claimed. A disconnected MCP client
	// must not cancel the preflight or cut the deployment POST in half.
	if a.serviceAdmission() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 210*time.Second)
		defer cancel()
	}
	if a.renewablePublication() && a.ExpiresAt <= time.Now().Unix() && instruction == nil {
		if err := s.checkConfirmationEnvironment(ctx, t, a.Query.Get("environment"), true); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "change_work_item_state" && stringArg(a.Body, "action") == "close" {
		err := fmt.Errorf("%s", bugCloseAtSource)
		s.actions.finishAction(id, "stale", nil, err)
		return nil, err
	}
	if a.Tool == "publish_delivery" {
		if err := publicationAccess(t, a.Query.Get("environment")); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if strings.HasPrefix(a.Scope, "resources:") {
		if boundOperationPath(a.Tool) != "" && !canExecuteResource(t) {
			err := fmt.Errorf("资源执行授权已变化")
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if err := resourceAccess(t, a.Query.Get("service"), a.Query.Get("environment"), a.Tool == "configure_resource_connection"); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if strings.HasPrefix(a.Scope, "apitests:") {
		var accessErr error
		if a.TestingScenario {
			accessErr = scenarioAccess(t, a.Query.Get("environment"), a.TestingServices)
		} else {
			accessErr = testingAccess(t, a.Query.Get("service"), a.Query.Get("environment"))
		}
		if bugID := intArg(a.Body, "bug_id", 0); accessErr == nil && a.Tool == "execute_api_test" && bugID > 0 {
			_, accessErr = s.regressionBug(ctx, t, bugID)
		}
		if err := accessErr; err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if a.TestingScenario && a.Body["confirm_protected"] == true && t.role != "admin" {
			err := fmt.Errorf("受保护环境的管理员身份已变化")
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if a.Tool == "configure_api_testing" && t.role != "admin" {
			err := fmt.Errorf("管理员身份已变化")
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "report_api_document" || a.Tool == "patch_api_document" {
		if err := documentAccess(t, a.Query.Get("service"), a.Query.Get("environment"), true); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "create_work_loop" || a.Tool == "create_change_tracking" || a.Tool == "reauthorize_work_loop" {
		if err := workLoopAccess(t, mapValue(a.Body["spec"]), true); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "deploy_service" || a.Tool == "publish_delivery" && a.Path == "/api/service-deployments" {
		if err := deploymentGrantAccess(t, a.Preview); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if strings.HasPrefix(a.Scope, "delivery:") && a.Tool != "deploy_service" {
		var accessErr error
		if a.Tool == "resume_code_preparation" {
			accessErr = s.publicationRecoveryAccess(ctx, t, stringArg(a.Preview, "publication_task_id"), stringArg(mapValue(a.Preview["code_preparation"]), "id"), a.Query.Get("environment"))
		} else if a.Tool == "advance_service_deployment" {
			accessErr = s.unprotectedDeliveryEnvironment(ctx, t, a.Query.Get("environment"))
		} else {
			accessErr = s.deliveryEnvironment(ctx, t, a.Query.Get("environment"))
		}
		if err := accessErr; err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if (a.Tool == "advance_delivery" && mapValue(a.Preview["plan"])["preparation_request"] != nil || a.Tool == "start_code_preparation" || a.Tool == "resume_code_preparation" || a.Tool == "retry_prepared_builds") && !t.HasScope("delivery:prepare") {
			err := fmt.Errorf("代码准备权限已变化")
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if a.Tool == "confirm_delivery_scope" {
			if err := scopeConfirmationPeople(t, mapValue(a.Preview["confirmation_node"])); err != nil {
				s.actions.finishAction(id, "stale", nil, err)
				return nil, err
			}
		}
	}
	if a.Tool == "trigger_build" {
		if err := t.Allows(stringArg(a.Body, "service"), a.Query.Get("environment")); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "maintain_change" || a.Tool == "mark_independent_changes_ready" {
		if err := globalWorkScope(t); err != nil && a.Tool == "maintain_change" && stringArg(a.Body, "action") != "ready" {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		if err := t.Allows(a.Query.Get("service"), ""); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
	}
	if a.Tool == "mark_work_item_changes_ready" {
		if err := globalWorkScope(t); err != nil {
			s.actions.finishAction(id, "stale", nil, err)
			return nil, err
		}
		rows, _ := a.Body["changes"].([]any)
		for _, row := range rows {
			if err := t.Allows(stringArg(mapValue(row), "service"), ""); err != nil {
				s.actions.finishAction(id, "stale", nil, err)
				return nil, err
			}
		}
	}
	if a.Tool == "report_changes" || a.Tool == "add_work_item_changes" {
		if strings.HasPrefix(a.Path, "/api/work-items/") {
			if err := globalWorkScope(t); err != nil {
				s.actions.finishAction(id, "stale", nil, err)
				return nil, err
			}
		}
		rows, _ := a.Body["changes"].([]any)
		for _, row := range rows {
			if err := t.Allows(stringArg(mapValue(row), "service"), ""); err != nil {
				s.actions.finishAction(id, "stale", nil, err)
				return nil, err
			}
		}
	}
	baseline := a.Baseline
	if a.Tool == "advance_service_deployment" {
		var result any
		var handled bool
		result, handled, e = s.refreshPreparationRetry(ctx, t, a)
		if handled {
			return result, e
		}
	} else if a.Tool == "mark_independent_changes_ready" || a.Tool == "mark_work_item_changes_ready" {
		var result any
		var handled bool
		result, handled, e = s.refreshReadiness(ctx, t, &a)
		if handled {
			return result, e
		}
	} else if a.renewablePublication() || a.Tool == "deploy_service" || a.Tool == "publish_delivery" && (a.Path == "/api/service-deployments" || publicationSnapshot(a)["execution_digest"] != nil) {
		var result any
		var handled bool
		result, handled, e = s.refreshPublication(ctx, t, &a)
		if handled {
			return result, e
		}
	} else {
		baseline, e = s.actionBaseline(ctx, t, &a)
	}
	if e != nil || baseline != a.Baseline {
		if e == nil {
			e = fmt.Errorf("目标状态或配置已变化，请重新预览")
		}
		s.actions.finishAction(id, "stale", nil, e)
		return nil, e
	}
	v, e := s.platformRequest(ctx, t, a.Method, a.Path, a.Query, a.Body)
	state := "success"
	if e != nil {
		state = "uncertain"
	}
	if saveErr := s.actions.finishAction(id, state, scrubAny(v), e); saveErr != nil {
		return nil, fmt.Errorf("结果记录失败，请核对平台记录，不得自动重试")
	}
	if e != nil {
		if a.serviceAdmission() && s.reconcilePublication(context.WithoutCancel(ctx), t, id) {
			return s.actions.actionStatus(t, id)
		}
		return nil, fmt.Errorf("结果待核对，勿自动重放；confirmation_id=%s: %w", id, e)
	}
	return s.actions.actionStatus(t, id)
}
