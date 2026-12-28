package deploy

import (
	"fmt"
	"regexp"
	"slices"
)

// Only an explicit declaration in a frozen publication may narrow a standalone
// change record to a technical readback. Never classify prose or template gates.
type TechnicalCheck struct {
	ChangeID    int64  `json:"change_id"`
	Kind        string `json:"kind"`
	SQLChangeID int64  `json:"sql_change_id,omitempty"`
	Target      string `json:"target,omitempty"`
}

type TechnicalReceipt struct {
	TechnicalCheck
	Ref string `json:"ref"`
}

var technicalNames = regexp.MustCompile(`[a-zA-Z0-9_.-]+`)
var technicalTarget = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{1,127}$`)

func checkDeclaration(plan *DeliveryPlan, owner string, check TechnicalCheck) (*DeliveryNode, *SQLExecutionPlan, error) {
	err := fmt.Errorf("技术核验 #%d 需要本人独立记录、同范围来源和明确的只读核验目标", check.ChangeID)
	if plan.Scope == nil || owner == "" || check.ChangeID <= 0 || plan.Environment.Protected || (plan.Environment.Purpose != "development" && plan.Environment.Purpose != "test") {
		return nil, nil, err
	}
	var record, source *Change
	for i := range plan.Scope.Changes {
		c := &plan.Scope.Changes[i]
		if c.ID == check.ChangeID {
			record = c
		}
		if c.ID == check.SQLChangeID {
			source = c
		}
	}
	if record == nil || record.Owner != owner || record.Kind != "manual" || record.Service == "" || (record.RiskLevel != "low" && record.RiskLevel != "medium") {
		return nil, nil, err
	}
	id := standardNodeID("manual", record.Service, "", fmt.Sprint(record.ID))
	n := nodeByID(plan.Nodes, id)
	if n == nil || n.Kind != "manual" || n.Service != record.Service || n.XXLJobVerification || n.Verification != nil || len(n.Approvers) > 0 || n.AssigneeSource != "" || n.ApprovalMode != "" || !slices.Equal(n.ChangeIDs, []int64{record.ID}) || nodeByID(plan.Template.Nodes, id) != nil {
		return nil, nil, err
	}
	if _, skip := plan.SkippedNodes[id]; skip {
		return nil, nil, err
	}
	for _, job := range plan.XXLJobPlans {
		if job.Verification == id {
			return nil, nil, err
		}
	}
	switch check.Kind {
	case "external_readback":
		if check.SQLChangeID == 0 && technicalTarget.MatchString(check.Target) && slices.Contains(technicalNames.FindAllString(record.Reference+" "+record.Summary, -1), check.Target) {
			return n, nil, nil
		}
	case "sql_schema":
		if check.Target != "" || check.SQLChangeID <= 0 || source == nil || source.Kind != "mysql" || source.Service != record.Service || plan.SQLWriteReview != sqlNoWrite {
			return nil, nil, err
		}
		for _, p := range plan.SQLPlans {
			if p.Mode != "ddl" || p.requiresWrite() || !slices.Contains(p.ChangeIDs, source.ID) {
				continue
			}
			found := false
			for _, op := range p.Statements {
				if op.ChangeID != source.ID {
					continue
				}
				if op.Action != "create-table" {
					return nil, nil, err
				}
				found = true
			}
			if found {
				return n, p, nil
			}
		}
	}
	return nil, nil, err
}

func validateTechnicalChecks(plan *DeliveryPlan, owner string, checks []TechnicalCheck) error {
	seen := map[int64]bool{}
	for _, check := range checks {
		if seen[check.ChangeID] {
			return fmt.Errorf("变更 #%d 重复声明技术核验", check.ChangeID)
		}
		seen[check.ChangeID] = true
		if _, _, err := checkDeclaration(plan, owner, check); err != nil {
			return err
		}
	}
	return nil
}

// Resolve the currently schedulable node, not just the first unfinished step.
func (s *Store) pendingRecord(run *DeliveryRun) *DeliveryStep {
	if run.Status != "approved" && run.Status != "running" {
		return nil
	}
	if run.Plan.ExecutionMode == dependencyExecution {
		i, d, _ := s.deliveryGraphNext(run)
		if d == "pause" && i >= 0 && run.Steps[i].Kind == "manual" && run.Steps[i].Status == "pending" {
			return &run.Steps[i]
		}
		return nil
	}
	for i := range run.Steps {
		st := &run.Steps[i]
		if st.Status == "skipped" || st.Status == "success" {
			continue
		}
		if st.Kind == "manual" && st.Status == "pending" {
			return st
		}
		break
	}
	return nil
}

func currentCheck(t *ServiceDeployment, run *DeliveryRun, step *DeliveryStep) (*TechnicalCheck, *SQLExecutionPlan) {
	if t == nil || step == nil || t.Grant.Change == nil || t.Grant.Change.Batch == nil ||
		t.State != "running" || t.ReceiptUnknown || t.LeaseUntil != 0 ||
		run.ID != t.DeliveryID || run.Owner != t.Owner || run.Plan.Environment.Name != t.Grant.Spec.Environment ||
		run.Plan.PreparationRunID != t.PreparationID || run.Plan.PreparationRequest != nil ||
		step.Kind != "manual" || step.Status != "pending" {
		return nil, nil
	}
	for _, check := range t.Grant.Change.Request.TechnicalChecks {
		n, sql, err := checkDeclaration(&run.Plan, t.Owner, check)
		if err == nil && n.ID == step.NodeID {
			return &check, sql
		}
	}
	return nil, nil
}

func (s *Store) schemaReceipt(t *ServiceDeployment, run *DeliveryRun, step *DeliveryStep) *TechnicalReceipt {
	check, p := currentCheck(t, run, step)
	if p == nil {
		return nil
	}
	for _, st := range run.Steps {
		if st.Kind != "mysql" || st.NodeID != p.NodeID || st.Status != "success" || st.ManualRecovery != nil || st.Disposition != nil {
			continue
		}
		var digest string
		err := s.db.QueryRow(`SELECT digest FROM sql_execution_ledger WHERE connection=? AND database_name=? AND change_id=? AND run_id=? AND node_id=? AND status='success'`, p.Connection, p.Database, check.SQLChangeID, run.ID, p.NodeID).Scan(&digest)
		if err == nil && digest == sqlChangeDigest(p, check.SQLChangeID) {
			return &TechnicalReceipt{*check, fmt.Sprintf("delivery:%d/node:%s", run.ID, p.NodeID)}
		}
	}
	return nil
}

type pendingChangeRecord struct {
	RunID     int64           `json:"run_id"`
	Revision  int64           `json:"revision"`
	NodeID    string          `json:"node_id"`
	ChangeIDs []int64         `json:"change_ids,omitempty"`
	Name      string          `json:"name"`
	Check     *TechnicalCheck `json:"check,omitempty"`
}

type externalReadback struct {
	TaskID   string `json:"task_id"`
	Revision int64  `json:"revision"`
	ChangeID int64  `json:"change_id"`
	Target   string `json:"target"`
	Ref      string `json:"evidence_ref"`
	Outcome  string `json:"outcome"`
}

func (s *Store) externalReceipt(run *DeliveryRun, step *DeliveryStep, actor, key string, in externalReadback) (*TechnicalReceipt, error) {
	invalid := fmt.Errorf("外部证据与原发布授权、当前核验节点或目标不一致，请核对原单")
	task, err := s.serviceDeployment(in.TaskID)
	if err != nil || in.Revision != run.Revision || task.Authority != "mcp" || key == "" || task.AuthorityKeyID != key || task.Owner != actor || in.Outcome != "matched" || !technicalTarget.MatchString(in.Ref) || in.Ref == in.Target || task.Stage != "delivery" {
		return nil, invalid
	}
	check, _ := currentCheck(task, run, step)
	if check == nil || check.Kind != "external_readback" || check.ChangeID != in.ChangeID || check.Target != in.Target {
		return nil, invalid
	}
	if err := s.checkDeliveryPolicy(&run.Plan); err != nil {
		return nil, err
	}
	return &TechnicalReceipt{*check, in.Ref}, nil
}
