package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
)

// Only bound resource identities cross the MCP boundary. The caller cannot
// supply a URL, a credential, an arbitrary scheduler operation or an ES body.
type boundOperation struct {
	Service     string    `json:"service"`
	Environment string    `json:"environment"`
	Alias       string    `json:"alias"`
	RequestID   string    `json:"request_id"`
	Expected    string    `json:"expected_digest,omitempty"`
	Mode        string    `json:"mode,omitempty"`
	Fields      []esField `json:"fields,omitempty"`
	TaskID      int       `json:"task_id,omitempty"`
	Handler     string    `json:"handler,omitempty"`
	Parameters  *string   `json:"parameters,omitempty"`
}

var operationRequestID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{15,63}$`)

func registerBoundOperations(mux *http.ServeMux, s *Store) {
	mux.HandleFunc("GET /api/resources/es-mapping", func(w http.ResponseWriter, r *http.Request) {
		if !deliveryManage(r, "") {
			deliveryWriteError(w, 403, "需要管理员权限")
			return
		}
		q := r.URL.Query()
		c, b, err := s.esTarget(r.Context(), q.Get("service"), q.Get("environment"), q.Get("alias"))
		if err != nil {
			deliveryWriteError(w, 400, err)
			return
		}
		result, err := s.readES(r.Context(), c, b)
		if err != nil {
			deliveryWriteError(w, 502, err)
			return
		}
		deliveryJSON(w, result)
	})
	for _, kind := range []string{"es-mapping", "xxl-trigger"} {
		for _, phase := range []string{"preview", "execute"} {
			mux.HandleFunc("POST /api/resources/"+kind+"/"+phase, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Work-Loop-Authority") != "mcp" || r.Header.Get("X-Work-Loop-Key-ID") == "" || !sameOrigin(r) || r.Header.Get("X-Role") != "admin" || deliveryActor(r) == "local" {
					deliveryWriteError(w, 403, "仅本人管理员身份可操作资源")
					return
				}
				var in boundOperation
				decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
				decoder.DisallowUnknownFields()
				if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF || !operationRequestID.MatchString(in.RequestID) || in.Service == "" || in.Alias == "" || in.Environment == "" || !s.allowsBoundResourceWrite(in.Service, in.Environment) {
					deliveryWriteError(w, 400, "请核对请求编号、应用和非受保护的开发/测试环境")
					return
				}
				if phase == "execute" && in.Expected == "" {
					deliveryWriteError(w, 400, "缺少冻结摘要")
					return
				}
				var result any
				var err error
				if kind == "es-mapping" {
					result, err = s.esOperation(r, in, phase == "execute")
				} else {
					result, err = s.triggerOperation(r, in, phase == "execute")
				}
				if err != nil {
					deliveryWriteError(w, 409, err)
					return
				}
				deliveryJSON(w, result)
			})
		}
	}
}

func (s *Store) triggerOperation(r *http.Request, in boundOperation, execute bool) (any, error) {
	if in.Mode != "" || len(in.Fields) > 0 || in.TaskID < 1 || in.Handler == "" || in.Parameters == nil || len(*in.Parameters) > 512 {
		return nil, fmt.Errorf("请指定任务、Handler 和本次参数，最多 512 字节")
	}
	binding, err := s.xxlJobBinding(in.Service, in.Environment, in.Alias)
	if err != nil {
		return nil, err
	}
	group, err := binding.group(r.Context())
	if err != nil {
		return nil, err
	}
	query := xxlGroupInput(group)
	query["task_id"] = in.TaskID
	var task XXLJobTask
	if err := xxlCall(r.Context(), binding.Connection, "task", query, &task); err != nil {
		return nil, err
	}
	if task.ID != in.TaskID || task.GroupID != group.ID || task.Handler != in.Handler || task.Revision == "" || task.GlueType != "BEAN" {
		return nil, fmt.Errorf("执行器、任务或 Handler 不匹配，或未返回可校验的 BEAN 任务修订")
	}
	expected := in.Expected
	in.Expected = ""
	digest := s.privateResourceDigest([]any{deliveryActor(r), in, s.connectionCheckFingerprint(binding.Connection), group.ID, group.AppName, task})
	if !execute {
		return map[string]any{"digest": digest, "request": in, "task": task, "executor": group.AppName, "one_time": true, "changes_schedule": false}, nil
	}
	if expected != digest {
		return nil, fmt.Errorf("任务配置、参数或执行目标已变化")
	}
	nonce := "mcp-" + s.privateResourceDigest(in.RequestID)[:40]
	receipt, err := s.triggerReviewedJob(r.Context(), binding, group, task.ID, deliveryActor(r), nonce, *in.Parameters, task.Revision)
	if err != nil {
		return nil, err
	}
	s.Audit(deliveryActor(r), "trigger-once", "xxl-job-task", fmt.Sprint(task.ID), map[string]any{"environment": in.Environment, "application": in.Service, "request_id": in.RequestID, "run_ids": receipt.RunIDs, "accepted": receipt.Accepted || len(receipt.RunIDs) > 0})
	next := "get_xxl_job_run"
	if len(receipt.RunIDs) == 0 {
		next = "list_xxl_job_runs"
	}
	return map[string]any{"request_id": in.RequestID, "task_id": task.ID, "handler": task.Handler, "accepted": true, "run_ids": receipt.RunIDs, "next_action": next, "changes_schedule": false}, nil
}

func (s *Store) esOperation(r *http.Request, in boundOperation, execute bool) (any, error) {
	if in.TaskID != 0 || in.Handler != "" || in.Parameters != nil {
		return nil, fmt.Errorf("ES 核验不接受任务参数")
	}
	c, b, err := s.esTarget(r.Context(), in.Service, in.Environment, in.Alias)
	if err != nil {
		return nil, err
	}
	before, err := s.readES(r.Context(), c, b)
	if err != nil {
		return nil, err
	}
	props, err := esAdditions(before, in.Mode, in.Fields)
	if err != nil {
		return nil, err
	}
	expected := in.Expected
	in.Expected = ""
	digest := s.privateResourceDigest([]any{deliveryActor(r), in, before.Ref})
	if !execute {
		return map[string]any{"digest": digest, "request": in, "before": before, "creates_alias": in.Mode == "create" && before.Alias != ""}, nil
	}
	if expected != digest {
		return nil, fmt.Errorf("索引、连接或映射已变化，请核对原目标")
	}
	key := "es-mapping:" + s.privateResourceDigest([]any{deliveryActor(r), in.RequestID})
	res, err := s.db.Exec("INSERT OR IGNORE INTO deploy_meta(key,value) VALUES(?,?)", key, digest)
	if err != nil {
		return nil, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return nil, fmt.Errorf("此请求已登记，请核对原映射，不重复发送")
	}
	s.Audit(deliveryActor(r), "mapping-"+in.Mode, "elasticsearch", before.Index, map[string]any{"service": in.Service, "environment": in.Environment, "request_id": in.RequestID, "digest": digest})
	if err := putESMapping(r.Context(), c, before, props); err != nil {
		return nil, err
	}
	after, err := s.readES(r.Context(), c, b)
	if err != nil || !after.Exists || before.Exists && before.uuid != after.uuid || after.Alias != "" && (!after.AliasBound || in.Mode == "create" && !after.WriteIndex) {
		return nil, fmt.Errorf("ES 写入后回读不完整，请核对原索引")
	}
	for _, field := range in.Fields {
		if !slices.ContainsFunc(after.Fields, func(f esField) bool {
			return f.Path == field.Path && f.Type == field.Type && (field.Analyzer == "" || f.Analyzer == field.Analyzer)
		}) {
			return nil, fmt.Errorf("ES 字段回读不一致，请核对原映射")
		}
	}
	return after, nil
}

func putESMapping(ctx context.Context, c *ResourceConnection, before esSnapshot, props map[string]*esProperty) error {
	path := "/" + before.Index + "/_mapping"
	payload := map[string]any{"properties": props}
	if !before.Exists {
		path = "/" + before.Index
		payload = map[string]any{"mappings": payload}
		if before.Alias != "" {
			payload["aliases"] = map[string]any{before.Alias: map[string]bool{"is_write_index": true}}
		}
	}
	data, _, err := esHTTP(ctx, c, path, payload)
	var ack struct {
		Acknowledged bool `json:"acknowledged"`
	}
	if err != nil || json.Unmarshal(data, &ack) != nil || !ack.Acknowledged {
		return fmt.Errorf("未取得 ES 写入确认，需回读原索引，禁止重放")
	}
	return nil
}
