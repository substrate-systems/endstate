## Why

Endstate shows which apps can be updated and what changed since a save. It can do nothing about either.

- **Updating** means going back to each package manager. A person with Winget and Chocolatey uses two of them.
- **The save gets old.** After an update, or a new app, it no longer describes the computer until somebody saves again.
- **A second save by hand is all or nothing.** `capture --update` reads all settings again. It loses the saved settings of an app that is gone, and nothing brings back the save from before.

## What Changes

- A new command `install-updates` installs the updates that the person saw, for one app, several or all. A dry run says exactly what a run will do, which apps need permission, and how often the system asks.
- After it, the new versions are in the save. The rest of the save stays as it was.
- The engine keeps its own copy of the last save by hand, in a folder that only the person can read. A new command `saves` puts changes into it, lists the history, takes back the newest change, and goes back to an earlier save by hand.
- The daily run can save new versions, and on Linux also new apps. For that it reads only local lists. On Windows a new app from the uninstall list goes into the save when Manage opens, because only Winget can say what the entry is. Settings are saved only by hand.
- A switch for it, "Save what changed", through `schedule set`.

People who already use the daily run with automatic upload keep it exactly as it is.

## Out of scope

- Updates through Homebrew and the Microsoft Store. Nix apps have no update of their own: a new Endstate brings it.
- Settings in automatic saves, and a kept save on macOS.
- Uploading automatic saves, answers for one app, putting an app back, removing one, and taking back one change that is not the newest.
- The screens. The desktop repository has its own change.

## Capabilities

### New Capabilities

- `install-updates`: installing the updates that a person saw.
- `kept-saves`: the engine's own copy of the save, automatic saves, history and undo.

### Modified Capabilities

- `scheduled-drift-check`: the switch, and a daily run that needs no package manager.

## Impact

- **Needs:** `show-changes-since-a-save`, for `scan`, `updates` and the lock.
- **Replaces a part of `let-changes-wait-for-an-answer`:** its copy of the save, its five automatic saves and its rule for a new one. Its backup in Endstate Cloud stays and comes later.
- **Contracts:** `cli-json-contract.md`, `event-contract.md`, `profile-contract.md`, `gui-integration-contract.md`. The desktop repository copies them.
- [answers.md](answers.md) has the JSON, and `samples/` a full example of each case.
