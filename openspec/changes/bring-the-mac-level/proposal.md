## Why

On a Mac, Endstate saves the apps, sets a computer up from a save and takes that back. Four things that Windows and Linux have are missing:

- **No history.** The engine keeps no save there, so the app has no list of changes, no `Undo` for one of them and no `Save them`.
- **No updates.** `updates` names them, and the person has to install each one in a terminal.
- **No daily save.** The save gets old until the person saves again.
- **Apps with an installer fail.** Homebrew runs the installer package of an app such as Zoom with `sudo`, and `sudo` asks for the password in a terminal. The app has none, so the app is not installed, and the row says only that Homebrew failed.

## What Changes

- `saves` works on macOS as it does elsewhere, and `commands.saves` says so. A new app in the folders of apps goes into the save by itself, as a new package does.
- `install-updates` installs updates through Homebrew. It never ends an open app: that app is skipped with `app_open`, as on Windows.
- `updates` lets Homebrew fetch its list of packages first. Otherwise a person who never uses a terminal would never see an update.
- `schedule` registers a daily run with `launchd`.
- When Homebrew needs the password of the person and Endstate has no terminal, a window asks for it. The password goes from that window to `sudo`. Endstate never has it.

## Out of scope

- One password for a whole setup. `sudo` remembers the answer for one program, and Homebrew is a new one for each app. So the window comes once for each app that needs it, as on Windows.
- Updates of apps from the App Store or from a website. macOS and the apps do that themselves.
- Signing the app. Until then, macOS warns at the first start.

## Impact

- **Contracts:** `cli-json-contract.md`, `event-contract.md`, `gui-integration-contract.md`. The desktop repository copies them.
- **Desktop app:** its pages follow `commands.saves`, `commands.install-updates` and `features.schedule`. They need no change to appear.
