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
	"time"

	"github.com/dceoy/eclair/internal/config"
	"github.com/dceoy/eclair/internal/proc"
	"github.com/dceoy/eclair/internal/runner"
)

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("ECLAIR_CLI_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "write_file":
		outPath := os.Getenv("ECLAIR_HELPER_OUT")
		payload := os.Getenv("ECLAIR_HELPER_PAYLOAD")
		if err := os.WriteFile(outPath, []byte(payload), 0o600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "stdin_check":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(2)
		}
		outPath := os.Getenv("ECLAIR_HELPER_OUT")
		payload := fmt.Sprintf(`{"bytes":%d,"secret":"%s"}`, len(data), os.Getenv("ECLAIR_HELPER_SECRET"))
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
		payload := fmt.Sprintf(`{"bytes":%d,"has_footer":%t}`, len(data), strings.Contains(string(data), "[eclair output contract]"))
		if err := os.WriteFile(outPath, []byte(payload), 0o600); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	case "reply_stdout":
		_, _ = fmt.Fprint(os.Stdout, os.Getenv("ECLAIR_HELPER_PAYLOAD"))
		os.Exit(0)
	case "fail":
		_, _ = fmt.Fprint(os.Stderr, os.Getenv("ECLAIR_HELPER_STDERR"))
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
			wantStderr: "eclair: unknown command \"bogus\"\n\n" + usage,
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
	if !strings.HasPrefix(usage, "eclair - ") {
		t.Errorf("usage = %q, want eclair banner", usage)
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
		app, stdout, _ := newTestApp(map[string]string{"ECLAIR_CONFIG": cfgPath}, dir, nil)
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
		if parsed.Defaults.OutputKind != config.DefaultOutputKind {
			t.Errorf("dumped defaults.output_kind = %q, want %q", parsed.Defaults.OutputKind, config.DefaultOutputKind)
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
					"ECLAIR_CLI_HELPER":    "fail",
					"ECLAIR_HELPER_STDERR": stderrSentinel,
				},
			},
			{
				"name": "stdout-rung",
				"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
				"env": map[string]string{
					"ECLAIR_CLI_HELPER":     "reply_stdout",
					"ECLAIR_HELPER_PAYLOAD": `{"answer":"` + outputSentinel + `"}`,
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
					"env":   map[string]string{"ECLAIR_CLI_HELPER": "prompt_file_check"},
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
						"ECLAIR_CLI_HELPER":    "stdin_check",
						"ECLAIR_HELPER_OUT":    stdinOut,
						"ECLAIR_HELPER_SECRET": outputSentinel,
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
					"env":  map[string]string{"ECLAIR_CLI_HELPER": "fail"},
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
					"ECLAIR_CLI_HELPER":     "write_file",
					"ECLAIR_HELPER_OUT":     outPath,
					"ECLAIR_HELPER_PAYLOAD": `{"ok":true}`,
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

func TestRunOutputKindFromConfig(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(promptPath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "o.txt")

	// The rung writes a non-JSON payload, so the run outcome depends on the
	// effective output kind.
	writeCfg := func(t *testing.T, name string, defaults map[string]any) string {
		t.Helper()
		cfg := map[string]any{
			"version": 1,
			"rungs": []map[string]any{
				{
					"name": "r1",
					"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
					"env": map[string]string{
						"ECLAIR_CLI_HELPER":     "write_file",
						"ECLAIR_HELPER_OUT":     outPath,
						"ECLAIR_HELPER_PAYLOAD": "plain text output",
					},
				},
			},
		}
		if defaults != nil {
			cfg["defaults"] = defaults
		}
		cfgPath := filepath.Join(dir, name)
		writeJSONFile(t, cfgPath, cfg)
		return cfgPath
	}
	textCfg := writeCfg(t, "text.json", map[string]any{"output_kind": "text"})
	jsonCfg := writeCfg(t, "json.json", map[string]any{"output_kind": "json"})
	absentCfg := writeCfg(t, "absent.json", nil)
	badCfg := writeCfg(t, "bad.json", map[string]any{"output_kind": "yaml"})

	run := func(t *testing.T, cfgPath string, extra ...string) (int, string) {
		t.Helper()
		app, _, stderr := newTestApp(nil, dir, nil)
		args := append([]string{"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath}, extra...)
		code := app.Run(context.Background(), args)
		return code, stderr.String()
	}

	t.Run("config text kind honored", func(t *testing.T) {
		if code, stderr := run(t, textCfg); code != ExitOK {
			t.Fatalf("run exit = %d, want 0; stderr=%s", code, stderr)
		}
	})

	t.Run("absent output kind defaults to json", func(t *testing.T) {
		if code, stderr := run(t, absentCfg); code != ExitError {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitError, stderr)
		}
	})

	t.Run("cli json override wins over config text", func(t *testing.T) {
		if code, stderr := run(t, textCfg, "--output-kind", "json"); code != ExitError {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitError, stderr)
		}
	})

	t.Run("cli text override wins over config json", func(t *testing.T) {
		if code, stderr := run(t, jsonCfg, "--output-kind", "text"); code != ExitOK {
			t.Fatalf("run exit = %d, want 0; stderr=%s", code, stderr)
		}
	})

	t.Run("required keys rejected with config text kind", func(t *testing.T) {
		if code, stderr := run(t, textCfg, "--required-keys", "answer"); code != ExitUsage {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitUsage, stderr)
		}
	})

	t.Run("required keys allowed when cli json overrides config text", func(t *testing.T) {
		if code, stderr := run(t, textCfg, "--output-kind", "json", "--required-keys", "answer"); code == ExitUsage {
			t.Fatalf("run exit = %d, want not %d; stderr=%s", code, ExitUsage, stderr)
		}
	})

	t.Run("required keys rejected when cli text overrides config json", func(t *testing.T) {
		if code, stderr := run(t, jsonCfg, "--output-kind", "text", "--required-keys", "answer"); code != ExitUsage {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitUsage, stderr)
		}
	})

	t.Run("invalid config rejected even with valid cli override", func(t *testing.T) {
		if code, stderr := run(t, badCfg, "--output-kind", "text"); code != ExitUsage {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitUsage, stderr)
		}
	})

	t.Run("explicitly empty cli output kind rejected", func(t *testing.T) {
		if code, stderr := run(t, textCfg, "--output-kind="); code != ExitUsage {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitUsage, stderr)
		}
	})

	t.Run("invalid config output kind rejected", func(t *testing.T) {
		code, stderr := run(t, badCfg)
		if code != ExitUsage {
			t.Fatalf("run exit = %d, want %d; stderr=%s", code, ExitUsage, stderr)
		}
		if !strings.Contains(stderr, "defaults.output_kind") {
			t.Errorf("stderr = %q, want defaults.output_kind error", stderr)
		}
	})
}

