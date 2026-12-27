// Package proc executes subprocesses in isolated process groups with bounded
// stdout capture, stderr byte counting, per-attempt timeouts, and
// SIGTERM-to-SIGKILL escalation.
package proc

import (
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const groupPollInterval = 5 * time.Millisecond

// Executor runs a single subprocess request.
type Executor interface {
	Run(ctx context.Context, req Request) Result
}

// Request describes a subprocess invocation.
type Request struct {
	Argv           []string
	StdinFile      string
	Env            map[string]string
	Workdir        string
	Timeout        time.Duration
	KillGrace      time.Duration
	MaxStdoutBytes int64
}

// Result holds mechanical execution metadata and bounded captured stdout.
// Stderr contents are never retained; only the byte count is recorded.
type Result struct {
	ExitCode    *int
	Signal      string
	Stdout      []byte
	StderrBytes int64
	Duration    time.Duration
	SpawnErr    error
	TimedOut    bool
	Canceled    bool
	// StdoutTruncated reports that stdout exceeded MaxStdoutBytes and the
	// captured Stdout is an incomplete prefix.
	StdoutTruncated bool
}

// ExecExecutor implements Executor using os/exec.
type ExecExecutor struct{}

// Run executes req in its own process group (on Unix) and reaps the process
// before returning.
func (ExecExecutor) Run(ctx context.Context, req Request) Result {
	start := time.Now()
	if ctx.Err() != nil {
		return Result{Canceled: true, Duration: time.Since(start)}
	}

	// Running the commands the user configures is this tool's purpose; no shell is involved.
	// bearer:disable go_gosec_injection_subproc_injection
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command(req.Argv[0], req.Argv[1:]...) // #nosec G204 -- rung argv is explicitly configured by the user
	configureCmd(cmd)
	cmd.Dir = req.Workdir
	if len(req.Env) > 0 {
		cmd.Env = mergeEnv(os.Environ(), req.Env)
	}

	if req.StdinFile != "" {
		f, err := os.Open(req.StdinFile) // #nosec G304 -- temp prompt file managed by runner
		if err != nil {
			return Result{SpawnErr: err, Duration: time.Since(start)}
		}
		defer func() { _ = f.Close() }()
		cmd.Stdin = f
	}

	stdout := &boundedBuffer{limit: req.MaxStdoutBytes}
	stderr := &countingDiscard{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return Result{SpawnErr: err, Duration: time.Since(start)}
	}

	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()

	var timeoutCh <-chan time.Time
	if req.Timeout > 0 {
		timer := time.NewTimer(req.Timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}

	var res Result
	select {
	case <-done:
	case <-ctx.Done():
		terminateAndReap(cmd.Process, req.KillGrace, done)
		res.Canceled = true
	case <-timeoutCh:
		terminateAndReap(cmd.Process, req.KillGrace, done)
		res.TimedOut = true
	}
	res.Stdout = stdout.data
	res.StdoutTruncated = stdout.truncated
	res.StderrBytes = stderr.n
	res.Duration = time.Since(start)
	if res.Canceled || res.TimedOut {
		return res
	}
	if waitErr == nil {
		zero := 0
		res.ExitCode = &zero
		return res
	}
	if sig := exitSignal(cmd.ProcessState); sig != "" {
		res.Signal = sig
		return res
	}
	code := cmd.ProcessState.ExitCode()
	res.ExitCode = &code
	return res
}

func terminateAndReap(p *os.Process, grace time.Duration, done <-chan struct{}) {
	terminateGroup(p)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		killGroup(p)
		<-done
		return
	}
	// The leader is reaped, but group members that ignored SIGTERM may
	// survive; keep checking until the grace deadline.
	for processGroupAlive(p) {
		select {
		case <-timer.C:
			killGroup(p)
			return
		case <-time.After(groupPollInterval):
		}
	}
}

func mergeEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if _, overridden := overrides[key]; overridden {
			continue
		}
		out = append(out, entry)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

// boundedBuffer keeps at most limit bytes and records whether more arrived.
// data stays nil until a non-empty write is kept.
type boundedBuffer struct {
	data      []byte
	limit     int64
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if rem := b.limit - int64(len(b.data)); int64(n) > rem {
		b.truncated = true
		p = p[:rem]
	}
	b.data = append(b.data, p...)
	return n, nil
}

type countingDiscard struct {
	n int64
}

func (c *countingDiscard) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}
