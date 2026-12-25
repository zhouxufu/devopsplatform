package deploy

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestServiceDeploymentContextReadsManualOrder(t *testing.T) {
	s, m, task := serviceDeploymentFixture(t)
	task.Attempt = 1
	if err := s.advanceServiceDeployment(task, nil, m); err != nil {
		t.Fatal(err)
	}
	saved, err := s.serviceDeployment(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := s.serviceDeploymentReceipt(saved).Context
	if c.Attempt != 1 || c.State != "running" || c.Decision.NextAction != "wait_for_human" || len(c.Evidence) != 2 || c.Evidence[1].State != "waiting_manual" {
		t.Fatalf("%+v", c)
	}
	saved.Grant.Spec.Environment = "other"
	if other := s.serviceDeploymentReceipt(saved).Context; other.Decision.Decision != "uncertain" || len(other.Evidence) > 1 {
		t.Fatal(other)
	}
}
func TestRunContextKeepsAttempts(t *testing.T) {
	v := DeliveryRun{ID: 9, Revision: 8, Status: "failed", Steps: []DeliveryStep{{NodeID: "ship", Service: "orders", Status: "success", PreviousReleaseIDs: []int64{4}, ReleaseID: 8, ManualRecovery: &DeliveryManualRecovery{}}, {NodeID: "other", Status: "uncertain"}}}
	c := runContext(&v)
	if c.Attempt != 0 || c.Evidence[1].State != "manual_done" || c.Evidence[3].Attempt != 2 || c.Evidence[3].State != "referenced" || c.Decision.Decision != "uncertain" {
		t.Fatal(c)
	}
}
func TestDesignContextScope(t *testing.T) {
	s, _, _ := serviceDeploymentFixture(t)
	if _, err := s.db.Exec(`INSERT INTO api_handoffs(owner,revision,work_item_id,title,updated_at,item_count,document) VALUES('alice',2,28,'private',1,1,'[]')`); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, env := range []string{"test", "*"} {
		l, err := designLinks(tx, 28, url.Values{"api_env": {env}})
		if err != nil {
			t.Fatal(err)
		}
		l.inventory = []designAssociation{{Ref: "change:22", Service: "orders"}}
		l.Delivery = map[string][]workChangeEnvironment{"change:22": {{Environment: "test", RunID: 11, Status: "step_uncertain", CoveredBy: 8}, {Environment: "dev", Status: "no_receipt"}}}
		c := designContext(&workDesign{Work: 28, Links: l, designMeta: designMeta{Revision: 3}})
		b, _ := json.Marshal(c)
		raw := string(b)
		if strings.Contains(raw, "handoff:1/v2") != (env == "*") || strings.Contains(raw, "private") || !strings.Contains(raw, "change:22/delivery:11") || !strings.Contains(raw, "change:22/delivery:8") || strings.Contains(raw, "delivery:0") {
			t.Fatal(raw)
		}
	}
}
func TestDeliverySQLCompatibilityMatrix(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"text", "tag varchar(12) CHARACTER SET ascii COLLATE ascii_bin", true},
		{"binary_json", "tag varbinary(32), meta JSON", true},
		{"check", "qty int, CHECK(qty > 0)", true},
		{"unknown_column", "qty int, CHECK(missing > 0)", false},
		{"unverified", "qty int, CHECK(qty > 0) NOT ENFORCED", false},
		{"charset_mismatch", "tag varchar(12) CHARACTER SET ascii COLLATE utf8mb4_bin", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseChangeSQL("CREATE TABLE delivery_matrix (id int," + tc.fields + ")")
			if (err == nil) != tc.valid {
				t.Fatal(err)
			}
		})
	}
}
