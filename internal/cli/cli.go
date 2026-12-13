// Package cli implements the agfbc command-line interface.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
)

// Version is set at build time with -ldflags "-X github.com/dceoy/agfbc/internal/cli.Version=...".
var Version = "dev"

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1 // runtime or unexpected error
	ExitUsage = 2 // invalid command line or arguments
)

const usage = `agfbc - deterministic fallback-chain runner for AI agent CLIs

Usage:
  agfbc <command> [flags]

Commands:
  version   Print the agfbc version
  help      Print this help
`

// App is the CLI application. Fields are injectable for tests.
type App struct {
	Stdout io.Writer
	Stderr io.Writer
}

// New returns an App bound to the process's stdio.
func New() *App {
	return &App{Stdout: os.Stdout, Stderr: os.Stderr}
}

// Run executes the CLI with args (excluding the program name) and returns
// the process exit code.
func (a *App) Run(_ context.Context, args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(a.Stderr, usage)
		return ExitUsage
	}
	switch args[0] {
	case "version":
		_, _ = fmt.Fprintln(a.Stdout, Version)
		return ExitOK
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(a.Stdout, usage)
		return ExitOK
	default:
		_, _ = fmt.Fprintf(a.Stderr, "agfbc: unknown command %q\n\n%s", args[0], usage)
		return ExitUsage
	}
}
