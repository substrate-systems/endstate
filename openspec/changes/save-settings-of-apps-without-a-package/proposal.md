# Save the settings of apps without a package

## Why

On Windows, an app that a person installed from its maker's site can be in the list of installed software and in no package manager. A save lists such an app, but it does not have all of its settings:

- The files of its module come only when the module also names a path of the program. About half of the modules do not, and then the save lacks the files and says nothing about it.
- Its preferences (`portableSettings`) are never read. For these the save gives the warning `app_identity_unavailable`, because a name is no proof of the app.

The people who need Endstate most install apps this way, and they do not know which package an app has.

## What Changes

An installed app without a package counts by its name in the list of installed software (`matches.uninstallDisplayName`). A capture on Windows then takes the files and the preferences of its module as for a package. Plan, apply and verify treat the preferences as those of a package when the app is on the computer. It is there when the list of installed software has it, also from another installer, or when a package manager has a package that the module names. Without the app, each preference waits with the reason `setting_owner_unavailable`, and the files come as before.

This replaces the earlier decision that a name is no proof, for this one use. A name decides whether the module's own places are read, and whether a preference is written to its own place there. It never decides what is installed or removed. The contract and the cross-system spec change with it. So does the requirement "A program without a package is present when the uninstall list proves it" of the change `show-programs-before-the-answer`: an entry with the same name and another key was another program there, and for the app of a module it is now the app.

- **One program has the settings of a module**, for its files and its preferences: a package that the module names, else a program with all of a name of the module or another channel of that package, else the one with the fewest more words. A package that the module names and a program with all of a name are the app itself, whatever their key or their source is. A channel with more words in its name, and an entry whose publisher the catalogue does not have for the app, can be another program. The last is only a program with a similar name. The order of the entries never decides. A key of a game store or of a web page in a browser rules an entry out. A publisher that the catalogue does not have for the app puts it last, because a maker can get a new name.
- **An update** asks which program has the settings of the module on this computer now:
  - The app itself, or the uninstall entry that the app has in the save, also beside other programs that fit: its files and its preferences are read, and it has them in the save, also when another program or another package had them there.
  - Only what can be another program or has a similar name, and the save has the app itself: the files and the preferences stay as they were. A warning says so, and that a new save takes those of the other program.
  - The save does not have the app itself either: the settings are read. Those of what can be another program stay when only a program with a similar name is here.
  - No program: the preferences stay as they were. Files that the run still finds are read, and the others stay.
- **What stays as it is:** an app whose package a module names goes by that package.
- **A selection with `--only`** takes the settings of such an app when its name is all of a name that the module expects. When only the start fits, the name can be that of another program, so the save has no settings of it and the warning `app_identity_unavailable` says how to add them. `--share` takes nothing by a name and says so too.
- **An exclusion** leaves a preference in the save when the app that stays is the app itself or a channel of it too.
- **`app_identity_unavailable`** stays for an app that the save has no row for, for example one whose entry names no maker, or one that arrived since the save and that can belong to a package without details (`inventory_union_skipped`). The save then reads no preference of it and keeps the values that it had.

## Risks

- **A wrong match.** The start of a name can fit another program: "Dolphin Anty" fits the module of the Dolphin emulator. When the emulator is not there, a new save can hold what it left on this computer, and show it with the other program. It holds nothing outside the places of the module. A restore writes them only to the same places, and a package of the emulator does not count as the other program.
- **Logins.** The module's own rules hold as for a package: its `secrets.files` and `secrets.registry` stay out. A file that is saved whole can hold a login that the person typed into it, such as the address of a proxy in the `settings.json` of an editor. `docs/what-a-save-holds.md` names these files, and the save itself does not warn. This is the same for an app with a package, and more people now have such files in a save.

## Not in this change

- Modules that find their app with a `package` detector (`moduleSchemaVersion` 2) still need the package, for example ownCloud. The save says nothing about it.
- An entry without a maker whose module has files and no preferences. The save has no row for it and does not name it.
- A question to the person whether an entry with another key and another publisher is the saved app. Its preferences are not written, with the reason `setting_owner_unavailable`.
- The entries of the apps in an update. One with the saved key and another publisher still gives the warning `uncertain_match`. The settings of the app are read all the same.
- An app that has another name on the new computer, apart from its version, its architecture and the words of its installer. It counts only as a package that the module names.
- A warning when a file that is saved whole holds a login.

## Impact

- Engine: `internal/arp/another.go`, `internal/modules/owner.go`, `internal/modules/matcher.go`, `internal/modules/types.go`, `internal/modules/platform.go`, `internal/modules/catalog.go`, `internal/portable/place.go`, `internal/portable/settings.go`, `internal/manifest/types.go`, `internal/bundle/config_capture.go`; in `internal/commands` the capture (`capture.go`, `capture_config.go`, `capture_exclude.go`, `capture_update.go`, `installed_apps.go`, `module_users.go`, `portable.go`, `settings_owner.go`, `validation_preflight.go`) and the apps that a computer has (`platform_resolution.go`)
- No new field, flag or code. Saves get settings that were missing before.
