package deploy

import "strings"

const (
	sqlNoWrite           = "no_write"
	sqlApprovalRequired  = "required"
	sqlDevelopmentExempt = "development_exempt"
)

// Only frozen receipts, explicit environment exclusions and individually
// verified DDL skips can prove that a stage won't write to the target.
func (stage *SQLExecutionPlan) requiresWrite() bool {
	switch stage.Mode {
	case "applied":
		return len(stage.Applied) == 0 || len(stage.ChangeIDs) != 0
	case "skipped":
		return len(stage.ScriptSelections) == 0 || len(stage.ChangeIDs) != 0
	case "ddl":
		for _, op := range stage.Statements {
			if !op.Skip {
				return true
			}
		}
		return len(stage.Statements) == 0
	default:
		return true
	}
}

// Resolve after target expansion and schema preflight. An unresolved stage
// already blocks submission and cannot serve as evidence of a no-write plan.
func (s *Store) resolveSQLReview(p *DeliveryPlan) error {
	if p.Template.Workbench != "" || len(p.SQLPlans) == 0 {
		return nil
	}
	env := p.Environment
	count := 0
	for _, node := range p.Nodes {
		if _, skipped := p.SkippedNodes[node.ID]; node.Kind == "mysql" && !skipped {
			count++
		}
	}
	writes := false
	for _, stage := range p.SQLPlans {
		writes = writes || stage.requiresWrite()
	}
	if !writes && count == len(p.SQLPlans) && !env.Protected && (env.Purpose == "development" || env.Purpose == "test") {
		p.SQLWriteReview = sqlNoWrite
		return nil
	}
	if !env.Protected && env.Purpose == "development" {
		policy, err := s.workbenchPolicy("dbms", env.Name)
		if err != nil {
			return err
		}
		if !policy.ChangeApproval {
			p.SQLWriteReview = sqlDevelopmentExempt
			return nil
		}
	} else if !deliveryReviewRequired(p) {
		return nil
	}
	p.SQLWriteReview = sqlApprovalRequired
	if strings.TrimSpace(env.Approvers) == "" && !env.Protected {
		message := "SQL 写操作需要审核，请在环境管理中配置审核人"
		p.Blockers = append(p.Blockers, message)
		p.Checks.add("policy", "SQL_REVIEWER_REQUIRED", 0, message)
	}
	return nil
}
