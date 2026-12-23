package deploy

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type designSummary struct {
	designMeta
	Work     int64  `json:"work_item_id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	External string `json:"external_id,omitempty"`
}

func (s *Store) listWorkDesigns(w http.ResponseWriter, r *http.Request) {
	actor := strings.TrimSpace(r.Header.Get("X-User"))
	if actor == "" || actor == "local" {
		deliveryWriteError(w, 403, "请使用已登录的平台账号")
		return
	}
	q := r.URL.Query()
	term, kind := strings.TrimSpace(q.Get("q")), q.Get("kind")
	page, err := strconv.Atoi(q.Get("page"))
	if q.Get("page") == "" {
		page, err = 1, nil
	}
	if err != nil || page < 1 || page > 1000000 || utf8.RuneCountInString(term) > 120 || (kind != "" && kind != "requirement" && kind != "bug") {
		deliveryWriteError(w, 400, "请检查关键词、工作项类型和页码")
		return
	}
	// Select the latest metadata only. Never scan the document bodies or page over revisions.
	from := ` FROM work_items w JOIN research_design_revisions d ON d.work_item_id=w.id
 AND d.revision=(SELECT MAX(last_rev.revision) FROM research_design_revisions last_rev WHERE last_rev.work_item_id=w.id) WHERE 1=1`
	meta := "d.revision,d.actor,d.created_at,d.note"
	order := "d.created_at DESC,w.id DESC"
	size := 20
	var args []any
	if q.Get("available") == "true" {
		// The creation picker only offers unstarted work the actor can edit.
		from = ` FROM work_items w WHERE NOT EXISTS (SELECT 1 FROM research_design_revisions d WHERE d.work_item_id=w.id)`
		if r.Header.Get("X-Role") != "admin" {
			from += ` AND (w.owner=? OR w.assigned_to=? OR EXISTS (SELECT 1 FROM research_work_relations rel WHERE rel.work_item_id=w.id AND rel.actor=? AND rel.kind='participant'))`
			args = append(args, actor, actor, actor)
		}
		meta = "0,'',0,''"
		order = "w.updated_at DESC,w.id DESC"
		size = 10
	}
	if kind != "" {
		from += " AND w.kind=?"
		args = append(args, kind)
	}
	if term != "" {
		id, _ := strconv.ParseInt(strings.TrimPrefix(term, "#"), 10, 64)
		if strings.HasPrefix(term, "#") && id > 0 {
			from += " AND (w.id=? OR w.external_id=?)"
			args = append(args, id, strings.TrimPrefix(term, "#"))
		} else {
			from += ` AND (LOWER(w.title) LIKE LOWER(?) ESCAPE '!' OR LOWER(w.external_id) LIKE LOWER(?) ESCAPE '!' OR w.id=?)`
			args = append(args, buildLike(term), buildLike(term), id)
		}
	}
	fail := func() { deliveryWriteError(w, 500, "读取设计文档列表失败") }
	tx, err := s.db.Begin()
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	var total int
	if tx.QueryRow("SELECT COUNT(*)"+from, args...).Scan(&total) != nil {
		fail()
		return
	}
	if maxPage := (total + size - 1) / size; page > maxPage {
		page = max(1, maxPage)
	}
	rows, err := tx.Query(`SELECT w.id,w.title,w.kind,w.source,COALESCE(w.external_id,''),`+meta+from+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	entries := make([]designSummary, 0, size)
	for rows.Next() {
		var v designSummary
		if rows.Scan(&v.Work, &v.Title, &v.Kind, &v.Source, &v.External, &v.Revision, &v.Actor, &v.Time, &v.Note) != nil {
			fail()
			return
		}
		entries = append(entries, v)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	deliveryJSON(w, map[string]any{"items": entries, "page": page, "page_size": size, "total": total})
}
