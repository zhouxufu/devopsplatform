package deploy

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"logplatform/pkg/deliverycontext"
)

// The stored model contains business facts only. Views share stable identifiers;
// clients derive geometry and navigation from the same revision.
type designItem struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Text    string   `json:"text,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Step    string   `json:"step,omitempty"`
	Views   []string `json:"views,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
	Table   string   `json:"table,omitempty"`
	Related []string `json:"related,omitempty"`
	Order   int      `json:"order,omitempty"`
}
type designPatch struct {
	Bindings []designBinding `json:"bindings,omitempty"`
	Base     *int64          `json:"base_revision"`
	Upsert   []designItem    `json:"upsert"`
	Remove   []string        `json:"remove"`
	Note     string          `json:"note"`
}
type designMeta struct {
	Revision int64  `json:"revision"`
	Actor    string `json:"actor,omitempty"`
	Time     int64  `json:"created_at,omitempty"`
	Note     string `json:"note,omitempty"`
}
type workDesign struct {
	Context *deliverycontext.Context `json:"delivery_context,omitempty"`
	Links   *designEvidence          `json:"links,omitempty"`
	designMeta
	Work     int64        `json:"work_item_id"`
	Items    []designItem `json:"items,omitempty"`
	History  []designMeta `json:"history,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
	CanEdit  bool         `json:"can_edit"`
	Changed  []string     `json:"changed,omitempty"`
	Link     string       `json:"link"`
}

var designID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var designKind = regexp.MustCompile(`^(section|step|app|api|method|table|field|change|config|test|edge|rule)$`)
var designView = regexp.MustCompile(`^(arch|flow|seq|code|er|impact)$`)

func mergeDesign(old []designItem, p designPatch) ([]designItem, []string, []string, error) {
	index := map[string]int{}
	rows := append([]designItem{}, old...)
	for i, v := range rows {
		index[v.ID] = i
	}
	touched := map[string]bool{}
	var changed, warnings []string
	fail := func(msg string) ([]designItem, []string, []string, error) { return nil, nil, nil, errors.New(msg) }
	for _, v := range p.Upsert {
		if touched[v.ID] || !designID.MatchString(v.ID) || !designKind.MatchString(v.Kind) || strings.TrimSpace(v.Title) == "" {
			return fail("条目 ID 重复、格式不正确、类型不支持或缺少标题：" + v.ID)
		}
		touched[v.ID] = true
		if i, ok := index[v.ID]; ok {
			if reflect.DeepEqual(rows[i], v) {
				continue
			}
			if rows[i].Kind != v.Kind {
				return fail("不能改变已有 ID 的类型：" + v.ID)
			}
			rows[i] = v
		} else {
			rows = append(rows, v)
		}
		changed = append(changed, v.ID)
	}
	for _, id := range p.Remove {
		if _, ok := index[id]; !ok || touched[id] {
			return fail("删除项不存在或重复：" + id)
		}
		touched[id] = true
		changed = append(changed, id)
		rows[index[id]].ID = ""
	}
	byID := map[string]designItem{}
	out := []designItem{}
	for _, v := range rows {
		if v.ID != "" {
			byID[v.ID] = v
			out = append(out, v)
		}
	}
	if len(out) == 0 || len(out) > 600 {
		return fail("设计需要包含 1 至 600 个条目")
	}
	for _, v := range out {
		bad := func(s string) ([]designItem, []string, []string, error) { return fail(v.ID + " · " + s) }
		if v.Step != "" && byID[v.Step].Kind != "step" {
			return bad("步骤引用不存在")
		}
		if v.Kind == "field" {
			if byID[v.Table].Kind != "table" {
				return bad("字段必须引用已有表")
			}
		} else if v.Table != "" {
			return bad("只有字段可以指定 table")
		}
		seen := map[string]bool{}
		for _, key := range v.Views {
			if seen[key] || !designView.MatchString(key) {
				return bad("视图重复或不支持")
			}
			seen[key] = true
		}
		if v.Kind == "edge" {
			a, b := byID[v.From], byID[v.To]
			if len(v.Views) == 0 || a.ID == "" || b.ID == "" || a.Kind == "edge" || b.Kind == "edge" || a.Kind == "section" || b.Kind == "section" {
				return bad("连线必须指定视图和有效的起止节点")
			}
			if seen["er"] && !((a.Kind == "field" && b.Kind == "field") || (a.Kind == "table" && b.Kind == "table")) {
				return bad("ER 关系两端必须都是表或都是字段")
			}
		} else if v.From != "" || v.To != "" {
			return bad("只有连线可以指定 from/to")
		}
		for _, id := range v.Related {
			if id == v.ID || byID[id].ID == "" {
				return bad("关联项无效：" + id)
			}
		}
		if utf8.RuneCountInString(v.Title) > 20 {
			warnings = append(warnings, v.ID+" 标题建议精简至 20 字")
		}
		limit := 80
		switch v.Kind {
		case "method":
			limit = 150
		case "step", "section":
			limit = 100
		case "config", "change", "field":
			limit = 0
		}
		if limit > 0 && utf8.RuneCountInString(v.Text) > limit && !strings.Contains(v.Text, "```") {
			warnings = append(warnings, fmt.Sprintf("%s 说明建议精简至 %d 字", v.ID, limit))
		}
	}
	return out, changed, warnings, nil
}

