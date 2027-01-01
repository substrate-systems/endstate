# Tasks

The slices merge in this order. Slice 1 can be a release of its own, and the others can
follow in the same one. Each slice has a test for every scenario of its part of the spec,
and updates `docs/contracts/` in the same commit. The tests use invented homes and never
the settings of the computer that runs them.

## 1. Slice: from Windows to Linux, with eight apps

- [x] 1.1 Prove the idea first. On a hosted runner, install each of the eight apps as its module does: Krita, Joplin, Kdenlive, Shotcut, VS Code, VSCodium, Cursor and bat. List the files that the app itself makes at the declared places at its first start, by design part 3. Put an invented file at the declared place before the first start, start and end the app, and show that it read the file. Repeat it with the file put there after the first start. For bat, show a theme before and after `bat cache --build`. A file that fails stays, with its reason in `modules.md`. The column "Shown by the run" there has the result of two runs.
- [x] 1.2 Add `across` to `capture.files`, with every refusal of design part 2. Test each refusal, and `portableSettingsRequireAppClosed` in a module without preferences and without a process name.
- [x] 1.3 Teach `portable.place` the data directory and the dot folder of a Flatpak, for a file and for a folder, and give a file the coordinates `${xdg.config}` and `${xdg.data}`. Test the Flatpak, a distribution package, a Nix package and an `XDG_CONFIG_HOME` outside of `~/.config`. Test that the place of every existing preference stays the same.
- [x] 1.4 Keep the saved entries of another system in a field that no command runs. Turn the proven ones into entries for the host, by design part 4. Test a save of today, two entries with one place, and an entry without a module.
- [x] 1.5 Test that a save never decides a path: a changed target, a source that is absolute, that starts with `~` or `%APPDATA%`, that has `..`, that leads out through a link, and that lies in the folder of another module. Each file stays, and the engine opens nothing outside of the save.
- [x] 1.6 Test a save with whole folders, as in 2.35.0 to 2.38.1: nothing of the folder is written, also not a file with an invented login. The reason is `save_again` when the folder has a file at a declared place. Test the reason `no_place_on_this_system` for a folder with only empty declared folders, one with no declared file, one whose only file there the module leaves out today, and a source that leads out of the save.
- [x] 1.7 Ask at the placement of the apps whether the app of a crossing file is there, in which copy, and whether another app replaces it. Test a Flatpak, a distribution package, a Nix package, two copies, no copy and a replaced app.
- [x] 1.8 Report `app_running` for a crossing file when the module needs the app closed.
- [x] 1.9 Run the file or its preferences, never both, by design part 8. Test a save with the file, without it, with an unproven one, and the undo of each.
- [x] 1.10 Add `staying[]` with its four reasons and its `message` to `plan`, the preview, `apply` and `rebuild`, and `partly` with `staying[]` to `plan --target`. Test that `config_not_carried` names no module of which a file or a preference comes, and that `restore` says why it brings nothing.
- [x] 1.11 Find a place of the other system by design part 5, and add `file_names_other_system` to `plan`, `plan --target`, `apply` and `rebuild`. Test a hit for each form, no hit for a web address or an escaped character, a file above the limit and a file that is no text. Test that no text of the file is in the answer, the events or the log.
- [x] 1.12 Give a save without a source system the `across` entries, by design part 12.7. Test for VS Code and VSCodium that `apply` of such a save restores the same files as before. `restore` names `apply` for them.
- [x] 1.13 Give `HostRestores` the `across` entries by design part 12. Test each path of the table there: the row has its `module`, a filter by module and `--only` bring the file, `restoreModulesAvailable` counts it, no answer calls it unknown, and `plan --target` asks for the other system. Test it with the file in another copy of the app too.
- [x] 1.14 Make the outcome by design part 10. Test each row of the table there, in `apply`, `apply --dry-run` and `rebuild`.
- [x] 1.15 Say in `platforms.linux.note` of bat and in `docs/what-a-save-holds.md` that bat uses restored themes and syntaxes only after `bat cache --build`.
- [x] 1.16 Declare the eight modules, each with the link to its source and its run. Test each row of the table in design part 7 in `plan`, `apply --dry-run`, `apply`, `rebuild` and `revert`.
- [x] 1.17 Change the requirement "A foreign capture transfers only supported preferences" and decision 4 in `add-cross-os-transfer`, `docs/COMPATIBILITY.md`, `readme.md`, `docs/what-a-save-holds.md` and the module author's guide.
- [ ] 1.18 Mirror the contract in endstate-gui: `partly`, `staying[]` with its `message` and the reasons `for_another_system`, `in_earlier_save` and `several_places_on_this_system`, `file_names_other_system` and the outcome. `IN_PART` in `setup-finished.tsx` takes `config_not_carried` for the sign of a partial run. Take the code out of it for an engine that sends `staying[]`, and read the reasons there. Test that a complete run shows no trouble, that a module in `staying[]` keeps its tick, and an older engine that sends none of them.
- [x] 1.19 Let only files cross that a new save would hold, by design part 4, and say what to do about a name that Linux cannot store, by part 6. One function answers it for the choice, the plan, the run, `verify` and the reason. Test an older save of Joplin, a file with a login in an allowed folder, and each rule alone.
- [x] 1.20 Decide the source system for each entry, by design part 4. Test a save without a system that is updated on Linux never, once and twice, also with new apps of Linux in it. Test that every saved file is written or named.
- [x] 1.21 Close the way from Linux to Windows in `plan --target windows` and in a run on Windows, until slice 3. Test both.
- [x] 1.22 Leave `resourceproviders` of Kdenlive out of a save, and name in `docs/what-a-save-holds.md` each file of the eight apps in which a person can type a login.

