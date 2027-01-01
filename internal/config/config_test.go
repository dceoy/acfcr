package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dceoy/eclair/internal/validate"
)

func TestParseValidAndNormalize(t *testing.T) {
	input := `{
		"version": 1,
		"defaults": {
			"timeout": "2m",
			"kill_grace": "3s",
			"max_concurrency": 4,
			"output_footer": false,
			"output_footer_template": "Write to {out_file}",
			"output_kind": "text",
			"stdout_recovery": false,
			"max_stdout_bytes": 1024
		},
		"rungs": [
			{
				"name": " first ",
				"argv": ["agent-a", "--prompt-file", "{prompt_file}"],
				"env": {"FOO": "bar"},
				"workdir": "/tmp"
			},
			{
				"name": "second",
				"argv": ["agent-b"],
				"stdin": "prompt",
				"timeout": "30s",
				"max_concurrency": 0,
				"stdout_recovery": true
			}
		]
	}`

	cfg, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.Version != 1 {
		t.Errorf("Version = %d, want 1", cfg.Version)
	}
	if cfg.Defaults.Timeout.Duration() != 2*time.Minute {
		t.Errorf("Defaults.Timeout = %v, want 2m", cfg.Defaults.Timeout.Duration())
	}
	if cfg.Defaults.KillGrace.Duration() != 3*time.Second {
		t.Errorf("Defaults.KillGrace = %v, want 3s", cfg.Defaults.KillGrace.Duration())
	}
	if cfg.Defaults.MaxConcurrency != 4 {
		t.Errorf("Defaults.MaxConcurrency = %d, want 4", cfg.Defaults.MaxConcurrency)
	}
	if cfg.Defaults.OutputFooter {
		t.Error("Defaults.OutputFooter = true, want false")
	}
	if cfg.Defaults.OutputFooterTemplate != "Write to {out_file}" {
		t.Errorf("Defaults.OutputFooterTemplate = %q", cfg.Defaults.OutputFooterTemplate)
	}
	if cfg.Defaults.OutputKind != validate.KindText {
		t.Errorf("Defaults.OutputKind = %q, want %q", cfg.Defaults.OutputKind, validate.KindText)
	}
	if cfg.Defaults.StdoutRecovery {
		t.Error("Defaults.StdoutRecovery = true, want false")
	}
	if cfg.Defaults.MaxStdoutBytes != 1024 {
		t.Errorf("Defaults.MaxStdoutBytes = %d, want 1024", cfg.Defaults.MaxStdoutBytes)
	}
	if len(cfg.Rungs) != 2 {
		t.Fatalf("len(Rungs) = %d, want 2", len(cfg.Rungs))
	}

	r0 := cfg.Rungs[0]
	if r0.TimeoutExplicit() {
		t.Error("Rungs[0].TimeoutExplicit() = true, want false for inherited timeout")
	}
	if r0.Name != "first" || r0.Stdin != StdinNone || r0.Timeout.Duration() != 2*time.Minute ||
		r0.MaxConcurrency != 4 || r0.StdoutRecovery || r0.Env["FOO"] != "bar" || r0.Workdir != "/tmp" {
		t.Errorf("unexpected rung[0]: %+v", r0)
	}

	r1 := cfg.Rungs[1]
	if !r1.TimeoutExplicit() {
		t.Error("Rungs[1].TimeoutExplicit() = false, want true for explicit timeout")
	}
	if r1.Name != "second" || r1.Stdin != StdinPrompt || r1.Timeout.Duration() != 30*time.Second ||
		r1.MaxConcurrency != 0 || !r1.StdoutRecovery {
		t.Errorf("unexpected rung[1]: %+v", r1)
	}

	// Verify normalized config round-trips through JSON marshaling and strict Parse.
	marshaled, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal(cfg) error = %v", err)
	}
	roundTrip, err := Parse(bytes.NewReader(marshaled))
	if err != nil {
		t.Fatalf("round-trip Parse() error = %v", err)
	}
	if len(roundTrip.Rungs) != 2 || roundTrip.Rungs[1].Timeout.Duration() != 30*time.Second {
		t.Errorf("unexpected roundTrip: %+v", roundTrip)
	}
}

