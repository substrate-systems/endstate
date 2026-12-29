# Save the settings of apps without a package

## Why

On Windows, an app that a person installed from its maker's site can be in the list of installed software and in no package manager. A save lists such an app, but it does not have all of its settings:

- The files of its module come only when the module also names a path of the program. Most modules do not, and then the save lacks the files and says nothing about it.
- Its preferences (`portableSettings`) are never read. For these the save gives the warning `app_identity_unavailable`, because a name is no proof of the app.

The people who need Endstate most install apps this way, and they do not know which package an app has.

## What Changes

An installed app without a package counts by its name in the list of installed software (`matches.uninstallDisplayName`). A capture on Windows then takes the files and the preferences of its module as for a package. Apply writes the preferences back when such an app is installed.

This replaces the earlier decision that a name is no proof, for this one use. A name decides only whether the module's own places are read, and never what is installed or removed. The contract and the cross-system spec change with it.

- **What stays as it is:** an app with a package goes by the package. A name attaches no module to a selection with `--only`. The rule for which app the saved settings belong to does not change.
- **An app that is gone** does not count. A save that is updated keeps the settings that it had, and not what the app left on the computer.
- **`app_identity_unavailable`** stays for an entry that the save has no row for, for example one that names no maker.

## Risks

- **A wrong match.** The start of a name can fit another program: "Dolphin Anty" fits the module of the Dolphin emulator. The save can then hold what the emulator left on this computer, and show it with the other program. It holds nothing outside the places of the module.
- **Logins.** The module's own rules hold as for a package: its `secrets.files` and `secrets.registry` stay out. A file that is saved whole can hold a login that the person typed into it, such as the address of a proxy in the `settings.json` of an editor. `docs/what-a-save-holds.md` names these files, and the save itself does not warn. This is the same for an app with a package, and more people now have such files in a save.

## Not in this change

- Modules that find their app with a `package` detector (`moduleSchemaVersion` 2) still need the package, for example ownCloud. The save says nothing about it.
- `--only` with an app without a package brings no settings, and the save says nothing about it.
- A warning when a file that is saved whole holds a login.

## Impact

- Engine: `internal/modules/matcher.go`, `internal/portable/place.go`, `internal/portable/settings.go`, `internal/commands/capture.go`
- No new field, flag or code. Saves get settings that were missing before.
