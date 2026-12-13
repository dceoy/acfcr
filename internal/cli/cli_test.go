package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dceoy/agfbc/internal/config"
	"github.com/dceoy/agfbc/internal/proc"
	"github.com/dceoy/agfbc/internal/runner"
)

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("AGFBC_CLI_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "write_file":
		outPath := os.Getenv("AGFBC_HELPER_OUT")
		payload := os.Getenv("AGFBC_HELPER_PAYLOAD")
		if err := os.WriteFile(outPath, []byte(payload), 0o600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "stdin_check":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(2)
		}
		outPath := os.Getenv("AGFBC_HELPER_OUT")
		payload := fmt.Sprintf(`{"bytes":%d,"secret":"%s"}`, len(data), os.Getenv("AGFBC_HELPER_SECRET"))
		if err := os.WriteFile(outPath, []byte(payload), 0o600); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	case "prompt_file_check":
		pPath := os.Args[len(os.Args)-2]
		outPath := os.Args[len(os.Args)-1]
		data, err := os.ReadFile(pPath) // #nosec G304 -- test helper path
		if err != nil {
			os.Exit(2)
		}
		payload := fmt.Sprintf(`{"bytes":%d,"has_footer":%t}`, len(data), strings.Contains(string(data), "[agfbc output contract]"))
		if err := os.WriteFile(outPath, []byte(payload), 0o600); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	case "reply_stdout":
		_, _ = fmt.Fprint(os.Stdout, os.Getenv("AGFBC_HELPER_PAYLOAD"))
		os.Exit(0)
	case "fail":
		_, _ = fmt.Fprint(os.Stderr, os.Getenv("AGFBC_HELPER_STDERR"))
		os.Exit(1)
	default:
		os.Exit(99)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func newTestApp(env map[string]string, home string, homeErr error) (*App, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	app := &App{
		Stdout:      &stdout,
		Stderr:      &stderr,
		Getenv:      func(k string) string { return env[k] },
		UserHomeDir: func() (string, error) { return home, homeErr },
		NewExecutor: func() proc.Executor { return proc.ExecExecutor{} },
	}
	return app, &stdout, &stderr
}

func writeJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTopLevelCommands(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "version", args: []string{"version"}, wantCode: ExitOK, wantStdout: Version + "\n"},
		{name: "help", args: []string{"help"}, wantCode: ExitOK, wantStdout: usage},
		{name: "short help", args: []string{"-h"}, wantCode: ExitOK, wantStdout: usage},
		{name: "long help", args: []string{"--help"}, wantCode: ExitOK, wantStdout: usage},
		{name: "no args", args: nil, wantCode: ExitUsage, wantStderr: usage},
		{
			name:       "unknown command",
			args:       []string{"bogus"},
			wantCode:   ExitUsage,
			wantStderr: "agfbc: unknown command \"bogus\"\n\n" + usage,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, stdout, stderr := newTestApp(nil, "", nil)
			if code := app.Run(context.Background(), tt.args); code != tt.wantCode {
				t.Errorf("Run(%v) exit code = %d, want %d", tt.args, code, tt.wantCode)
			}
			if stdout.String() != tt.wantStdout {
				t.Errorf("Run(%v) stdout = %q, want %q", tt.args, stdout.String(), tt.wantStdout)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("Run(%v) stderr = %q, want %q", tt.args, stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestNew(t *testing.T) {
	app := New()
	if app.Stdout == nil || app.Stderr == nil || app.Getenv == nil || app.UserHomeDir == nil || app.NewExecutor == nil {
		t.Fatal("New() returned an App with nil injectable fields")
	}
	if app.NewExecutor() == nil {
		t.Fatal("NewExecutor() returned nil")
	}
	if !strings.HasPrefix(usage, "agfbc - ") {
		t.Errorf("usage = %q, want agfbc banner", usage)
	}
}

func TestValidateAndDumpConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	writeJSONFile(t, cfgPath, map[string]any{
		"version": 1,
		"rungs": []map[string]any{
			{"name": "r1", "argv": []string{"echo", "ok"}},
		},
	})
	promptPath := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(promptPath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobsPath := filepath.Join(dir, "jobs.json")
	writeJSONFile(t, jobsPath, []config.Job{{PromptFile: promptPath, OutFile: filepath.Join(dir, "o.json")}})

	badJobsPath := filepath.Join(dir, "bad-jobs.json")
	writeJSONFile(t, badJobsPath, []config.Job{{PromptFile: filepath.Join(dir, "missing.txt"), OutFile: filepath.Join(dir, "o.json")}})

	t.Run("validate ok with jobs-file", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		if code := app.Run(context.Background(), []string{"validate", "--config", cfgPath, "--jobs-file", jobsPath}); code != ExitOK {
			t.Fatalf("validate exit = %d, want 0", code)
		}
	})

	t.Run("validate help and errors", func(t *testing.T) {
		cases := []struct {
			name    string
			args    []string
			homeErr error
			want    int
		}{
			{name: "help", args: []string{"validate", "-h"}, want: ExitOK},
			{name: "bad flag", args: []string{"validate", "--nope"}, want: ExitUsage},
			{name: "positional arg", args: []string{"validate", "extra"}, want: ExitUsage},
			{name: "home dir error", args: []string{"validate"}, homeErr: errors.New("no home"), want: ExitUsage},
			{name: "missing jobs file", args: []string{"validate", "--config", cfgPath, "--jobs-file", filepath.Join(dir, "none.json")}, want: ExitUsage},
			{name: "invalid jobs", args: []string{"validate", "--config", cfgPath, "--jobs-file", badJobsPath}, want: ExitUsage},
		}
		for _, tc := range cases {
			app, _, _ := newTestApp(nil, dir, tc.homeErr)
			if code := app.Run(context.Background(), tc.args); code != tc.want {
				t.Errorf("%s: exit = %d, want %d", tc.name, code, tc.want)
			}
		}
	})

	t.Run("dump-config ok and errors", func(t *testing.T) {
		app, stdout, _ := newTestApp(map[string]string{"AGFBC_CONFIG": cfgPath}, dir, nil)
		if code := app.Run(context.Background(), []string{"dump-config"}); code != ExitOK {
			t.Fatalf("dump-config exit = %d, want 0", code)
		}
		var parsed config.Config
		if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
			t.Fatalf("dump-config output not valid JSON: %v", err)
		}
		if len(parsed.Rungs) != 1 || parsed.Rungs[0].Stdin != config.StdinNone {
			t.Errorf("unexpected dumped config: %+v", parsed)
		}

		// Failing stdout write.
		appFail := &App{
			Stdout:      failingWriter{},
			Stderr:      &bytes.Buffer{},
			Getenv:      func(string) string { return cfgPath },
			UserHomeDir: func() (string, error) { return dir, nil },
		}
		if code := appFail.Run(context.Background(), []string{"dump-config"}); code != ExitError {
			t.Errorf("dump-config write failure exit = %d, want %d", code, ExitError)
		}

		cases := []struct {
			name string
			args []string
			want int
		}{
			{name: "help", args: []string{"dump-config", "-h"}, want: ExitOK},
			{name: "bad flag", args: []string{"dump-config", "--nope"}, want: ExitUsage},
			{name: "positional", args: []string{"dump-config", "extra"}, want: ExitUsage},
			{name: "missing config", args: []string{"dump-config", "--config", filepath.Join(dir, "missing.json")}, want: ExitUsage},
		}
		for _, tc := range cases {
			app2, _, _ := newTestApp(nil, dir, nil)
			if code := app2.Run(context.Background(), tc.args); code != tc.want {
				t.Errorf("%s: exit = %d, want %d", tc.name, code, tc.want)
			}
		}
	})
}

func TestRunEndToEnd(t *testing.T) {
	dir := t.TempDir()
	promptSentinel := "CLI_PROMPT_SECRET_999"
	outputSentinel := "CLI_OUTPUT_SECRET_888"
	stderrSentinel := "CLI_STDERR_SECRET_777"

	promptPath := filepath.Join(dir, "prompt.txt")
	outPath := filepath.Join(dir, "out.json")
	resultPath := filepath.Join(dir, "result.json")
	if err := os.WriteFile(promptPath, []byte(promptSentinel), 0o600); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(dir, "config.json")
	writeJSONFile(t, cfgPath, map[string]any{
		"version": 1,
		"rungs": []map[string]any{
			{
				"name": "fail-rung",
				"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
				"env": map[string]string{
					"AGFBC_CLI_HELPER":    "fail",
					"AGFBC_HELPER_STDERR": stderrSentinel,
				},
			},
			{
				"name": "stdout-rung",
				"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
				"env": map[string]string{
					"AGFBC_CLI_HELPER":     "reply_stdout",
					"AGFBC_HELPER_PAYLOAD": `{"answer":"` + outputSentinel + `"}`,
				},
			},
		},
	})

	t.Run("single job fallback with result-file and zero sentinel leak", func(t *testing.T) {
		app, stdout, stderr := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run",
			"--config", cfgPath,
			"--prompt-file", promptPath,
			"--out-file", outPath,
			"--required-keys", "answer",
			"--result-file", resultPath,
			"--timeout", "10s",
			"--max-concurrency", "2",
		})
		if code != ExitOK {
			t.Fatalf("run exit = %d, want 0; stderr=%s", code, stderr.String())
		}
		var res runner.Result
		if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
			t.Fatalf("decode result JSON: %v", err)
		}
		if !res.OK || len(res.Jobs) != 1 || *res.Jobs[0].ChosenRung != "stdout-rung" {
			t.Fatalf("unexpected result: %+v", res)
		}
		if res.Jobs[0].Attempts[0].StderrBytes != int64(len(stderrSentinel)) {
			t.Errorf("stderr_bytes = %d, want %d", res.Jobs[0].Attempts[0].StderrBytes, len(stderrSentinel))
		}
		resFileBytes, err := os.ReadFile(resultPath) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		combined := stdout.String() + stderr.String() + string(resFileBytes)
		for _, sentinel := range []string{promptSentinel, outputSentinel, stderrSentinel} {
			if strings.Contains(combined, sentinel) {
				t.Errorf("leaked sentinel %q into telemetry", sentinel)
			}
		}
	})

	t.Run("oversized >131072 byte prompts via stdin and prompt_file in batch mode", func(t *testing.T) {
		bigPrompt := bytes.Repeat([]byte("P"), 150000)
		bigP1 := filepath.Join(dir, "big1.txt")
		bigP2 := filepath.Join(dir, "big2.txt")
		bigO1 := filepath.Join(dir, "big1.json")
		bigO2 := filepath.Join(dir, "big2.json")
		if err := os.WriteFile(bigP1, bigPrompt, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bigP2, bigPrompt, 0o600); err != nil {
			t.Fatal(err)
		}
		jobsPath := filepath.Join(dir, "big-jobs.json")
		writeJSONFile(t, jobsPath, []config.Job{
			{PromptFile: bigP1, OutFile: bigO1},
			{PromptFile: bigP2, OutFile: bigO2},
		})

		bigCfgPath := filepath.Join(dir, "big-cfg.json")
		writeJSONFile(t, bigCfgPath, map[string]any{
			"version": 1,
			"rungs": []map[string]any{
				{
					"name":  "prompt-file-rung",
					"argv":  []string{os.Args[0], "-test.run=^TestHelperProcess$", "{prompt_file}", "{out_file}"},
					"stdin": "none",
					"env":   map[string]string{"AGFBC_CLI_HELPER": "prompt_file_check"},
				},
			},
		})

		app, _, stderr := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run",
			"--config", bigCfgPath,
			"--jobs-file", jobsPath,
			"--no-output-footer",
			"--no-stdout-recovery",
		})
		if code != ExitOK {
			t.Fatalf("batch prompt_file run exit = %d, want 0; stderr=%s", code, stderr.String())
		}
		outBytes, err := os.ReadFile(bigO1) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		if string(outBytes) != `{"bytes":150000,"has_footer":false}` {
			t.Errorf("bigO1 = %q, want 150000 bytes without footer", string(outBytes))
		}

		// Also verify stdin=prompt with >131072 bytes.
		stdinCfgPath := filepath.Join(dir, "stdin-cfg.json")
		stdinOut := filepath.Join(dir, "stdin-out.json")
		writeJSONFile(t, stdinCfgPath, map[string]any{
			"version": 1,
			"rungs": []map[string]any{
				{
					"name":  "stdin-rung",
					"argv":  []string{os.Args[0], "-test.run=^TestHelperProcess$"},
					"stdin": "prompt",
					"env": map[string]string{
						"AGFBC_CLI_HELPER":    "stdin_check",
						"AGFBC_HELPER_OUT":    stdinOut,
						"AGFBC_HELPER_SECRET": outputSentinel,
					},
				},
			},
		})
		app2, stdout2, stderr2 := newTestApp(nil, dir, nil)
		code2 := app2.Run(context.Background(), []string{
			"run",
			"--config", stdinCfgPath,
			"--prompt-file", bigP1,
			"--out-file", stdinOut,
			"--required-keys", "bytes,secret",
		})
		if code2 != ExitOK {
			t.Fatalf("stdin run exit = %d, want 0; stderr=%s", code2, stderr2.String())
		}
		if strings.Contains(stdout2.String(), outputSentinel) {
			t.Errorf("leaked secret into stdout: %s", stdout2.String())
		}
	})

	t.Run("exhausted rungs return ExitError with result JSON", func(t *testing.T) {
		failCfg := filepath.Join(dir, "fail-cfg.json")
		writeJSONFile(t, failCfg, map[string]any{
			"version": 1,
			"rungs": []map[string]any{
				{
					"name": "always-fail",
					"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
					"env":  map[string]string{"AGFBC_CLI_HELPER": "fail"},
				},
			},
		})
		app, stdout, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", failCfg, "--prompt-file", promptPath, "--out-file", filepath.Join(dir, "fail.json"),
		})
		if code != ExitError {
			t.Fatalf("exhausted run exit = %d, want %d", code, ExitError)
		}
		var res runner.Result
		if err := json.Unmarshal(stdout.Bytes(), &res); err != nil || res.OK {
			t.Fatalf("expected valid result JSON with ok=false, got %q err=%v", stdout.String(), err)
		}
	})
}

