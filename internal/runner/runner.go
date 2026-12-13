package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/dceoy/acfcr/internal/config"
	"github.com/dceoy/acfcr/internal/proc"
	"github.com/dceoy/acfcr/internal/validate"
)

// Options configures output validation for a chain run.
type Options struct {
	OutputKind   string
	RequiredKeys []string
}

// Runner executes a validated chain configuration against a set of jobs.
type Runner struct {
	cfg  *config.Config
	exec proc.Executor
}

// New constructs a Runner using cfg and exec.
func New(cfg *config.Config, exec proc.Executor) *Runner {
	return &Runner{cfg: cfg, exec: exec}
}

// Run executes jobs rung-major until every job succeeds, all rungs are
// exhausted, or ctx is canceled.
func (r *Runner) Run(ctx context.Context, jobs []config.Job, opts Options) (*Result, error) {
	tmpDir, prepared, err := preparePrompts(jobs, r.cfg.Defaults.OutputFooter, r.cfg.Defaults.OutputFooterTemplate)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	runID := strings.ToLower(rand.Text()[:12])

	jobResults := make([]JobResult, len(prepared))
	pending := make([]int, len(prepared))
	for i, pj := range prepared {
		jobResults[i] = JobResult{
			OutFile:  pj.origOutFile,
			Attempts: make([]Attempt, 0, len(r.cfg.Rungs)),
		}
		pending[i] = i
	}

	for _, rung := range r.cfg.Rungs {
		if len(pending) == 0 || ctx.Err() != nil {
			break
		}
		attempts, err := r.runRung(ctx, rung, prepared, pending, runID, opts)
		if err != nil {
			return nil, err
		}
		nextPending := make([]int, 0, len(pending))
		for pos, jobIdx := range pending {
			att := attempts[pos]
			jobResults[jobIdx].Attempts = append(jobResults[jobIdx].Attempts, att)
			if att.Reason.IsSuccess() {
				name := rung.Name
				jobResults[jobIdx].ChosenRung = &name
			} else {
				nextPending = append(nextPending, jobIdx)
			}
		}
		pending = nextPending
	}

	allOK := len(pending) == 0
	return &Result{
		OK:    allOK,
		RunID: runID,
		Jobs:  jobResults,
	}, nil
}

func (r *Runner) runRung(
	ctx context.Context,
	rung config.Rung,
	prepared []preparedJob,
	pending []int,
	runID string,
	opts Options,
) ([]Attempt, error) {
	attempts := make([]Attempt, len(pending))
	attemptErrs := make([]error, len(pending))
	var sem chan struct{}
	if rung.MaxConcurrency > 0 {
		sem = make(chan struct{}, rung.MaxConcurrency)
	}

	var wg sync.WaitGroup
	for pos, jobIdx := range pending {
		wg.Add(1)
		go func(pos, jobIdx int) {
			defer wg.Done()
			if sem != nil {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					attempts[pos] = Attempt{Rung: rung.Name, Reason: ReasonCanceled}
					return
				}
			}
			attempts[pos], attemptErrs[pos] = r.runAttempt(ctx, rung, prepared[jobIdx], runID, jobIdx, opts)
		}(pos, jobIdx)
	}
	wg.Wait()
	for _, err := range attemptErrs {
		if err != nil {
			return attempts, err
		}
	}
	return attempts, nil
}

func (r *Runner) runAttempt(
	ctx context.Context,
	rung config.Rung,
	pj preparedJob,
	runID string,
	jobIdx int,
	opts Options,
) (Attempt, error) {
	// Never allow a stale output from a prior run or failed rung to count.
	// A removal failure other than "not exist" is a runtime I/O error:
	// validating the path could accept the stale file as this rung's output.
	if err := removeOutFile(pj.absOutFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Attempt{Rung: rung.Name}, fmt.Errorf("remove stale out_file %q: %w", pj.origOutFile, err)
	}

	sessionID := fmt.Sprintf("acfcr-%s-%d", runID, jobIdx)
	req := proc.Request{
		Argv:           expandArgv(rung.Argv, pj.promptText, pj.promptFile, pj.absOutFile, sessionID),
		Env:            rung.Env,
		Workdir:        rung.Workdir,
		Timeout:        rung.Timeout.Duration(),
		KillGrace:      r.cfg.Defaults.KillGrace.Duration(),
		MaxStdoutBytes: r.cfg.Defaults.MaxStdoutBytes,
	}
	if rung.Stdin == config.StdinPrompt {
		req.StdinFile = pj.promptFile
	}

	res := r.exec.Run(ctx, req)
	att := Attempt{
		Rung:        rung.Name,
		ExitCode:    res.ExitCode,
		Signal:      res.Signal,
		DurationMS:  res.Duration.Milliseconds(),
		StderrBytes: res.StderrBytes,
	}

	if res.Canceled {
		att.Reason = ReasonCanceled
		return att, nil
	}
	if res.SpawnErr != nil {
		att.Reason = ReasonSpawnError
		return att, nil
	}
	if res.TimedOut {
		if ok, _ := validate.Output(pj.absOutFile, opts.OutputKind, opts.RequiredKeys); ok {
			att.Reason = ReasonTimeoutAdopted
			att.Via = ViaFile
			return att, nil
		}
		att.Reason = ReasonTimeout
		return att, nil
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		att.Reason = ReasonNonzeroExit
		return att, nil
	}

	if ok, reason := validate.Output(pj.absOutFile, opts.OutputKind, opts.RequiredKeys); ok {
		att.Reason = ReasonOK
		att.Via = ViaFile
		return att, nil
	} else if rung.StdoutRecovery && !res.StdoutTruncated && validate.RecoverFromStdout(res.Stdout, pj.absOutFile, opts.OutputKind, opts.RequiredKeys) {
		// Truncated stdout is an incomplete prefix; never recover it as
		// a complete reply. Independently valid files above still count.
		att.Reason = ReasonOK
		att.Via = ViaStdout
		return att, nil
	} else {
		att.Reason = Reason(reason)
		return att, nil
	}
}

func expandArgv(argv []string, promptText, promptFile, absOutFile, sessionID string) []string {
	repl := strings.NewReplacer(
		"{prompt}", promptText,
		"{prompt_file}", promptFile,
		"{out_file}", absOutFile,
		"{session_id}", sessionID,
	)
	out := make([]string, len(argv))
	for i, arg := range argv {
		out[i] = repl.Replace(arg)
	}
	return out
}
