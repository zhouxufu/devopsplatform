package deliverycontext

import "strings"

// EvidenceRef identifies an auditable fact without embedding sensitive payloads.
type EvidenceRef struct {
	Ref         string `json:"ref"`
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
	Decision     string   `json:"decision"`
	NextAction   string   `json:"next_action,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	ChangedIDs   []int64  `json:"changed_ids,omitempty"`
	AffectedIDs  []int64  `json:"affected_ids,omitempty"`
	ReusedIDs    []int64  `json:"reused_ids,omitempty"`
	EvidenceRefs []string `json:"evidence_refs,omitempty"`
}

// Context is the stable cross-entry contract for one delivery attempt.
// It is a summary only; frozen plans and original receipts remain authoritative.
type Context struct {
	ProtocolVersion string        `json:"protocol_version"`
	TaskRef         string        `json:"task_ref,omitempty"`
	Attempt         int64         `json:"attempt,omitempty"`
	PlanRevision    int64         `json:"plan_revision,omitempty"`
	PlanDigest      string        `json:"plan_digest,omitempty"`
	State           string        `json:"state"`
	SourceType      string        `json:"source_type,omitempty"`
	Environment     string        `json:"environment,omitempty"`
	WorkItemIDs     []int64       `json:"work_item_ids,omitempty"`
	ChangeIDs       []int64       `json:"change_ids,omitempty"`
	Services        []string      `json:"services,omitempty"`
	Decision        Decision      `json:"decision"`
	Evidence        []EvidenceRef `json:"evidence,omitempty"`
}

func DecisionForRunState(value string) Decision {
	state := strings.ToLower(strings.TrimSpace(value))
	switch state {
	case "pending_approval", "awaiting_approval":
		return Decision{Decision: "requires_approval", NextAction: "wait_for_approval"}
	case "failed", "blocked", "interrupted", "cancelled", "canceled":
		return Decision{Decision: "blocked", NextAction: "inspect_original_receipt"}
	case "success", "completed":
		return Decision{Decision: "complete", NextAction: "none"}
	case "running", "waiting", "paused", "approved", "waiting_confirmation", "waiting_manual", "waiting_next_batch":
		return Decision{Decision: "in_progress", NextAction: "get_delivery_run"}
	default:
		return Decision{Decision: "uncertain", NextAction: "read_original_receipt"}
	}
}
