package apidoc

import "reflect"

// A field comparison must not use Comparison.Changes as its work list: that
// presentation is truncated by count and size. Compare the actual contracts
// and their transitive local references before expanding any schema fields.
type fieldDocument struct {
	root map[string]any
	ops  []Operation
}

func fieldDelta(before, after []byte, operation string) (fieldDocument, fieldDocument, map[string]bool, error) {
	var a, b fieldDocument
	var err error
	a.root, a.ops, err = decodeDocument(before)
	if err != nil {
		return a, b, nil, err
	}
	b.root, b.ops, err = decodeDocument(after)
	if err != nil {
		return a, b, nil, err
	}
	if operation != "" {
		return a, b, map[string]bool{operation: true}, nil
	}
	changed := map[string]bool{}
	old := map[string]int{}
	for i, op := range a.ops {
		old[op.ID] = i
	}
	left, right := newContractIndex(a.root), newContractIndex(b.root)
	for j, op := range b.ops {
		i, ok := old[op.ID]
		delete(old, op.ID)
		// Dubbo field pointers include the original method array position.
		if !ok || op.Protocol == "dubbo" && i != j {
			changed[op.ID] = true
			continue
		}
		prev, next := operationContract(a.root, a.ops[i]), operationContract(b.root, op)
		if !reflect.DeepEqual(prev, next) {
			changed[op.ID] = true
			continue
		}
		refs, err := left.dependencies(prev)
		if err != nil {
			return a, b, nil, err
		}
		if len(refs) == 0 {
			continue
		}
		other, err := right.dependencies(next)
		if err != nil {
			return a, b, nil, err
		}
		if len(refs) != len(other) {
			changed[op.ID] = true
			continue
		}
		for ref := range refs {
			if _, exists := other[ref]; !exists || left.hashes[ref] != right.hashes[ref] {
				changed[op.ID] = true
				break
			}
		}
	}
	for id := range old {
		changed[id] = true
	}
	return a, b, changed, nil
}

// ChangedDocumentEntities returns both sides for the same complete set of
// affected operations. Absence from both sets means preserve prior provenance.
func ChangedDocumentEntities(before, after []byte) (map[string]Entity, map[string]Entity, error) {
	a, b, changed, err := fieldDelta(before, after, "")
	if err != nil {
		return nil, nil, err
	}
	previous, err := a.entities(changed)
	if err != nil {
		return nil, nil, err
	}
	current, err := b.entities(changed)
	if err != nil {
		return nil, nil, err
	}
	return previous, current, nil
}