func TestRunErrors(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(promptPath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "o.json")
	cfgPath := filepath.Join(dir, "cfg.json")
	writeJSONFile(t, cfgPath, map[string]any{
		"version": 1,
		"rungs": []map[string]any{
			{
				"name": "r1",
				"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
				"env": map[string]string{
					"AGFBC_CLI_HELPER":     "write_file",
					"AGFBC_HELPER_OUT":     outPath,
					"AGFBC_HELPER_PAYLOAD": `{"ok":true}`,
				},
			},
		},
	})

	tests := []struct {
		name string
		args []string
		want int
	}{
		{name: "help", args: []string{"run", "-h"}, want: ExitOK},
		{name: "bad flag", args: []string{"run", "--nope"}, want: ExitUsage},
		{name: "positional", args: []string{"run", "extra"}, want: ExitUsage},
		{name: "bad output kind", args: []string{"run", "--output-kind", "yaml"}, want: ExitUsage},
		{name: "required keys with text", args: []string{"run", "--output-kind", "text", "--required-keys", "a"}, want: ExitUsage},
		{name: "non-positive timeout", args: []string{"run", "--timeout", "0s"}, want: ExitUsage},
		{name: "negative max concurrency", args: []string{"run", "--max-concurrency", "-1"}, want: ExitUsage},
		{name: "missing job flags", args: []string{"run", "--config", cfgPath}, want: ExitUsage},
		{name: "both jobs-file and single", args: []string{"run", "--config", cfgPath, "--jobs-file", "j.json", "--prompt-file", promptPath, "--out-file", outPath}, want: ExitUsage},
		{name: "missing config", args: []string{"run", "--config", filepath.Join(dir, "none.json"), "--prompt-file", promptPath, "--out-file", outPath}, want: ExitUsage},
		{name: "missing prompt file", args: []string{"run", "--config", cfgPath, "--prompt-file", filepath.Join(dir, "none.txt"), "--out-file", outPath}, want: ExitUsage},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, _, _ := newTestApp(nil, dir, nil)
			if code := app.Run(context.Background(), tt.args); code != tt.want {
				t.Errorf("Run(%v) = %d, want %d", tt.args, code, tt.want)
			}
		})
	}

	t.Run("runner error (unreadable temp dir)", func(t *testing.T) {
		t.Setenv("TMPDIR", filepath.Join(promptPath, "not-a-dir"))
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath})
		if code != ExitError {
			t.Errorf("runner error exit = %d, want %d", code, ExitError)
		}
	})

	t.Run("stdout write error", func(t *testing.T) {
		app := &App{
			Stdout:      failingWriter{},
			Stderr:      &bytes.Buffer{},
			Getenv:      func(string) string { return "" },
			UserHomeDir: func() (string, error) { return dir, nil },
			NewExecutor: func() proc.Executor { return proc.ExecExecutor{} },
		}
		code := app.Run(context.Background(), []string{"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath})
		if code != ExitError {
			t.Errorf("stdout write error exit = %d, want %d", code, ExitError)
		}
	})

	t.Run("result-file write error", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		badResultFile := filepath.Join(promptPath, "sub", "result.json")
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath, "--result-file", badResultFile,
		})
		if code != ExitError {
			t.Errorf("result-file write error exit = %d, want %d", code, ExitError)
		}
	})
}
