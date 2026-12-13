# agfbc

Deterministic fallback-chain runner for AI agent CLIs.

`agfbc` (agent fallback chain) runs user-configured AI agent CLIs in a fixed
order across one or more jobs until each job produces a mechanically valid
output. Success and failure are decided purely mechanically — exit code, output
file presence, JSON validity, required top-level keys, and timeout with
adoption of a valid output file — so the calling agent or script never spends
tokens sequencing rungs. Prompt and output contents are never printed or
logged; results carry only mechanical metadata.

## Build

```sh
make build   # writes bin/agfbc
./bin/agfbc version
```

## Usage

```text
agfbc <command> [flags]
```

### Subcommands

- `run` — execute the fallback chain for a single job (`--prompt-file` + `--out-file`) or a batch (`--jobs-file`).
- `validate` — parse and validate a chain config file (and optional `--jobs-file`) without running any rungs.
- `dump-config` — resolve, validate, and print the effective normalized config JSON to stdout.
- `version` — print the `agfbc` version.
- `help` — print top-level usage.

### Examples

```sh
# Validate configuration and a batch jobs file
agfbc validate --config ~/.config/agfbc/config.json --jobs-file jobs.json

# Run a single job requiring top-level keys "plan" and "steps"
agfbc run \
  --prompt-file prompt.txt \
  --out-file out.json \
  --required-keys plan,steps \
  --result-file result.json

# Run a batch of jobs in rung-major parallel mode with bounded concurrency
agfbc run --jobs-file jobs.json --max-concurrency 4 --timeout 10m
```

## Configuration

`agfbc` ships with no baked-in rung defaults. Config discovery follows:

1. `--config <path>`
2. `AGFBC_CONFIG` environment variable
3. `$XDG_CONFIG_HOME/agfbc/config.json` (falling back to `~/.config/agfbc/config.json`)

See [examples/config.example.json](examples/config.example.json) for a generic
starting template. Config files are decoded strictly (`version: 1`, unknown
fields rejected).

Supported placeholders in rung `argv` (substituted in a single pass, with no
shell or `~` expansion):

- `{prompt}` — augmented prompt text
- `{prompt_file}` — path to a temporary `0600` augmented prompt file
- `{out_file}` — resolved absolute path to the job's output file
- `{session_id}` — deterministic per-job session ID (`agfbc-<run_id>-<job_index>`)

Setting `"stdin": "prompt"` on a rung passes the temporary augmented prompt
file directly on stdin, avoiding OS `ARG_MAX`/`E2BIG` limits on large prompts.

## Result JSON & Exit Codes

`agfbc run` emits a single compact JSON line to stdout (and optionally writes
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
