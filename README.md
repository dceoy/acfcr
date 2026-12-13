# acfcr

Deterministic fallback-chain runner for AI agent CLIs.

`acfcr` (Agent CLI Fallback Chain Runner) runs user-configured AI agent CLIs in a fixed
order across one or more jobs until each job produces a mechanically valid
output. Success and failure are decided purely mechanically — exit code, output
file presence, JSON validity, required top-level keys, and timeout with
adoption of a valid output file — so the calling agent or script never spends
tokens sequencing rungs. Prompt and output contents are never printed or
logged; results carry only mechanical metadata.

## Build

```sh
make build   # writes bin/acfcr
./bin/acfcr version
```

## Usage

```text
acfcr <command> [flags]
```

### Subcommands

- `run` — execute the fallback chain for a single job (`--prompt-file` + `--out-file`) or a batch (`--jobs-file`).
- `validate` — parse and validate a chain config file (and optional `--jobs-file`) without running any rungs.
- `dump-config` — resolve, validate, and print the effective normalized config JSON to stdout.
- `version` — print the `acfcr` version.
- `help` — print top-level usage.

### Examples

```sh
# Validate configuration and a batch jobs file
acfcr validate --config ~/.config/acfcr/config.json --jobs-file jobs.json

# Run a single job requiring top-level keys "plan" and "steps"
acfcr run \
  --prompt-file prompt.txt \
  --out-file out.json \
  --required-keys plan,steps \
  --result-file result.json

# Run a batch of jobs in rung-major parallel mode with bounded concurrency
acfcr run --jobs-file jobs.json --max-concurrency 4 --timeout 10m
```

## Configuration

`acfcr` ships with no baked-in rung defaults. Config discovery follows:

1. `--config <path>`
2. `ACFCR_CONFIG` environment variable
3. `$XDG_CONFIG_HOME/acfcr/config.json` (falling back to `~/.config/acfcr/config.json`)

See [examples/config.example.json](examples/config.example.json) for a generic
starting template. Config files are decoded strictly (`version: 1`, unknown
fields rejected).

Supported placeholders in rung `argv` (substituted in a single pass, with no
shell or `~` expansion):

- `{prompt}` — augmented prompt text
- `{prompt_file}` — path to a temporary `0600` augmented prompt file
- `{out_file}` — resolved absolute path to the job's output file
- `{session_id}` — deterministic per-job session ID (`acfcr-<run_id>-<job_index>`)

Setting `"stdin": "prompt"` on a rung passes the temporary augmented prompt
file directly on stdin, avoiding OS `ARG_MAX`/`E2BIG` limits on large prompts.

## Result JSON & Exit Codes

`acfcr run` emits a single compact JSON line to stdout (and optionally writes
it atomically to `--result-file` with `0600` permissions) containing `ok`,
`run_id`, and per-job `out_file`, `chosen_rung`, and `attempts` (`rung`,
`exit_code`, optional `signal`, `duration_ms`, optional `stderr_bytes`,
`reason`, and `via` on successes).

| Exit Code | Meaning                                                                              |
| --------- | ------------------------------------------------------------------------------------ |
| `0`       | Command succeeded (`run`: all jobs succeeded).                                       |
| `1`       | `run`: one or more jobs exhausted all rungs, run was canceled, or runtime I/O error. |
| `2`       | Invalid flags/arguments, missing/invalid config, or invalid job inputs.              |

## License

[AGPL-3.0](LICENSE)
