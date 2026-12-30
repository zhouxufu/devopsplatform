package deploy

import (
	"bytes"
	"compress/zlib"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"logplatform/pkg/apidoc"
	"sync"
)

// Cache only immutable data, never formatted responses, identities resolved for
// the current user, current-version state, or editable report associations.
const detailCacheLimit = 64 << 20

type detailKey struct {
	app, environment, digest, part string
	id                             int64
}
type detailPart struct {
	index   *apidoc.HTTPViewIndex
	owners  map[string]DocumentMaintainer
	lineage DocumentLineage
	updates map[string]DocumentOperationUpdate
	cost    int
	used    uint64
}
type documentDetailCache struct {
	mu      sync.Mutex
	entries map[detailKey]*detailPart
	loading map[detailKey]chan struct{}
	size    int
	tick    uint64
}

// Concurrent requests for a snapshot share the load. Cancellation or a failed
// read never populates the cache or poisons the other requests.
func (c *documentDetailCache) get(ctx context.Context, key detailKey, load func() (*detailPart, error)) (*detailPart, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		if v := c.entries[key]; v != nil {
			c.tick++
			v.used = c.tick
			c.mu.Unlock()
			return v, nil
		}
		if ready := c.loading[key]; ready != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-ready:
				continue
			}
		}
		if c.loading == nil {
			c.loading = make(map[detailKey]chan struct{})
			c.entries = make(map[detailKey]*detailPart)
		}
		ready := make(chan struct{})
		c.loading[key] = ready
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			delete(c.loading, key)
			close(ready)
			c.mu.Unlock()
		}()
		v, err := load()
		if err == nil && v.cost <= detailCacheLimit && key.digest != "" {
			c.mu.Lock()
			for len(c.entries) >= 256 || c.size+v.cost > detailCacheLimit {
				var victim detailKey
				for k, p := range c.entries {
					if c.entries[victim] == nil || p.used < c.entries[victim].used {
						victim = k
					}
				}
				c.size -= c.entries[victim].cost
				delete(c.entries, victim)
			}
			c.tick++
			v.used = c.tick
			c.entries[key] = v
			c.size += v.cost
			c.mu.Unlock()
		}
		return v, err
	}
}

// MySQL COMPRESS prefixes a zlib stream with a little-endian length and may
// append a padding byte. Limit decompression before allocating any output.
func unpackDocument(data []byte) ([]byte, error) {
	if len(data) < 5 {
		return nil, fmt.Errorf("压缩文档不完整")
	}
	n := int64(binary.LittleEndian.Uint32(data[:4]))
	if n > detailCacheLimit {
		return nil, fmt.Errorf("压缩文档超过读取上限")
	}
	r, err := zlib.NewReader(bytes.NewReader(data[4:]))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// Reading to a clean EOF also verifies the zlib trailer. A truncated
	// checksum can still produce exactly n bytes and io.ErrUnexpectedEOF.
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	extra, err := io.Copy(io.Discard, io.LimitReader(r, 1))
	if err != nil {
		return nil, err
	}
	if extra != 0 {
		return nil, fmt.Errorf("文档长度不符")
	}
	return b, nil
}

const (
	detailContract = "api_document_versions"
	detailOwners   = "api_document_maintainer_maps"
	detailHistory  = "api_document_lineage"
	detailUpdates  = "api_document_operation_updates"
)

