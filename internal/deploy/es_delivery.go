package deploy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type ESMappingChange struct {
	ResourceAlias string    `json:"resource_alias"`
	Fields        []esField `json:"fields"`
}

type ESPlan struct {
	NodeID       string    `json:"node_id"`
	ChangeID     int64     `json:"change_id"`
	Service      string    `json:"service"`
	Environment  string    `json:"environment"`
	Alias        string    `json:"alias"`
	Index        string    `json:"index"`
	IndexAlias   string    `json:"index_alias,omitempty"`
	Action       string    `json:"action"`
	Fields       []esField `json:"fields"`
	Missing      []esField `json:"missing"`
	Binding      string    `json:"binding_digest"`
	TargetDigest string    `json:"target_digest"`
	Baseline     string    `json:"evidence_ref"`
	Identity     string    `json:"identity,omitempty"`
}

func validateESChange(c *Change) error {
	x := c.Elasticsearch
	if c.Kind != esKind || x == nil || c.Service == "" || !validResourceName(x.ResourceAlias) || c.XXLJob != nil || c.SQL != nil || c.Nacos != nil || c.Redis != nil {
		return fmt.Errorf("ES 变更需要独立的应用、资源别名和字段定义")
	}
	_, err := esAdditions(esSnapshot{}, "create", x.Fields)
	return err
}

func includeESNodes(nodes []DeliveryNode, scope *DeliveryScope) []DeliveryNode {
	if scope == nil {
		return nodes
	}
	var steps []DeliveryNode
	for _, c := range scope.Changes {
		if c.Kind != esKind {
			continue
		}
		steps = append(steps, DeliveryNode{ID: standardNodeID(esKind, fmt.Sprint(c.ID)), Kind: esKind, Service: c.Service, Name: "ES Mapping · " + c.Title, ChangeIDs: []int64{c.ID}})
	}
	if len(steps) == 0 {
		return nodes
	}
	at := len(nodes)
	for i := range nodes {
		n := &nodes[i]
		if n.Kind != "deploy" {
			continue
		}
		at = min(i, at)
		for _, step := range steps {
			n.DependsOn = append(n.DependsOn, step.ID)
		}
	}
	return slices.Insert(nodes, at, steps...)
}

func validateESOverrides(expected, actual []DeliveryNode) error {
	for _, pair := range [][2][]DeliveryNode{{expected, actual}, {actual, expected}} {
		for _, n := range pair[0] {
			if n.Kind == esKind && digestJSON(nodeByID(pair[1], n.ID)) != digestJSON(n) {
				return fmt.Errorf("ES 节点必须随变更范围生成，不能增删或改写")
			}
		}
	}
	return nil
}

// Build a validated tree from the full contract, then prune matching leaves.
// Retain object/nested ancestors only where a missing descendant requires them.
func esDelta(v esSnapshot, fields []esField) (map[string]*esProperty, []esField, error) {
	props, err := esAdditions(esSnapshot{}, "create", fields)
	if err != nil {
		return nil, nil, err
	}
	if v.Exists && v.Alias != "" && !v.AliasBound {
		return nil, nil, fmt.Errorf("已有索引未绑定预期别名，请核对归属")
	}
	old := map[string]esField{}
	for _, f := range v.Fields {
		if _, ok := old[f.Path]; ok {
			return nil, nil, fmt.Errorf("ES 路径不唯一 %s", f.Path)
		}
		old[f.Path] = f
	}
	missing := []esField{}
	for _, f := range fields {
		existing, ok := old[f.Path]
		if !ok {
			missing = append(missing, f)
			continue
		}
		if existing.Type != f.Type || f.Analyzer != "" && f.Analyzer != existing.Analyzer {
			return nil, nil, fmt.Errorf("ES 字段 %s 冲突，当前 %s/%s，期望 %s/%s", f.Path, existing.Type, existing.Analyzer, f.Type, f.Analyzer)
		}
	}
	var prune func(string, map[string]*esProperty)
	prune = func(prefix string, m map[string]*esProperty) {
		for name, p := range m {
			path := prefix + name
			prune(path+".", p.Properties)
			if _, ok := old[path]; ok && len(p.Properties) == 0 {
				delete(m, name)
			}
		}
	}
	prune("", props)
	return props, missing, nil
}

