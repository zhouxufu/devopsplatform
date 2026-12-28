package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"logplatform/pkg/apidoc"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type handoffItem struct {
	Snapshot    int64  `json:"snapshot_id"`
	Operation   string `json:"id"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
	Protocol    string `json:"protocol"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Summary     string `json:"summary"`
	Note        string `json:"note"`
}
type apiHandoff struct {
	CanEdit  bool          `json:"can_edit"`
	ID       int64         `json:"id"`
	Work     int64         `json:"work_item_id"`
	Revision int64         `json:"revision"`
	Owner    string        `json:"owner"`
	Title    string        `json:"title"`
	Updated  int64         `json:"updated_at"`
	Count    int           `json:"item_count"`
	Items    []handoffItem `json:"items,omitempty"`
}

func (store *Store) hydrateHandoff(ctx context.Context, items []handoffItem) error {
	groups := map[int64]map[string]*handoffItem{}
	for index := range items {
		entry := &items[index]
		if entry.Snapshot <= 0 || entry.Operation == "" || utf8.RuneCountInString(entry.Note) > 500 {
			return fmt.Errorf("接口引用无效或备注超过 500 字")
		}
		if groups[entry.Snapshot] == nil {
			groups[entry.Snapshot] = map[string]*handoffItem{}
		}
		if groups[entry.Snapshot][entry.Operation] != nil {
			return fmt.Errorf("已选择相同快照的同一接口")
		}
		groups[entry.Snapshot][entry.Operation] = entry
	}
	if len(groups) > 32 {
		return fmt.Errorf("一份清单最多引用 32 份快照")
	}
	for snapshot, entries := range groups {
		var raw, app, env, protocol string
		err := store.db.QueryRowContext(ctx, "SELECT v.service,v.environment,COALESCE(p.protocol,'http'),v.document FROM api_document_versions v JOIN services s ON s.application_id=v.application_id AND s.name=v.service LEFT JOIN api_document_protocols p ON p.snapshot_id=v.id WHERE v.id=?", snapshot).Scan(&app, &env, &protocol, &raw)
		if err != nil {
			return fmt.Errorf("快照 #%d 不可用，请重新选择", snapshot)
		}
		_, operations, _, err := apidoc.Parse([]byte(raw))
		if err != nil {
			return fmt.Errorf("快照 #%d 无法解析", snapshot)
		}
		for _, operation := range operations {
			entry := entries[operation.ID]
			if entry == nil {
				continue
			}
			if entry.Service != app || entry.Environment != env || entry.Protocol != protocol {
				return fmt.Errorf("接口归属与原快照不符")
			}
			entry.Summary = operation.Summary
			entry.Method = operation.Method
			entry.Path = operation.Path
			delete(entries, operation.ID)
		}
		if len(entries) > 0 {
			return fmt.Errorf("快照 #%d 不包含所选接口", snapshot)
		}
	}
	return nil
}
func registerAPIHandoffs(mux *http.ServeMux, store *Store) {
	const path = "/api/api-documents/handoffs"
	const summary = "id,owner,revision,work_item_id,title,updated_at,item_count"
	registerHandoffSync(mux, store, path)
	mux.HandleFunc("GET "+path, func(writer http.ResponseWriter, req *http.Request) {
		actor := deliveryActor(req)
		if actor == "local" {
			deliveryWriteError(writer, 403, "请登录后查看清单")
			return
		}
		query := req.URL.Query()
		if query.Has("id") {
			id, err := strconv.ParseInt(query.Get("id"), 10, 64)
			if err != nil || id < 1 {
				deliveryWriteError(writer, 400, "清单编号无效")
				return
			}
			var row apiHandoff
			var document string
			err = store.db.QueryRowContext(req.Context(), "SELECT "+summary+",document FROM api_handoffs WHERE id=?", id).Scan(&row.ID, &row.Owner, &row.Revision, &row.Work, &row.Title, &row.Updated, &row.Count, &document)
			if err != nil || row.Work > 0 && store.canReadResearchItem(req.Context(), actor, store.GetWorkItem(row.Work)) != nil {
				deliveryWriteError(writer, 404, "清单不存在或无权查看")
				return
			}
			if json.Unmarshal([]byte(document), &row.Items) != nil {
				deliveryWriteError(writer, 500, "清单读取失败")
				return
			}
			row.CanEdit = actor == row.Owner
			deliveryJSON(writer, row)
			return
		}
		columns := summary
		scoped := query.Has("allowed_service") || query.Has("allowed_env")
		if scoped {
			columns += ",document"
		}
		statement := "SELECT " + columns + " FROM api_handoffs WHERE 1=1"
		params := []any{}
		if query.Has("work_item_id") {
			id, err := strconv.ParseInt(query.Get("work_item_id"), 10, 64)
			if err != nil || id < 1 {
				deliveryWriteError(writer, 400, "需求编号无效")
				return
			}
			statement += " AND work_item_id=?"
			params = append(params, id)
		}
		if value := strings.TrimSpace(query.Get("q")); value != "" {
			statement += " AND (title LIKE ? OR owner LIKE ?)"
			params = append(params, "%"+value+"%", "%"+value+"%")
		}
		if query.Has("before") {
			before, err := strconv.ParseInt(query.Get("before"), 10, 64)
			if err != nil || before < 1 {
				deliveryWriteError(writer, 400, "分页位置无效")
				return
			}
			statement += " AND id<?"
			params = append(params, before)
		}
		rows, err := store.db.QueryContext(req.Context(), statement+" ORDER BY id DESC LIMIT 31", params...)
		if err != nil {
			deliveryWriteError(writer, 500, "清单读取失败")
			return
		}
		defer rows.Close()
		var results []apiHandoff
		for rows.Next() {
			var row apiHandoff
			dest := []any{&row.ID, &row.Owner, &row.Revision, &row.Work, &row.Title, &row.Updated, &row.Count}
			var raw string
			if scoped {
				dest = append(dest, &raw)
			}
			if rows.Scan(dest...) != nil || scoped && json.Unmarshal([]byte(raw), &row.Items) != nil {
				deliveryWriteError(writer, 500, "清单读取失败")
				return
			}
			results = append(results, row)
		}
		rows.Close()
		if rows.Err() != nil {
			deliveryWriteError(writer, 500, "清单读取失败")
			return
		}
		var next int64
		if len(results) > 30 {
			next = results[29].ID
			results = results[:30]
		}
		visible := []apiHandoff{}
		checked := map[int64]bool{0: true}
		for _, row := range results {
			if scoped {
				allowed := func(key, value string) bool {
					return slices.Contains(query[key], "*") || slices.Contains(query[key], value)
				}
				if len(row.Items) == 0 || slices.ContainsFunc(row.Items, func(i handoffItem) bool {
					return !allowed("allowed_service", i.Service) || !allowed("allowed_env", i.Environment)
				}) {
					continue
				}
				row.Items = nil
			}
			row.CanEdit = actor == row.Owner
			if _, seen := checked[row.Work]; !seen {
				checked[row.Work] = store.canReadResearchItem(req.Context(), actor, store.GetWorkItem(row.Work)) == nil
			}
			if checked[row.Work] {
				visible = append(visible, row)
			}
		}
		deliveryJSON(writer, map[string]any{"items": visible, "next": next})
	})
	mux.HandleFunc("POST "+path, func(writer http.ResponseWriter, req *http.Request) {
		actor := deliveryActor(req)
		if actor == "local" {
			deliveryWriteError(writer, 403, "请登录后维护清单")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, req.Body, 1<<20))
		decoder.DisallowUnknownFields()
		var input apiHandoff
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.ID < 0 || input.Work < 0 || input.Revision < 0 || (input.ID == 0) != (input.Revision == 0) || len(input.Items) == 0 || len(input.Items) > 200 {
			deliveryWriteError(writer, 400, "请选择 1–200 个接口并核对清单版本")
			return
		}
		input.Title = strings.TrimSpace(input.Title)
		if input.Title == "" || utf8.RuneCountInString(input.Title) > 120 {
			deliveryWriteError(writer, 400, "请输入 1–120 字的清单名称")
			return
		}
		if input.ID > 0 {
			var owner string
			var original int64
			if store.db.QueryRowContext(req.Context(), "SELECT owner,work_item_id FROM api_handoffs WHERE id=?", input.ID).Scan(&owner, &original) != nil || owner != actor || original > 0 && store.canReadResearchItem(req.Context(), actor, store.GetWorkItem(original)) != nil {
				deliveryWriteError(writer, 403, "仅清单创建人可维护")
				return
			}
		}
		if input.Work > 0 && store.canReadResearchItem(req.Context(), actor, store.GetWorkItem(input.Work)) != nil {
			deliveryWriteError(writer, 403, "工作项不存在或无权访问")
			return
		}
		if err := store.hydrateHandoff(req.Context(), input.Items); err != nil {
			deliveryWriteError(writer, 400, err)
			return
		}
		store.persistHandoff(writer, req, actor, input, nil)
	})
}

