## Why

After "Save this computer", and when the app lists the apps of this computer, a person sees nothing of the own computer until every package manager has answered. Windows knows the names of most programs at once: its uninstall list is in the registry.

## What Changes

- On Windows, `capture` and `scan` name the programs of the uninstall list as events while they wait and while the package managers work, then their icons.
- The icons that it read then are the ones of the answer and of the save, so nothing is read twice.

## Out of scope

- Early events of `plan` and `apply --dry-run`: `profile inspect` already gives the names, makers and icons of a save without a question to a package manager.
- Apps of the Store, and Linux and macOS.

## Capabilities

### New Capabilities

- `early-programs`: what a run tells before the package managers have answered.

## Impact

- The event stream: a new optional event type `installed-app`. A client that does not know it ignores it.
- The desktop app needs a change of its own to show these programs.
