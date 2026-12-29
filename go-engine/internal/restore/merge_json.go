// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
)

// RestoreMergeJson implements the merge-json restore strategy. It deep-merges
// source JSON into target JSON, with sorted keys and 2-space indentation. A byte
// order mark of the target stays.
func RestoreMergeJson(entry RestoreAction, source, target string, opts RestoreOptions) (*RestoreResult, error) {
	result := &RestoreResult{
		Source: source,
		Target: target,
	}
	boundary := targetBoundary(opts)

	// Check source exists.
	if _, err := boundary.stat("source-stat", source); os.IsNotExist(err) {
		result.Status = "failed"
		result.Error = requiredSourceMissingMessage
		return result, nil
	}

	// Read source JSON.
	sourceData, err := boundary.readSettings("source-read", source, configdoc.SavedJSON)
	if err != nil {
		result.Status = "failed"
		result.Error = sourceFailure("cannot read source", err)
		return result, nil
	}

	_, sourceData = configdoc.CutMark(sourceData)
	var sourceObj interface{}
	if err := json.Unmarshal(sourceData, &sourceObj); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("source JSON parse error: %v", err)
		return result, nil
	}

	// Read target JSON (empty object if file doesn't exist).
	var targetObj interface{} = map[string]interface{}{}
	var mark []byte
	if _, statErr := boundary.stat("target-snapshot-stat", target); statErr == nil {
		targetData, readErr := boundary.readSettings("target-snapshot-read", target, configdoc.OwnJSON)
		if readErr != nil {
			result.Status = "failed"
			result.Error = readFailure("cannot read target", readErr, target)
			return result, nil
		}
		mark, targetData = configdoc.CutMark(targetData)
		if len(targetData) > 0 {
			if err := json.Unmarshal(targetData, &targetObj); err != nil {
				// Target exists but isn't valid JSON — will be overwritten.
				targetObj = map[string]interface{}{}
			}
		}
	} else if opts.ValidationContext != nil && !os.IsNotExist(statErr) {
		result.Status = "failed"
		result.Error = fmt.Sprintf("cannot inspect target: %v", statErr)
		return result, nil
	}

	// Perform deep merge.
	merged := DeepMerge(targetObj, sourceObj)

	// Serialize with sorted keys and 2-space indent.
	mergedBytes, err := marshalSorted(merged)
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("JSON marshal error: %v", err)
		return result, nil
	}

	// Check if already up-to-date.
	if _, statErr := boundary.stat("target-up-to-date-stat", target); statErr == nil {
		existingData, readErr := boundary.readSettings("target-up-to-date-read", target, configdoc.OwnJSON)
		if readErr == nil {
			_, existingData = configdoc.CutMark(existingData)
			var existingObj interface{}
			if json.Unmarshal(existingData, &existingObj) == nil {
				existingBytes, marshalErr := marshalSorted(existingObj)
				if marshalErr == nil && string(existingBytes) == string(mergedBytes) {
					result.Status = "skipped_up_to_date"
					return result, nil
				}
			}
		}
	} else if opts.ValidationContext != nil && !os.IsNotExist(statErr) {
		result.Status = "failed"
		result.Error = fmt.Sprintf("cannot recheck target: %v", statErr)
		return result, nil
	}

	// Dry-run.
	if opts.DryRun {
		result.Status = "restored"
		return result, nil
	}
	finished, ok := beginFileWrite(entry, target, result, opts)
	if !ok {
		return result, nil
	}

	if err := boundary.atomicWrite("target-atomic-write", target, slices.Concat(mark, mergedBytes, []byte("\n")), boundary.mergeMode(target)); err != nil {
		result.Status = "failed"
		result.Error = writeFailure("write failed", err, target)
		return result, nil
	}
	finished()

	result.Status = "restored"
	return result, nil
}

// DeepMerge recursively merges source into target. Objects merge keys;
// arrays replace; scalars overwrite from source.
func DeepMerge(target, source interface{}) interface{} {
	if source == nil {
		return target
	}
	if target == nil {
		return source
	}

	targetMap, targetIsMap := target.(map[string]interface{})
	sourceMap, sourceIsMap := source.(map[string]interface{})

	if targetIsMap && sourceIsMap {
		result := make(map[string]interface{})
		// Copy all target keys.
		for k, v := range targetMap {
			result[k] = v
		}
		// Merge source keys.
		for k, v := range sourceMap {
			if existing, exists := result[k]; exists {
				result[k] = DeepMerge(existing, v)
			} else {
				result[k] = v
			}
		}
		return result
	}

	// For arrays and scalars, source wins.
	return source
}

// marshalSorted serializes an object as JSON with sorted keys and 2-space
// indentation.
func marshalSorted(v interface{}) ([]byte, error) {
	sorted := sortKeys(v)
	return json.MarshalIndent(sorted, "", "  ")
}

// sortKeys recursively sorts map keys for deterministic output.
func sortKeys(v interface{}) interface{} {
	switch val := v.(type) {
	case map[string]interface{}:
		sorted := newOrderedMap()
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sorted.keys = append(sorted.keys, k)
			sorted.values[k] = sortKeys(val[k])
		}
		return sorted
	case []interface{}:
		result := make([]interface{}, len(val))
		for i, item := range val {
			result[i] = sortKeys(item)
		}
		return result
	default:
		return v
	}
}

// orderedMap is a JSON-serializable map that preserves key insertion order.
type orderedMap struct {
	keys   []string
	values map[string]interface{}
}

func newOrderedMap() *orderedMap {
	return &orderedMap{values: make(map[string]interface{})}
}

// MarshalJSON implements json.Marshaler for orderedMap, producing a JSON
// object with keys in their insertion order.
func (om *orderedMap) MarshalJSON() ([]byte, error) {
	var buf []byte
	buf = append(buf, '{')
	for i, key := range om.keys {
		if i > 0 {
			buf = append(buf, ',')
		}
		keyBytes, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buf = append(buf, keyBytes...)
		buf = append(buf, ':')
		valBytes, err := json.Marshal(om.values[key])
		if err != nil {
			return nil, err
		}
		buf = append(buf, valBytes...)
	}
	buf = append(buf, '}')
	return buf, nil
}
