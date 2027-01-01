## Why

On a Mac, Endstate saves the apps, sets a computer up from a save and takes that back. Three things that Windows and Linux have are missing:

- **No history.** The engine keeps no save there, so the app has no list of changes, no `Undo` for one of them and no `Save them`.
- **No updates.** `updates` names them, and the person has to install each one in a terminal.
- **No daily save.** The save gets old until the person saves again.

## What Changes

- `saves` works on macOS as it does elsewhere, and `commands.saves` says so. A new app in the folders of apps goes into the save by itself, as a new package does.
- `install-updates` installs updates through Homebrew. It starts one for a cask only when it knows each step that Homebrew takes there. Otherwise the row says that the person has to do it by hand. It skips an app that it sees open with `app_open`, and looks once more after the download. When it cannot tell, it says to close the app first.
- `updates` lets Homebrew update itself and its lists first, as Homebrew does for anybody in a terminal. Otherwise a person who never uses one would never see an update.
- When macOS does not let Endstate change an app, the row says so and names the place in the system settings.
- `schedule` registers a daily run with `launchd`.

## Out of scope

- The password of the Mac, which apps with an installer package need, such as Zoom. Their update does not start and says `needs_administrator`, and their setup fails as it does today. A change of its own will bring a window for it.
- Updates of apps from the App Store or from a website. Many of them update themselves, and Endstate does not say which do not.
- Signing the app. Until then, macOS warns at the first start.

## Impact

- **Contracts:** `cli-json-contract.md`. The desktop repository copies it.
- **Desktop app:** its pages follow `commands.saves`, `commands.install-updates` and `features.schedule`. They need a sentence for each new reason.