func (s *Store) readDetailPart(ctx context.Context, v APIDocumentSnapshot, part string) (*detailPart, error) {
	key := detailKey{v.ApplicationID, v.Environment, v.Digest, part, v.ID}
	return s.documentDetails.get(ctx, key, func() (*detailPart, error) {
		var from string
		args := []any{v.ID}
		switch part {
		case detailContract:
			from = " FROM api_document_versions WHERE id=? AND application_id=? AND environment=? AND digest=?"
			args = append(args, v.ApplicationID, v.Environment, v.Digest)
		case detailOwners, detailHistory, detailUpdates:
			from = " FROM " + part + " WHERE snapshot_id=?"
		default:
			return nil, fmt.Errorf("未知接口文档数据")
		}
		var raw []byte
		if s.db.dialect == "mysql" {
			var packed []byte
			err := s.db.QueryRowContext(ctx, "SELECT COMPRESS(document)"+from, args...).Scan(&packed)
			if err == sql.ErrNoRows {
				return nil, err
			}
			if err == nil && len(packed) > 0 {
				raw, _ = unpackDocument(packed)
			}
		}
		// SQLite, MySQL without compression, and oversized blobs use the original
		// query. No partial or invalid decompression result is ever used.
		if raw == nil {
			if err := s.db.QueryRowContext(ctx, "SELECT document"+from, args...).Scan(&raw); err != nil {
				return nil, err
			}
		}
		// Parsed metadata belongs to the cache. Readers must project to new
		// maps before filtering, resolving names or enriching report details.
		p := &detailPart{cost: 3 * len(raw)}
		var err error
		switch part {
		case detailContract:
			p.index, err = apidoc.IndexHTTP(raw)
			if err == nil {
				p.cost = p.index.EstimatedBytes()
			}
		case detailOwners:
			p.owners, err = decodeDocumentMaintainers(string(raw))
		case detailHistory:
			p.lineage, err = decodeDocumentLineage(raw, v.ID, nil)
		case detailUpdates:
			err = json.Unmarshal(raw, &p.updates)
		}
		return p, err
	})
}

func (s *Store) detailView(ctx context.Context, v APIDocumentSnapshot, op string) ([]byte, error) {
	part, err := s.readDetailPart(ctx, v, detailContract)
	if err != nil {
		return nil, err
	}
	return part.index.View(op)
}

type detailBaseline struct {
	document []byte
	err      error
}

func (s *Store) readDetailBaseline(ctx context.Context, v APIDocumentSnapshot, op string) detailBaseline {
	if v.BaselineID == 0 {
		return detailBaseline{}
	}
	base, err := s.documentMetadata(ctx, v.ApplicationID, v.BaselineID)
	if err != nil {
		return detailBaseline{err: err}
	}
	if base.Environment != v.Environment || base.Protocol != v.Protocol {
		return detailBaseline{err: fmt.Errorf("文档基线环境或协议不匹配")}
	}
	b, err := s.detailView(ctx, base, op)
	return detailBaseline{b, err}
}

func (s *Store) documentMetadata(ctx context.Context, app string, id int64) (APIDocumentSnapshot, error) {
	return scanDocument(s.db.QueryRowContext(ctx, "SELECT "+documentMetadataColumns+" FROM api_document_versions WHERE application_id=? AND id=?", app, id))
}

type operationDetail struct {
	document   []byte
	baseline   detailBaseline
	owners     map[string]DocumentMaintainer
	lineage    DocumentLineage
	lineageErr error
	updates    map[string]DocumentOperationUpdate
}

// The contract, baseline and provenance are independent reads. Join all
// workers even on missing paths or cancellation. Missing baseline/provenance
// remains a warning, whereas failures reading frozen owners must fail closed.
func (s *Store) operationDetail(ctx context.Context, v APIDocumentSnapshot, operation string) (operationDetail, error) {
	var result operationDetail
	var ownerErr, err error
	var wg sync.WaitGroup
	if v.Protocol == "http" && v.BaselineID != 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result.baseline = s.readDetailBaseline(ctx, v, operation)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if owners, e := s.readDetailPart(ctx, v, detailOwners); e == nil {
			result.owners = owners.owners
		} else if e != sql.ErrNoRows {
			ownerErr = e
			return
		}
		if history, e := s.readDetailPart(ctx, v, detailHistory); e == nil {
			result.lineage = history.lineage
		} else {
			result.lineage, result.lineageErr = decodeDocumentLineage(nil, v.ID, e)
		}
		if updates, e := s.readDetailPart(ctx, v, detailUpdates); e == nil {
			result.updates = updates.updates
		}
	}()
	if v.Protocol == "http" {
		result.document, err = s.detailView(ctx, v, operation)
	} else {
		result.document = v.Document
	}
	wg.Wait()
	if err != nil {
		return result, err
	}
	return result, ownerErr
}
