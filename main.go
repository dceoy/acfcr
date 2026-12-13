// Command afbc is a deterministic fallback-chain runner for AI agent CLIs.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/dceoy/afbc/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.New().Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
