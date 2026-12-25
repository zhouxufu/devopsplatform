package deliverycontext

// DesignProgress is a read model. Only visible receipts participate in each environment.
type DesignProgress struct {
	Revision        int64           `json:"revision"`
	ItemCount       int             `json:"item_count"`
	Steps           []DesignStep    `json:"steps"`
	Unassigned      []string        `json:"unassigned,omitempty"`
	UnmappedChanges []string        `json:"unmapped_changes,omitempty"`
	Environments    []DesignSummary `json:"environments,omitempty"`
}

type DesignStep struct {
	ID           string              `json:"id"`
	Items        []string            `json:"items"`
	Changes      []string            `json:"changes,omitempty"`
	Tests        []string            `json:"tests,omitempty"`
	Development  string              `json:"development"`
	Environments []DesignEnvironment `json:"environments,omitempty"`
}

type DesignEnvironment struct {
	Environment  string   `json:"environment"`
	Delivery     string   `json:"delivery"`
	Verification string   `json:"verification"`
	Decision     Decision `json:"decision"`
}

type DesignSummary struct {
	Environment string   `json:"environment"`
	Delivered   int      `json:"delivered"`
	Verified    int      `json:"verified"`
	Pending     []string `json:"pending,omitempty"`
}
