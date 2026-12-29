# Save the settings of apps without a package

## Why

An app that a person installed from its maker's site can be in the list of installed software and in no package manager. A save then lists the app, but takes its settings only when the module also names a path of the program. For other modules the save has no settings and says nothing about it.

## What Changes

A capture also counts such an app by its name in the list of installed software (`matches.uninstallDisplayName`). The module's own places are then looked at, as for a package.

Nothing changes for an app with a package, for a selection with `--only`, and for apply, plan and verify. A name can be the start of another program's name. In a capture it decides only whether the module's own places are looked at, so a wrong match saves at most settings that this computer has for the module's app.

## Impact

- Engine: `internal/modules/matcher.go`, `internal/commands/capture.go`
- No new field, flag or code. Saves get settings that were missing before.
