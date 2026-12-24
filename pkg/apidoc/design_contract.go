package apidoc

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

func DesignContracts(raw []byte, wanted map[string]bool) map[string]string {
	root, operations, err := decodeDocument(raw)
	if err != nil {
		return nil
	}
	index := newContractIndex(root)
	result := map[string]string{}
	for _, operation := range operations {
		if !wanted[operation.ID] {
			continue
		}
		contract := operationContract(root, operation)
		dependencies, err := index.dependencies(contract)
		if err != nil {
			return nil
		}
		body, err := json.Marshal([]any{contract, dependencies})
		if err != nil {
			return nil
		}
		result[operation.ID] = fmt.Sprintf("%x", sha256.Sum256(body))
	}
	return result
}
