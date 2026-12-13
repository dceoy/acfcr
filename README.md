# agfbc

Deterministic fallback-chain runner for AI agent CLIs.

`agfbc` (agent fallback chain) runs agent CLIs in a fixed order until one
produces a valid result. Success and failure are decided mechanically —
exit code, output file presence, JSON validity, required keys, and timeout
with adoption of a valid output file — so the calling agent or script never
spends tokens sequencing rungs. Prompt and output contents are never
printed; the result is a compact JSON summary of the chosen rung and each
attempt.

> Status: scaffold only. The chain runner itself is not implemented yet.

## Build

```sh
make build   # writes bin/agfbc
./bin/agfbc version
```

## License

[AGPL-3.0](LICENSE)
