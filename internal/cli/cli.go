// Package cli implements the eclair command-line interface.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/dceoy/eclair/internal/proc"
)

// Version is set at build time with -ldflags "-X github.com/dceoy/eclair/internal/cli.Version=...".
var Version = "dev"

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1 // runtime error, exhausted rungs, or canceled run
	ExitUsage = 2 // invalid command line, config, or job inputs
)

const usage = `eclair - deterministic fallback-chain runner for AI agent CLIs

Usage:
  eclair <command> [flags]

Commands:
  run          Execute the fallback chain for a single job or batch
  validate     Parse and validate a config file (and optional jobs file)
  dump-config  Resolve, validate, and print the effective config JSON
  version      Print the eclair version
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
		_, _ = fmt.Fprintf(a.Stderr, "eclair: unknown command %q\n\n%s", args[0], usage)
		return ExitUsage
	}
}

func (a *App) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	return fs
}

// parseFlags parses args into fs and rejects positional arguments. When the
// command must stop (help, bad flags, positional arguments) it returns
// ok=false and the exit code to return.
func (a *App) parseFlags(fs *flag.FlagSet, args []string) (code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK, false
		}
		return ExitUsage, false
	}
	if fs.NArg() > 0 {
		return a.fail(fs.Name(), ExitUsage, fmt.Errorf("unexpected positional arguments: %v", fs.Args())), false
	}
	return ExitOK, true
}

// fail prints err prefixed with the subcommand name and returns code.
func (a *App) fail(cmd string, code int, err error) int {
	_, _ = fmt.Fprintf(a.Stderr, "eclair %s: %v\n", cmd, err)
	return code
}