func (s *Store) esBound(ctx context.Context, p *ESPlan) (*ResourceConnection, ApplicationEnvironmentResource, esSnapshot, error) {
	c, b, err := s.esTarget(ctx, p.Service, p.Environment, p.Alias)
	if err != nil {
		return nil, b, esSnapshot{}, err
	}
	digest := s.privateResourceDigest([]any{b, s.connectionCheckFingerprint(c)})
	if p.Binding != "" && p.Binding != digest {
		return nil, b, esSnapshot{}, fmt.Errorf("ES 绑定或连接已变化，请重新预检")
	}
	p.Binding = digest
	v, err := s.readES(ctx, c, b)
	return c, b, v, err
}

func (s *Store) prepareES(ctx context.Context, req DeliveryRequest, plan *DeliveryPlan, n DeliveryNode, targets map[string]bool) (*ESPlan, error) {
	if plan.Scope == nil || len(n.ChangeIDs) != 1 {
		return nil, fmt.Errorf("ES 节点必须对应一项变更")
	}
	i := slices.IndexFunc(plan.Scope.Changes, func(c Change) bool { return c.ID == n.ChangeIDs[0] && c.Kind == esKind && c.Service == n.Service })
	if i < 0 {
		return nil, fmt.Errorf("ES 变更未选入本次范围")
	}
	change := plan.Scope.Changes[i]
	if !req.resourceReady(&change, plan.Template.Workbench) {
		return nil, fmt.Errorf("ES 变更 #%d 尚未就绪", change.ID)
	}
	if err := validateESChange(&change); err != nil {
		return nil, err
	}
	p := &ESPlan{NodeID: n.ID, ChangeID: change.ID, Environment: plan.Environment.Name, Service: change.Service, Alias: change.Elasticsearch.ResourceAlias, Fields: change.Elasticsearch.Fields}
	c, _, v, err := s.esBound(ctx, p)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{v.Index, v.Alias} {
		if name == "" {
			continue
		}
		key := digestJSON([]string{strings.TrimSuffix(c.Endpoint, "/"), name})
		if targets[key] {
			return nil, fmt.Errorf("同一索引或别名 %s 存在多项 ES 变更，请合并字段", name)
		}
		targets[key] = true
	}
	p.Baseline, p.Index, p.IndexAlias = v.Ref, v.Index, v.Alias
	p.TargetDigest = s.privateResourceDigest([]string{strings.TrimSuffix(c.Endpoint, "/"), v.Index})
	if v.Exists {
		p.Identity = s.privateResourceDigest(v.uuid)
	}
	_, p.Missing, err = esDelta(v, p.Fields)
	if err != nil {
		return nil, err
	}
	p.Action = "add_fields"
	if !v.Exists {
		p.Action = "create"
	} else if len(p.Missing) == 0 {
		p.Action = "verify"
	}
	if err := s.checkESClaim(p); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *ESPlan) summary() string {
	action := map[string]string{"create": "创建索引", "add_fields": "补充字段", "verify": "已一致，仅核验"}[p.Action]
	parts := []string{action, p.Index}
	if p.IndexAlias != "" {
		parts = append(parts, "别名 "+p.IndexAlias)
	}
	for _, f := range p.Missing {
		parts = append(parts, strings.TrimSpace(f.Path+" "+f.Type+" "+f.Analyzer))
	}
	return strings.Join(parts, " · ")
}

var errESUncertain = errors.New("ES 写入结果待核对，继续原单只回读，不重复写入")

func esClaimKey(p *ESPlan) string {
	return "es-delivery:" + p.TargetDigest
}
func (s *Store) checkESClaim(p *ESPlan) error {
	var run string
	err := s.db.QueryRow("SELECT value FROM deploy_meta WHERE key=?", esClaimKey(p)).Scan(&run)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("请先核对原 ES 执行单 #%s，禁止重复派发", run)
}

