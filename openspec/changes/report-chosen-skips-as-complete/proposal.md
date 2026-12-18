## Why

A person who leaves settings restore off, or excludes an app in the choices,
asked for that result. Apply still reports `outcome: "partial"` for those
skips, and a following `verify` reports the unrestored settings as drift. A
client then shows an incomplete setup and a failed check for a run that did what
was asked. The desktop app worked around this by rewriting the engine's
outcome. The engine owns the outcome, so the engine fixes it.

## What Changes

- Apply keeps `outcome: "complete"` when the only skips are settings left alone
  because restore is off (`restore_disabled`) or apps excluded in the choices
  (`excluded_by_profile`). Every other skip, a failed item or a partial-making
  warning still gives `partial`. The skipped items stay in the result.
- `verify` takes `--no-restore`. Portable settings then report `skipped` with
  reason `restore_disabled` and no drift. `rebuild --no-restore` passes it to
  its own verify. Without the flag, verify behaves as before.

## Impact

CLI flag and outcome semantics, so `docs/contracts/cli-json-contract.md`,
`readme.md` usage text and the endstate-gui contract copy change together.