func (store *Store) persistHandoff(writer http.ResponseWriter, req *http.Request, actor string, input apiHandoff, expectedLast *int64) {
	input.Count = len(input.Items)
	input.Owner = actor
	input.CanEdit = true
	input.Updated = time.Now().Unix()
	body, err := json.Marshal(input.Items)
	if err != nil || len(body) > 1<<20 {
		deliveryWriteError(writer, 400, "清单过大，请缩小范围")
		return
	}
	if input.ID == 0 {
		statement := "INSERT INTO api_handoffs(owner,revision,work_item_id,title,updated_at,item_count,document) SELECT ?,1,?,?,?,?,?"
		params := []any{actor, input.Work, input.Title, input.Updated, input.Count, string(body)}
		// Concurrent first syncs must not both create a list. Manual page creates remain independent.
		if expectedLast != nil {
			statement += " FROM (SELECT COALESCE(MAX(id),0) AS last_id FROM api_handoffs WHERE owner=? AND work_item_id=?) AS previous_list WHERE last_id=?"
			params = append(params, actor, input.Work, *expectedLast)
		}
		result, err := store.db.ExecContext(req.Context(), statement, params...)
		if err != nil {
			deliveryWriteError(writer, 500, "保存结果未确认，请先查询清单")
			return
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			deliveryWriteError(writer, 409, "已有新清单，请重新预览")
			return
		}
		input.ID, err = result.LastInsertId()
		if err != nil {
			deliveryWriteError(writer, 500, "请先回查清单")
			return
		}
	} else {
		result, err := store.db.ExecContext(req.Context(), "UPDATE api_handoffs SET revision=revision+1,work_item_id=?,title=?,updated_at=?,item_count=?,document=? WHERE id=? AND owner=? AND revision=?", input.Work, input.Title, input.Updated, input.Count, string(body), input.ID, actor, input.Revision)
		if err != nil {
			deliveryWriteError(writer, 500, "请先核对清单保存结果")
			return
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			deliveryWriteError(writer, 409, "清单已更新，请保留当前输入并核对最新版")
			return
		}
	}
	input.Revision++
	store.Audit(actor, "save-api-handoff", "api-handoff", strconv.FormatInt(input.ID, 10), map[string]any{"revision": input.Revision, "work_item_id": input.Work, "count": input.Count})
	deliveryJSON(writer, input)
}
