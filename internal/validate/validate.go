// Package validate implements deterministic output-file validation and stdout
// recovery for acfcr.
package validate

import (
	"bytes"
	"encoding/json"
	"os"
)

// Output kinds supported by validation and recovery.
const (
	KindJSON = "json"
	KindText = "text"
)

// Reason is the machine-readable outcome of output validation.
type Reason string

// Validation reasons.
const (
	ReasonOK                  Reason = "ok"
	ReasonMissingOutput       Reason = "missing_output"
	ReasonInvalidJSON         Reason = "invalid_json"
	ReasonMissingRequiredKeys Reason = "missing_required_keys"
)

// readFile is injectable in tests to cover read errors portably.
var readFile = os.ReadFile

// Output checks whether path is a valid regular file for the given output kind
// and required top-level JSON keys.
func Output(path, kind string, requiredKeys []string) (bool, Reason) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, ReasonMissingOutput
	}
	data, err := readFile(path)
	if err != nil {
		return false, ReasonMissingOutput
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return false, ReasonMissingOutput
	}
	if kind == KindText {
		return true, ReasonOK
	}
	return JSONBytes(data, requiredKeys)
}

// JSONBytes validates raw bytes as a single JSON value and, when requiredKeys
// is non-empty, verifies the root is a JSON object containing every required key.
func JSONBytes(data []byte, requiredKeys []string) (bool, Reason) {
	var val any
	if err := json.Unmarshal(data, &val); err != nil {
		return false, ReasonInvalidJSON
	}
	if len(requiredKeys) > 0 {
		obj, ok := val.(map[string]any)
		if !ok {
			return false, ReasonMissingRequiredKeys
		}
		for _, k := range requiredKeys {
			if _, exists := obj[k]; !exists {
				return false, ReasonMissingRequiredKeys
			}
		}
	}
	return true, ReasonOK
}
