package proc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("ACFCR_PROC_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		_, _ = fmt.Fprint(os.Stdout, "hello stdout")
		_, _ = fmt.Fprint(os.Stderr, "12345")
		os.Exit(0)
	case "fail":
		_, _ = fmt.Fprint(os.Stderr, "err-body")
		os.Exit(7)
	case "signal_self":
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		time.Sleep(time.Second)
	case "stdin":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(2)
		}
		_, _ = fmt.Fprintf(os.Stdout, "%d", len(data))
		os.Exit(0)
	case "echo_env_cwd":
		wd, _ := os.Getwd()
		_, _ = fmt.Fprintf(os.Stdout, "%s|%s", os.Getenv("ACFCR_TEST_VAR"), wd)
		os.Exit(0)
	case "large_stdout":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("A"), 4096))
		os.Exit(0)
	case "sleep":
		if ready := os.Getenv("ACFCR_READY_FILE"); ready != "" {
			_ = os.WriteFile(ready, []byte("ready"), 0o600)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "trap_term":
		signal.Ignore(syscall.SIGTERM)
		if ready := os.Getenv("ACFCR_READY_FILE"); ready != "" {
			_ = os.WriteFile(ready, []byte("ready"), 0o600)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "spawn_child":
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$") // #nosec G204 -- self-reexec test helper
		child.Env = append(os.Environ(), "ACFCR_PROC_HELPER=sleep", "ACFCR_READY_FILE=")
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		if pidFile := os.Getenv("ACFCR_PID_FILE"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		_ = child.Wait()
		os.Exit(0)
	case "spawn_child_term_ignoring":
		// TERM-compliant parent (default disposition) whose grandchild
		// ignores SIGTERM and does not hold the stdout/stderr pipes open.
		devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0) // #nosec G304 -- devnull path constant
		if err != nil {
			os.Exit(3)
		}
		defer func() { _ = devnull.Close() }()
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$") // #nosec G204 -- self-reexec test helper
		child.Env = append(os.Environ(), "ACFCR_PROC_HELPER=trap_term")
		child.Stdout = devnull
		child.Stderr = devnull
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		// Wait until the grandchild has installed its SIGTERM ignore.
		ready := os.Getenv("ACFCR_READY_FILE")
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(ready); err == nil {
				break
			}
			if time.Now().After(deadline) {
				os.Exit(4)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if pidFile := os.Getenv("ACFCR_PID_FILE"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	default:
		os.Exit(99)
	}
}

func helperReq(mode string) Request {
	return Request{
		Argv:           []string{os.Args[0], "-test.run=^TestHelperProcess$"},
		Env:            map[string]string{"ACFCR_PROC_HELPER": mode},
		Timeout:        5 * time.Second,
		KillGrace:      50 * time.Millisecond,
		MaxStdoutBytes: 1024 * 1024,
	}
}

func waitForFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path) // #nosec G304 -- test temp file
		if err == nil && len(data) > 0 {
			return string(data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %q", path)
	return ""
}

func TestExecExecutorBasicCases(t *testing.T) {
	ex := ExecExecutor{}

	t.Run("empty argv", func(t *testing.T) {
		res := ex.Run(context.Background(), Request{})
		if res.SpawnErr == nil {
			t.Fatal("expected SpawnErr for empty argv")
		}
	})

	t.Run("pre-canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		res := ex.Run(ctx, helperReq("ok"))
		if !res.Canceled {
			t.Fatalf("expected Canceled=true, got %+v", res)
		}
	})

	t.Run("missing binary spawn error", func(t *testing.T) {
		res := ex.Run(context.Background(), Request{
			Argv: []string{filepath.Join(t.TempDir(), "no-such-binary")},
		})
		if res.SpawnErr == nil {
			t.Fatalf("expected SpawnErr, got %+v", res)
		}
	})

	t.Run("missing stdin file spawn error", func(t *testing.T) {
		req := helperReq("stdin")
		req.StdinFile = filepath.Join(t.TempDir(), "missing.txt")
		res := ex.Run(context.Background(), req)
		if res.SpawnErr == nil {
			t.Fatalf("expected SpawnErr for missing stdin file, got %+v", res)
		}
	})

	t.Run("exit 0 captures stdout and counts stderr bytes", func(t *testing.T) {
		res := ex.Run(context.Background(), helperReq("ok"))
		if res.SpawnErr != nil || res.TimedOut || res.Canceled {
			t.Fatalf("unexpected error flags: %+v", res)
		}
		if res.ExitCode == nil || *res.ExitCode != 0 {
			t.Fatalf("ExitCode = %v, want 0", res.ExitCode)
		}
		if string(res.Stdout) != "hello stdout" {
			t.Errorf("Stdout = %q, want %q", string(res.Stdout), "hello stdout")
		}
		if res.StderrBytes != 5 {
			t.Errorf("StderrBytes = %d, want 5", res.StderrBytes)
		}
	})

	t.Run("nonzero exit", func(t *testing.T) {
		res := ex.Run(context.Background(), helperReq("fail"))
		if res.ExitCode == nil || *res.ExitCode != 7 {
			t.Fatalf("ExitCode = %v, want 7", res.ExitCode)
		}
		if res.StderrBytes != 8 {
			t.Errorf("StderrBytes = %d, want 8", res.StderrBytes)
		}
	})

	t.Run("signal death", func(t *testing.T) {
		res := ex.Run(context.Background(), helperReq("signal_self"))
		if res.ExitCode != nil {
			t.Errorf("ExitCode = %v, want nil on signal death", *res.ExitCode)
		}
		if res.Signal == "" {
			t.Errorf("Signal = %q, want non-empty signal name", res.Signal)
		}
	})

	t.Run("oversized stdin >131072 bytes", func(t *testing.T) {
		stdinPath := filepath.Join(t.TempDir(), "big.txt")
		payload := bytes.Repeat([]byte("x"), 200000)
		if err := os.WriteFile(stdinPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		req := helperReq("stdin")
		req.StdinFile = stdinPath
		res := ex.Run(context.Background(), req)
		if res.ExitCode == nil || *res.ExitCode != 0 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if string(res.Stdout) != "200000" {
			t.Errorf("Stdout = %q, want 200000", string(res.Stdout))
		}
	})

	t.Run("env override and workdir", func(t *testing.T) {
		t.Setenv("ACFCR_TEST_VAR", "old")
		wd := t.TempDir()
		resolvedWD, err := filepath.EvalSymlinks(wd)
		if err != nil {
			t.Fatal(err)
		}
		req := helperReq("echo_env_cwd")
		req.Env["ACFCR_TEST_VAR"] = "new"
		req.Workdir = wd
		res := ex.Run(context.Background(), req)
		if res.ExitCode == nil || *res.ExitCode != 0 {
			t.Fatalf("unexpected result: %+v", res)
		}
		want := "new|" + resolvedWD
		if string(res.Stdout) != want {
			t.Errorf("Stdout = %q, want %q", string(res.Stdout), want)
		}
	})

	t.Run("stdout cap truncation and zero cap", func(t *testing.T) {
		req := helperReq("large_stdout")
		req.MaxStdoutBytes = 128
		res := ex.Run(context.Background(), req)
		if res.ExitCode == nil || *res.ExitCode != 0 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if len(res.Stdout) != 128 {
			t.Errorf("len(Stdout) = %d, want 128", len(res.Stdout))
		}
		if !res.StdoutTruncated {
			t.Error("StdoutTruncated = false, want true when stdout exceeds cap")
		}

		req.MaxStdoutBytes = 8192
		resFull := ex.Run(context.Background(), req)
		if len(resFull.Stdout) != 4096 {
			t.Errorf("len(Stdout) = %d, want 4096", len(resFull.Stdout))
		}
		if resFull.StdoutTruncated {
			t.Error("StdoutTruncated = true, want false when stdout fits cap")
		}

		req.MaxStdoutBytes = 0
		res0 := ex.Run(context.Background(), req)
		if len(res0.Stdout) != 0 {
			t.Errorf("len(Stdout) with cap 0 = %d, want 0", len(res0.Stdout))
		}
		if !res0.StdoutTruncated {
			t.Error("StdoutTruncated = false, want true when cap 0 discards stdout")
		}
	})
}

func TestExecExecutorTimeoutAndCancel(t *testing.T) {
	ex := ExecExecutor{}

	t.Run("timeout with SIGTERM compliance and default kill grace", func(t *testing.T) {
		req := helperReq("sleep")
		req.Timeout = 100 * time.Millisecond
		req.KillGrace = 0 // exercises defaultKillGrace fallback
		res := ex.Run(context.Background(), req)
		if !res.TimedOut || res.ExitCode != nil {
			t.Fatalf("expected TimedOut=true and nil ExitCode, got %+v", res)
		}
	})

	t.Run("cancel ignoring SIGTERM escalates to SIGKILL", func(t *testing.T) {
		readyFile := filepath.Join(t.TempDir(), "ready")
		req := helperReq("trap_term")
		req.Env["ACFCR_READY_FILE"] = readyFile
		req.Timeout = 0
		req.KillGrace = 50 * time.Millisecond

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan Result, 1)
		go func() {
			done <- ex.Run(ctx, req)
		}()

		waitForFile(t, readyFile)
		cancel()

		res := <-done
		if !res.Canceled || res.ExitCode != nil {
			t.Fatalf("expected Canceled=true and nil ExitCode, got %+v", res)
		}
	})

	t.Run("process group kill cleans up grandchild", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "child.pid")
		req := helperReq("spawn_child")
		req.Env["ACFCR_PID_FILE"] = pidFile
		req.Timeout = 0
		req.KillGrace = 50 * time.Millisecond

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan Result, 1)
		go func() {
			done <- ex.Run(ctx, req)
		}()

		pidStr := strings.TrimSpace(waitForFile(t, pidFile))
		childPID, err := strconv.Atoi(pidStr)
		if err != nil {
			t.Fatalf("parse child pid %q: %v", pidStr, err)
		}
		cancel()

		res := <-done
		if !res.Canceled {
			t.Fatalf("expected Canceled=true, got %+v", res)
		}

		// Verify grandchild is gone (ESRCH).
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(childPID, 0); err == syscall.ESRCH {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("grandchild process %d still alive after process group kill", childPID)
	})

	t.Run("process group kill tracks TERM-ignoring grandchild after leader exits", func(t *testing.T) {
		dir := t.TempDir()
		pidFile := filepath.Join(dir, "child.pid")
		readyFile := filepath.Join(dir, "ready")
		req := helperReq("spawn_child_term_ignoring")
		req.Env["ACFCR_PID_FILE"] = pidFile
		req.Env["ACFCR_READY_FILE"] = readyFile
		req.Timeout = 0
		req.KillGrace = 50 * time.Millisecond

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan Result, 1)
		go func() {
			done <- ex.Run(ctx, req)
		}()

		pidStr := strings.TrimSpace(waitForFile(t, pidFile))
		childPID, err := strconv.Atoi(pidStr)
		if err != nil {
			t.Fatalf("parse child pid %q: %v", pidStr, err)
		}
		// Best-effort cleanup if an assertion fails before the fix kills it.
		t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })
		cancel()

		res := <-done
		if !res.Canceled {
			t.Fatalf("expected Canceled=true, got %+v", res)
		}

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(childPID, 0); err == syscall.ESRCH {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("TERM-ignoring grandchild %d still alive after leader exit and grace kill", childPID)
	})
}
