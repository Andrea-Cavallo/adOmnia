package oassync

import (
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// Change is one difference between two spec documents. From is set only for
// moved operations and holds their previous key.
type Change struct {
	Operation string `json:"operation"`
	From      string `json:"from,omitempty"`
}

// SpecDiff is the comparison of a base spec with the current one at its source.
// CompareSpecDocuments fills only the change lists and InSync: Collection, Source and
// Unlinked are filled by the caller that knows the collection and its requests.
type SpecDiff struct {
	Collection string   `json:"collection"`
	Source     string   `json:"source"`
	InSync     bool     `json:"inSync"`
	Added      []Change `json:"added"`
	Removed    []Change `json:"removed"`
	Changed    []Change `json:"changed"`
	Moved      []Change `json:"moved"`
	Unlinked   []string `json:"unlinkedRequests,omitempty"`
}

// operationFingerprint is one operation's identity for the comparison: its
// operationId and a deterministic JSON sum of its resolved shape.
type operationFingerprint struct {
	operationID string
	sum         string
}

// CompareSpecDocuments diffs two parsed specs operation by operation. Operations are
// matched by "METHOD /path" key; an operation that keeps its operationId on a
// new key counts as moved, one whose resolved shape changed as changed. A
// difference in the resolved servers (or the Swagger host/basePath) adds a
// "servers" change. Fingerprints are deterministic JSON (jsonutil), so map
// iteration order never produces false drift.
func CompareSpecDocuments(base, next map[string]any) (SpecDiff, error) {
	before, err := fingerprintsOf(base)
	if err != nil {
		return SpecDiff{}, err
	}
	after, err := fingerprintsOf(next)
	if err != nil {
		return SpecDiff{}, err
	}
	diff := SpecDiff{Added: []Change{}, Removed: []Change{}, Changed: []Change{}, Moved: []Change{}}
	byID := map[string]string{}
	for key, info := range after {
		if info.operationID != "" {
			byID[info.operationID] = key
		}
	}
	claimed := map[string]bool{}
	for _, key := range sortedKeys(before) {
		info := before[key]
		if current, ok := after[key]; ok {
			claimed[key] = true
			if current.sum != info.sum {
				diff.Changed = append(diff.Changed, Change{Operation: key})
			}
			continue
		}
		_, targetExisted := before[byID[info.operationID]]
		if target, ok := byID[info.operationID]; ok && info.operationID != "" && !targetExisted && !claimed[target] {
			claimed[target] = true
			diff.Moved = append(diff.Moved, Change{Operation: target, From: key})
			continue
		}
		diff.Removed = append(diff.Removed, Change{Operation: key})
	}
	for _, key := range sortedKeys(after) {
		if _, existed := before[key]; !existed && !claimed[key] {
			diff.Added = append(diff.Added, Change{Operation: key})
		}
	}
	baseServers, err := jsonutil.Marshal(resolveDeep(base, base["servers"], map[string]bool{}, 0))
	if err != nil {
		return SpecDiff{}, fmt.Errorf("fingerprinting the base servers: %w", err)
	}
	nextServers, err := jsonutil.Marshal(resolveDeep(next, next["servers"], map[string]bool{}, 0))
	if err != nil {
		return SpecDiff{}, fmt.Errorf("fingerprinting the next servers: %w", err)
	}
	if string(baseServers) != string(nextServers) || stringValue(base, "host") != stringValue(next, "host") || stringValue(base, "basePath") != stringValue(next, "basePath") {
		diff.Changed = append(diff.Changed, Change{Operation: "servers"})
	}
	diff.InSync = len(diff.Added)+len(diff.Removed)+len(diff.Changed)+len(diff.Moved) == 0
	return diff, nil
}

// fingerprintsOf indexes the operations of a spec by OperationKey, each with
// the deterministic JSON sum of its resolved shape: parameters (path item and
// operation level merged), requestBody, responses, security, description and
// consumes.
func fingerprintsOf(spec map[string]any) (map[string]operationFingerprint, error) {
	operations := map[string]operationFingerprint{}
	paths := nestedMap(spec, "paths")
	for _, path := range sortedKeys(paths) {
		item := resolveRefObject(spec, paths[path])
		if item == nil {
			continue
		}
		for _, method := range operationMethods {
			operation := resolveRefObject(spec, item[method])
			if operation == nil {
				continue
			}
			parameters := map[string]any{}
			for _, raw := range append(append([]any{}, arrayValue(item["parameters"])...), arrayValue(operation["parameters"])...) {
				param := resolveRefObject(spec, raw)
				if param == nil {
					continue
				}
				parameters[stringValue(param, "in")+" "+stringValue(param, "name")] = resolveDeep(spec, param, map[string]bool{}, 0)
			}
			shape := map[string]any{
				"parameters":  parameters,
				"requestBody": resolveDeep(spec, operation["requestBody"], map[string]bool{}, 0),
				"responses":   resolveDeep(spec, operation["responses"], map[string]bool{}, 0),
				"security":    operation["security"],
				"description": operation["description"],
				"consumes":    operation["consumes"],
			}
			sum, err := jsonutil.Marshal(shape)
			if err != nil {
				return nil, fmt.Errorf("fingerprinting %s: %w", OperationKey(method, path), err)
			}
			operations[OperationKey(method, path)] = operationFingerprint{operationID: stringValue(operation, "operationId"), sum: string(sum)}
		}
	}
	return operations, nil
}
