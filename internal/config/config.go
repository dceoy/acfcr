// Package config parses, normalizes, and validates eclair chain configurations
// and batch job manifests.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dceoy/eclair/internal/validate"
)

// SupportedVersion is the only supported chain config schema version.
const SupportedVersion = 1

// Built-in default values applied when omitted from config.defaults.
const (
	DefaultTimeout        = 10 * time.Minute
	DefaultKillGrace      = 5 * time.Second
	DefaultMaxConcurrency = 0
	DefaultOutputFooter   = true
	DefaultStdoutRecovery = true
	DefaultMaxStdoutBytes = int64(16 * 1024 * 1024) // 16 MiB
	DefaultOutputKind     = validate.KindJSON
)

// Stdin mode values for rungs.
const (
	StdinNone   = "none"
	StdinPrompt = "prompt"
)

// Duration is a JSON-serializable wrapper around time.Duration encoded as a Go
// duration string (e.g. "10m", "5s").
type Duration time.Duration

// Duration returns the underlying time.Duration value.
func (d Duration) Duration() time.Duration {
	return time.Duration(d)
}

// MarshalJSON encodes d as a JSON string using time.Duration.String.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// UnmarshalJSON decodes a Go duration string into d.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string: %w", err)
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Config is the validated, normalized chain configuration.
type Config struct {
	Version  int      `json:"version"`
	Defaults Defaults `json:"defaults"`
	Rungs    []Rung   `json:"rungs"`
}

// Defaults holds normalized run-wide default settings.
type Defaults struct {
	Timeout              Duration `json:"timeout"`
	KillGrace            Duration `json:"kill_grace"`
	MaxConcurrency       int      `json:"max_concurrency"`
	OutputFooter         bool     `json:"output_footer"`
	OutputFooterTemplate string   `json:"output_footer_template,omitempty"`
	OutputKind           string   `json:"output_kind"`
	StdoutRecovery       bool     `json:"stdout_recovery"`
	MaxStdoutBytes       int64    `json:"max_stdout_bytes"`
}

// Rung holds the normalized configuration for a single fallback rung.
type Rung struct {
	Name           string            `json:"name"`
	Argv           []string          `json:"argv"`
	Stdin          string            `json:"stdin"`
	Timeout        Duration          `json:"timeout"`
	MaxConcurrency int               `json:"max_concurrency"`
	StdoutRecovery bool              `json:"stdout_recovery"`
	Env            map[string]string `json:"env,omitempty"`
	Workdir        string            `json:"workdir,omitempty"`

	timeoutExplicit bool
}

// TimeoutExplicit reports whether the rung set its own timeout in the
// source config, as opposed to inheriting defaults.timeout.
func (r Rung) TimeoutExplicit() bool {
	return r.timeoutExplicit
}

// nonNullString decodes a JSON string and rejects JSON null, which Go
// would otherwise decode into an empty string.
type nonNullString string

func (s *nonNullString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return errors.New("string values must not be null")
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("string value must be a string: %w", err)
	}
	*s = nonNullString(v)
	return nil
}

// optionalString records whether a JSON string field was present, so an
// explicit null can be rejected instead of decoding as absent.
type optionalString struct {
	set   bool
	value string
}

func (s *optionalString) UnmarshalJSON(b []byte) error {
	var v nonNullString
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	s.set = true
	s.value = string(v)
	return nil
}

type rawConfig struct {
	Version  *int        `json:"version"`
	Defaults rawDefaults `json:"defaults"`
	Rungs    []rawRung   `json:"rungs"`
}

type rawDefaults struct {
	Timeout              *Duration      `json:"timeout"`
	KillGrace            *Duration      `json:"kill_grace"`
	MaxConcurrency       *int           `json:"max_concurrency"`
	OutputFooter         *bool          `json:"output_footer"`
	OutputFooterTemplate string         `json:"output_footer_template"`
	OutputKind           optionalString `json:"output_kind"`
	StdoutRecovery       *bool          `json:"stdout_recovery"`
	MaxStdoutBytes       *int64         `json:"max_stdout_bytes"`
}

