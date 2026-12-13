// Package runner orchestrates rung-major fallback execution, prompt
// augmentation, and mechanical attempt classification.
package runner

// Reason is the closed enum of mechanical attempt outcomes.
type Reason string

// Attempt outcome reasons.
const (
	ReasonOK                  Reason = "ok"
	ReasonTimeoutAdopted      Reason = "timeout_adopted"
	ReasonSpawnError          Reason = "spawn_error"
	ReasonNonzeroExit         Reason = "nonzero_exit"
	ReasonTimeout             Reason = "timeout"
	ReasonMissingOutput       Reason = "missing_output"
	ReasonInvalidJSON         Reason = "invalid_json"
	ReasonMissingRequiredKeys Reason = "missing_required_keys"
	ReasonCanceled            Reason = "canceled"
)

// IsSuccess reports whether r represents a mechanically valid rung outcome.
func (r Reason) IsSuccess() bool {
	return r == ReasonOK || r == ReasonTimeoutAdopted
}

// Via records how a successful rung produced its validated output.
type Via string

// Output provenance values.
const (
	ViaFile   Via = "file"
	ViaStdout Via = "stdout"
)

// Result is the top-level JSON summary emitted after a chain run.
// It contains mechanical metadata only — never prompt or output contents.
type Result struct {
	OK    bool        `json:"ok"`
	RunID string      `json:"run_id"`
	Jobs  []JobResult `json:"jobs"`
}

// JobResult summarizes the outcome of a single job across all attempted rungs.
type JobResult struct {
	OutFile    string    `json:"out_file"`
	ChosenRung *string   `json:"chosen_rung"`
	Attempts   []Attempt `json:"attempts"`
}

// Attempt records mechanical metadata for one rung invocation on one job.
type Attempt struct {
	Rung        string `json:"rung"`
	ExitCode    *int   `json:"exit_code"`
	Signal      string `json:"signal,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	StderrBytes int64  `json:"stderr_bytes,omitempty"`
	Reason      Reason `json:"reason"`
	Via         Via    `json:"via,omitempty"`
}
