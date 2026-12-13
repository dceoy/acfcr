package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/dceoy/agfbc/internal/config"
	"github.com/dceoy/agfbc/internal/runner"
	"github.com/dceoy/agfbc/internal/validate"
)

func (a *App) runCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	var (
		configPath       string
		promptFile       string
		outFile          string
		jobsFile         string
		timeout          time.Duration
		requiredKeysRaw  string
		outputKind       string
		resultFile       string
		maxConcurrency   int
		noOutputFooter   bool
		noStdoutRecovery bool
	)

	fs.StringVar(&configPath, "config", "", "path to chain config JSON")
	fs.StringVar(&promptFile, "prompt-file", "", "single job: path to prompt text file")
	fs.StringVar(&outFile, "out-file", "", "single job: path to output file")
	fs.StringVar(&jobsFile, "jobs-file", "", "batch mode: path to JSON array of {prompt_file, out_file}")
	fs.DurationVar(&timeout, "timeout", 0, "override default per-rung timeout (e.g. 10m, 600s)")
	fs.StringVar(&requiredKeysRaw, "required-keys", "", "comma-separated required top-level JSON object keys")
	fs.StringVar(&outputKind, "output-kind", validate.KindJSON, "output validation mode: json or text")
	fs.StringVar(&resultFile, "result-file", "", "atomically write result JSON here in addition to stdout")
	fs.IntVar(&maxConcurrency, "max-concurrency", 0, "max concurrent jobs per rung (0 = unlimited)")
	fs.BoolVar(&noOutputFooter, "no-output-footer", false, "disable appending the output-contract footer")
	fs.BoolVar(&noStdoutRecovery, "no-stdout-recovery", false, "disable stdout recovery on exit 0")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: unexpected positional arguments: %v\n", fs.Args())
		return ExitUsage
	}

	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })

	if outputKind != validate.KindJSON && outputKind != validate.KindText {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: --output-kind must be %q or %q, got %q\n", validate.KindJSON, validate.KindText, outputKind)
		return ExitUsage
	}

	requiredKeys := parseRequiredKeys(requiredKeysRaw)
	if len(requiredKeys) > 0 && outputKind == validate.KindText {
		_, _ = fmt.Fprintln(a.Stderr, "agfbc run: --required-keys cannot be used with --output-kind=text")
		return ExitUsage
	}
	if visited["timeout"] && timeout <= 0 {
		_, _ = fmt.Fprintln(a.Stderr, "agfbc run: --timeout must be > 0")
		return ExitUsage
	}
	if visited["max-concurrency"] && maxConcurrency < 0 {
		_, _ = fmt.Fprintln(a.Stderr, "agfbc run: --max-concurrency must be >= 0")
		return ExitUsage
	}

	jobs, err := resolveJobs(jobsFile, promptFile, outFile)
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: %v\n", err)
		return ExitUsage
	}

	cfg, err := a.loadConfig(configPath)
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: %v\n", err)
		return ExitUsage
	}

	if err := config.ValidateJobs(jobs); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: %v\n", err)
		return ExitUsage
	}

	applyRunOverrides(cfg, visited["timeout"], timeout, visited["max-concurrency"], maxConcurrency, noOutputFooter, noStdoutRecovery)

	res, err := runner.New(cfg, a.NewExecutor()).Run(ctx, jobs, runner.Options{
		OutputKind:   outputKind,
		RequiredKeys: requiredKeys,
	})
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: %v\n", err)
		return ExitError
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(res)

	if _, err := a.Stdout.Write(buf.Bytes()); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "agfbc run: write stdout: %v\n", err)
		return ExitError
	}
	if resultFile != "" {
		if err := validate.WriteFileAtomic(resultFile, buf.Bytes()); err != nil {
			_, _ = fmt.Fprintf(a.Stderr, "agfbc run: write result file %q: %v\n", resultFile, err)
			return ExitError
		}
	}

	if !res.OK {
		return ExitError
	}
	return ExitOK
}

func resolveJobs(jobsFile, promptFile, outFile string) ([]config.Job, error) {
	hasJobsFile := jobsFile != ""
	hasSingle := promptFile != "" || outFile != ""
	if hasJobsFile && hasSingle {
		return nil, errors.New("specify either --jobs-file or both --prompt-file and --out-file, not both")
	}
	if hasJobsFile {
		return config.LoadJobsFile(jobsFile)
	}
	if promptFile == "" || outFile == "" {
		return nil, errors.New("specify either --jobs-file or both --prompt-file and --out-file")
	}
	return []config.Job{{PromptFile: promptFile, OutFile: outFile}}, nil
}

func parseRequiredKeys(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	keys := make([]string, 0, len(parts))
	for _, p := range parts {
		if k := strings.TrimSpace(p); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

func applyRunOverrides(
	cfg *config.Config,
	overrideTimeout bool,
	timeout time.Duration,
	overrideMaxConc bool,
	maxConc int,
	noOutputFooter bool,
	noStdoutRecovery bool,
) {
	if overrideTimeout {
		oldDefault := cfg.Defaults.Timeout
		cfg.Defaults.Timeout = config.Duration(timeout)
		for i := range cfg.Rungs {
			if cfg.Rungs[i].Timeout == oldDefault {
				cfg.Rungs[i].Timeout = config.Duration(timeout)
			}
		}
	}
	if overrideMaxConc {
		cfg.Defaults.MaxConcurrency = maxConc
		for i := range cfg.Rungs {
			cfg.Rungs[i].MaxConcurrency = maxConc
		}
	}
	if noOutputFooter {
		cfg.Defaults.OutputFooter = false
	}
	if noStdoutRecovery {
		cfg.Defaults.StdoutRecovery = false
		for i := range cfg.Rungs {
			cfg.Rungs[i].StdoutRecovery = false
		}
	}
}
