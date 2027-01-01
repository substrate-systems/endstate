## Why

After "Save this computer", and when the app lists the apps of this computer, a person sees nothing of the own computer until every package manager has answered. Windows knows the names of most programs at once: its uninstall list is in the registry.

## What Changes

- On Windows, `capture` and `scan` name the programs of the uninstall list as events while they wait and while the package managers work, then their icons.
- The icons that it read then are the ones of the answer and of the save, so nothing is read twice.
- The rows of `apply --dry-run` have the maker and the icon that the save holds, as those of `plan` have, or else those that this computer gives.
- `apply --dry-run` has `networkPaths`, and with `--show-left-out` the warning about secrets that nothing places. So a client that opens a save looks once and not twice, and `features.previewNetworkPaths` tells it so.
- `updates` sends the updates of each package manager as an event as soon as that manager answers, and names those that still look. So a slow package manager keeps no other list from the person.
- `plan`, `apply` and `verify` say of a program without a package that it is here, when the uninstall list of this Windows computer has it. So a save opened on its own computer does not call its programs missing. The app of a module is also here with the entry of another installer: the change `save-settings-of-apps-without-a-package` gives its settings back there.
- More apps have an icon: on Windows also from Windows Installer, the start menu, the folder of the program and the package of a Store app, on Linux also from desktop entries and the lists of apps on the computer. So a replacement has one before it is installed.
- `capture` asks Winget once for the apps of both its sources. When that answer has no app of the Store, it asks once more for the Store alone, because a person can mark a source as one that Winget searches only when it is named.
- `capture` works on a Mac that has Homebrew and no trace of Nix. A Nix that left a trace and cannot start stays an error, so no save lacks its packages unnoticed. The capture writes no empty save when Homebrew has nothing and there is no other app either.
- The questions to Homebrew that only read run side by side.
- A row says when it is a tool, a library, a runtime or a driver and no app that a person opens.
- `scan` gives way when another command wants the package managers, as `updates` does.
- A row says in one line what the app is, and whose words these are. The lines come with Endstate or are on the computer already.

## Out of scope

- Early events of `plan` and `apply --dry-run`: `profile inspect` already gives the names, makers and icons of a save without a question to a package manager.
- Early `installed-app` events of apps of the Store, and on Linux and macOS. Their rows come with the answer.
- Icons on macOS.

## Capabilities

### New Capabilities

- `early-programs`: what a run tells before the package managers have answered.
- `saved-app-look`: the preview of a setup shows the looks too.
- `setup-preview`: one preview says what `plan` says about a run.
- `available-updates`: the updates of one package manager do not wait for another one.
- `program-on-this-computer`: a program that no package manager can place is present when the uninstall list proves it.
- `icon-places`: where the engine looks for an icon.
- `store-apps-in-one-question`: a save finds the apps of the Store also when Winget leaves that source out of a question for both.
- `mac-without-nix`: a Mac without a trace of Nix can save its Homebrew packages.
- `app-kind`: a row says when it is a tool and no app.
- `scan-gives-way`: a scan does not hold up a save or a setup.
- `app-descriptions`: a row says in one line what the app is.

### Modified Capabilities

- `nix-package-backend`: a default capture goes on without a Nix that is not there.

## Impact

- `apply --dry-run`: two optional fields in its rows, and the optional list `networkPaths`.
- `capabilities`: `features.previewNetworkPaths`.
- The event stream: a new optional event type `installed-app`. A client that does not know it ignores it.
- `updates`: a new optional event type `updates`, after a `phase` event. The answer stays as it is.
- `plan`, `apply`, `verify`: such a program has a `present` or `pass` row under driver `catalog`, where it was `skipped`.
- `plan`, `apply --dry-run`: an optional field `icon` in `mapping.suggestions[]`, and icons in Linux rows whose save holds none.
- The desktop app needs a change of its own to show these programs.
