package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"logplatform/pkg/apidoc"
	"sort"
	"strings"
	"sync"
)

type searchSnapshot struct {
	base   documentSearchItem
	digest string
	bytes  int64
}
type searchOperation struct {
	item  documentSearchItem
	terms string
}
type searchIndex struct {
	operations []searchOperation
	groups     []string
	cost       int
}
type documentIndexCache struct {
	mutex   sync.Mutex
	entries map[int64]cachedDocument
	size    int
	tick    uint64
}
type cachedDocument struct {
	digest string
	bytes  int64
	index  *searchIndex
	used   uint64
}

func (cache *documentIndexCache) lookup(snapshot searchSnapshot) *searchIndex {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cached, ok := cache.entries[snapshot.base.SnapshotID]
	if !ok || cached.digest != snapshot.digest || cached.bytes != snapshot.bytes {
		return nil
	}
	cache.tick++
	cached.used = cache.tick
	cache.entries[snapshot.base.SnapshotID] = cached
	return cached.index
}
func (cache *documentIndexCache) put(snapshot searchSnapshot, index *searchIndex) {
	const limit = 48 << 20
	if index.cost > limit {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.entries == nil {
		cache.entries = make(map[int64]cachedDocument)
	}
	id := snapshot.base.SnapshotID
	if old, ok := cache.entries[id]; ok {
		cache.size -= old.index.cost
		delete(cache.entries, id)
	}
	for len(cache.entries) >= 128 || cache.size+index.cost > limit {
		var victim int64
		for key, value := range cache.entries {
			if victim == 0 || value.used < cache.entries[victim].used {
				victim = key
			}
		}
		cache.size -= cache.entries[victim].index.cost
		delete(cache.entries, victim)
	}
	cache.tick++
	cache.entries[id] = cachedDocument{snapshot.digest, snapshot.bytes, index, cache.tick}
	cache.size += index.cost
}
func (cache *documentIndexCache) load(ctx context.Context, store *Store, snapshot searchSnapshot) (*searchIndex, error) {
	if cached := cache.lookup(snapshot); cached != nil {
		return cached, nil
	}
	var raw, fallback, ownerRaw, history, updateRaw string
	err := store.db.QueryRowContext(ctx, `SELECT v.document,COALESCE(m.maintainer,''),COALESCE(om.document,''),CASE WHEN updates.document IS NULL THEN COALESCE(lineage.document,'{}') ELSE '{}' END,COALESCE(updates.document,'') FROM api_document_versions v LEFT JOIN api_document_maintainers m ON m.snapshot_id=v.id LEFT JOIN api_document_maintainer_maps om ON om.snapshot_id=v.id LEFT JOIN api_document_operation_updates updates ON updates.snapshot_id=v.id LEFT JOIN api_document_lineage lineage ON lineage.snapshot_id=v.id AND updates.document IS NULL WHERE v.id=? AND v.application_id=? AND COALESCE(v.digest,'')=?`, snapshot.base.SnapshotID, snapshot.base.ApplicationID, snapshot.digest).Scan(&raw, &fallback, &ownerRaw, &history, &updateRaw)
	if err != nil {
		return nil, fmt.Errorf("文档检索失败，请刷新")
	}
	_, operations, _, err := apidoc.Parse([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("文档快照 #%d 无法读取，请核对文档后重试", snapshot.base.SnapshotID)
	}
	owners, err := decodeDocumentMaintainers(ownerRaw)
	if err != nil {
		return nil, err
	}
	if err = applyFrozenDocumentMaintainers(operations, owners, fallback); err != nil {
		return nil, err
	}
	var updates map[string]DocumentOperationUpdate
	if updateRaw != "" {
		if json.Unmarshal([]byte(updateRaw), &updates) != nil {
			return nil, fmt.Errorf("接口更新记录无法读取")
		}
	} else {
		updates = decodeOperationUpdates(history, snapshot.base.SnapshotID)
	}
	sort.Slice(operations, func(left, right int) bool { return operations[left].ID < operations[right].ID })
	index := &searchIndex{operations: make([]searchOperation, 0, len(operations))}
	seen := map[string]bool{}
	for _, operation := range operations {
		item := documentSearchItem{ID: operation.ID, Path: operation.Path, Method: operation.Method, Summary: operation.Summary, Maintainer: operation.Maintainer, Tags: operation.Tags, SSE: operation.SSE, Update: updates[operation.ID]}
		terms := strings.ToLower(strings.Join([]string{item.Summary, operation.Description, item.Path, item.Method, item.Maintainer, strings.Join(item.Tags, " ")}, " "))
		index.operations = append(index.operations, searchOperation{item, terms})
		index.cost += 384 + len(terms)*2 + len(item.ID) + len(item.Tags)*16
		for _, tag := range item.Tags {
			if !seen[tag] {
				seen[tag] = true
				index.groups = append(index.groups, tag)
			}
		}
	}
	cache.put(snapshot, index)
	return index, nil
}
