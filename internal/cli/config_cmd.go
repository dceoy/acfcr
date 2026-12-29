package cli

import (
	"encoding/json"
	"fmt"

	"github.com/dceoy/eclair/internal/config"
)

func (a *App) validateCmd(args []string) int {
	fs := a.newFlagSet("validate")
	var configPath, jobsFile string
	fs.StringVar(&configPath, "config", "", "path to chain config JSON")
	fs.StringVar(&jobsFile, "jobs-file", "", "optional path to batch jobs JSON")

	if code, ok := a.parseFlags(fs, args); !ok {
		return code
	}

	_, resolvedConfigPath, err := a.loadConfig(configPath)
	if err != nil {
		return a.fail("validate", ExitUsage, err)
	}

	if jobsFile != "" {
		jobs, err := config.LoadJobsFile(jobsFile)
		if err != nil {
			return a.fail("validate", ExitUsage, err)
		}
		if err := config.ValidateJobs(jobs); err != nil {
			return a.fail("validate", ExitUsage, err)
		}
		if err := validatePathOverlaps(jobs, "", []string{resolvedConfigPath, jobsFile}); err != nil {
			return a.fail("validate", ExitUsage, err)
		}
	}
	return ExitOK
}

func (a *App) dumpConfigCmd(args []string) int {
	fs := a.newFlagSet("dump-config")
	var configPath string
	fs.StringVar(&configPath, "config", "", "path to chain config JSON")

	if code, ok := a.parseFlags(fs, args); !ok {
		return code
	}

	cfg, _, err := a.loadConfig(configPath)
	if err != nil {
		return a.fail("dump-config", ExitUsage, err)
	}

	enc := json.NewEncoder(a.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cfg); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "eclair dump-config: write stdout: %v\n", err)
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
	return cfg, path, err
}
