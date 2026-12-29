package server

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"logplatform/internal/types"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrLogQueueFull = errors.New("日志投递队列已满，尚未确认本批次，请稍后重试")
var ErrLogIdentityConflict = errors.New("相同日志事件或批次标识携带不同内容")

type queuedLog struct {
	Event    types.Event `json:"event"`
	Key      string      `json:"key"`
	Sequence int64       `json:"sequence"`
}

func hashLog(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func compressLogs(v any) ([]byte, error) {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err := json.NewEncoder(z).Encode(v); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
func unpackLogs(b []byte) ([]queuedLog, error) {
	z, e := gzip.NewReader(bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	defer z.Close()
	var out []queuedLog
	e = json.NewDecoder(io.LimitReader(z, 32<<20)).Decode(&out)
	return out, e
}
func newLogID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func invalidLog(e types.Event, retention int) string {
	if e.Service == "" || strings.TrimSpace(e.Message) == "" {
		return "缺少服务或日志正文"
	}
	now := time.Now()
	if e.Ts < now.AddDate(0, 0, -retention).UnixMilli() || e.Ts > now.Add(24*time.Hour).UnixMilli() {
		return "日志时间超出保留期或未来容差"
	}
	for _, s := range []string{e.ID, e.Service, e.Environment, e.Host, e.Path, e.TraceID, e.ApplicationID} {
		if len(s) > 4096 || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\r\n") {
			return "日志维度非法或过长"
		}
	}
	if len(e.Message) > 256<<10 || !utf8.ValidString(e.Message) {
		return "日志正文无效或超过 256 KiB"
	}
	return ""
}

// AcceptBatch commits receipt identities and compressed payload atomically before
// acknowledging the Agent. The queue is not a second searchable log backend.
func (s *Storage) AcceptBatch(agent, batch, sourceHash string, evs []types.Event) ([]types.Event, int, error) {
	if len(evs) == 0 {
		return []types.Event{}, 0, nil
	}
	if batch == "" {
		batch = newLogID()
	}
	batchKey := hashLog([]string{agent, batch})
	s.mu.Lock()
	defer s.mu.Unlock()
	var existing string
	if err := s.db.QueryRow(`SELECT source_hash FROM log_batch_receipts WHERE id=?`, batchKey).Scan(&existing); err == nil {
		if existing != sourceHash {
			return nil, 0, ErrLogIdentityConflict
		}
		return []types.Event{}, 0, nil
	} else if err != sql.ErrNoRows {
		return nil, 0, err
	}
	if s.DiskUsage() >= s.opts.QueueMaxBytes {
		return nil, 0, ErrLogQueueFull
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	var seq int64
	tx.QueryRow(`SELECT CAST(value AS INTEGER) FROM log_state WHERE key='sequence'`).Scan(&seq)
	now := time.Now().UnixMilli()
	accepted := []types.Event{}
	payload := []queuedLog{}
	quarantined := 0
	var quarantineBytes int64
	for i, original := range evs {
		e := original
		if e.ID == "" {
			e.ID = hashLog([]any{batchKey, i})
		}
		key := hashLog([]string{e.Service, e.Environment, e.ID})
		// App catalog resolution and enrichment are server-side, not source identity.
		identity := original
		identity.ID = e.ID
		identity.ApplicationID = ""
		fingerprint := hashLog(identity)
		var prior string
		err = tx.QueryRow(`SELECT payload_hash FROM log_receipts WHERE event_key=?`, key).Scan(&prior)
		if err == nil {
			if prior != fingerprint {
				return nil, 0, ErrLogIdentityConflict
			}
			continue
		}
		if err != sql.ErrNoRows {
			return nil, 0, err
		}
		reason := invalidLog(e, s.retentionDays)
		if reason == "" && e.Ts < time.Now().Add(-s.opts.RetryWindow).UnixMilli() {
			reason = "超过接收重试窗口；需明确检查后修复/补录"
		}
		if _, err = tx.Exec(`INSERT INTO log_receipts(event_key,payload_hash,batch_id,created_at) VALUES(?,?,?,?)`, key, fingerprint, batchKey, now); err != nil {
			return nil, 0, err
		}
		if reason != "" {
			raw, _ := json.Marshal(original)
			compressed, e2 := compressLogs(json.RawMessage(raw))
			if e2 != nil {
				return nil, 0, e2
			}
			if _, err = tx.Exec(`INSERT INTO log_quarantine(batch_id,event_id,payload,reason,created_at) VALUES(?,?,?,?,?)`, batchKey, e.ID, compressed, reason, now); err != nil {
				return nil, 0, err
			}
			quarantineBytes += int64(len(compressed))
			quarantined++
			continue
		}
		Enrich(&e, 256<<10)
		seq++
		payload = append(payload, queuedLog{e, key, seq})
		accepted = append(accepted, e)
	}
	compressed, err := compressLogs(payload)
	if err != nil {
		return nil, 0, err
	}
	// Account for page/index/WAL overhead and refuse the entire transaction.
	if s.DiskUsage()+(int64(len(compressed))+quarantineBytes)*3+int64(len(evs))*2048 > s.opts.QueueMaxBytes {
		return nil, 0, ErrLogQueueFull
	}
	if _, err = tx.Exec(`INSERT INTO log_batch_receipts(id,source_hash,created_at) VALUES(?,?,?)`, batchKey, sourceHash, now); err != nil {
		return nil, 0, err
	}
	if _, err = tx.Exec(`INSERT INTO log_batches(id,source_hash,payload,created_at) VALUES(?,?,?,?)`, batchKey, sourceHash, compressed, now); err != nil {
		return nil, 0, err
	}
	if _, err = tx.Exec(`INSERT INTO log_state(key,value) VALUES('sequence',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.FormatInt(seq, 10)); err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return accepted, quarantined, nil
}
func (s *Storage) InsertUnique(evs []types.Event) ([]types.Event, error) {
	out, _, err := s.AcceptBatch("internal", newLogID(), hashLog(evs), evs)
	return out, err
}
func (s *Storage) Insert(evs []types.Event) (int, error) {
	out, err := s.InsertUnique(evs)
	return len(out), err
}
func logsWire(events []queuedLog) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, r := range events {
		e := r.Event
		if err := enc.Encode(map[string]any{"_time": time.UnixMilli(e.Ts).UTC().Format(time.RFC3339Nano), "ts": e.Ts, "event_id": e.ID, "event_key": r.Key, "ingest_sequence": r.Sequence, "application_id": e.ApplicationID, "service": e.Service, "environment": e.Environment, "host": e.Host, "path": e.Path, "level": e.Level, "trace_id": e.TraceID, "_msg": e.Message}); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

// Keep verification queries below the backend's default 16 KiB query limit,
// including a full 2,000-event Agent request. Never use physical counts as ACKs.
func (s *Storage) visibleLogKeys(events []queuedLog) (map[string]bool, error) {
	visible := map[string]bool{}
	for start := 0; start < len(events); start += 100 {
		end := start + 100
		if end > len(events) {
			end = len(events)
		}
		ids := []string{}
		for _, e := range events[start:end] {
			ids = append(ids, vlQuote(e.Key))
		}
		// Keys identify immutable events whose timestamps are known. Do not
		// search the entire retention period on every confirmation.
		lo, hi := events[start].Event.Ts, events[start].Event.Ts
		for _, e := range events[start:end] {
			lo = min(lo, e.Event.Ts)
			hi = max(hi, e.Event.Ts)
		}
		rows, err := s.query(s.ctx, "event_key:in("+strings.Join(ids, ",")+") | uniq event_key", lo, hi)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			visible[r["event_key"]] = true
		}
	}
	return visible, nil
}
func (s *Storage) verifyBatch(events []queuedLog) (bool, error) {
	visible, err := s.visibleLogKeys(events)
	if err != nil {
		return false, err
	}
	for _, e := range events {
		if !visible[e.Key] {
			return false, nil
		}
	}
	return true, nil
}

// The original query sorted the entire queue to get one row. Each lane now
// walks an ordered index. A zero checked_at also covers manual rechecks.
// The last lane includes any overdue pending batch as well as replay copies.
const (
	deliveryColumns = "SELECT id,payload,sent_at,attempts FROM log_batches "
	deliveryOrder   = " ORDER BY checked_at,created_at LIMIT 64"
	firstDelivery   = deliveryColumns + "WHERE checked_at=0" + deliveryOrder
	confirmDelivery = deliveryColumns + "WHERE visible_at=0 AND checked_at>0 AND checked_at<?" + deliveryOrder
	replayDelivery  = deliveryColumns + "WHERE checked_at>0 AND checked_at<?" + deliveryOrder
)

type deliveryBatch struct {
	id       string
	sent     int64
	attempts int
	events   []queuedLog
	missing  bool
}

// Bound the work per turn without splitting an agent's durable receipt.
// Release the only database connection before contacting VictoriaLogs.
func (s *Storage) deliveryGroup(query string, args ...any) ([]deliveryBatch, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var group []deliveryBatch
	count, size := 0, 0
	for rows.Next() {
		var b deliveryBatch
		var packed []byte
		if err = rows.Scan(&b.id, &packed, &b.sent, &b.attempts); err != nil {
			return nil, err
		}
		b.events, err = unpackLogs(packed)
		if err != nil {
			return nil, fmt.Errorf("持久队列载荷损坏，保留原记录，未确认投递")
		}
		for _, e := range b.events {
			size += len(e.Event.Message) + len(e.Event.Path) + len(e.Event.TraceID) + len(e.Event.Host) + 512
		}
		group = append(group, b)
		count += len(b.events)
		if count >= 400 || size >= 1<<20 {
			break
		}
	}
	return group, rows.Err()
}

func (s *Storage) deliverOne() (bool, error) {
	s.deliveryMu.Lock()
	defer s.deliveryMu.Unlock()
	return s.deliverTurn()
}

// Caller holds deliveryMu.
func (s *Storage) deliverTurn() (bool, error) {
	// Give confirmations and replay their own turns even during a sustained
	// influx. If a lane is empty, immediately use the next one.
	for i := 0; i < 3; i++ {
		turn := s.deliveryTurn
		s.deliveryTurn = (turn + 1) % 3
		var group []deliveryBatch
		var err error
		switch turn {
		case 0:
			group, err = s.deliveryGroup(firstDelivery)
		case 1:
			group, err = s.deliveryGroup(confirmDelivery, time.Now().Add(-time.Second).UnixMilli())
		case 2:
			group, err = s.deliveryGroup(replayDelivery, time.Now().Add(-time.Minute).UnixMilli())
		}
		if err != nil {
			return false, err
		}
		if len(group) == 0 {
			continue
		}
		err = s.deliverGroup(group)
		return err == nil, err
	}
	return false, nil
}

func (s *Storage) deliverGroup(group []deliveryBatch) error {
	var all, missing []queuedLog
	for _, b := range group {
		all = append(all, b.events...)
	}
	visible, err := s.visibleLogKeys(all)
	if err != nil {
		return err
	}
	for i := range group {
		b := &group[i]
		for _, e := range b.events {
			if !visible[e.Key] {
				b.missing = true
				if b.attempts < 5 {
					missing = append(missing, e)
				}
			}
		}
		if b.missing && b.attempts >= 5 {
			if err = s.quarantineUnconfirmed(b.id, b.events); err != nil {
				return err
			}
		}
	}
	if len(missing) > 0 {
		wire, err := logsWire(missing)
		if err != nil {
			return err
		}
		resp, err := s.request(s.ctx, "POST", "/insert/jsonline", url.Values{"_stream_fields": {"application_id,environment,host"}}, wire, "application/x-ndjson")
		if err != nil {
			for _, b := range group {
				if b.missing && b.attempts < 5 {
					_, _ = s.db.Exec("UPDATE log_batches SET last_error=? WHERE id=?", err.Error(), b.id)
					break
				}
			}
			return err
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
	}

	// A 2xx response is not evidence of visibility. Keep each original
	// payload until all its keys are observed after the replay window.
	now := time.Now()
	stamp := now.UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, b := range group {
		switch {
		case b.missing && b.attempts >= 5:
			continue // handled atomically by quarantineUnconfirmed
		case b.missing:
			_, err = tx.Exec("UPDATE log_batches SET sent_at=?,checked_at=?,visible_at=0,attempts=attempts+1,last_error='' WHERE id=?", stamp, stamp, b.id)
		case b.sent > 0 && now.Sub(time.UnixMilli(b.sent)) >= s.opts.ReplayWindow:
			_, err = tx.Exec("DELETE FROM log_batches WHERE id=? AND sent_at=?", b.id, b.sent)
		default:
			if b.sent == 0 {
				b.sent = stamp
			}
			_, err = tx.Exec("UPDATE log_batches SET sent_at=?,checked_at=?,visible_at=?,attempts=0,last_error='' WHERE id=?", b.sent, stamp, stamp, b.id)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Storage) maintainQueue() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-s.opts.RetryWindow).UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Pending/replay batches and unresolved quarantine always retain their keys.
	if _, err = tx.Exec(`DELETE FROM log_receipts WHERE created_at<? AND batch_id NOT IN (SELECT id FROM log_batches) AND batch_id NOT IN (SELECT batch_id FROM log_quarantine WHERE resolved_at=0)`, cutoff); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM log_batch_receipts WHERE created_at<? AND id NOT IN (SELECT id FROM log_batches) AND id NOT IN (SELECT batch_id FROM log_quarantine WHERE resolved_at=0)`, cutoff); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM log_quarantine WHERE resolved_at>0 AND resolved_at<?`, cutoff); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, _ = s.db.Exec(`PRAGMA incremental_vacuum(256)`)
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}
func (s *Storage) deliveryLoop() {
	defer close(s.stopped)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	maintenance := time.NewTicker(time.Minute)
	defer maintenance.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-s.wake:
		case <-tick.C:
		case <-maintenance.C:
			_ = s.backendHealth()
			_ = s.maintainQueue()
		}
		for i := 0; i < 100; i++ {
			ok, err := s.deliverOne()
			if err != nil {
				break
			}
			if !ok {
				break
			}
			select {
			case <-s.stop:
				return
			default:
			}
		}
	}
}

type LogStorageStatus struct {
	Backend             string `json:"backend"`
	QueueBytes          int64  `json:"queue_bytes"`
	QueueLimit          int64  `json:"queue_limit_bytes"`
	PendingBatches      int64  `json:"pending_batches"`
	ReplayBatches       int64  `json:"replay_batches"`
	Quarantined         int64  `json:"quarantined"`
	OldestPending       int64  `json:"oldest_pending"`
	LastError           string `json:"last_error,omitempty"`
	ReplayWindowSeconds int64  `json:"replay_window_seconds"`
	RetryWindowSeconds  int64  `json:"retry_window_seconds"`
}

func (s *Storage) StorageStatus() LogStorageStatus {
	out := LogStorageStatus{Backend: "victorialogs", QueueBytes: s.DiskUsage(), QueueLimit: s.opts.QueueMaxBytes, ReplayWindowSeconds: int64(s.opts.ReplayWindow.Seconds()), RetryWindowSeconds: int64(s.opts.RetryWindow.Seconds())}
	_ = s.db.QueryRow(`SELECT COUNT(*),COALESCE(MIN(created_at),0) FROM log_batches WHERE visible_at=0`).Scan(&out.PendingBatches, &out.OldestPending)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM log_batches WHERE visible_at>0`).Scan(&out.ReplayBatches)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM log_quarantine WHERE resolved_at=0`).Scan(&out.Quarantined)
	_ = s.db.QueryRow(`SELECT last_error FROM log_batches WHERE last_error<>'' ORDER BY checked_at LIMIT 1`).Scan(&out.LastError)
	return out
}
