## Why

After "Save this computer", and when the app lists the apps of this computer, a person sees nothing of the own computer until every package manager has answered. Windows knows the names of most programs at once: its uninstall list is in the registry.

## What Changes

- On Windows, `capture` and `scan` name the programs of the uninstall list as events while they wait and while the package managers work, then their icons.
- The icons that it read then are the ones of the answer and of the save, so nothing is read twice.
- The rows of `apply --dry-run` have the maker and the icon that the save holds, as those of `plan` have, or else those that this computer gives.
- `apply --dry-run` has `networkPaths`, and with `--show-left-out` the warning about secrets that nothing places. So a client that opens a save looks once and not twice, and `features.previewNetworkPaths` tells it so.
- `updates` sends the updates of each package manager as an event as soon as that manager answers, and names those that still look. So a slow package manager keeps no other list from the person.
- `plan`, `apply` and `verify` say of a program without a package that it is here, when the uninstall list of this Windows computer has it. So a save opened on its own computer does not call its programs missing.

## Out of scope

- Early events of `plan` and `apply --dry-run`: `profile inspect` already gives the names, makers and icons of a save without a question to a package manager.
- Apps of the Store, and Linux and macOS.

## Capabilities

### New Capabilities

- `early-programs`: what a run tells before the package managers have answered.
- `saved-app-look`: the preview of a setup shows the looks too.
- `setup-preview`: one preview says what `plan` says about a run.
- `available-updates`: the updates of one package manager do not wait for another one.
- `program-on-this-computer`: a program that no package manager can place is present when the uninstall list proves it.

## Impact

- `apply --dry-run`: two optional fields in its rows, and the optional list `networkPaths`.
- `capabilities`: `features.previewNetworkPaths`.
- The event stream: a new optional event type `installed-app`. A client that does not know it ignores it.
- `updates`: a new optional event type `updates`, after a `phase` event. The answer stays as it is.
- `plan`, `apply`, `verify`: such a program has a `present` or `pass` row under driver `catalog`, where it was `skipped`.
- The desktop app needs a change of its own to show these programs.
