package deliverycontext

import (
	"fmt"
	"strings"
)

const Version = "devops-delivery-context/v1"

// EvidenceRef identifies an auditable fact without embedding sensitive payloads.
type EvidenceRef struct {
	Ref         string `json:"ref"`
	Service     string `json:"service,omitempty"`
	Attempt     int64  `json:"attempt,omitempty"`
	Kind        string `json:"kind"`
	Source      string `json:"source,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
	Environment string `json:"environment,omitempty"`
	State       string `json:"state"`
	Digest      string `json:"digest,omitempty"`
	Summary     string `json:"summary,omitempty"`
	RecordedAt  int64  `json:"recorded_at,omitempty"`
}

// Decision is the only action contract consumed by the page, MCP and Skill.
type Decision struct {
	// Only set on a frozen, unsubmitted MCP release. The client must still
	// match an actual user request and the server rechecks the environment.
	OnMatchingReleaseInstruction string   `json:"on_matching_release_instruction,omitempty"`
	Decision                     string   `json:"decision"`
	NextAction                   string   `json:"next_action,omitempty"`
	Reason                       string   `json:"reason,omitempty"`
	ChangedIDs                   []int64  `json:"changed_ids,omitempty"`
	AffectedIDs                  []int64  `json:"affected_ids,omitempty"`
	ReusedIDs                    []int64  `json:"reused_ids,omitempty"`
	EvidenceRefs                 []string `json:"evidence_refs,omitempty"`
}

// Context is the stable cross-entry contract for one delivery attempt.
// It is a summary only; frozen plans and original receipts remain authoritative.
type Context struct {
	Design          *DesignProgress `json:"design,omitempty"`
	ProtocolVersion string          `json:"protocol_version"`
	TaskRef         string          `json:"task_ref,omitempty"`
	Attempt         int64           `json:"attempt,omitempty"`
	PlanRevision    int64           `json:"plan_revision,omitempty"`
	PlanDigest      string          `json:"plan_digest,omitempty"`
	State           string          `json:"state"`
	SourceType      string          `json:"source_type,omitempty"`
	Environment     string          `json:"environment,omitempty"`
	WorkItemIDs     []int64         `json:"work_item_ids,omitempty"`
	ChangeIDs       []int64         `json:"change_ids,omitempty"`
	Services        []string        `json:"services,omitempty"`
	Decision        Decision        `json:"decision"`
	Evidence        []EvidenceRef   `json:"evidence,omitempty"`
}

func DecisionForRunState(value string) Decision {
	state := strings.ToLower(strings.TrimSpace(value))
	switch state {
	case "pending_approval", "awaiting_approval":
		return Decision{Decision: "requires_approval", NextAction: "wait_for_approval"}
	case "completed_with_exceptions":
		return Decision{Decision: "review_exceptions", NextAction: "inspect_original_receipt"}
	case "failed", "blocked", "interrupted", "cancelled", "canceled", "rejected":
		return Decision{Decision: "blocked", NextAction: "inspect_original_receipt"}
	case "success", "completed":
		return Decision{Decision: "complete", NextAction: "none"}
	case "running", "waiting", "paused", "approved", "waiting_confirmation", "waiting_manual", "waiting_next_batch":
		return Decision{Decision: "in_progress", NextAction: "get_delivery_run"}
	default:
		return Decision{Decision: "uncertain", NextAction: "read_original_receipt"}
	}
}

func DecisionForServiceDeploymentState(value string) Decision {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "pending_approval", "awaiting_approval", "waiting_review", "waiting_approval":
		return Decision{Decision: "requires_approval", NextAction: "wait_for_approval"}
	case "waiting_manual", "waiting_human", "waiting_confirmation", "waiting_next_batch":
		return Decision{Decision: "in_progress", NextAction: "wait_for_human"}
	case "running", "waiting", "queued", "building", "merging", "rolling_back", "approved", "paused":
		return Decision{Decision: "in_progress", NextAction: "get_service_deployment"}
	case "rejected", "rolled-back", "rollback-failed", "waiting_build_retry":
		return Decision{Decision: "blocked", NextAction: "inspect_original_receipt"}
	case "waiting_conflict", "conflict":
		return Decision{Decision: "blocked", NextAction: "get_code_conflict"}
	default:
		return DecisionForRunState(value)
	}
}

// ServiceDecision never turns an observation into an execution instruction.
func ServiceDecision(state, stage string, unknown bool) Decision {
	d := DecisionForServiceDeploymentState(state)
	if unknown {
		return DecisionForRunState("uncertain")
	}
	if d.NextAction != "get_service_deployment" || stage == "" {
		return d
	}
	switch stage {
	case "authorized", "create_preparation", "confirm_scope", "prepare", "merge_build", "create_delivery", "deliver", "delivery", "release", "build_dispatching", "release_dispatching":
		return d
	case "waiting_review", "waiting_approval", "waiting_conflict", "waiting_build_retry", "building", "merging", "waiting_manual", "waiting_human", "waiting_next_batch":
		return DecisionForServiceDeploymentState(stage)
	default:
		return DecisionForRunState("uncertain")
	}
}

func (c *Context) AddEvidence(e EvidenceRef) {
	if e.State == "" {
		e.State = "referenced"
	}
	if e.Environment == "" {
		e.Environment = c.Environment
	}
	c.Evidence = append(c.Evidence, e)
	c.Decision.EvidenceRefs = append(c.Decision.EvidenceRefs, e.Ref)
}

func (c *Context) Link(prefix, kind string, id int64, state, service string) {
	if id > 0 {
		c.AddEvidence(EvidenceRef{Ref: fmt.Sprintf("%s:%d", prefix, id), Kind: kind, OperationID: fmt.Sprint(id), State: state, Service: service})
	}
}

func (c *Context) Decide(d Decision) {
	d.EvidenceRefs = c.Decision.EvidenceRefs
	c.Decision = d
}
