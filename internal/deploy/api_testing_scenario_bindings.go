package deploy

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type scenarioBindingInput struct {
	ClientKey       string            `json:"client_key"`
	ClientRevision  int64             `json:"client_revision"`
	Service         string            `json:"service"`
	Environment     string            `json:"environment"`
	CaseRevision    int64             `json:"case_revision"`
	TargetKey       string            `json:"target_key"`
	Fingerprint     string            `json:"fingerprint"`
	VariablesDigest string            `json:"variables_digest"`
	Values          map[string]string `json:"values"`
}

// Add only missing bindings for the selected case and target. Updating the two
// encrypted-variable columns leaves concurrently edited deployment settings intact.
func (s *Store) bindScenarioVariables(c *apiTestCase, in scenarioBindingInput) error {
	if c.Revision != in.CaseRevision || (len(in.Values) == 0 && in.ClientKey == "") || len(in.Values) > 128 {
		return fmt.Errorf("请刷新用例后重新核对待绑定变量")
	}
	if err := s.validateScenario(c); err != nil {
		return err
	}
	sv := s.GetService(in.Service)
	env := s.GetServiceEnvironment(in.Service, in.Environment)
	if sv == nil || env == nil {
		return fmt.Errorf("应用未绑定所选环境")
	}
	p, err := s.apiTestingProfile(sv.ApplicationID, in.Environment)
	if err != nil {
		return fmt.Errorf("无法读取测试配置")
	}
	values, err := s.apiTestVariables(sv, env)
	if err != nil || s.privateOperationDigest(values) != in.VariablesDigest {
		return fmt.Errorf("变量配置已变化，请刷新配置")
	}
	validTarget := false
	for _, target := range s.apiTestTargets(sv, env, p) {
		if target.Key == in.TargetKey && target.Fingerprint == in.Fingerprint {
			validTarget = true
			break
		}
	}
	if !validTarget {
		return fmt.Errorf("执行入口已变化，请刷新配置")
	}
	if in.ClientKey != "" {
		refs, err := s.scenarioTestClients(c, sv, in.Environment, p, in.TargetKey)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if ref.Key == in.ClientKey && ref.Revision == in.ClientRevision {
				return s.saveTestClient(sv.ApplicationID, in.Environment, ref, in.Values)
			}
		}
		return fmt.Errorf("客户端配置已变化，请刷新配置")
	}
	_, missing := scenarioInputs(c, in.Service, p, in.TargetKey, values)
	allowed := map[string]bool{}
	for _, k := range missing {
		allowed[k] = testClientKey(k) == ""
	}
	stored, err := s.decryptRuntimeEnvironment(env.runtimeEnvEncrypted)
	if err != nil {
		return fmt.Errorf("无法读取环境绑定")
	}
	for k, v := range in.Values {
		if !allowed[k] || strings.TrimSpace(v) == "" || len(v) > 4096 {
			return fmt.Errorf("只能填写本用例缺失的环境绑定，每项最多 4096 字节")
		}
		stored[k] = v
	}
	encrypted, keys, err := s.encryptRuntimeEnvironment(stored)
	if err != nil {
		return fmt.Errorf("环境绑定名称或值无效")
	}
	raw, _ := json.Marshal(keys)
	result, err := s.db.Exec(`UPDATE service_environments SET runtime_env_encrypted=?,runtime_env_keys=?,updated_at=? WHERE service=? AND environment=? AND COALESCE(runtime_env_encrypted,'')=? AND EXISTS (SELECT 1 FROM services WHERE name=? AND application_id=?)`, encrypted, string(raw), time.Now().Unix(), in.Service, in.Environment, env.runtimeEnvEncrypted, in.Service, sv.ApplicationID)
	if err != nil {
		return fmt.Errorf("保存环境绑定失败")
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("环境绑定已变化，请刷新配置")
	}
	return nil
}
