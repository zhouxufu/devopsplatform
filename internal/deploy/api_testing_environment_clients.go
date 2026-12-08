package deploy

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type testClientReference struct {
	Key      string `json:"key"`
	Revision int64  `json:"revision"`
	Linked   bool   `json:"linked"`
}

// Preserve the imported variable names so existing requests continue to resolve.
func testClientKey(name string) string {
	for _, suffix := range []string{"OAuthClientId", "OAuthClientSecret"} {
		if strings.HasSuffix(name, suffix) {
			return strings.TrimSuffix(name, suffix) + "OAuthClient"
		}
	}
	return ""
}

func (s *Store) scenarioTestClients(c *apiTestCase, sv *Service, environment string, p apiTestProfile, target string) ([]testClientReference, error) {
	_, names := scenarioInputs(c, sv.Name, p, target, nil)
	var refs []testClientReference
	seen := map[string]bool{}
	for _, name := range names {
		key := testClientKey(name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		ref := testClientReference{Key: key}
		err := s.db.QueryRow(`SELECT c.revision, EXISTS(SELECT 1 FROM api_test_client_links l WHERE l.environment=c.environment AND l.client_key=c.client_key AND l.application_id=?) FROM api_test_environment_clients c WHERE c.environment=? AND c.client_key=?`, sv.ApplicationID, environment, key).Scan(&ref.Revision, &ref.Linked)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func (s *Store) addTestClientVariables(app, env string, values map[string]string) error {
	rows, err := s.db.Query(`SELECT c.document FROM api_test_environment_clients c JOIN api_test_client_links l ON l.environment=c.environment AND l.client_key=c.client_key WHERE c.environment=? AND l.application_id=?`, env, app)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var encrypted string
		if err = rows.Scan(&encrypted); err != nil {
			return err
		}
		pair, err := s.decryptRuntimeEnvironment(encrypted)
		if err != nil {
			return err
		}
		for key, v := range pair {
			values[key] = v
		}
	}
	return rows.Err()
}

func (s *Store) saveTestClient(app, env string, ref testClientReference, values map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stale := errors.New("客户端配置已变化，请刷新配置")
	if len(values) > 0 {
		if len(values) != 2 || len(ref.Key) > 128 || len(values[ref.Key+"Id"]) > 4096 || len(values[ref.Key+"Secret"]) > 4096 || strings.TrimSpace(values[ref.Key+"Id"]) == "" || strings.TrimSpace(values[ref.Key+"Secret"]) == "" {
			return fmt.Errorf("请同时填写客户端 ID 和密钥，每项最多 4096 字节")
		}
		encrypted, _, err := s.encryptRuntimeEnvironment(values)
		if err != nil {
			return err
		}
		if ref.Revision == 0 {
			if _, err = tx.Exec(`INSERT INTO api_test_environment_clients(environment,client_key,document,revision) VALUES(?,?,?,1)`, env, ref.Key, encrypted); err != nil {
				return stale
			}
		} else {
			if !ref.Linked {
				return fmt.Errorf("请先选用此环境客户端")
			}
			res, err := tx.Exec(`UPDATE api_test_environment_clients SET document=?,revision=revision+1 WHERE environment=? AND client_key=? AND revision=?`, encrypted, env, ref.Key, ref.Revision)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil || n != 1 {
				return stale
			}
		}
	} else if ref.Revision == 0 || ref.Linked {
		return stale
	}
	if !ref.Linked {
		revision := ref.Revision
		if revision == 0 {
			revision = 1
		}
		res, err := tx.Exec(`INSERT INTO api_test_client_links(environment,client_key,application_id) SELECT c.environment,c.client_key,se.application_id FROM api_test_environment_clients c JOIN services se ON se.application_id=? JOIN service_environments e ON e.service=se.name AND e.environment=c.environment WHERE c.environment=? AND c.client_key=? AND c.revision=?`, app, env, ref.Key, revision)
		if err != nil {
			return stale
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return stale
		}
	}
	return tx.Commit()
}
