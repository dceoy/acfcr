// Package validate implements deterministic output-file validation and stdout
// recovery for eclair.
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
// and required top-level JSON keys, returning ReasonOK when it is.
func Output(path, kind string, requiredKeys []string) Reason {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ReasonMissingOutput
	}
	data, err := readFile(path)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return ReasonMissingOutput
	}
	if kind == KindText {
		return ReasonOK
	}
	return checkJSON(data, requiredKeys)
}

// checkJSON validates raw bytes as a single JSON value and, when requiredKeys
// is non-empty, verifies the root is a JSON object containing every required key.
func checkJSON(data []byte, requiredKeys []string) Reason {
	var val any
	if err := json.Unmarshal(data, &val); err != nil {
		return ReasonInvalidJSON
	}
	if len(requiredKeys) == 0 {
		return ReasonOK
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return ReasonMissingRequiredKeys
	}
	for _, k := range requiredKeys {
		if _, exists := obj[k]; !exists {
			return ReasonMissingRequiredKeys
		}
	}
	return ReasonOK
}
