package deploy

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Admission and a lost-response check contend on the same unique key, in
// the transaction that records the task and marks drafts ready. A negative
// receipt therefore excludes even a late request still doing preflight.
func admissionIdentity(t *ServiceDeployment) string {
	return digestJSON([]string{t.ID, t.Owner, t.Authority, t.AuthorityKeyID, t.Grant.Spec.Environment, t.Grant.Digest})
}

func insertDeploymentTask(tx *deployTx, t *ServiceDeployment, body []byte) error {
	if t.Authority == "mcp" {
		if _, err := tx.Exec("INSERT INTO deploy_meta(key,value) VALUES(?,?)", "service_admission:"+t.ID, admissionIdentity(t)); err != nil {
			return fmt.Errorf("发布编号已受理或已封存，请核对原回执: %w", err)
		}
	}
	_, err := tx.Exec("INSERT INTO deploy_meta(key,value) VALUES(?,?)", "service_deployment:"+t.ID, string(body))
	return err
}

type admissionReceipt struct {
	ID          string `json:"confirmation_id"`
	Digest      string `json:"digest"`
	Environment string `json:"environment"`
	State       string `json:"state"`
	TaskID      string `json:"task_id,omitempty"`
}

func (s *Store) reconcileAdmission(t *ServiceDeployment) (*admissionReceipt, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	key := "service_admission:" + t.ID
	identity := admissionIdentity(t)
	if _, err = tx.Exec("INSERT OR IGNORE INTO deploy_meta(key,value) VALUES(?,?)", key, "closed:"+identity); err != nil {
		return nil, err
	}
	binding, err := publicationClaimOwner(tx, key)
	if err != nil {
		return nil, err
	}
	if binding != identity && binding != "closed:"+identity {
		return nil, ErrRunConflict
	}

	receipt := &admissionReceipt{ID: t.ID, Digest: t.Grant.Digest, Environment: t.Grant.Spec.Environment}
	raw, err := publicationClaimOwner(tx, "service_deployment:"+t.ID)
	if errors.Is(err, sql.ErrNoRows) && binding == "closed:"+identity {
		// A duplicate grant may have returned the existing task without creating
		// another row. Look up its exact owner, key, environment and grant too.
		err = tx.QueryRow(`SELECT value FROM deploy_meta WHERE key LIKE 'service_deployment:%' AND json_extract(value,'$.grant.digest')=? AND json_extract(value,'$.owner')=? AND json_extract(value,'$.authority_key_id')=? ORDER BY json_extract(value,'$.updated_at') DESC LIMIT 1`, t.Grant.Digest, t.Owner, t.AuthorityKeyID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			receipt.State = "not_submitted"
			return receipt, tx.Commit()
		}
	}
	if err != nil {
		return nil, err
	}
	var existing ServiceDeployment
	if json.Unmarshal([]byte(raw), &existing) != nil || !attachmentIDRE.MatchString(existing.ID) || existing.Authority != t.Authority || existing.AuthorityKeyID != t.AuthorityKeyID || existing.Owner != t.Owner || existing.Grant.Digest != t.Grant.Digest || existing.Grant.Spec.Environment != t.Grant.Spec.Environment {
		return nil, ErrRunConflict
	}
	receipt.State, receipt.TaskID = "accepted", existing.ID
	return receipt, tx.Commit()
}

func (s *Store) reconcileDeploymentRequest(w http.ResponseWriter, r *http.Request) {
	id, actor, key := r.PathValue("id"), deliveryActor(r), r.Header.Get("X-Work-Loop-Key-ID")
	if !attachmentIDRE.MatchString(id) || actor == "" || actor == "local" || key == "" || r.Header.Get("X-Work-Loop-Authority") != "mcp" {
		deliveryWriteError(w, 403, "仅原发布授权人可核对受理回执")
		return
	}
	var body struct {
		Environment string `json:"environment"`
		Digest      string `json:"digest"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.Digest == "" || body.Environment == "" {
		deliveryWriteError(w, 400, "发布身份不完整")
		return
	}
	env := s.GetEnvironment(body.Environment)
	if env == nil || env.Protected || (env.Purpose != "development" && env.Purpose != "test") {
		deliveryWriteError(w, 403, "仅可核对非保护开发、测试环境")
		return
	}
	receipt, err := s.reconcileAdmission(&ServiceDeployment{ID: id, Owner: actor, Authority: "mcp", AuthorityKeyID: key, Grant: ServiceDeploymentGrant{Digest: body.Digest, Spec: ServiceDeploymentSpec{Environment: env.Name}}})
	if err != nil {
		deliveryWriteError(w, 409, "无法确定原发布受理结果")
		return
	}
	deliveryJSON(w, receipt)
}