func TestParseDefaultsOmitted(t *testing.T) {
	cfg, err := Parse(strings.NewReader(`{"version":1,"rungs":[{"name":"a","argv":["echo"]}]}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.Defaults.Timeout.Duration() != DefaultTimeout ||
		cfg.Defaults.KillGrace.Duration() != DefaultKillGrace ||
		cfg.Defaults.MaxConcurrency != DefaultMaxConcurrency ||
		cfg.Defaults.OutputFooter != DefaultOutputFooter ||
		cfg.Defaults.OutputKind != DefaultOutputKind ||
		cfg.Defaults.StdoutRecovery != DefaultStdoutRecovery ||
		cfg.Defaults.MaxStdoutBytes != DefaultMaxStdoutBytes {
		t.Errorf("unexpected defaults: %+v", cfg.Defaults)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{
			name:    "invalid json",
			input:   `{`,
			wantErr: "decode JSON",
		},
		{
			name:    "unknown field",
			input:   `{"version":1,"extra":true,"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "decode JSON",
		},
		{
			name:    "trailing tokens",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"]}]}{}`,
			wantErr: "trailing data",
		},
		{
			name:    "missing version",
			input:   `{"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "version is required",
		},
		{
			name:    "unsupported version",
			input:   `{"version":2,"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "unsupported config version",
		},
		{
			name:    "non-string duration",
			input:   `{"version":1,"defaults":{"timeout":60},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "duration must be a string",
		},
		{
			name:    "invalid duration string",
			input:   `{"version":1,"defaults":{"timeout":"nope"},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "invalid duration",
		},
		{
			name:    "zero defaults timeout",
			input:   `{"version":1,"defaults":{"timeout":"0s"},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.timeout must be > 0",
		},
		{
			name:    "negative kill_grace",
			input:   `{"version":1,"defaults":{"kill_grace":"-1s"},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.kill_grace must be > 0",
		},
		{
			name:    "negative max_concurrency",
			input:   `{"version":1,"defaults":{"max_concurrency":-1},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.max_concurrency must be >= 0",
		},
		{
			name:    "zero max_stdout_bytes",
			input:   `{"version":1,"defaults":{"max_stdout_bytes":0},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.max_stdout_bytes must be > 0",
		},
		{
			name:    "invalid output kind",
			input:   `{"version":1,"defaults":{"output_kind":"yaml"},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.output_kind must be",
		},
		{
			name:    "empty output kind",
			input:   `{"version":1,"defaults":{"output_kind":""},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "defaults.output_kind must be",
		},
		{
			name:    "null output kind",
			input:   `{"version":1,"defaults":{"output_kind":null},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "string values must not be null",
		},
		{
			name:    "non-string output kind",
			input:   `{"version":1,"defaults":{"output_kind":1},"rungs":[{"name":"a","argv":["x"]}]}`,
			wantErr: "decode JSON",
		},
		{
			name:    "empty rungs",
			input:   `{"version":1,"rungs":[]}`,
			wantErr: "rungs must be a non-empty array",
		},
		{
			name:    "empty rung name",
			input:   `{"version":1,"rungs":[{"name":"   ","argv":["x"]}]}`,
			wantErr: "rungs[0].name is required",
		},
		{
			name:    "duplicate rung name",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"]},{"name":"a","argv":["y"]}]}`,
			wantErr: "duplicated",
		},
		{
			name:    "empty argv",
			input:   `{"version":1,"rungs":[{"name":"a","argv":[]}]}`,
			wantErr: "rungs[0].argv must be non-empty",
		},
		{
			name:    "blank argv[0]",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["  "]}]}`,
			wantErr: "rungs[0].argv must be non-empty",
		},
		{
			name:    "invalid stdin",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"stdin":"pipe"}]}`,
			wantErr: "rungs[0].stdin must be",
		},
		{
			name:    "non-positive rung timeout",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"timeout":"0s"}]}`,
			wantErr: "rungs[0].timeout must be > 0",
		},
		{
			name:    "negative rung max_concurrency",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"max_concurrency":-2}]}`,
			wantErr: "rungs[0].max_concurrency must be >= 0",
		},
		{
			name:    "empty env key",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"env":{"":"1"}}]}`,
			wantErr: "invalid key",
		},
		{
			name:    "env key with equals",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"env":{"A=B":"1"}}]}`,
			wantErr: "invalid key",
		},
		{
			name:    "null argv element",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["agent","--model",null]}]}`,
			wantErr: "must not be null",
		},
		{
			name:    "null env value",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x"],"env":{"MODE":null}}]}`,
			wantErr: "must not be null",
		},
		{
			name:    "non-string argv element",
			input:   `{"version":1,"rungs":[{"name":"a","argv":["x",1]}]}`,
			wantErr: "must be a string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.input))
			if err == nil {
				t.Fatalf("Parse() succeeded, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Parse() error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestParseExplicitEmptyStringsValid(t *testing.T) {
	cfg, err := Parse(strings.NewReader(`{"version":1,"rungs":[{"name":"a","argv":["x",""],"env":{"MODE":""}}]}`))
	if err != nil {
		t.Fatalf("Parse() error = %v, want explicit empty strings valid", err)
	}
	if v, ok := cfg.Rungs[0].Env["MODE"]; !ok || v != "" {
		t.Errorf("Env[MODE] = %q (present=%v), want present empty string", v, ok)
	}
	if cfg.Rungs[0].Argv[1] != "" {
		t.Errorf("Argv[1] = %q, want empty string", cfg.Rungs[0].Argv[1])
	}
}

func TestResolvePath(t *testing.T) {
	tests := []struct {
		name     string
		flagPath string
		env      map[string]string
		home     string
		homeErr  error
		want     string
		wantErr  string
	}{
		{
			name:     "flag takes precedence",
			flagPath: "/custom/config.json",
			env:      map[string]string{"ECLAIR_CONFIG": "/env/config.json", "XDG_CONFIG_HOME": "/xdg"},
			home:     "/home/user",
			want:     "/custom/config.json",
		},
		{
			name: "ECLAIR_CONFIG second",
			env:  map[string]string{"ECLAIR_CONFIG": "/env/config.json", "XDG_CONFIG_HOME": "/xdg"},
			home: "/home/user",
			want: "/env/config.json",
		},
		{
			name: "XDG_CONFIG_HOME third",
			env:  map[string]string{"XDG_CONFIG_HOME": "/xdg"},
			home: "/home/user",
			want: filepath.Join("/xdg", "eclair", "config.json"),
		},
		{
			name: "home fallback",
			home: "/home/user",
			want: filepath.Join("/home/user", ".config", "eclair", "config.json"),
		},
		{
			name:    "home dir error",
			homeErr: errors.New("no home"),
			wantErr: "resolve home directory",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(k string) string { return tt.env[k] }
			homeFn := func() (string, error) { return tt.home, tt.homeErr }
			got, err := ResolvePath(tt.flagPath, getenv, homeFn)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ResolvePath() err = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolvePath() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("ResolvePath() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()

	// Valid example config shipped in the repo.
	examplePath := filepath.Join("..", "..", "examples", "config.example.json")
	cfg, err := LoadFile(examplePath)
	if err != nil {
		t.Fatalf("LoadFile(examples/config.example.json) error = %v", err)
	}
	if len(cfg.Rungs) != 2 {
		t.Errorf("example config rungs = %d, want 2", len(cfg.Rungs))
	}

	// Not found error names --config and ECLAIR_CONFIG.
	missing := filepath.Join(dir, "missing.json")
	if _, err := LoadFile(missing); err == nil || !strings.Contains(err.Error(), "ECLAIR_CONFIG") {
		t.Errorf("LoadFile(missing) err = %v, want actionable not-found error", err)
	}

	// Non-NotExist read error (reading a directory).
	if _, err := LoadFile(dir); err == nil || !strings.Contains(err.Error(), "read config") {
		t.Errorf("LoadFile(dir) err = %v, want read config error", err)
	}

	// Invalid JSON file.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{"version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(badPath); err == nil || !strings.Contains(err.Error(), "invalid config") {
		t.Errorf("LoadFile(bad) err = %v, want invalid config error", err)
	}
}
