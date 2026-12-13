package validate

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// createTemp is injectable in tests to cover temp-file creation failures.
var createTemp = os.CreateTemp

// RecoverFromStdout extracts a valid output payload from captured stdout and
// atomically writes it to outPath (0600). Returns true iff recovery succeeded.
func RecoverFromStdout(stdout []byte, outPath, kind string, requiredKeys []string) bool {
	if len(bytes.TrimSpace(stdout)) == 0 {
		return false
	}
	var payload []byte
	if kind == KindText {
		payload = stdout
	} else {
		payload = extractJSON(stdout, requiredKeys)
		if payload == nil {
			return false
		}
	}
	return WriteFileAtomic(outPath, payload) == nil
}

// WriteFileAtomic creates parent directories as needed and atomically writes
// data to path with 0600 permissions via a sibling temporary file and rename.
// The rename replaces the leaf directory entry itself: when path is a
// symlink, the link is replaced and its target is preserved, and when
// path is a hard link, only this entry is replaced.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := createTemp(dir, ".acfcr-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := writeAndClose(tmp, data); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeAndClose(w io.WriteCloser, data []byte) error {
	_, writeErr := w.Write(data)
	closeErr := w.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func extractJSON(stdout []byte, requiredKeys []string) []byte {
	trimmed := bytes.TrimSpace(stdout)
	if ok, _ := JSONBytes(trimmed, requiredKeys); ok {
		return trimmed
	}

	// Stage 2: markdown fenced blocks (```json ... ``` or ``` ... ```).
	for _, block := range extractFencedBlocks(string(stdout)) {
		b := bytes.TrimSpace([]byte(block))
		if ok, _ := JSONBytes(b, requiredKeys); ok {
			return b
		}
	}

	// Stage 3: balanced JSON object/array scanning via json.Decoder.
	for i := 0; i < len(stdout); i++ {
		if stdout[i] != '{' && stdout[i] != '[' {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(stdout[i:]))
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			continue
		}
		if ok, _ := JSONBytes(raw, requiredKeys); ok {
			return raw
		}
		// Skip the whole decoded value so a nested object failing the
		// top-level key check is not retried at its inner braces.
		i += int(dec.InputOffset()) - 1
	}
	return nil
}

func extractFencedBlocks(text string) []string {
	var blocks []string
	lines := strings.Split(text, "\n")
	inFence := false
	var current strings.Builder
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				inFence = true
				current.Reset()
			} else {
				inFence = false
				blocks = append(blocks, current.String())
			}
			continue
		}
		if inFence {
			current.WriteString(line)
			current.WriteByte('\n')
		}
	}
	return blocks
}
