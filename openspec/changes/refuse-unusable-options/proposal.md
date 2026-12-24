## Why

The engine ignores an option that it does not know. A misspelt `--dry-run` therefore runs live, and a misspelt `--sanitize` writes a save that was not sanitised. A command also ignores an option that only another command has: `capture --dry-run` writes a save. `restore --only` restores everything, because `restore` has no such option and nothing says so.

## What Changes

- `apply`, `capture`, `rebuild`, `restore`, `revert` and `export-config` refuse an option that the engine does not know. The error names the option without its value.
- `restore`, `revert` and `export-config` refuse `--only`. `apply`, `rebuild`, `restore`, `revert` and `export-config` refuse `--exclude`. `revert` and `export-config` refuse `--restore-filter`.
- Every command that writes and has no dry run refuses `--dry-run`: `capture`, `import`, `bootstrap`, `backup`, `account` and `schedule`.
- Every command but `plan` refuses `--target`, every command but `plan` and `apply` refuses `--show-left-out`, and every command but `apply` refuses `--expect-manifest-hash`.
- `rollback` and `native` refuse every argument that they do not have, as before. Every other command still ignores an option that it does not know, also `import`, `bootstrap`, `backup`, `account` and `schedule`, which write.
- The six commands still ignore an option of another command that is not named here, for example `capture --prune`.

A script that passes a stray option to one of the six commands, or `--dry-run` to a command without a dry run, now stops with an error before anything changes. The desktop app sends no such option.

## Capabilities

### Modified Capabilities

- `cli-source-of-truth`: six commands that write refuse an unknown option, and a command without a dry run refuses `--dry-run`.

## Impact

- `go-engine/cmd/endstate/main.go`
- `docs/contracts/cli-json-contract.md`
- `readme.md`
