// Package cli implements the acfcr command-line interface.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/dceoy/acfcr/internal/proc"
)

// Version is set at build time with -ldflags "-X github.com/dceoy/acfcr/internal/cli.Version=...".
var Version = "dev"

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1 // runtime error, exhausted rungs, or canceled run
	ExitUsage = 2 // invalid command line, config, or job inputs
)

const usage = `acfcr - deterministic fallback-chain runner for AI agent CLIs

Usage:
  acfcr <command> [flags]

Commands:
  run          Execute the fallback chain for a single job or batch
  validate     Parse and validate a config file (and optional jobs file)
  dump-config  Resolve, validate, and print the effective config JSON
  version      Print the acfcr version
  help         Print this help
`

// App is the CLI application. Fields are injectable for tests.
type App struct {
	Stdout      io.Writer
	Stderr      io.Writer
	Getenv      func(string) string
	UserHomeDir func() (string, error)
	NewExecutor func() proc.Executor
}

// New returns an App bound to the process's stdio and OS environment.
func New() *App {
	return &App{
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Getenv:      os.Getenv,
		UserHomeDir: os.UserHomeDir,
		NewExecutor: func() proc.Executor { return proc.ExecExecutor{} },
	}
}

// Run executes the CLI with args (excluding the program name) and returns
// the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(a.Stderr, usage)
		return ExitUsage
	}
	switch args[0] {
	case "run":
		return a.runCmd(ctx, args[1:])
	case "validate":
		return a.validateCmd(args[1:])
	case "dump-config":
		return a.dumpConfigCmd(args[1:])
	case "version":
		_, _ = fmt.Fprintln(a.Stdout, Version)
		return ExitOK
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(a.Stdout, usage)
		return ExitOK
	default:
		_, _ = fmt.Fprintf(a.Stderr, "acfcr: unknown command %q\n\n%s", args[0], usage)
		return ExitUsage
	}
}