## 2. Slice: the other modules with a proof

- [ ] 2.1 Read the source for each module of `modules.md` in the version that the module installs. Add `across` to each one that qualifies, with the link. Run each app as in 1.1. For a row with the proof "source", the round with the file there before the first start is enough. Each row also needs the list of the files that the app itself makes at its first start, and a proof that it keeps a file with such a name (design part 3). Move a module without a proof to "Needs a check".
- [ ] 2.2 Move the entries in `platforms.linux.restore` that cross to `across`. Test that `apply` of a save without a source system restores the same files as before. `restore` names `apply` for GitHub CLI, PowerShell and Zed. Make `catalog/former-targets.json` again.
- [ ] 2.3 Test over the whole catalogue: a save from Windows with every declared file gives each file at its declared place, with the bytes of the save. This test shows the way through the engine, and the proof of 2.1 shows the reader.
- [ ] 2.4 Correct `modules.md` where a source says something else, with its counts.
- [x] 2.5 Name a program of Windows that is not on this system, by design part 5. Test a terminal, a multiplexer and the terminal profiles of an editor, a comment, a file name inside a text, and an app that the run installs.
- [x] 2.6 Take two places of Windows in the order in which the app reads them, and leave a file behind that stops its app when a plugin is missing.

## 3. Slice: a save on Linux, and the way back

- [x] 3.1 Give the Linux form of a version 1 module, and match it by its package on Linux. Test that a module without `across` stays out.
- [x] 3.2 Read the copy that `portable.place` names. Test one copy of each kind, and two copies.
- [x] 3.3 Write the short forms into the save as `~/.config` and `~/.local/share`, and take both spellings for one place by design part 9. Test a save from Linux on a host with another `XDG_CONFIG_HOME`: the file goes there, and its row has its module.
- [x] 3.4 Test that no path from `secrets.files` enters a save on Linux, for every declared folder of the catalogue.
- [x] 3.5 Leave out and name a file whose name Windows cannot store, and the second of two names that differ only in case.
- [x] 3.6 Test Windows to Linux to Windows over the whole catalogue: the first bytes are back, or the first values of a merged file, and no file that stayed is changed. Test the file and its preferences for the three editors in both directions.
- [x] 3.7 Test a person's own entry for a file that a module now covers on Linux.
- [x] 3.8 On hosted runners, change a setting of bat and VSCodium on Linux, save there, and restore the save on a second Linux and on Windows, each with the undo. Show that bat reads its file there. For the editor, show that the file is there unchanged in the folder from which a save on Windows takes it.
- [x] 3.9 Give `addSaved` in `formertargets` the `across` places for Linux. Test that a place which changes later stands in `catalog/former-targets.json`, and that a save with the older place keeps its owner.
- [x] 3.10 Update `docs/contracts/capture-artifact-contract.md`.
- [x] 3.11 Give a file of a save from Linux on Linux the steps of a file from Windows, by design parts 7 and 9, and let `restore` leave it to `apply`. Test every declared file of the catalogue: from Windows and from Linux, with `apply` and `restore`, with the app missing, running, never started, there as a Flatpak and there as a package.
- [x] 3.12 Name the file that was read in the notice about a login, and say in the docs that a save holds no right to execute and what an older engine on Linux does.
- [x] 3.13 Leave a file of a save from Linux in the save on Windows when its module names more than one place for it there, by design part 9. Find these files in the catalogue.
- [x] 3.14 Choose one copy of an app for its preferences and its files, by design part 9. Count the files and not the places. Test empty folders, the files of a first start, more files in the one copy and in the other, as many in both with one newer, and the sentence of each case.
- [x] 3.15 Name in the answer of a save the apps of which it holds no settings or only a part, by design part 9. Test over the catalogue that each module with settings on Windows and an install on Linux is complete or named.
- [x] 3.16 Find the places and the shells of Linux in a file that comes to Windows, by design part 5. Test a part for Linux and the first line of a script.
- [x] 3.17 Name what a file of another Linux computer needs and this one lacks, by design part 5. Test a shell and a place below the home folder of another name, missing and there, and the same for a save that names this computer. Test a program by a path that is missing while another folder has the name, and a path at which the run installs it.
- [x] 3.18 Name the apps with settings on this computer that no copy known to Endstate reads, in one warning, by design part 9. Test a known copy that is not used beside another package and beside a snap, an app with preferences only, settings in both and in none, and the reason for an app of an unknown source. Test over the catalogue that the files of another copy are named.
- [x] 3.19 Give the outcome `partial` for a file that stays because its module names more than one place on Windows.
- [x] 3.20 Name the apps of 3.15 also when the module installs nothing on Linux and the catalogue knows a package, and when `plan`, `plan --target`, `apply`, `rebuild` or `restore` opens the save, by design part 9. Test over the catalogue that the save and the command name each app alike, and test `--only`, a save from Windows, and settings that only the Home Manager part has.
- [x] 3.21 Write the modules that the answer of a capture on Linux names into `missingSettings`, and read that list when the save opens, by design part 9. Test each reason of a capture with each command that opens the save, a shared save, an update, `--only`, an included file, a save without the list, and an unknown ID.
- [x] 3.22 On hosted runners, show three cases with real packages: settings beside a Flatpak that nobody uses, an app without its settings that the next computer names too, and a program that is not at the path in a file while another folder has one of the same name.
- [x] 3.23 Bring the name of an app along when `saves keep`, `saves refresh`, the daily run or `install-updates` adds it to a save with `missingSettings`, by design part 9. Test each of the two writers, an app whose settings the person left out, and a save without the list.