type rawRung struct {
	Name           string                   `json:"name"`
	Argv           []nonNullString          `json:"argv"`
	Stdin          string                   `json:"stdin"`
	Timeout        *Duration                `json:"timeout"`
	MaxConcurrency *int                     `json:"max_concurrency"`
	StdoutRecovery *bool                    `json:"stdout_recovery"`
	Env            map[string]nonNullString `json:"env"`
	Workdir        string                   `json:"workdir"`
}

// ResolvePath determines the config file path using the precedence:
//  1. flagPath (--config)
//  2. ECLAIR_CONFIG environment variable
//  3. $XDG_CONFIG_HOME/eclair/config.json
//  4. ~/.config/eclair/config.json
func ResolvePath(flagPath string, getenv func(string) string, userHomeDir func() (string, error)) (string, error) {
	if p := strings.TrimSpace(flagPath); p != "" {
		return p, nil
	}
	if p := strings.TrimSpace(getenv("ECLAIR_CONFIG")); p != "" {
		return p, nil
	}
	if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "eclair", "config.json"), nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for default config path: %w", err)
	}
	return filepath.Join(home, ".config", "eclair", "config.json"), nil
}

// LoadFile reads, parses, normalizes, and validates a chain config JSON file.
func LoadFile(path string) (*Config, error) {
	// The config path is the invoking user's own flag, environment, or default path.
	// bearer:disable go_gosec_filesystem_filereadtaint
	data, err := os.ReadFile(path) // #nosec G304 -- config path is explicitly supplied by the user
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf(
				"config file not found at %q (set --config, ECLAIR_CONFIG, or create the default config file): %w",
				path, err,
			)
		}
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	cfg, err := Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return cfg, nil
}

// Parse strictly decodes, normalizes, and validates a chain config from r.
func Parse(r io.Reader) (*Config, error) {
	var raw rawConfig
	if err := decodeStrict(r, &raw); err != nil {
		return nil, err
	}
	if raw.Version == nil {
		return nil, errors.New("version is required")
	}
	if *raw.Version != SupportedVersion {
		return nil, fmt.Errorf("unsupported config version %d (expected %d)", *raw.Version, SupportedVersion)
	}

	defs, err := normalizeDefaults(raw.Defaults)
	if err != nil {
		return nil, err
	}

	if len(raw.Rungs) == 0 {
		return nil, errors.New("rungs must be a non-empty array")
	}

	seen := make(map[string]struct{}, len(raw.Rungs))
	rungs := make([]Rung, 0, len(raw.Rungs))
	for i, rr := range raw.Rungs {
		rung, err := normalizeRung(i, rr, defs, seen)
		if err != nil {
			return nil, err
		}
		rungs = append(rungs, rung)
	}

	return &Config{
		Version:  SupportedVersion,
		Defaults: defs,
		Rungs:    rungs,
	}, nil
}

