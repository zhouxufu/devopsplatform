package deploy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"logplatform/pkg/apitest"
)

const (
	maxAPITestCaseBatchBytes = 2 << 20
	maxAPITestCaseBatchCount = 50
)

type apiTestCaseBatchInput struct {
	Cases  []json.RawMessage `json:"cases"`
	Digest string            `json:"digest,omitempty"`
}

type apiTestCaseBatchItem struct {
	Name           string `json:"name"`
	Visibility     string `json:"visibility"`
	StepCount      int    `json:"step_count"`
	AssertionCount int    `json:"assertion_count"`
	ID             int64  `json:"id,omitempty"`
	Revision       int64  `json:"revision,omitempty"`
}

func (s *Store) validateApplicationTestCase(app string, c *apiTestCase) error {
	if err := validateAPITestCase(c); err != nil {
		return err
	}
	if _, err := s.apiTestDocument(app, c.DocumentID); err != nil {
		return err
	}
	return s.validateCaseDocumentLinks(app, c)
}

func insertAPITestCase(tx *deployTx, app string, c *apiTestCase, encrypted string) error {
	result, err := tx.Exec(`INSERT INTO api_test_cases(application_id,owner,document,revision,deleted,updated_at) VALUES(?,?,?,?,0,?)`, app, c.Owner, encrypted, c.Revision, time.Now().Unix())
	if err != nil {
		return err
	}
	c.ID, err = result.LastInsertId()
	return err
}

func (s *Store) validateNewAPITestCase(app string, c *apiTestCase) error {
	if c.ID != 0 || c.Revision != 0 {
		return fmt.Errorf("批量保存只新增用例，编号和修订均须为 0")
	}
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 200 {
		return fmt.Errorf("用例名称不能为空或超过 200 字节")
	}
	if app == "" {
		return s.validateScenario(c)
	}
	if c.Scope != "" {
		return fmt.Errorf("跨应用用例请省略顶层应用")
	}
	if err := s.validateApplicationTestCase(app, c); err != nil {
		return err
	}
	for _, step := range c.Steps {
		if err := apitest.ValidateReferences(step.Request); err != nil {
			return err
		}
	}
	return nil
}

func registerAPITestCaseBatchRoutes(mux *http.ServeMux, st *Store, wj func(http.ResponseWriter, any), fail func(http.ResponseWriter, int, any), actor func(*http.Request) string, scope func(http.ResponseWriter, *http.Request) *Service) {
	handle := func(w http.ResponseWriter, r *http.Request, save bool) {
		owner := actor(r)
		if owner == "" || owner == "local" {
			fail(w, 403, "请使用已绑定用户")
			return
		}
		service, env := r.URL.Query().Get("service"), r.URL.Query().Get("environment")
		if env == "" || env == "*" {
			fail(w, 400, "请选择具体环境")
			return
		}
		app := ""
		services := []string{}
		if service != "" {
			sv := scope(w, r)
			if sv == nil {
				return
			}
			app = sv.ApplicationID
			services = append(services, service)
		}
		var input apiTestCaseBatchInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPITestCaseBatchBytes))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || len(input.Cases) == 0 || len(input.Cases) > maxAPITestCaseBatchCount {
			fail(w, 400, "请提交 1–50 条完整用例，整批大小不得超过 2 MiB")
			return
		}
		cases := make([]apiTestCase, len(input.Cases))
		items := make([]apiTestCaseBatchItem, len(input.Cases))
		for i, raw := range input.Cases {
			c := &cases[i]
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if len(raw) > 384<<10 || decoder.Decode(c) != nil {
				fail(w, 400, fmt.Sprintf("第 %d 条用例格式有误或超过 384 KiB", i+1))
				return
			}
			if err := st.validateNewAPITestCase(app, c); err != nil {
				fail(w, 400, fmt.Sprintf("第 %d 条用例：%v", i+1, err))
				return
			}
			c.Owner = owner
			c.CanEdit = true
			assertionCount := 0
			for _, step := range c.Steps {
				assertionCount += len(step.Request.Assertions)
			}
			items[i] = apiTestCaseBatchItem{Name: c.Name, Visibility: c.Visibility, StepCount: len(c.Steps), AssertionCount: assertionCount}
			if app == "" {
				services = append(services, scenarioServices(c)...)
			}
		}
		slices.Sort(services)
		services = slices.Compact(services)
		for _, name := range services {
			if st.GetServiceEnvironment(name, env) == nil {
				fail(w, 400, fmt.Sprintf("应用 %s 未绑定环境 %s", name, env))
				return
			}
		}
		// Only the frozen definitions and resolved scope affect this digest.
		// Unrelated case creations or edits cannot invalidate the batch.
		frozen, err := json.Marshal(map[string]any{"application_id": app, "environment": env, "cases": cases})
		if err != nil {
			fail(w, 400, "无法冻结用例定义")
			return
		}
		sum := sha256.Sum256(frozen)
		digest := hex.EncodeToString(sum[:])
		if save {
			if input.Digest != digest {
				fail(w, 409, "预览内容或应用范围已变化，请重新预览")
				return
			}
			if err := st.insertAPITestCaseBatch(app, cases); err != nil {
				fail(w, 500, "整批用例保存失败，请核对操作回执")
				return
			}
			for i, c := range cases {
				items[i].ID, items[i].Revision = c.ID, c.Revision
			}
		}
		wj(w, map[string]any{"digest": digest, "service": service, "services": services, "environment": env, "count": len(cases), "items": items, "sends_requests": false})
	}
	mux.HandleFunc("POST /api/api-testing/mcp/case-batch/preview", func(w http.ResponseWriter, r *http.Request) { handle(w, r, false) })
	mux.HandleFunc("POST /api/api-testing/mcp/case-batch", func(w http.ResponseWriter, r *http.Request) { handle(w, r, true) })
}

func (s *Store) insertAPITestCaseBatch(app string, cases []apiTestCase) error {
	sealed := make([]string, len(cases))
	for i := range cases {
		cases[i].Revision = 1
		raw, err := json.Marshal(cases[i])
		if err != nil {
			return err
		}
		sealed[i], err = s.encryptSecret(string(raw))
		if err != nil {
			return err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range cases {
		c := &cases[i]
		if err := insertAPITestCase(tx, app, c, sealed[i]); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO api_test_case_access(case_id,visibility) VALUES(?,?)`, c.ID, c.Visibility); err != nil {
			return err
		}
	}
	return tx.Commit()
}
