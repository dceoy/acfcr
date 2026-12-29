package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dceoy/eclair/internal/config"
	"github.com/dceoy/eclair/internal/proc"
	"github.com/dceoy/eclair/internal/validate"
)

type funcExecutor func(ctx context.Context, req proc.Request) proc.Result

func (f funcExecutor) Run(ctx context.Context, req proc.Request) proc.Result {
	return f(ctx, req)
}

func intPtr(v int) *int { return &v }

func baseConfig(rungs ...config.Rung) *config.Config {
	return &config.Config{
		Version: config.SupportedVersion,
		Defaults: config.Defaults{
			Timeout:        config.Duration(5 * time.Second),
			KillGrace:      config.Duration(50 * time.Millisecond),
			OutputFooter:   true,
			StdoutRecovery: true,
			MaxStdoutBytes: config.DefaultMaxStdoutBytes,
		},
		Rungs: rungs,
	}
}

func TestRunnerFallbackReasonsAndNoLeak(t *testing.T) {
	dir := t.TempDir()
	promptSentinel := "PROMPT_SECRET_SENTINEL_XYZ"
	outputSentinel := "OUTPUT_SECRET_SENTINEL_ABC"
	promptPath := filepath.Join(dir, "prompt.txt")
	outPath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(promptPath, []byte(promptSentinel+" literal {out_file} ~/keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pre-populate stale output to verify runner removes it before each rung.
	if err := os.WriteFile(outPath, []byte(`{"k":"stale"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(
		config.Rung{Name: "r-spawn", Argv: []string{"r-spawn", "{prompt}", "{prompt_file}", "{out_file}", "{session_id}"}, Stdin: config.StdinNone},
		config.Rung{Name: "r-nonzero", Argv: []string{"r-nonzero"}, Stdin: config.StdinNone},
		config.Rung{Name: "r-signal", Argv: []string{"r-signal"}, Stdin: config.StdinNone},
		config.Rung{Name: "r-timeout", Argv: []string{"r-timeout"}, Stdin: config.StdinNone},
		config.Rung{Name: "r-missing", Argv: []string{"r-missing"}, Stdin: config.StdinNone, StdoutRecovery: false},
		config.Rung{Name: "r-badjson", Argv: []string{"r-badjson"}, Stdin: config.StdinNone, StdoutRecovery: false},
		config.Rung{Name: "r-missing-keys", Argv: []string{"r-missing-keys"}, Stdin: config.StdinNone, StdoutRecovery: false},
		config.Rung{Name: "r-stdout-ok", Argv: []string{"r-stdout-ok"}, Stdin: config.StdinPrompt, StdoutRecovery: true},
		config.Rung{Name: "r-never-reached", Argv: []string{"r-never-reached"}, Stdin: config.StdinNone},
	)

	var seenPromptFile string
	exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
		// Stale file must already be deleted before rung runs.
		if _, err := os.Stat(outPath); !os.IsNotExist(err) {
			t.Errorf("rung %s saw stale out_file", req.Argv[0])
		}
		switch req.Argv[0] {
		case "r-spawn":
			// Single-pass placeholder safety: literal {out_file} and ~/keep in prompt remain intact.
			if !strings.Contains(req.Argv[1], "literal {out_file} ~/keep") {
				t.Errorf("prompt placeholder was double-substituted or tilde-expanded: %q", req.Argv[1])
			}
			if !strings.Contains(req.Argv[1], "[eclair output contract]") {
				t.Errorf("missing output-contract footer in prompt: %q", req.Argv[1])
			}
			seenPromptFile = req.Argv[2]
			if !strings.HasPrefix(req.Argv[4], "eclair-") {
				t.Errorf("unexpected session_id: %q", req.Argv[4])
			}
			return proc.Result{SpawnErr: errors.New("not found"), Duration: 5 * time.Millisecond}
		case "r-nonzero":
			return proc.Result{ExitCode: intPtr(1), StderrBytes: 42, Duration: 10 * time.Millisecond}
		case "r-signal":
			return proc.Result{Signal: "killed", Duration: 10 * time.Millisecond}
		case "r-timeout":
			return proc.Result{TimedOut: true, Duration: 20 * time.Millisecond}
		case "r-missing":
			return proc.Result{ExitCode: intPtr(0), Duration: 10 * time.Millisecond}
		case "r-badjson":
			_ = os.WriteFile(outPath, []byte("{broken"), 0o600)
			return proc.Result{ExitCode: intPtr(0), Duration: 10 * time.Millisecond}
		case "r-missing-keys":
			_ = os.WriteFile(outPath, []byte(`{"other":1}`), 0o600)
			return proc.Result{ExitCode: intPtr(0), Duration: 10 * time.Millisecond}
		case "r-stdout-ok":
			if req.StdinFile == "" {
				t.Error("expected StdinFile for stdin=prompt rung")
			}
			return proc.Result{
				ExitCode: intPtr(0),
				Stdout:   []byte(`{"k":"` + outputSentinel + `"}`),
				Duration: 15 * time.Millisecond,
			}
		default:
			t.Errorf("unexpected rung invoked: %s", req.Argv[0])
			return proc.Result{ExitCode: intPtr(1)}
		}
	})

	res, err := New(cfg, exec).Run(context.Background(), []config.Job{{PromptFile: promptPath, OutFile: outPath}}, Options{
		OutputKind:   validate.KindJSON,
		RequiredKeys: []string{"k"},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !res.OK || len(res.RunID) != 12 {
		t.Fatalf("unexpected top-level result: %+v", res)
	}
	// Temp prompt file must be cleaned up unconditionally.
	if _, err := os.Stat(seenPromptFile); !os.IsNotExist(err) {
		t.Errorf("temp prompt file %q was not cleaned up", seenPromptFile)
	}

	job := res.Jobs[0]
	if job.ChosenRung == nil || *job.ChosenRung != "r-stdout-ok" {
		t.Fatalf("ChosenRung = %v, want r-stdout-ok", job.ChosenRung)
	}
	wantReasons := []Reason{
		ReasonSpawnError,
		ReasonNonzeroExit,
		ReasonNonzeroExit,
		ReasonTimeout,
		ReasonMissingOutput,
		ReasonInvalidJSON,
		ReasonMissingRequiredKeys,
		ReasonOK,
	}
	if len(job.Attempts) != len(wantReasons) {
		t.Fatalf("len(Attempts) = %d, want %d", len(job.Attempts), len(wantReasons))
	}
	for i, want := range wantReasons {
		if job.Attempts[i].Reason != want {
			t.Errorf("attempt[%d].Reason = %q, want %q", i, job.Attempts[i].Reason, want)
		}
	}
	if job.Attempts[len(job.Attempts)-1].Via != ViaStdout {
		t.Errorf("winning attempt Via = %q, want stdout", job.Attempts[len(job.Attempts)-1].Via)
	}

	// Verify zero sentinel leakage in serialized Result JSON.
	rawJSON, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), promptSentinel) || strings.Contains(string(rawJSON), outputSentinel) {
		t.Errorf("result JSON leaked prompt or output sentinel: %s", rawJSON)
	}
}

func TestRunnerTimeoutAdoptedAndFileSuccess(t *testing.T) {
	dir := t.TempDir()
	// {out_file} is canonicalized by the runner, so resolve temp-dir
	// prefixes such as macOS /var -> /private/var before comparing.
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	p1 := filepath.Join(dir, "p1.txt")
	p2 := filepath.Join(dir, "p2.txt")
	o1 := filepath.Join(dir, "o1.json")
	o2 := filepath.Join(dir, "o2.json")
	if err := os.WriteFile(p1, []byte("job1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("job2"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(
		config.Rung{Name: "r1", Argv: []string{"r1", "{out_file}"}, Stdin: config.StdinNone},
		config.Rung{Name: "r2", Argv: []string{"r2", "{out_file}"}, Stdin: config.StdinNone},
	)
	cfg.Defaults.OutputFooterTemplate = "CUSTOM FOOTER: {out_file}"

	exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
		outFile := req.Argv[1]
		if req.Argv[0] == "r1" {
			if outFile == o1 {
				// Timeout with valid file written -> timeout_adopted.
				_ = os.WriteFile(outFile, []byte(`{"ok":true}`), 0o600)
				return proc.Result{TimedOut: true}
			}
			// Job 2 fails rung 1 and advances to rung 2.
			return proc.Result{ExitCode: intPtr(1)}
		}
		// Rung 2 should only run for job 2.
		if outFile != o2 {
			t.Errorf("rung 2 unexpectedly ran for %s", outFile)
		}
		_ = os.WriteFile(outFile, []byte(`{"ok":true}`), 0o600)
		return proc.Result{ExitCode: intPtr(0)}
	})

	res, err := New(cfg, exec).Run(context.Background(), []config.Job{
		{PromptFile: p1, OutFile: o1},
		{PromptFile: p2, OutFile: o2},
	}, Options{OutputKind: validate.KindJSON})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !res.OK {
		t.Fatalf("expected OK=true, got %+v", res)
	}
	if *res.Jobs[0].ChosenRung != "r1" || res.Jobs[0].Attempts[0].Reason != ReasonTimeoutAdopted || res.Jobs[0].Attempts[0].Via != ViaFile {
		t.Errorf("unexpected job[0]: %+v", res.Jobs[0])
	}
	if *res.Jobs[1].ChosenRung != "r2" || len(res.Jobs[1].Attempts) != 2 || res.Jobs[1].Attempts[1].Via != ViaFile {
		t.Errorf("unexpected job[1]: %+v", res.Jobs[1])
	}
}

func TestRunnerConcurrencyCapAndCancellation(t *testing.T) {
	dir := t.TempDir()
	jobs := make([]config.Job, 4)
	for i := range jobs {
		p := filepath.Join(dir, "p"+string(rune('0'+i))+".txt")
		if err := os.WriteFile(p, []byte("hi"), 0o600); err != nil {
			t.Fatal(err)
		}
		jobs[i] = config.Job{PromptFile: p, OutFile: filepath.Join(dir, "o"+string(rune('0'+i))+".txt")}
	}

	t.Run("max_concurrency enforced", func(t *testing.T) {
		cfg := baseConfig(config.Rung{
			Name:           "r1",
			Argv:           []string{"r1", "{out_file}"},
			Stdin:          config.StdinNone,
			MaxConcurrency: 2,
		})
		var active, maxSeen atomic.Int32
		exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
			cur := active.Add(1)
			for {
				prev := maxSeen.Load()
				if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			active.Add(-1)
			_ = os.WriteFile(req.Argv[1], []byte("done"), 0o600)
			return proc.Result{ExitCode: intPtr(0)}
		})
		res, err := New(cfg, exec).Run(context.Background(), jobs, Options{OutputKind: validate.KindText})
		if err != nil || !res.OK {
			t.Fatalf("Run() = (%+v, %v), want OK", res, err)
		}
		if maxSeen.Load() > 2 {
			t.Errorf("max concurrent = %d, want <= 2", maxSeen.Load())
		}
	})

	t.Run("cancellation stops queued jobs and skips later rungs", func(t *testing.T) {
		cfg := baseConfig(
			config.Rung{Name: "r1", Argv: []string{"r1"}, Stdin: config.StdinNone, MaxConcurrency: 1},
			config.Rung{Name: "r2", Argv: []string{"r2"}, Stdin: config.StdinNone},
		)
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{}, 1)
		exec := funcExecutor(func(ctx context.Context, req proc.Request) proc.Result {
			if req.Argv[0] == "r2" {
				t.Error("rung 2 should not launch after cancellation")
			}
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return proc.Result{Canceled: true}
		})

		go func() {
			<-started
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()

		res, err := New(cfg, exec).Run(ctx, jobs, Options{OutputKind: validate.KindText})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.OK {
			t.Error("expected OK=false on canceled run")
		}
		for i, jr := range res.Jobs {
			if jr.ChosenRung != nil || len(jr.Attempts) != 1 || jr.Attempts[0].Reason != ReasonCanceled {
				t.Errorf("job[%d] = %+v, want 1 canceled attempt", i, jr)
			}
		}
	})
}

func TestPreparePromptsErrors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(p, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	job := config.Job{PromptFile: p, OutFile: filepath.Join(dir, "o.json")}
	cfg := baseConfig(config.Rung{Name: "r1", Argv: []string{"r1"}})
	r := New(cfg, funcExecutor(func(context.Context, proc.Request) proc.Result { return proc.Result{} }))

	t.Run("mkTempDir error", func(t *testing.T) {
		orig := mkTempDir
		t.Cleanup(func() { mkTempDir = orig })
		mkTempDir = func(string, string) (string, error) { return "", errors.New("tmpdir fail") }
		if _, err := r.Run(context.Background(), []config.Job{job}, Options{}); err == nil {
			t.Fatal("expected error from mkTempDir")
		}
	})

	t.Run("canonicalPath error", func(t *testing.T) {
		orig := canonicalPath
		t.Cleanup(func() { canonicalPath = orig })
		canonicalPath = func(string) (string, error) { return "", errors.New("abs fail") }
		if _, err := r.Run(context.Background(), []config.Job{job}, Options{}); err == nil {
			t.Fatal("expected error from canonicalPath")
		}
	})

	t.Run("unreadable prompt file", func(t *testing.T) {
		badJob := config.Job{PromptFile: filepath.Join(dir, "missing.txt"), OutFile: filepath.Join(dir, "o.json")}
		if _, err := r.Run(context.Background(), []config.Job{badJob}, Options{}); err == nil {
			t.Fatal("expected error from missing prompt file")
		}
	})

	t.Run("writePromptFile error", func(t *testing.T) {
		orig := writePromptFile
		t.Cleanup(func() { writePromptFile = orig })
		writePromptFile = func(string, []byte, os.FileMode) error { return errors.New("write fail") }
		if _, err := r.Run(context.Background(), []config.Job{job}, Options{}); err == nil {
			t.Fatal("expected error from writePromptFile")
		}
	})
}

func TestRunnerStaleRemovalErrors(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "p.txt")
	outPath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(promptPath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A valid stale file must never be adopted when removal fails.
	if err := os.WriteFile(outPath, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	job := config.Job{PromptFile: promptPath, OutFile: outPath}
	cfg := baseConfig(config.Rung{Name: "r1", Argv: []string{"r1", "{out_file}"}})

	t.Run("non-NotExist removal error propagates without spawning", func(t *testing.T) {
		orig := removeOutFile
		t.Cleanup(func() { removeOutFile = orig })
		removeOutFile = func(string) error { return errors.New("cannot unlink") }

		var calls atomic.Int32
		exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
			calls.Add(1)
			return proc.Result{ExitCode: intPtr(0)}
		})
		res, err := New(cfg, exec).Run(context.Background(), []config.Job{job}, Options{OutputKind: validate.KindJSON})
		if err == nil || !strings.Contains(err.Error(), "remove stale out_file") {
			t.Fatalf("Run() err = %v, want remove stale out_file error", err)
		}
		if res != nil {
			t.Errorf("Run() res = %+v, want nil on runtime I/O error", res)
		}
		if calls.Load() != 0 {
			t.Errorf("executor calls = %d, want 0 when stale removal fails", calls.Load())
		}
	})

	t.Run("NotExist removal error is ignored", func(t *testing.T) {
		orig := removeOutFile
		t.Cleanup(func() { removeOutFile = orig })
		removeOutFile = func(string) error { return fmt.Errorf("gone: %w", fs.ErrNotExist) }

		exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
			_ = os.WriteFile(req.Argv[1], []byte(`{"ok":true}`), 0o600)
			return proc.Result{ExitCode: intPtr(0)}
		})
		res, err := New(cfg, exec).Run(context.Background(), []config.Job{job}, Options{OutputKind: validate.KindJSON})
		if err != nil || !res.OK {
			t.Fatalf("Run() = (%+v, %v), want OK with NotExist removal ignored", res, err)
		}
	})
}

func TestRunnerSkipsTruncatedStdoutRecovery(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "p.txt")
	outPath := filepath.Join(dir, "out.txt")
	if err := os.WriteFile(promptPath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(
		config.Rung{Name: "r-truncated", Argv: []string{"r-truncated"}, StdoutRecovery: true},
		config.Rung{Name: "r-file", Argv: []string{"r-file", "{out_file}"}, StdoutRecovery: true},
	)
	exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
		if req.Argv[0] == "r-truncated" {
			// Capped capture of a longer reply: "abcd" is a truncated prefix.
			return proc.Result{ExitCode: intPtr(0), Stdout: []byte("abcd"), StdoutTruncated: true}
		}
		_ = os.WriteFile(req.Argv[1], []byte("complete"), 0o600)
		return proc.Result{ExitCode: intPtr(0)}
	})

	res, err := New(cfg, exec).Run(context.Background(), []config.Job{{PromptFile: promptPath, OutFile: outPath}}, Options{OutputKind: validate.KindText})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !res.OK || res.Jobs[0].ChosenRung == nil || *res.Jobs[0].ChosenRung != "r-file" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := res.Jobs[0].Attempts[0].Reason; got != ReasonMissingOutput {
		t.Errorf("truncated attempt reason = %q, want %q", got, ReasonMissingOutput)
	}
	data, err := os.ReadFile(outPath) // #nosec G304 -- test temp path
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "complete" {
		t.Errorf("out_file = %q, want %q from winning rung file", string(data), "complete")
	}
}

func TestRunnerFinalSymlinkTargetPreserved(t *testing.T) {
	// latest.json -> archive/previous.json: stale cleanup must remove
	// only the link, never the archived target, and a successful rung
	// writes a fresh regular file at the leaf path.
	setup := func(t *testing.T) (promptPath, outPath, archivePath string) {
		t.Helper()
		dir := t.TempDir()
		promptPath = filepath.Join(dir, "p.txt")
		if err := os.WriteFile(promptPath, []byte("hi"), 0o600); err != nil {
			t.Fatal(err)
		}
		archiveDir := filepath.Join(dir, "archive")
		if err := os.MkdirAll(archiveDir, 0o750); err != nil {
			t.Fatal(err)
		}
		archivePath = filepath.Join(archiveDir, "previous.json")
		if err := os.WriteFile(archivePath, []byte(`{"k":"archive"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		outPath = filepath.Join(dir, "latest.json")
		if err := os.Symlink(filepath.Join("archive", "previous.json"), outPath); err != nil {
			t.Fatal(err)
		}
		return promptPath, outPath, archivePath
	}
	assertArchiveIntact := func(t *testing.T, archivePath string) {
		t.Helper()
		data, err := os.ReadFile(archivePath) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatalf("archive target lost: %v", err)
		}
		if string(data) != `{"k":"archive"}` {
			t.Errorf("archive target = %q, want preserved %q", data, `{"k":"archive"}`)
		}
	}

	t.Run("failing rung preserves archive and removes only the link", func(t *testing.T) {
		promptPath, outPath, archivePath := setup(t)
		cfg := baseConfig(config.Rung{Name: "r1", Argv: []string{"r1", "{out_file}"}})
		exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
			return proc.Result{ExitCode: intPtr(1)}
		})
		res, err := New(cfg, exec).Run(context.Background(), []config.Job{{PromptFile: promptPath, OutFile: outPath}}, Options{OutputKind: validate.KindJSON})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.OK {
			t.Fatal("expected OK=false for failing rung")
		}
		assertArchiveIntact(t, archivePath)
		if _, err := os.Lstat(outPath); !os.IsNotExist(err) {
			t.Errorf("stale link still present after cleanup (Lstat err = %v), want removed", err)
		}
	})

	t.Run("successful rung writes fresh leaf file and preserves archive", func(t *testing.T) {
		promptPath, outPath, archivePath := setup(t)
		cfg := baseConfig(config.Rung{Name: "r1", Argv: []string{"r1", "{out_file}"}})
		exec := funcExecutor(func(_ context.Context, req proc.Request) proc.Result {
			_ = os.WriteFile(req.Argv[1], []byte(`{"k":"new"}`), 0o600)
			return proc.Result{ExitCode: intPtr(0)}
		})
		res, err := New(cfg, exec).Run(context.Background(), []config.Job{{PromptFile: promptPath, OutFile: outPath}}, Options{OutputKind: validate.KindJSON})
		if err != nil || !res.OK {
			t.Fatalf("Run() = (%+v, %v), want OK", res, err)
		}
		assertArchiveIntact(t, archivePath)
		info, err := os.Lstat(outPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			t.Error("out_file leaf is still a symlink after successful rung, want regular file")
		}
		data, err := os.ReadFile(outPath) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != `{"k":"new"}` {
			t.Errorf("out_file = %q, want fresh %q", data, `{"k":"new"}`)
		}
	})
}
