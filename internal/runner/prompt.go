package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dceoy/eclair/internal/config"
)

// Injectable filesystem hooks for deterministic 100% error-path testing.
// canonicalPath resolves the output's parent in traversal order but
// retains the leaf, so stale cleanup, validation, stdout recovery, and
// the {out_file} handed to a rung act on the leaf directory entry
// itself — a final output symlink's target is never deleted or
// replaced (see config.CanonicalParentPath).
var (
	mkTempDir       = os.MkdirTemp
	canonicalPath   = config.CanonicalParentPath
	writePromptFile = os.WriteFile
	removeOutFile   = os.Remove
)

type preparedJob struct {
	origOutFile string
	absOutFile  string
	promptText  string
	promptFile  string
}

func formatFooter(template, absOutFile string) string {
	if template != "" {
		return "\n\n" + strings.ReplaceAll(template, "{out_file}", absOutFile)
	}
	return "\n\n---\n[eclair output contract] Write the final result directly to this file, not only as reply text:\n" + absOutFile + "\n"
}

func preparePrompts(jobs []config.Job, footerEnabled bool, footerTemplate string) (string, []preparedJob, error) {
	tmpDir, err := mkTempDir("", "eclair-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temp prompt directory: %w", err)
	}
	prepared, err := writePrompts(tmpDir, jobs, footerEnabled, footerTemplate)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", nil, err
	}
	return tmpDir, prepared, nil
}

func writePrompts(tmpDir string, jobs []config.Job, footerEnabled bool, footerTemplate string) ([]preparedJob, error) {
	prepared := make([]preparedJob, 0, len(jobs))
	for i, job := range jobs {
		absOut, err := canonicalPath(job.OutFile)
		if err != nil {
			return nil, fmt.Errorf("resolve out_file %q: %w", job.OutFile, err)
		}
		raw, err := os.ReadFile(job.PromptFile) // #nosec G304 -- prompt file path is explicitly supplied by the user
		if err != nil {
			return nil, fmt.Errorf("read prompt_file %q: %w", job.PromptFile, err)
		}
		text := string(raw)
		if footerEnabled {
			text += formatFooter(footerTemplate, absOut)
		}
		tmpPrompt := filepath.Join(tmpDir, fmt.Sprintf("prompt-%d.txt", i))
		if err := writePromptFile(tmpPrompt, []byte(text), 0o600); err != nil {
			return nil, fmt.Errorf("write augmented prompt: %w", err)
		}
		prepared = append(prepared, preparedJob{
			origOutFile: job.OutFile,
			absOutFile:  absOut,
			promptText:  text,
			promptFile:  tmpPrompt,
		})
	}
	return prepared, nil
}
