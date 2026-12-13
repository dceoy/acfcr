package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"

	"github.com/dceoy/acfcr/internal/config"
)

func (a *App) validateCmd(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var configPath, jobsFile string
	fs.StringVar(&configPath, "config", "", "path to chain config JSON")
	fs.StringVar(&jobsFile, "jobs-file", "", "optional path to batch jobs JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(a.Stderr, "acfcr validate: unexpected positional arguments: %v\n", fs.Args())
		return ExitUsage
	}

	_, resolvedConfigPath, err := a.loadConfig(configPath)
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "acfcr validate: %v\n", err)
		return ExitUsage
	}

	if jobsFile != "" {
		jobs, err := config.LoadJobsFile(jobsFile)
		if err != nil {
			_, _ = fmt.Fprintf(a.Stderr, "acfcr validate: %v\n", err)
			return ExitUsage
		}
		if err := config.ValidateJobs(jobs); err != nil {
			_, _ = fmt.Fprintf(a.Stderr, "acfcr validate: %v\n", err)
			return ExitUsage
		}
		if err := validatePathOverlaps(jobs, "", []string{resolvedConfigPath, jobsFile}); err != nil {
			_, _ = fmt.Fprintf(a.Stderr, "acfcr validate: %v\n", err)
			return ExitUsage
		}
	}
	return ExitOK
}

func (a *App) dumpConfigCmd(args []string) int {
	fs := flag.NewFlagSet("dump-config", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var configPath string
	fs.StringVar(&configPath, "config", "", "path to chain config JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(a.Stderr, "acfcr dump-config: unexpected positional arguments: %v\n", fs.Args())
		return ExitUsage
	}

	cfg, _, err := a.loadConfig(configPath)
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "acfcr dump-config: %v\n", err)
		return ExitUsage
	}

	enc := json.NewEncoder(a.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cfg); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "acfcr dump-config: write stdout: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func (a *App) loadConfig(flagPath string) (*config.Config, string, error) {
	path, err := config.ResolvePath(flagPath, a.Getenv, a.UserHomeDir)
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.LoadFile(path)
	if err != nil {
		return nil, "", err
	}
	return cfg, path, nil
}
