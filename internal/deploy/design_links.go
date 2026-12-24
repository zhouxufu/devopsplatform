package deploy

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type designAssociation struct {
	Ref     string `json:"ref"`
	Service string `json:"service"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	App     string `json:"app,omitempty"`
}
type designEvidence struct {
	Targets    []designTarget      `json:"targets,omitempty"`
	Live       map[string]any      `json:"live,omitempty"`
	Auto       []designAssociation `json:"auto,omitempty"`
	inventory  []designAssociation
	Checks     map[string]string                  `json:"checks,omitempty"`
	Delivery   map[string][]workChangeEnvironment `json:"delivery,omitempty"`
	Gaps       []designGap                        `json:"gaps,omitempty"`
	Changes    map[string]string                  `json:"changes"`
	Operations map[string]int64                   `json:"operations"`
}

func designLinks(tx *deployTx, work int64, query url.Values) (*designEvidence, error) {
	result := &designEvidence{}
	if query.Get("links") == "true" || query.Get("changes") == "true" {
		rows, err := tx.Query("SELECT id,status,COALESCE(service,''),title,kind FROM changes WHERE id IN (SELECT change_id FROM work_item_changes WHERE work_item_id=?) AND "+deliveryChangeOnly+" ORDER BY id", work)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result.Changes = map[string]string{}
		for rows.Next() {
			var change int64
			var status string
			var entry designAssociation
			if err = rows.Scan(&change, &status, &entry.Service, &entry.Title, &entry.Kind); err != nil {
				return nil, err
			}
			entry.Ref = "change:" + strconv.FormatInt(change, 10)
			result.Changes[entry.Ref] = status
			result.inventory = append(result.inventory, entry)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	if query.Get("links") == "true" || len(query["api_env"]) > 0 {
		rows, err := tx.Query("SELECT v.id,v.service,v.environment,e.document FROM api_document_work_item_events e JOIN api_document_versions v ON v.id=e.snapshot_id WHERE e.work_item_id=? ORDER BY v.id", work)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result.Operations = map[string]int64{}
		for rows.Next() {
			var snapshot int64
			var app, env, raw string
			if err = rows.Scan(&snapshot, &app, &env, &raw); err != nil {
				return nil, err
			}
			if !designEnv(query, env) {
				continue
			}
			var events []DocumentEvent
			if err = json.Unmarshal([]byte(raw), &events); err != nil {
				return nil, err
			}
			for _, event := range events {
				if event.Operation != "" {
					result.Operations[fmt.Sprintf("api:%s:%s:%d:%s", app, env, snapshot, designOperation(event.Operation))] = snapshot
				}
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}
func designEnv(query url.Values, env string) bool {
	if query.Get("links") == "true" {
		return true
	}
	for _, allowed := range query["api_env"] {
		if allowed == "*" || allowed == env {
			return true
		}
	}
	return false
}
func designOperation(operation string) string {
	method, path, _ := strings.Cut(strings.TrimSpace(operation), " ")
	return strings.ToLower(method) + " " + path
}
