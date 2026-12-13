# AGENTS.md

Guidance for coding agents working on this repository.

## Layout

- `main.go` – entry point (signal wiring + `os.Exit`; sole coverage exclusion).
- `examples/config.example.json` – generic example config (placeholder commands only).
- `internal/config/` – chain config & jobs-file schema, discovery, strict parsing, validation.
- `internal/validate/` – output file validation (`json`/`text`/required keys) & stdout recovery.
- `internal/proc/` – process-group subprocess execution, timeout, `SIGTERM`->`SIGKILL`, bounded capture.
- `internal/runner/` – prompt augmentation, rung-major parallel fan-out, result types.
- `internal/cli/` – the `agfbc` CLI subcommands (`run`, `validate`, `dump-config`, `version`, `help`).
- `.agents/skills/` – agent skills (`local-qa`); `.claude/skills` is a symlink to it.
- `.github/workflows/` – CI built on the shared `dceoy/gha-for-devops` reusable workflows.

## Rules

- Do not add third-party dependencies.
- Never print or log prompt or output contents; results carry only mechanical metadata (chosen rung, attempts, exit codes, durations).
- Success and failure of a rung are decided mechanically (exit code, output file presence, JSON validity, required keys, timeout with adoption) — never by asking a model.
- Prefer table-driven tests with stub commands; no test may invoke a real agent CLI.

## Checks

```sh
make check   # Go: fmt, vet, golangci-lint, gosec, race tests, govulncheck
make qa      # everything, incl. Markdown and GitHub Actions linting (local-qa skill)
```
