# AGENTS.md

Guidance for coding agents working on this repository.

## Layout

- `internal/cli/` – the `agfbc` CLI.
- `main.go` – entry point.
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