func TestRunPathOverlaps(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "prompt.txt")
	outPath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(promptPath, []byte("PROMPT-ORIGINAL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, []byte("OUT-ORIGINAL"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "cfg.json")
	writeJSONFile(t, cfgPath, map[string]any{
		"version": 1,
		"rungs": []map[string]any{
			{
				"name": "r1",
				"argv": []string{os.Args[0], "-test.run=^TestHelperProcess$"},
				"env": map[string]string{
					"ECLAIR_CLI_HELPER":     "write_file",
					"ECLAIR_HELPER_OUT":     outPath,
					"ECLAIR_HELPER_PAYLOAD": `{"ok":true}`,
				},
			},
		},
	})

	assertUnchanged := func(t *testing.T, path, want string) {
		t.Helper()
		data, err := os.ReadFile(path) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("%s = %q, want %q unchanged (run must not start)", path, string(data), want)
		}
	}

	t.Run("result-file overlapping out-file via ./ segment", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath,
			"--result-file", dir + "/./out.json",
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, outPath, "OUT-ORIGINAL")
	})

	t.Run("out-file overlapping prompt-file", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", promptPath,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, promptPath, "PROMPT-ORIGINAL")
	})

	t.Run("result-file overlapping prompt-file", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", outPath,
			"--result-file", promptPath,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, promptPath, "PROMPT-ORIGINAL")
	})

	// Astra 6318938850: symlink traversal followed by ".." must
	// resolve symlinks before collapsing "..". link -> real/sub, so
	// the literal string link + "/../prompt.txt" names the prompt.
	realDir := filepath.Join(dir, "real")
	subDir := filepath.Join(realDir, "sub")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatal(err)
	}
	realPrompt := filepath.Join(realDir, "prompt.txt")
	if err := os.WriteFile(realPrompt, []byte("PROMPT-ORIGINAL"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(subDir, link); err != nil {
		t.Fatal(err)
	}
	linkDotDotPrompt := link + string(filepath.Separator) + ".." + string(filepath.Separator) + "prompt.txt"

	t.Run("out-file overlapping prompt via symlink/../", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", linkDotDotPrompt, "--out-file", realPrompt,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, realPrompt, "PROMPT-ORIGINAL")
	})

	t.Run("result-file overlapping prompt via symlink/../", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", realPrompt, "--out-file", outPath,
			"--result-file", linkDotDotPrompt,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, realPrompt, "PROMPT-ORIGINAL")
	})

	t.Run("out-file overlapping config file", func(t *testing.T) {
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--prompt-file", promptPath, "--out-file", cfgPath,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		cfgBytes, err := os.ReadFile(cfgPath) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cfgBytes), `"r1"`) {
			t.Errorf("config file was modified by rejected run: %q", cfgBytes)
		}
	})

	t.Run("out-file overlapping jobs file", func(t *testing.T) {
		jobsPath2 := filepath.Join(dir, "jobs2.json")
		writeJSONFile(t, jobsPath2, []config.Job{{PromptFile: promptPath, OutFile: jobsPath2}})
		origJobs, err := os.ReadFile(jobsPath2) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatal(err)
		}
		app, _, _ := newTestApp(nil, dir, nil)
		code := app.Run(context.Background(), []string{
			"run", "--config", cfgPath, "--jobs-file", jobsPath2,
		})
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, jobsPath2, string(origJobs))
	})

	t.Run("validate rejects out-file overlapping prompt", func(t *testing.T) {
		jobsPath3 := filepath.Join(dir, "jobs3.json")
		writeJSONFile(t, jobsPath3, []config.Job{{PromptFile: promptPath, OutFile: promptPath}})
		app, _, _ := newTestApp(nil, dir, nil)
		if code := app.Run(context.Background(), []string{"validate", "--config", cfgPath, "--jobs-file", jobsPath3}); code != ExitUsage {
			t.Fatalf("validate exit = %d, want %d (usage)", code, ExitUsage)
		}
		assertUnchanged(t, promptPath, "PROMPT-ORIGINAL")
	})
}