func (s *Store) verifyES(p *ESPlan, v esSnapshot) error {
	if !v.Exists || v.Index != p.Index || v.Alias != p.IndexAlias || p.Identity != "" && p.Identity != s.privateResourceDigest(v.uuid) || p.Action == "create" && v.Alias != "" && !v.WriteIndex {
		return errESUncertain
	}
	if _, missing, err := esDelta(v, p.Fields); err != nil || len(missing) > 0 {
		return errESUncertain
	}
	return nil
}

func esChangeTouchKey(id int64) string { return fmt.Sprintf("es-change:%d", id) }
func (s *Store) claimES(p *ESPlan, runID int64) error {
	result, err := s.db.Exec("INSERT OR IGNORE INTO deploy_meta(key,value) VALUES(?,?)", esClaimKey(p), fmt.Sprint(runID))
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return fmt.Errorf("该 ES 目标已有在途写入，请核对原执行单")
	}

	return nil
}

func (s *Store) executeES(ctx context.Context, run *DeliveryRun, plan *ESPlan) (string, error) {
	p := *plan
	// Reserve the physical target before checking the frozen baseline so concurrent
	// executions cannot both read the same version and then send the same write.
	if p.Action != "verify" {
		if err := s.claimES(&p, run.ID); err != nil {
			return "", err
		}
	}
	sent := false
	defer func() {
		if !sent && p.Action != "verify" {
			_ = s.finishES(&p, run.ID)
		}
	}()
	c, b, v, err := s.esBound(ctx, &p)
	if err != nil {
		return "", err
	}
	if v.Ref != p.Baseline {
		return "", fmt.Errorf("ES 映射、索引或别名已变化，请重新预检")
	}
	props, missing, err := esDelta(v, p.Fields)
	if err != nil {
		return "", err
	}
	if len(missing) == 0 {
		return esReceipt(&p, v), nil
	}
	// A lost ACK can still be reconciled from the original target. Never retry PUT.
	if p.Action == "verify" {
		return "", fmt.Errorf("ES 只读计划不允许派发变更")
	}
	if _, err := s.db.Exec("INSERT OR IGNORE INTO deploy_meta(key,value) VALUES(?,?)", esChangeTouchKey(p.ChangeID), "1"); err != nil {
		return "", err
	}
	sent = true
	writeErr := putESMapping(ctx, c, v, props)
	after, err := s.readES(ctx, c, b)
	if err != nil || s.verifyES(&p, after) != nil {
		if writeErr != nil {
			return writeErr.Error(), errESUncertain
		}
		return "ES 写入后回读不一致，请继续原单核对", errESUncertain
	}
	if err := s.finishES(&p, run.ID); err != nil {
		return "", errESUncertain
	}
	return esReceipt(&p, after), nil
}

func (s *Store) finishES(p *ESPlan, runID int64) error {
	_, err := s.db.Exec("DELETE FROM deploy_meta WHERE key=? AND value=?", esClaimKey(p), fmt.Sprint(runID))
	return err
}

func esReceipt(p *ESPlan, v esSnapshot) string {
	return fmt.Sprintf("%s · 已核验 %d 个字段 · %s", p.summary(), len(p.Fields), v.Ref)
}

func (s *Store) reconcileES(run *DeliveryRun, nodeID string) (bool, error) {
	for _, plan := range run.Plan.ESPlans {
		if nodeID != "" && plan.NodeID != nodeID {
			continue
		}
		for i := range run.Steps {
			st := &run.Steps[i]
			if st.NodeID != plan.NodeID || st.Status != "executing" && st.Status != "uncertain" || st.LeaseUntil > time.Now().Unix() {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			p := *plan
			_, _, v, err := s.esBound(ctx, &p)
			cancel()
			if err != nil || s.verifyES(&p, v) != nil {
				return false, errESUncertain
			}
			if err := s.finishES(&p, run.ID); err != nil {
				return false, err
			}
			st.Status, st.Detail, st.EndedAt, st.LeaseUntil = "success", esReceipt(&p, v), time.Now().Unix(), 0
			if !slices.ContainsFunc(run.Steps, func(st DeliveryStep) bool {
				return st.Status != "success" && !(run.Plan.ExecutionMode == dependencyExecution && scheduleStepDone(st))
			}) {
				run.Status = deliveryCompletedStatus(run)
			}
			return true, s.saveDeliveryRun(run)
		}
	}
	return false, nil
}
