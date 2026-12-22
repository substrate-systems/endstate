## Why

A person decides from `plan` and from the preview what a setup may change. Both have to
name everything that the setup can change, and a filter has to limit all of it.

## What Changes

- `plan`, `apply`, `restore` and `rebuild` return `restoreEntries`: one row for each
  thing that a setup can write, with what it does, where, and for which module.
- `--restore-filter` limits everything that a restore writes. The word `_manifest`
  selects what belongs to no module, the Home Manager configuration included.
- With a filter, an entry counts for a module only when this engine's catalogue gives
  that module the same target on this system.
- Package rows always hold the reference and the requested version, and `otherSource`
  when the package does not come from the standard collection of its driver.
- The Nix package check evaluates purely.
- A manifest cannot include a file from a network share that it does not lie on.
- `capabilities` gives the word in `features.restoreFilter`.

Without a filter a restore writes the same as before, also for older saves.

**Changed on purpose:** a command with a filter no longer runs entries without a module.
Add `_manifest` to the filter to keep them.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `restore-filter`: the filter limits every write; results list every write.
- `multi-driver-package-management`: rows name another package source.
- `nix-package-backend`: the package check is pure.
- `nix-home-manager-config`: the filter governs the configuration stage.

## Impact

- `go-engine/internal/commands`, `planner`, `realizer/nix`, `releaseinputs`, `modules`,
  `manifest`, and `cmd/endstate`.
- Contracts cli-json, event, gui-integration and restore-safety; `readme.md`.
- endstate-gui reads the new fields. All are additive; the schema stays 1.0.
- `undo-every-restore` copies what a restore replaces. This change relies on it.
