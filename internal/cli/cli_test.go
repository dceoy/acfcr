package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "version", args: []string{"version"}, wantCode: ExitOK, wantStdout: Version + "\n"},
		{name: "help", args: []string{"help"}, wantCode: ExitOK, wantStdout: usage},
		{name: "short help", args: []string{"-h"}, wantCode: ExitOK, wantStdout: usage},
		{name: "long help", args: []string{"--help"}, wantCode: ExitOK, wantStdout: usage},
		{name: "no args", args: nil, wantCode: ExitUsage, wantStderr: usage},
		{
			name:       "unknown command",
			args:       []string{"bogus"},
			wantCode:   ExitUsage,
			wantStderr: "agfbc: unknown command \"bogus\"\n\n" + usage,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := &App{Stdout: &stdout, Stderr: &stderr}
			if code := app.Run(context.Background(), tt.args); code != tt.wantCode {
				t.Errorf("Run(%v) exit code = %d, want %d", tt.args, code, tt.wantCode)
			}
			if stdout.String() != tt.wantStdout {
				t.Errorf("Run(%v) stdout = %q, want %q", tt.args, stdout.String(), tt.wantStdout)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("Run(%v) stderr = %q, want %q", tt.args, stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestNew(t *testing.T) {
	app := New()
	if app.Stdout == nil || app.Stderr == nil {
		t.Fatal("New() returned an App with nil stdio")
	}
	if !strings.HasPrefix(usage, "agfbc - ") {
		t.Errorf("usage = %q, want agfbc banner", usage)
	}
}