func normalizeDefaults(raw rawDefaults) (Defaults, error) {
	defs := Defaults{
		Timeout:              Duration(DefaultTimeout),
		KillGrace:            Duration(DefaultKillGrace),
		MaxConcurrency:       DefaultMaxConcurrency,
		OutputFooter:         DefaultOutputFooter,
		OutputFooterTemplate: raw.OutputFooterTemplate,
		OutputKind:           DefaultOutputKind,
		StdoutRecovery:       DefaultStdoutRecovery,
		MaxStdoutBytes:       DefaultMaxStdoutBytes,
	}
	if raw.Timeout != nil {
		if raw.Timeout.Duration() <= 0 {
			return Defaults{}, errors.New("defaults.timeout must be > 0")
		}
		defs.Timeout = *raw.Timeout
	}
	if raw.KillGrace != nil {
		if raw.KillGrace.Duration() <= 0 {
			return Defaults{}, errors.New("defaults.kill_grace must be > 0")
		}
		defs.KillGrace = *raw.KillGrace
	}
	if raw.MaxConcurrency != nil {
		if *raw.MaxConcurrency < 0 {
			return Defaults{}, errors.New("defaults.max_concurrency must be >= 0")
		}
		defs.MaxConcurrency = *raw.MaxConcurrency
	}
	if raw.OutputFooter != nil {
		defs.OutputFooter = *raw.OutputFooter
	}
	if raw.OutputKind.set {
		kind := raw.OutputKind.value
		if kind != validate.KindJSON && kind != validate.KindText {
			return Defaults{}, fmt.Errorf("defaults.output_kind must be %q or %q, got %q", validate.KindJSON, validate.KindText, kind)
		}
		defs.OutputKind = kind
	}
	if raw.StdoutRecovery != nil {
		defs.StdoutRecovery = *raw.StdoutRecovery
	}
	if raw.MaxStdoutBytes != nil {
		if *raw.MaxStdoutBytes <= 0 {
			return Defaults{}, errors.New("defaults.max_stdout_bytes must be > 0")
		}
		defs.MaxStdoutBytes = *raw.MaxStdoutBytes
	}
	return defs, nil
}

func normalizeRung(idx int, raw rawRung, defs Defaults, seen map[string]struct{}) (Rung, error) {
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		return Rung{}, fmt.Errorf("rungs[%d].name is required", idx)
	}
	if _, dup := seen[name]; dup {
		return Rung{}, fmt.Errorf("rungs[%d].name %q is duplicated", idx, name)
	}
	seen[name] = struct{}{}

	if len(raw.Argv) == 0 || strings.TrimSpace(string(raw.Argv[0])) == "" {
		return Rung{}, fmt.Errorf("rungs[%d].argv must be non-empty with a non-empty argv[0]", idx)
	}

	stdin := raw.Stdin
	if stdin == "" {
		stdin = StdinNone
	}
	if stdin != StdinNone && stdin != StdinPrompt {
		return Rung{}, fmt.Errorf("rungs[%d].stdin must be %q or %q, got %q", idx, StdinNone, StdinPrompt, stdin)
	}

	timeout := defs.Timeout
	timeoutExplicit := raw.Timeout != nil
	if raw.Timeout != nil {
		if raw.Timeout.Duration() <= 0 {
			return Rung{}, fmt.Errorf("rungs[%d].timeout must be > 0", idx)
		}
		timeout = *raw.Timeout
	}

	maxConc := defs.MaxConcurrency
	if raw.MaxConcurrency != nil {
		if *raw.MaxConcurrency < 0 {
			return Rung{}, fmt.Errorf("rungs[%d].max_concurrency must be >= 0", idx)
		}
		maxConc = *raw.MaxConcurrency
	}

	stdoutRec := defs.StdoutRecovery
	if raw.StdoutRecovery != nil {
		stdoutRec = *raw.StdoutRecovery
	}

	var envCopy map[string]string
	if len(raw.Env) > 0 {
		envCopy = make(map[string]string, len(raw.Env))
		for k, v := range raw.Env {
			if k == "" || strings.Contains(k, "=") {
				return Rung{}, fmt.Errorf("rungs[%d].env has invalid key %q", idx, k)
			}
			envCopy[k] = string(v)
		}
	}

	argvCopy := make([]string, len(raw.Argv))
	for i, a := range raw.Argv {
		argvCopy[i] = string(a)
	}

	return Rung{
		Name:            name,
		Argv:            argvCopy,
		Stdin:           stdin,
		Timeout:         timeout,
		timeoutExplicit: timeoutExplicit,
		MaxConcurrency:  maxConc,
		StdoutRecovery:  stdoutRec,
		Env:             envCopy,
		Workdir:         raw.Workdir,
	}, nil
}

func decodeStrict(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data after JSON document")
	}
	return nil
}
