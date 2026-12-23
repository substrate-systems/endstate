## Why

The engine ignores an option that it does not know. A misspelt `--dry-run` therefore runs live, and a misspelt `--sanitize` writes a save that was not sanitised. `restore --only` restores everything, because `restore` has no such option and nothing says so.

## What Changes

- `apply`, `capture`, `rebuild`, `restore` and `revert` refuse an option that the engine does not know. The error names the option without its value.
- `restore` and `revert` refuse `--only`. `apply`, `rebuild`, `restore` and `revert` refuse `--exclude`. `revert` refuses `--restore-filter`.
- Commands that only read go on as before.

A script that passes a stray option to one of the five commands now stops with an error before anything changes. The desktop app sends no such option.

## Capabilities

### Modified Capabilities

- `cli-source-of-truth`: a command that writes does not ignore an option.

## Impact

- `go-engine/cmd/endstate/main.go`
- `docs/contracts/cli-json-contract.md`
