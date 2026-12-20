## Why

A person who leaves settings restore off, or excludes an app in the choices,
asked for that result. Apply still reported `outcome: "partial"` for those
skips, and a following `verify` reported the unrestored settings as drift. A
client then showed an incomplete setup and a failed check for a run that did
what was asked. The desktop app worked around this by rewriting the engine's
outcome. The engine owns the outcome, so the engine fixes it.

The PATH note is not a skip, yet it also made a finished run partial. On a
fresh Linux account, an apply installed one package, failed none and reported
`partial` because its only warning was `user_bin_not_on_path`. The engine checks
its own process PATH, and a run started from the desktop can inherit a session
PATH that lacks `~/.local/bin` even when the person's shell has it. The note
tells the person what to do; it does not mean the run fell short.

## What Changes

- Apply keeps `outcome: "complete"` when the only skips are choices: a setting
  with a pending change left alone because restore is off (`restore_disabled`),
  and an app, an app's settings or a source package excluded in the choices
  (`excluded_by_profile`). A skipped source package now appears as a skipped
  row, with its source ID, instead of a `source_inventory_unmapped` warning.
- Every other skip still gives `partial`: a setting that needs a choice
  (`choose_playback_device`, `choose_in_system_settings`), an unreadable setting,
  an unsupported app, and the warnings `config_not_carried`,
  `source_inventory_unmapped`, `profile_path_unavailable` and
  `profile_path_conflict`. The advisory warning `user_bin_not_on_path` stays in
  `warnings` and leaves a run that installed everything `complete`.
- `verify --no-restore` mirrors an apply that left restore off. A setting that
  differs reports `skipped` with reason `restore_disabled` and a matching one
  still passes. Captured configuration and the Home Manager check report
  `skipped` with reason `restore_not_enabled`, the reason apply gives the same
  sets, and are not checked.
- `verify --restore-filter <expr>` limits the check to the modules a run
  restored, as `apply --restore-filter` does.
- A skip that comes from two conflicting choices for one app is not reported as
  the person's exclusion.

## Limits

A client that verifies without these flags, such as a start-up check, sees the
whole profile and reports settings that were never restored as drift.

## Impact

CLI flags and outcome semantics, so `docs/contracts/cli-json-contract.md`,
`readme.md` and the endstate-gui contract copy change together.
