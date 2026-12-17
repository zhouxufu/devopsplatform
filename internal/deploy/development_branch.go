package deploy

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Only automatic registration uses this guard. An explicitly scoped whole
// branch build, old release snapshot or manual edit has its own workflow.
type developmentBranches map[string]map[string]bool

func (b developmentBranches) add(service string, p CodePolicy) {
	if b[service] == nil {
		b[service] = map[string]bool{}
	}
	for _, name := range []string{p.TargetBranch, p.BaseBranch} {
		if name != "" && !strings.Contains(name, "{") {
			b[service][name] = true
		}
	}
}

func (b developmentBranches) issue(service, branch string) string {
	if !validPreparationBranch(branch) || strings.HasPrefix(branch, "refs/") || strings.HasPrefix(branch, "origin/") || branch == "HEAD" {
		return "缺少有效的需求独立分支"
	}
	switch strings.ToLower(branch) {
	case "main", "master", "dev", "develop", "development", "dev-common", "test", "test-release", "staging", "prod", "production":
		return "公共分支"
	}
	if b[service][branch] || b[""][branch] {
		return "环境交付分支"
	}
	return ""
}

func (s *Store) developmentBranches() (developmentBranches, error) {
	rules := developmentBranches{}
	bound := map[int64]bool{}
	rows, err := s.db.Query("SELECT value FROM deploy_meta WHERE key LIKE 'delivery!_policy:%' ESCAPE '!'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var p DeliveryPolicy
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, fmt.Errorf("无法读取交付分支策略：%w", err)
		}
		for service, app := range p.Defaults.Applications {
			rules.add(service, app.CodePolicy)
		}
		for _, id := range []int64{p.WorkflowTemplateID, p.HotfixTemplateID, p.Defaults.TemplateID} {
			if id > 0 {
				bound[id] = true
			}
		}
	}
	if err := rows.Err(); err != nil || len(bound) == 0 {
		return rules, err
	}
	for _, template := range s.DeliveryTemplates() {
		if !bound[template.ID] {
			continue
		}
		for _, node := range template.Preparation {
			for service, policy := range node.Policies {
				rules.add(service, policy)
			}
			if node.DefaultCodePolicy != nil {
				if node.Service == "" && len(template.Services) > 0 {
					for _, service := range template.Services {
						rules.add(service, *node.DefaultCodePolicy)
					}
				} else {
					rules.add(node.Service, *node.DefaultCodePolicy)
				}
			}
		}
	}
	return rules, nil
}