func TestValidatePathOverlapsCanonicalErrors(t *testing.T) {
	jobs := []config.Job{{PromptFile: "p.txt", OutFile: "o.json"}}
	orig := collisionKey
	t.Cleanup(func() { collisionKey = orig })

	for _, tc := range []struct {
		name      string
		failAt    int
		result    string
		protected []string
		wantErr   string
	}{
		{name: "prompt canonical failure", failAt: 1, wantErr: "prompt_file"},
		{name: "out canonical failure", failAt: 2, wantErr: "out_file"},
		{name: "protected canonical failure", failAt: 3, result: "r.json", protected: []string{"prot.txt"}, wantErr: "protected input path"},
		{name: "result canonical failure", failAt: 4, result: "r.json", protected: []string{"prot.txt"}, wantErr: "result-file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			collisionKey = func(p string) (string, error) {
				calls++
				if calls == tc.failAt {
					return "", errors.New("resolve failed")
				}
				return orig(p)
			}
			err := validatePathOverlaps(jobs, tc.result, tc.protected)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("validatePathOverlaps() err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidatePathOverlapsUnicodeAliases(t *testing.T) {
	dir := t.TempDir()
	pairs := []struct{ name, out, result string }{
		{"cyrillic rounded ve output and ve result", "\u1c80.json", "\u0432.json"},
		{"heart output and heart with variation selector result", "\u2764.json", "\u2764\ufe0f.json"},
	}
	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(dir, tc.out)
			res := filepath.Join(dir, tc.result)
			keyOut, err := config.CollisionKey(out)
			if err != nil {
				t.Fatal(err)
			}
			keyRes, err := config.CollisionKey(res)
			if err != nil {
				t.Fatal(err)
			}
			if keyOut != keyRes {
				t.Skip("volume probes do not fold this pair; covered deterministically in config tests")
			}
			jobs := []config.Job{{PromptFile: filepath.Join(dir, "p.txt"), OutFile: out}}
			if err := validatePathOverlaps(jobs, res, nil); err == nil || !strings.Contains(err.Error(), "result-file") {
				t.Errorf("validatePathOverlaps() err = %v, want result-file overlap error", err)
			}
		})
	}
}

func TestApplyRunOverridesPreservesExplicitTimeout(t *testing.T) {
	cfg, err := config.Parse(strings.NewReader(`{
		"version": 1,
		"defaults": {"timeout": "10m"},
		"rungs": [
			{"name": "inherited", "argv": ["a"]},
			{"name": "explicit-same-as-default", "argv": ["b"], "timeout": "10m"},
			{"name": "explicit-other", "argv": ["c"], "timeout": "9m"}
		]
	}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	applyRunOverrides(cfg, true, 30*time.Second, false, 0, false, false)

	if got := cfg.Rungs[0].Timeout.Duration(); got != 30*time.Second {
		t.Errorf("inherited rung timeout = %v, want 30s", got)
	}
	if got := cfg.Rungs[1].Timeout.Duration(); got != 10*time.Minute {
		t.Errorf("explicit 10m rung timeout = %v, want 10m preserved", got)
	}
	if got := cfg.Rungs[2].Timeout.Duration(); got != 9*time.Minute {
		t.Errorf("explicit 9m rung timeout = %v, want 9m preserved", got)
	}
}
