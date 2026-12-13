// Package proc executes subprocesses in isolated process groups with bounded
// stdout capture, stderr byte counting, per-attempt timeouts, and
// SIGTERM-to-SIGKILL escalation.
package proc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const defaultKillGrace = 5 * time.Second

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
	if len(req.Argv) == 0 {
		return Result{
			SpawnErr: errors.New("empty argv"),
			Duration: time.Since(start),
		}
	}
	if ctx.Err() != nil {
		return Result{
			Canceled: true,
			Duration: time.Since(start),
		}
	}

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
			return Result{
				SpawnErr: err,
				Duration: time.Since(start),
			}
		}
		defer func() { _ = f.Close() }()
		cmd.Stdin = f
	}

	stdoutBuf := &boundedBuffer{limit: req.MaxStdoutBytes}
	stderrCounter := &countingDiscard{}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrCounter

	if err := cmd.Start(); err != nil {
		return Result{
			SpawnErr: err,
			Duration: time.Since(start),
		}
	}

	type waitResult struct {
		err error
	}
	waitCh := make(chan waitResult, 1)
	go func() {
		waitCh <- waitResult{err: cmd.Wait()}
	}()

	var timeoutCh <-chan time.Time
	if req.Timeout > 0 {
		timer := time.NewTimer(req.Timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}

	grace := req.KillGrace
	if grace <= 0 {
		grace = defaultKillGrace
	}

	select {
	case wr := <-waitCh:
		res := Result{
			Stdout:          stdoutBuf.Bytes(),
			StderrBytes:     stderrCounter.n,
			Duration:        time.Since(start),
			StdoutTruncated: stdoutBuf.truncated,
		}
		if wr.err == nil {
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

	case <-ctx.Done():
		terminateAndReap(cmd.Process, grace, waitCh)
		return Result{
			Stdout:          stdoutBuf.Bytes(),
			StderrBytes:     stderrCounter.n,
			Duration:        time.Since(start),
			Canceled:        true,
			StdoutTruncated: stdoutBuf.truncated,
		}

	case <-timeoutCh:
		terminateAndReap(cmd.Process, grace, waitCh)
		return Result{
			Stdout:          stdoutBuf.Bytes(),
			StderrBytes:     stderrCounter.n,
			Duration:        time.Since(start),
			TimedOut:        true,
			StdoutTruncated: stdoutBuf.truncated,
		}
	}
}

func terminateAndReap[T any](p *os.Process, grace time.Duration, waitCh <-chan T) {
	terminateGroup(p)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	waited := false
	for {
		if !waited {
			select {
			case <-waitCh:
				waited = true
			case <-timer.C:
				killGroup(p)
				<-waitCh
				return
			}
			continue
		}
		// The leader is reaped, but group members that ignored SIGTERM
		// may survive; keep checking until the grace deadline.
		if !processGroupAlive(p) {
			return
		}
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

type boundedBuffer struct {
	buf       bytes.Buffer
	limit     int64
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		if len(p) > 0 {
			b.truncated = true
		}
		return len(p), nil
	}
	rem := b.limit - int64(b.buf.Len())
	if int64(len(p)) > rem {
		b.truncated = true
	}
	if rem > 0 {
		n := int64(len(p))
		if n > rem {
			n = rem
		}
		_, _ = b.buf.Write(p[:n])
	}
	return len(p), nil
}

func (b *boundedBuffer) Bytes() []byte {
	if b.buf.Len() == 0 {
		return nil
	}
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}

type countingDiscard struct {
	n int64
}

func (c *countingDiscard) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}
