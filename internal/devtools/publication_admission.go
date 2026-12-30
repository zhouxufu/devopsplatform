package devtools

import (
	"context"
	"regexp"
	"time"
)

var publicationActionID = regexp.MustCompile("^[a-f0-9]{32}$")

func (a PlatformAction) serviceAdmission() bool {
	return a.Path == "/api/service-deployments" && a.renewablePublication() && a.Method == "POST" &&
		publicationActionID.MatchString(a.ID) && a.Body["id"] == a.ID && stringArg(a.Body, "expected_digest") == stringArg(a.Preview, "digest") &&
		stringArg(mapValue(a.Body["spec"]), "environment") == a.Query.Get("environment")
}

// Do not hold the action lock across network I/O. Only reconcile a completed
// failed transport attempt, never an executing request in this process.
func (s *TokenStore) uncertainAdmission(t *AccessToken, id string) (PlatformAction, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Actions {
		if a.ID == id && a.TokenID == t.ID && a.Owner == t.Owner && a.State == "uncertain" && a.serviceAdmission() {
			return a, true
		}
	}
	return PlatformAction{}, false
}

func (s *TokenStore) resolveAdmission(a PlatformAction, state, task string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Actions {
		cur := &s.data.Actions[i]
		if cur.ID != a.ID || cur.TokenID != a.TokenID || cur.Owner != a.Owner || cur.State != "uncertain" || cur.Baseline != a.Baseline {
			continue
		}
		old := *cur
		cur.State = state
		cur.Result = map[string]any{"admission": state, "task_id": task, "transport_error": cur.Error}
		cur.Error = ""
		if err := s.saveLocked(); err != nil {
			*cur = old
			return err
		}
		return nil
	}
	return nil
}

// The deployment service serializes this receipt with the original insert.
// A 404, a timeout, an invalid response or missing authority proves nothing.
func (s *ToolService) reconcilePublication(ctx context.Context, t *AccessToken, id string) bool {
	a, ok := s.actions.uncertainAdmission(t, id)
	if !ok || !t.verified || releasePreviewAccess(t, a) != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	env, digest := a.Query.Get("environment"), stringArg(a.Body, "expected_digest")
	result, err := s.platformRequest(ctx, t, "POST", "/api/service-deployments/"+id+"/reconcile", nil, map[string]any{"environment": env, "digest": digest})
	if err != nil {
		return false
	}
	receipt := mapValue(result)
	if receipt["confirmation_id"] != a.ID || receipt["environment"] != env || receipt["digest"] != digest {
		return false
	}
	task := stringArg(receipt, "task_id")
	switch receipt["state"] {
	case "accepted":
		if !publicationActionID.MatchString(task) {
			return false
		}
		return s.actions.resolveAdmission(a, "success", task) == nil
	case "not_submitted":
		if task != "" {
			return false
		}
		return s.actions.resolveAdmission(a, "not_submitted", "") == nil
	}
	return false
}

func (s *ToolService) publicationStatus(ctx context.Context, t *AccessToken, id string) (any, error) {
	s.reconcilePublication(ctx, t, id)
	return s.actions.actionStatus(t, id)
}

func describeAdmission(a PlatformAction, out map[string]any) {
	result := mapValue(a.Result)
	if !a.serviceAdmission() || result["admission"] != a.State {
		return
	}
	if a.State == "success" {
		out["message"] = "平台已受理，按原任务查询执行结果，不重复提交。"
		out["next_action"] = map[string]any{"tool": "get_service_deployment", "arguments": map[string]any{"task_id": result["task_id"]}}
		return
	}
	if a.State != "not_submitted" {
		return
	}
	spec := mapValue(cloneJSON(a.Body["spec"]))
	args := spec
	if a.Tool == "deploy_service" {
		delete(spec, "delivery")
		if stringArg(spec, "reason") == "" {
			delete(spec, "reason")
		}
	}
	if a.Tool == "publish_delivery" {
		req := mapValue(spec["delivery"])
		if req == nil {
			return
		}
		if id := intArg(spec, "preparation_id", 0); id > 0 {
			req["preparation_run_id"] = id
		}
		for key, value := range req {
			if value == nil || (key == "template_id" || key == "version_id" || key == "max_active_nodes") && intArg(req, key, 0) == 0 {
				delete(req, key)
			}
		}
		args = map[string]any{"request": req}
	}
	out["message"] = "平台已核实原请求未受理，旧编号已封存。沿用原发布范围重新预检，匹配原指令时直接提交新预览，不重复询问。"
	out["next_action"] = map[string]any{"tool": a.Tool, "arguments": args, "on_matching_release_instruction": "submit_without_prompt", "previous_digest": a.Body["expected_digest"]}
}
