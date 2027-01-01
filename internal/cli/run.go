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

	"github.com/dceoy/eclair/internal/config"
	"github.com/dceoy/eclair/internal/runner"
	"github.com/dceoy/eclair/internal/validate"
)

// collisionKey is injectable in tests to cover path-resolution failures.
var collisionKey = config.CollisionKey

func (a *App) runCmd(ctx context.Context, args []string) int {
	fs := a.newFlagSet("run")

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
	fs.StringVar(&outputKind, "output-kind", "", "output validation mode: json or text (default: config defaults.output_kind)")
	fs.StringVar(&resultFile, "result-file", "", "atomically write result JSON here in addition to stdout")
	fs.IntVar(&maxConcurrency, "max-concurrency", 0, "max concurrent jobs per rung (0 = unlimited)")
	fs.BoolVar(&noOutputFooter, "no-output-footer", false, "disable appending the output-contract footer")
	fs.BoolVar(&noStdoutRecovery, "no-stdout-recovery", false, "disable stdout recovery on exit 0")

	if code, ok := a.parseFlags(fs, args); !ok {
		return code
	}

	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })

	if visited["output-kind"] && outputKind != validate.KindJSON && outputKind != validate.KindText {
		return a.fail("run", ExitUsage, fmt.Errorf("--output-kind must be %q or %q, got %q", validate.KindJSON, validate.KindText, outputKind))
	}

	if visited["timeout"] && timeout <= 0 {
		return a.fail("run", ExitUsage, errors.New("--timeout must be > 0"))
	}
	if visited["max-concurrency"] && maxConcurrency < 0 {
		return a.fail("run", ExitUsage, errors.New("--max-concurrency must be >= 0"))
	}

	jobs, err := resolveJobs(jobsFile, promptFile, outFile)
	if err != nil {
		return a.fail("run", ExitUsage, err)
	}

	cfg, resolvedConfigPath, err := a.loadConfig(configPath)
	if err != nil {
		return a.fail("run", ExitUsage, err)
	}

	effectiveKind := cfg.Defaults.OutputKind
	if visited["output-kind"] {
		effectiveKind = outputKind
	}
	requiredKeys := parseRequiredKeys(requiredKeysRaw)
	if len(requiredKeys) > 0 && effectiveKind == validate.KindText {
		return a.fail("run", ExitUsage, errors.New("--required-keys cannot be used with output kind \"text\""))
	}

	if err := config.ValidateJobs(jobs); err != nil {
		return a.fail("run", ExitUsage, err)
	}

	protectedPaths := []string{resolvedConfigPath}
	if jobsFile != "" {
		protectedPaths = append(protectedPaths, jobsFile)
	}
	if err := validatePathOverlaps(jobs, resultFile, protectedPaths); err != nil {
		return a.fail("run", ExitUsage, err)
	}

	applyRunOverrides(cfg, visited["timeout"], timeout, visited["max-concurrency"], maxConcurrency, noOutputFooter, noStdoutRecovery)

	res, err := runner.New(cfg, a.NewExecutor()).Run(ctx, jobs, runner.Options{
		OutputKind:   effectiveKind,
		RequiredKeys: requiredKeys,
	})
	if err != nil {
		return a.fail("run", ExitError, err)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(res)

	if _, err := a.Stdout.Write(buf.Bytes()); err != nil {
		return a.fail("run", ExitError, fmt.Errorf("write stdout: %w", err))
	}
	if resultFile != "" {
		if err := validate.WriteFileAtomic(resultFile, buf.Bytes()); err != nil {
			return a.fail("run", ExitError, fmt.Errorf("write result file %q: %w", resultFile, err))
		}
	}

	if !res.OK {
		return ExitError
	}
	return ExitOK
}

// validatePathOverlaps rejects destinations (--result-file and every job
// out_file) that alias a prompt_file, a protected input file (the chain
// config or the jobs file), or each other, before any rung runs and
// stale-output cleanup can delete an input. Aliasing covers symlinked
// parents and symlink-then-".." traversal, case-insensitive and
// normalization-insensitive volumes (for absent names too), and hard
// links, via config.CollisionKey.
func validatePathOverlaps(jobs []config.Job, resultFile string, protectedPaths []string) error {
	protected := make(map[string]struct{}, len(jobs)+len(protectedPaths))
	outs := make(map[string]int, len(jobs))
	resolvedOuts := make([]string, len(jobs))
	for i, j := range jobs {
		promptPath, err := collisionKey(j.PromptFile)
		if err != nil {
			return fmt.Errorf("jobs[%d].prompt_file %q: %w", i, j.PromptFile, err)
		}
		protected[promptPath] = struct{}{}
		outPath, err := collisionKey(j.OutFile)
		if err != nil {
			return fmt.Errorf("jobs[%d].out_file %q: %w", i, j.OutFile, err)
		}
		outs[outPath] = i
		resolvedOuts[i] = outPath
	}
	for _, p := range protectedPaths {
		protectedPath, err := collisionKey(p)
		if err != nil {
			return fmt.Errorf("protected input path %q: %w", p, err)
		}
		protected[protectedPath] = struct{}{}
	}
	for i, j := range jobs {
		if _, clash := protected[resolvedOuts[i]]; clash {
			return fmt.Errorf("jobs[%d].out_file %q overlaps a prompt_file or protected input file", i, j.OutFile)
		}
	}
	if resultFile != "" {
		resultPath, err := collisionKey(resultFile)
		if err != nil {
			return fmt.Errorf("--result-file %q: %w", resultFile, err)
		}
		if _, clash := protected[resultPath]; clash {
			return fmt.Errorf("--result-file %q overlaps a prompt_file or protected input file", resultFile)
		}
		if idx, clash := outs[resultPath]; clash {
			return fmt.Errorf("--result-file %q overlaps jobs[%d].out_file", resultFile, idx)
		}
	}
	return nil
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
		for i := range cfg.Rungs {
			if !cfg.Rungs[i].TimeoutExplicit() {
				cfg.Rungs[i].Timeout = config.Duration(timeout)
			}
		}
	}
	if overrideMaxConc {
		for i := range cfg.Rungs {
			cfg.Rungs[i].MaxConcurrency = maxConc
		}
	}
	if noOutputFooter {
		cfg.Defaults.OutputFooter = false
	}
	if noStdoutRecovery {
		for i := range cfg.Rungs {
			cfg.Rungs[i].StdoutRecovery = false
		}
	}
}
