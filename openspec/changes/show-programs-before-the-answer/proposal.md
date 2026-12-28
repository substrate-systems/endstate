## Why

After "Save this computer", and when the app lists the apps of this computer, a person sees nothing of the own computer until every package manager has answered. Windows knows the names of most programs at once: its uninstall list is in the registry.

## What Changes

- On Windows, `capture` and `scan` name the programs of the uninstall list as events while they wait and while the package managers work, then their icons.
- The icons that it read then are the ones of the answer and of the save, so nothing is read twice.
- The rows of `apply --dry-run` have the maker and the icon that the save holds, as those of `plan` have, or else those that this computer gives.

## Out of scope

- Early events of `plan` and `apply --dry-run`: `profile inspect` already gives the names, makers and icons of a save without a question to a package manager.
- Apps of the Store, and Linux and macOS.

## Capabilities

### New Capabilities

- `early-programs`: what a run tells before the package managers have answered.
- `saved-app-look`: the preview of a setup shows the looks too.

## Impact

- `apply --dry-run`: two optional fields in its rows.
- The event stream: a new optional event type `installed-app`. A client that does not know it ignores it.
- The desktop app needs a change of its own to show these programs.