func designAccess(tx *deployTx, id int64, actor string, admin, lock bool) (bool, error) {
	q := "SELECT owner,assigned_to FROM work_items WHERE id=?"
	if lock && tx.dialect == "mysql" {
		q += " FOR UPDATE"
	}
	var owner, assignee sql.NullString
	if err := tx.QueryRow(q, id).Scan(&owner, &assignee); err != nil {
		return false, err
	}
	if admin || actor == owner.String || actor == assignee.String {
		return true, nil
	}
	var n int
	err := tx.QueryRow("SELECT COUNT(*) FROM research_work_relations WHERE work_item_id=? AND actor=? AND kind='participant'", id, actor).Scan(&n)
	return n > 0, err
}
func registerWorkDesign(mux *http.ServeMux, s *Store) {
	mux.HandleFunc("GET /api/research/designs", s.listWorkDesigns)
	for _, method := range []string{"GET", "PATCH"} {
		mux.HandleFunc(method+" /api/research/work-items/{id}/design", func(w http.ResponseWriter, r *http.Request) {
			actor := strings.TrimSpace(r.Header.Get("X-User"))
			if actor == "" || actor == "local" {
				deliveryWriteError(w, 403, "请使用已登录的平台账号")
				return
			}
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil || id <= 0 {
				deliveryWriteError(w, 400, "工作项编号无效")
				return
			}
			write := r.Method == "PATCH"
			var patch designPatch
			if write {
				dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
				dec.DisallowUnknownFields()
				if dec.Decode(&patch) != nil || dec.Decode(new(any)) != io.EOF || patch.Base == nil || *patch.Base < 0 || len(patch.Upsert)+len(patch.Remove)+len(patch.Bindings) == 0 || utf8.RuneCountInString(patch.Note) > 500 {
					deliveryWriteError(w, 400, "需提供 base_revision 和增量条目，请检查结构、说明长度（500 字）及请求大小（1 MiB）")
					return
				}
			}
			fail := func() { deliveryWriteError(w, 500, "设计文档操作未确认，请重新读取原工作项") }
			tx, err := s.db.Begin()
			if err != nil {
				fail()
				return
			}
			defer tx.Rollback()
			canEdit, err := designAccess(tx, id, actor, r.Header.Get("X-Role") == "admin", write)
			if errors.Is(err, sql.ErrNoRows) {
				deliveryWriteError(w, 404, "工作项不存在")
				return
			}
			if err != nil {
				fail()
				return
			}
			if write && !canEdit {
				deliveryWriteError(w, 403, "仅工作项创建人、负责人、参与人或管理员可维护设计")
				return
			}
			doc := workDesign{Work: id, CanEdit: canEdit, Link: fmt.Sprintf("/#/research/work/%d/design", id)}
			q := "SELECT revision,actor,created_at,note,document FROM research_design_revisions WHERE work_item_id=?"
			args := []any{id}
			specific := r.URL.Query().Get("revision")
			if specific != "" {
				rev, e := strconv.ParseInt(specific, 10, 64)
				if write || e != nil || rev < 1 {
					deliveryWriteError(w, 400, "修订号无效")
					return
				}
				q += " AND revision=?"
				args = append(args, rev)
			}
			var raw string
			err = tx.QueryRow(q+" ORDER BY revision DESC LIMIT 1", args...).Scan(&doc.Revision, &doc.Actor, &doc.Time, &doc.Note, &raw)
			if errors.Is(err, sql.ErrNoRows) {
				if specific != "" {
					deliveryWriteError(w, 404, "修订不存在")
					return
				}
			} else if err != nil || json.Unmarshal([]byte(raw), &doc.Items) != nil {
				fail()
				return
			}
			if !write {
				query := r.URL.Query()
				if query.Get("schema_env") != "" && (specific != "" || r.Header.Get("X-Role") != "admin" || query.Get("changes") != "true" && query.Get("links") != "true") {
					deliveryWriteError(w, 403, "仅管理员可核对当前设计和授权资源")
					return
				}
				if specific == "" && (query.Get("links") == "true" || query.Get("changes") == "true" || len(query["api_env"]) > 0 || query.Get("cases") == "true") {
					doc.Links, err = designLinks(tx, id, query)
					if err == nil {
						doc.Links.Gaps = doc.Links.reconcile(id, doc.Items, nil)
					}
					if err != nil {
						doc.Warnings = append(doc.Warnings, "当前关联暂不可核对，请稍后刷新")
					}
				}
				if since := query.Get("since"); since != "" && specific == "" {
					base, _ := strconv.ParseInt(since, 10, 64)
					doc.Changed = designDelta(tx, &doc, base)
				}
				originalItems := doc.Items
				if r.URL.Query().Get("compact") == "true" {
					doc.Items = append([]designItem(nil), doc.Items...)
					for i := range doc.Items {
						doc.Items[i].Text = ""
					}
				}
				if filter := r.URL.Query().Get("item"); filter != "" {
					selected := []designItem{}
					for _, v := range doc.Items {
						if v.ID == filter {
							selected = append(selected, v)
						}
					}
					if len(selected) == 0 {
						deliveryWriteError(w, 404, "条目不存在")
						return
					}
					doc.Items = selected
				}
				if r.URL.Query().Get("history") == "true" {
					rows, e := tx.Query("SELECT revision,actor,created_at,note FROM research_design_revisions WHERE work_item_id=? ORDER BY revision DESC LIMIT 100", id)
					if e != nil {
						fail()
						return
					}
					defer rows.Close()
					for rows.Next() {
						var m designMeta
						if rows.Scan(&m.Revision, &m.Actor, &m.Time, &m.Note) != nil {
							fail()
							return
						}
						doc.History = append(doc.History, m)
					}
					if rows.Err() != nil {
						fail()
						return
					}
				}
				if doc.Links != nil {
					tx.Rollback()
					snapshot := doc
					snapshot.Items = originalItems
					s.checkDesign(&snapshot, actor, r.Header.Get("X-Role") == "admin", query)
					s.loadDesignBaselines(&snapshot)
					doc.Context = designContext(&snapshot)
					if doc.Links.Changes != nil && doc.Context != nil {
						doc.Links.Development = s.developmentReview(r.Context(), actor, doc.Context.ChangeIDs)
					}
					if r.Header.Get("X-Role") == "admin" && (query.Get("links") == "true" || query.Get("schema_env") != "") {
						if err := s.liveDesign(r, &snapshot, query, actor); err != nil {
							deliveryWriteError(w, 400, err)
							return
						}
					}
				}
				deliveryJSON(w, doc)
				return
			}
			if *patch.Base != doc.Revision {
				deliveryWriteError(w, 409, fmt.Sprintf("设计已更新至 v%d，请读取差异后再保存，原草稿保留", doc.Revision))
				return
			}
			if len(patch.Bindings) > 0 {
				if len(patch.Upsert)+len(patch.Remove) > 0 {
					deliveryWriteError(w, 400, "批量关联需独立提交")
					return
				}
				rows, err := s.bindingRows(tx, &doc, actor, patch.Bindings)
				if err != nil {
					deliveryWriteError(w, 400, err)
					return
				}
				patch.Upsert = rows
			}
			out, changed, warnings, e := mergeDesign(doc.Items, patch)
			if e != nil {
				deliveryWriteError(w, 400, e)
				return
			}
			doc.Items = nil
			doc.Warnings = warnings
			doc.Changed = changed
			if len(changed) == 0 {
				deliveryJSON(w, doc)
				return
			}
			data, e := json.Marshal(out)
			if e != nil || len(data) > 1<<20 {
				deliveryWriteError(w, 400, "文档超过 1 MiB，请精简重复内容")
				return
			}
			doc.designMeta = designMeta{Revision: doc.Revision + 1, Actor: actor, Time: time.Now().Unix(), Note: strings.TrimSpace(patch.Note)}
			_, err = tx.Exec("INSERT INTO research_design_revisions(work_item_id,revision,actor,created_at,note,document) VALUES(?,?,?,?,?,?)", id, doc.Revision, actor, doc.Time, doc.Note, string(data))
			if err != nil {
				fail()
				return
			}
			info, _ := json.Marshal(map[string]any{"revision": doc.Revision, "count": len(changed)})
			if _, err = tx.Exec("INSERT INTO audit_events(actor,action,resource_type,resource_id,detail,created_at) VALUES(?,?,?,?,?,?)", actor, "save-design", "work-items", strconv.FormatInt(id, 10), string(info), doc.Time); err != nil {
				fail()
				return
			}
			if tx.Commit() != nil {
				fail()
				return
			}
			deliveryJSON(w, doc)
		})
	}
}
