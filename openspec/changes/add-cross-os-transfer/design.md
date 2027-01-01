## Context

The pieces that exist today:
- `App.Refs` is a map keyed by GOOS. `App.Driver` is one string, and the
  validator accepts `""`, `winget`, `chocolatey` and `brew`.
- `App.Source` is the winget source. The validator rejects any other value.
- Linux registers only the Nix realizer (`commands/backend_registry.go`). The
  Nix lane looks up `Refs[runtime.GOOS]` strictly.
- Nix apply is one atomic generation switch. `defaultPin()` is the floating
  registry `nixpkgs`, not a fixed revision.
- macOS adds Brew as a per-package lane beside Nix. That is this change's
  precedent.
- Capture on a host with a realizer takes the realizer path. When reading the
  Nix set fails, it returns a top-level error.
- Windows capture writes winget and Chocolatey apps with refs. Apps found only
  in ARP have empty refs.
- Module matching (`modules/matcher.go`) uses winget refs, Chocolatey refs and
  `pathExists`. `pathExists` reads the local disk. Every module declares
  `matches.exe`, CLI tools included.
- The capture bundle zip (`capture-bundle-zip`) is the unit of portability:
  it carries the manifest and the config payloads.
- Config modules expand into restore and verify entries written with Windows
  `%VAR%` paths. On Linux `os.ExpandEnv` leaves `%APPDATA%` literal.

## Decisions

**D1. The map lives in the module catalogue.** A module already names one
application and its Windows identities. A `platforms.<os>` block on the same
module (`windows`, `linux` or `darwin`) gives its identity and config on that
OS. One place holds each app's identities on every OS. `platforms.windows`
declares only `install`: the module's own entries are its Windows config.

```jsonc
"platforms": {
  "linux": {
    "class": "exact",                       // exact | lossy | unsupported
    "install": { "ref": "ripgrep" },        // nixpkgs attribute
    // GUI app: { "ref": "com.visualstudio.code", "driver": "flatpak" }
    "equivalents": { "apt": ["ripgrep"], "dnf": ["ripgrep"], "pacman": ["ripgrep"] },
    "note": "",
    "restore": [ { "type": "copy", "source": "./payload/apps/ripgrep/.ripgreprc", "target": "~/.ripgreprc", "backup": true, "optional": true } ]
  }
}
```

Validation rules:
- `class` is required.
- `note` is required for `lossy` and `unsupported`.
- `install` is optional. A config-only module (for example `git-bash` beside
  `git`, both matching `Git.Git`) omits it and contributes config only. An
  app's class comes only from matched modules that declare `install`. When
  none does, the app is `unsupported`.
- Verify entries are added only where the payload is not optional, so a
  never-captured optional file is not reported as drift.
- `restore` and `verify` reuse the existing `RestoreDef` and verify shapes,
  with the same `source` payload naming that capture writes. There is no
  second name for a payload.
- A Flatpak module's targets sit under `~/.var/app/<ref>/`.

**D2. Apply resolves apps for the host at run time, by package identity
only.**
- A captured bundle or manifest is applied as-is on any OS. There is no
  conversion command and no target bundle.
- An authored manifest can specify a direct host reference. A foreign capture supplies only its source identity. Every other app is
  matched to a module through its winget ref, its Chocolatey ref, another
  OS's `platforms.<os>.install` ref, or its `sourceInventory` package names
  against any `platforms.<os>.equivalents`. The inventory was written on the
  source OS, so its names are matched against that OS's equivalents.
- Apply installs exact matches by default. A lossy port needs consent.
  A different app needs its catalogue option ID in the destination profile.
  A choice names a source package and cannot inject a command or package.
- The matcher never reads the host's disk, so `pathExists` takes no part.
- On Windows, a module with no `platforms.windows.install` installs its one
  `matches.winget` package, because the module's own entries are its Windows
  entries. A module that lists several winget packages gives no install, and
  the app is skipped with reason `ambiguous_install`. A module without a winget
  package installs its one `matches.chocolatey` package.
- On Linux and macOS, an app with no package identity (ARP-only Windows apps)
  is skipped with reason `no_package_identity`, unless the change
  `install-an-app-that-came-by-hand` finds the app by its uninstall entry. That
  change says which entries are the app itself.
- An app that matches no module with an install for X is skipped with reason
  `unsupported_on_<os>`. It is visible, never guessed.
- Two modules that declare `install` and claim the same source identity with
  different install refs produce a catalogue error diagnostic. Apply skips
  such an app with reason `conflicting_install_claim`; the winner is never
  decided at run time. Config-only modules may share an identity.
- Two apps that resolve to one host package install once; the later is
  skipped with reason `duplicate_package`.
- Each resolved action carries `mapping` (class, module id, note), and a
  lossy app's item events carry the module's note. `apply --dry-run` on the
  target is the preview; there is no separate report file.
- No name similarity is used: deciding by look-alike names is the word-list
  mistake the project rules forbid. A name that a module lists installs
  an app only together with a known publisher. What it does without one is in
  `install-an-app-that-came-by-hand`.

**D3. Desktop applications go through Flatpak; tools go through Nix.**
- A desktop application built by Nix misses the host GL/Vulkan driver on a
  non-NixOS host. Flathub's GL extensions follow the host driver.
- Each module's data decides the channel through `install.driver`. There is
  no code-level guard, because every module carries `matches.exe`.

**D4. Transfer only what the destination catalogue declares between operating systems.**

A capture identifies its source OS. For a different destination, retain package identities, bounded setting values and the files that a module takes across with `across`.
Drop source commands, paths, manual checks, pinned versions, other payload operations and Home Manager activation.
The capture never decides a path: the type, the place and the options of each file come from the destination catalogue. The change `carry-settings-files-between-systems` has the rules.
This rule makes a transfer predictable. It is no protection against a capture of a stranger, because a capture for the same system can already write such files.
Report omitted configuration. Leave same-system restore and legacy authored manifest projection available.
An incomplete capture and any cross-system projection are additive. Neither describes everything the destination should keep.

A local module owns both the package identity and the setting target. A replacement application cannot inherit the original application's preferences.
Record each previous value or its absence before the first write.
An undo checks the saved digest, binding and current values before package removal. A changed value keeps that value and the run's apps, and the undo still closes the run.
Only the latest outstanding apply run can be undone by ID. Serialize writers to preserve that order.

A preference is a bounded integer, a boolean or a `choice`: one word from a closed list that the module declares.
Free text stays behind, because the engine has no check for it.
The engine compares the bytes of the quoted word and writes only a listed word, so a bundle cannot add a value.
A `choice` works on JSONC and INI targets. The registry codecs would need their own rule.
An INI file holds the word bare. Qt and libobs write a word of letters, digits, `.`, `_` and `-` as it is, so INI words are limited to those characters and need no quoting code.
A value of another shape, such as the object form of a setting that also takes a word, makes that key alone unreadable.
An integer written with a fraction of zeros is that integer, because Zed writes a font size as a float.
`capture --update` drops an earlier value when it read the settings file and found no value that it can carry. It keeps the value of a preference that it could not read, and of an app without a settings file: an app that was never set up says nothing about the value.

These facts decide what happens to one preference: which copy of the app is installed, its version, what its settings file holds, whether an older settings file waits, whether the app runs, and whether an earlier capture holds a value.
The checks run in one order and the first that stops a preference gives its reason: the copy, its version, the settings file, the older file, the value, then whether the app runs. Undo passes over what an earlier undo gave back. Then it asks whether the app runs, finds the file and compares the value.
`portable.place` alone decides which file a copy reads. Capture, plan, apply and verify all ask it, and undo compares the files of the app with the binding in its record.

A row gives the answer for the state that it names, when no check before it stopped the preference. "Undo" is the state that the undo meets. The last column names the test of the row: tests in `internal/portable` start with `p.`, the others are in `internal/commands`.

| State | Capture | Plan and verify | Apply | Undo | Test |
|---|---|---|---|---|---|
| **Installed copy** | | | | | |
| The file is not in a Flatpak's directory (Windows, a default handler, Cursor) | reads it for any installed copy with a package identity | compare it | writes it | uses that file | `p.TestShippedEditorsCarryPreferencesFromWindowsToLinux`, `TestCursorPreferencesReachTheDistributionPackage`, `TestCaptureReadsTheDefaultBrowserOfADistributionCopy` |
| No copy yet, as on a fresh machine, and the run installs the app | no app to read | plan: drift in the file of the copy that the run installs; verify: the app is missing | installs the app, then writes that file | takes the value back, then removes the app | `TestPreferencesReachTheInstalledCopy`, destination `none` |
| Only the Flatpak | reads the file in the Flatpak's directory | compare that file | writes that file | uses that file | `TestPreferencesReachTheInstalledCopy`, `Flatpak` |
| Only a distribution package that the module names, or the Nix package that Endstate manages | reads the same file below the person's configuration directory | compare that file | installs nothing and writes that file | uses that file | `TestPreferencesReachTheInstalledCopy`, `own copy`; `p.TestNixCopyDoesNotReadTheFlatpakFile` |
| The Flatpak and a distribution package that the module names | reads the one with more settings files of the module, then the one with the newest, then the Flatpak's; warns `two_copies_installed` when one of them has any | compare the Flatpak's file; plan warns `two_copies_installed` when it will write a value | writes the Flatpak's file and warns `two_copies_installed`, which names the copy that keeps its own | uses the Flatpak's file | `TestPreferencesReachTheInstalledCopy`, `both`; `TestCaptureReadsPreferencesOnlyFromTheInstalledCopy`, `both copies` |
| The Flatpak and a copy that Endstate does not manage: a snap, a program in a Nix profile, a vendor's folder | reads the Flatpak's file; one `setting_owner_unavailable` without a `moduleId` names the app when another copy has a settings file in the person's folders, or in the own folder of a snap or a Flatpak | as in the row above | as in the row above | uses the Flatpak's file | `TestAppIsInstalledBesideAnUnmanagedCopy`, last step; `TestAKnownCopyDoesNotHideTheOneInUse` |
| Only such an unmanaged copy | reads nothing, a known limit; warns `setting_owner_unavailable` with the `moduleId` for VS Code when `code` is on `PATH` and for KeePassXC when `keepassxc` is, else without one when the copy has a settings file as in the row above | as for no copy yet; plan warns `two_copies_installed` and names the choice that leaves the app out | installs the Flatpak beside it, writes the Flatpak's file and warns `two_copies_installed` | as for no copy yet | `TestAppIsInstalledBesideAnUnmanagedCopy`; `TestSettingsWithoutAKnownPackageAreNamed` |
| Only a package that the module does not name and the transfer does, such as `code` on Arch | reads nothing and warns `setting_owner_unavailable` | the app is `present`, the preference is `setting_owner_unavailable`; plan warns `other_copy_installed` | installs nothing, writes nothing and warns `other_copy_installed`, which names the package | not in the record | `TestAPackageThatTheModuleDoesNotNameGetsNoPreferences`, `TestCaptureReadsPreferencesOnlyFromTheInstalledCopy` |
| Only a package that neither the module nor the transfer names, such as `code` on Arch with a transfer from Windows | `code` on Arch: as in the row above | as for no copy yet | installs the Flatpak beside it without a warning | as for no copy yet | none |
| Only an AppImage or an unpacked archive | as for an unmanaged copy | as for no copy yet | installs the Flatpak beside it without a warning | as for no copy yet | none: apply has no sign to look for |
| Another copy is there, and the Flatpak apps could not be listed | reads nothing, warns and says which list is missing | use the distribution package that the host check finds; plan warns `host_check_unavailable` | the same | uses that file | `TestCaptureReadsPreferencesOnlyFromTheInstalledCopy`, `TestUpdateNamesTheMissingFlatpakListForTheDefaultBrowser` |
| The question about the installed packages failed | reads the file of a Flatpak that is there and warns `host_check_unavailable`; without one reads nothing and warns `setting_owner_unavailable`; both give the tool's answer | plan warns `host_check_unavailable` with the tool's answer; an app without an answer is not installed | the same: installs the Flatpak and writes its file | uses that file | `TestPreferencesFollowTheOutcomeOfTheInstall`, `the package query fails` and `the Flatpak query fails`; `TestCaptureReadsPreferencesOnlyFromTheInstalledCopy`, `the package query fails` and `the package query fails, Flatpaks`; `TestInstalledReportsAFailedQuery` in `internal/distro` |
| No copy, and Flatpak is missing on the system | no app to read | plan: the app and its preferences are skipped; verify: the app is missing | installs nothing and writes nothing | not in the record | `TestPreferencesFollowTheOutcomeOfTheInstall`, `Flatpak is missing` |
| No copy, and the Flatpak's install failed | no app to read | as for no copy yet | writes nothing; when the app is there in spite of the error, as for no copy yet | not in the record | `TestPreferencesFollowTheOutcomeOfTheInstall`, `the install fails` and `the install fails after it added the app` |
| Windows lists the app's name and no package of it | reads the preferences like those of a package, of one app when several fit; without a row for the app in the save it reads nothing, keeps the earlier values and warns `app_identity_unavailable` once | when the app is there, by hand, as its package in the save or as a package that the module names, as for a package; else `setting_owner_unavailable` | the same | uses that file | `TestWindowsCaptureReadsAnAppWithoutAPackage`, `TestASaveHoldsTheSettingsOfAnAppWithoutAPackage`, `TestAnInstalledAppWithoutAPackageOwnsItsPreferences`, `TestAnAppInstalledByHandGetsBackItsFilesAndPreferences`, `TestOneProgramOwnsTheSettingsInASave`, `TestASetupGivesSettingsToTheirOwner`, `TestASaveSaysThatAnAppWithoutAMakerIsMissing`, `TestAnUpdateReadsTheAppHoweverItCameHere`, `TestAnUpdateWithoutWingetReadsThePreferencesOfAnAppWithoutAPackage` |
| No copy found, and the run does not install the app | reads nothing, and warns only when an earlier value stays | `setting_owner_unavailable` | writes nothing | uses that file | `TestUpdateSaysWhichEarlierValuesStay`, `TestExcludedAppAndItsSettingsKeepTheRunComplete` |
| **Installed version, when the module names a first version** | | | | | |
| Older | reads nothing and warns `app_version_unsupported` with the installed and the needed version | `app_version_unsupported` | writes nothing and warns | as for the settings file | `TestApplyAsksForTheInstalledVersionOfOBS`, `TestWindowsApplyAsksForTheInstalledVersionOfOBS`, `TestWindowsCaptureAsksForTheInstalledVersionOfOBS` |
| That version or later, or a version without a number | reads the file | compare the file | writes the file, also before the first start | as for the settings file | the same |
| **Settings file** | | | | | |
| Holds the value of the transfer | carries it | `present` | writes nothing | puts the previous value back, or removes the key that apply added | `p.TestEveryStateOfASettingsFile`, `the same value`; `p.TestUndoGivesBackTheSettingsFileByteForByte` |
| Holds another value that the type allows | carries it | drift | writes the value | the person changed it: keeps it and closes the run | `another value`; `TestUndoKeepsAnEditedPreferenceAndClosesTheRun` |
| Absent | carries nothing | drift | creates the file | nothing to undo when there was no value before, else keeps and closes | `no file` |
| Without the key | carries nothing | drift | adds the key | as for an absent file | `no key` |
| Emptied | carries nothing | INI: drift; JSONC: `setting_unreadable` | INI: adds the key; JSONC: writes nothing | INI: as for an absent file; JSONC: keeps and closes | `emptied` |
| Holds a value outside the type | carries nothing and warns `setting_unreadable` | `setting_unreadable` | writes nothing | the person changed it: keeps and closes | `a value outside the type` |
| Cannot be opened or parsed | reads nothing and warns `setting_unreadable` | `setting_unreadable` | writes nothing | leaves that app's preferences and warns; undoes the other apps and the packages; the run stays open | `broken`; `TestUndoWaitsForASettingsFileThatDoesNotParse` |
| Became a link, a special file or too large | reads nothing and warns `setting_unreadable` | `setting_unreadable` | writes nothing | the person changed it: keeps and closes | `a link to a valid file`; `TestUndoKeepsPreferencesWhoseFileBecameALink` |
| Is another file than the run wrote, because `XDG_CONFIG_HOME` is another directory | no effect | no effect | no effect | leaves that app's preferences and warns `settings_file_moved`; undoes the rest; the run stays open | `TestUndoWaitsForTheConfigurationDirectoryOfTheRun`, `p.TestUndoUnderAnotherConfigurationDirectory` |
| Is not where the run wrote, because a later catalogue moved the preference or dropped it | no effect | no effect | no effect | keeps the value, warns `setting_target_changed` and closes the run; the run's apps stay | `TestUndoClosesARunWhosePreferenceMoved` |
| Got its previous value back from an earlier undo that left the run open | no effect | no effect | no effect | leaves the preference alone, also when it has the run's value again | `TestALaterUndoRepeatsNoChange` |
| **Older settings file, while the settings file is absent** | | | | | |
| The app will still move it | reads nothing and warns `app_migration_pending` | `app_migration_pending` | writes nothing and warns | as for an absent file | `p.TestAppThatWouldStillMigrateGetsNoNewFile`, `p.TestKeePassXCOlderFileIsNotHidden`, `TestOlderSettingsFileIsReportedWithTheNextStep` |
| The app will not move it, or it is absent | as for an absent file | as for an absent file | as for an absent file | as for an absent file | `p.TestAppThatWouldStillMigrateGetsNoNewFile` |
| It cannot be read, and its content decides | as for a file that cannot be parsed | `setting_unreadable` | writes nothing | as for an absent file | the same, `an older file that does not parse` |
| **App that must be closed** | | | | | |
| Runs | reads the file as it is | plan: `app_running`; verify compares the file as it is | writes nothing and warns `app_running` | leaves that app's preferences and the run's packages; undoes the other apps; the run stays open | `TestRunningAppIsLeftAloneUntilItIsClosed` |
| The process list cannot be read | reads the file as it is | plan: `process_observation_failed`; verify compares the file as it is | writes nothing and warns `process_observation_failed` | as for a running app, with that reason | the same |
| **Earlier value, with `--update`** | | | | | |
| This capture read the settings file | replaces or drops it | | | | `p.TestEarlierPreferenceSurvivesOnlyAnUnreadSource`, `p.TestEarlierPreferenceInOtherFormats` |
| This capture did not read it, or the app has no settings file | keeps it, and one warning per module and cause names what stays | | | | `TestUpdateSaysWhichEarlierValuesStay`, `TestUpdateKeepsEarlierValuesWithoutASettingsFile` |
| The module no longer places it on this system | drops it and warns `setting_unavailable` | | | | `TestUpdateSaysThatAnUnplacedValueIsLeftOut` |
| The catalogue cannot be loaded | keeps all of them and warns once | | | | `TestUpdateWithoutTheCatalogueKeepsEarlierValues` |

LibreOffice and Krita differ in the rows without a settings file: apply creates one only for a distribution package on Linux. On Windows, for the Flatpak and for the Nix package their preferences wait with `app_migration_pending` until the app has made its file.

Flatpak sets `XDG_CONFIG_HOME` to `~/.var/app/<app>/config`, and a copy without a sandbox uses the person's own. One rule therefore gives the second file from the first, and no module repeats it.
A distribution package counts only when the module's `equivalents` name it. The package catalogue also joins programs that share a name and not a settings file, such as Code - OSS on Arch.
The host check asks for the packages that the module names on the destination, whatever system the capture comes from. A capture records only the names of its own distribution.
Apply writes to the Flatpak when both copies are installed, because one answer must hold for every app and nothing tells which copy the person uses. A capture can tell more: a copy without a settings file was never set up, so it reads the other one.

A legacy capture without a source OS restores whole files. For an app that its module installs as a Flatpak, apply writes them only to a copy that is there after the install step: to the Flatpak, or else to the same path below the person's configuration directory for a package that the module names.
Without such a copy the files stay out with reason `target_not_detected`. This also holds for files of an app that the bundle does not list, so the host check looks for that app too.
When the choices skip the app or `--only` leaves it out, its files stay out with reason `restore_filtered`, whatever copy is there, because both leave out the app and its preferences.

Known limit: Endstate neither reads nor writes the preferences of a copy that it does not manage, such as a snap, a program in a Nix profile, a vendor's folder, an AppImage or an unpacked archive. A confined snap has its own settings folder, while a classic snap and Zed's own install use the person's configuration directory, and Endstate does not tell them apart.
Such a copy does not hold the app back, because its signs are weak: a folder can be a leftover and a program named `code` can be another one, so a false sign would stop an install. Apply installs the Flatpak beside it and writes the preferences there. The person can then have two apps, and Endstate gives the values only to the Flatpak.
One `two_copies_installed` warning for the app names the other copy. Plan and a dry run give it before the install and name the `skip` choice, which leaves the app and its preferences out.
`otherCopies` in the module names the signs of such a copy, for this warning only: the snap's folder below `/snap` or `/var/lib/snapd/snap`, the program in a Nix profile, and the folder of a vendor's install script. An AppImage and an unpacked archive can be anywhere, so they have no reliable sign and get no warning. A distribution package that neither the module nor the transfer names gets none either.

A failed query for packages or Flatpaks does not say that an app is absent. The answers that did arrive count.
When an app stays without an answer, plan, apply and verify warn `host_check_unavailable` with the tool's message and treat the app as not installed. Apply installs its Flatpak, because a broken query tool must not stop a transfer. An unfree app still waits for consent, and apply installs no PackageKit package that has no answer.
When the package query fails, capture reads for such an app the file of a Flatpak that it found and warns `host_check_unavailable`. Without a Flatpak it reads nothing.

An undo record identifies the file and key of a change by a hash, `binding`. For a file in the person's configuration directory it also has `place`, a hash that names this directory without its path.
When only `place` matches a file of the app, `XDG_CONFIG_HOME` is another directory than in the run. The preference stays as it is and the run stays open, because an undo with the directory of the run can succeed.
When neither matches, the catalogue no longer names the place, so no later undo with it can succeed and the run closes. A record of v2.36.0 or earlier has no `place`, so its run closes in both cases.
Undo also records each preference that it gave back, in `settings-undone.json` beside the backup. The value is the person's from then on, so a later undo of a run that stayed open leaves it alone.

Windows can list an app whose package winget does not know. The name in that list is weaker than a package, because another program's name can start with the same words. The change `save-settings-of-apps-without-a-package` says which entry is the app, which one has the settings when several fit, and when an update, `--only` or `--share` leaves them alone.

`portableSettingsSince` names the first version of an app that reads the settings file. The host check and winget give the installed version.
OBS Studio before 31 keeps these preferences in `global.ini` and never reads `user.ini`, and some distributions still ship such a version. A start of that version changes nothing, so the message names version 31 and the Flatpak and not another start.

`portableSettingsOlderFiles` names the older file or folder that an app moves, optionally with an earlier name of it, and optionally the number in the file that decides the move.
OBS Studio 31 and later copies `global.ini` to `user.ini` while `[General] LastVersion` in `global.ini` is below 31.0.0. libobs packs a version as major, minor and patch in 8, 8 and 16 bits, so the bound is 520093696.
When `user.ini` is already there at that moment, OBS shows an error, starts, and leaves the older preferences behind; KeePassXC skips its move. So the engine creates no settings file while the move is due.
Version 0 counts as nothing to move, because the file then holds no older preferences. OBS 31.1 and later agrees. OBS 31.0 has no check for zero: on a computer where it never started, it shows that error once when apply made `user.ini` first, and the values still apply.
KeePassXC moves `AppData/Local/KeePassXC/keepassxc.ini` to `Roaming` on Windows whenever the Roaming file is absent. The same code runs on Linux, but there the older file never held a preference that Endstate carries, so the module names it for Windows only.
Flameshot, VS Code, VSCodium and Zed read one settings file and move none; Cursor is closed source and is taken to do what VS Code does.

Apply edits a JSONC file in place. An added key goes on its own line with the file's indentation and line ending, and a file written on one line stays so.
A comment after the last entry stays with that entry when the closing brace is on a later line, and a trailing comma stays as the file had it.
Undo writes a replaced number back as the file spelled it, so a file that nothing else changed returns byte for byte.
An empty object written `{}` keeps its closing brace after the last added key: that keeps it distinct from an empty object over two lines, which undo could not otherwise tell apart.

A capture can name a preference that an older destination catalogue lacks. Apply skips that one with `setting_unavailable` and restores the rest.
An older binary that reads a newer catalogue is a different case: it rejects a whole module that uses a type it does not know.
A release installs the binary and the catalogue together.

VS Code, VSCodium, Cursor and Zed use these types for tab width, tabs or spaces, line wrapping, line numbers, visible whitespace, font size, format on save, auto save and, per editor, the minimap or the wrap guides.
The names and words are each editor's own. Cursor is closed source, so its keys are taken to be those of VS Code.
Zed's minimap is an object and its gutter line-number switch is nested, so neither crosses.

Flameshot, KeePassXC, OBS Studio, VLC and Audacity use the same lane with their INI files. libobs starts its files with a byte order mark on Windows, so the INI lane reads past it and writes it back.
Their preferences cover appearance, tray behaviour, snapping, the capture overlay, the view, automatic saving and playback. No path, recent file, account, key, network, update or security setting crosses.
qBittorrent stays out of this lane: it treats a settings file that exists before its first run as an upgrade and then changes a default.
Of VLC only `vlc-qt-interface` is read. Its `vlcrc` has a description after every section name, which the strict INI reader rejects.

OBS Studio, VLC, LibreOffice and Krita write their preferences from memory, so a value written while one of them runs can be lost. Their modules set `portableSettingsRequireAppClosed`, and apply, plan and undo use the process check of the config restore lane with the names in `matches.exe`. Apply leaves the running app's preferences unwritten. Undo reverts the other apps and keeps its record, because a closed run would leave no way back for the app's preferences. A process list that cannot be read counts as a running app in both, because a write that the app may undo must not be reported as done. Flameshot, KeePassXC and Audacity write only the keys that they changed, so they have no check; a check for every module with `matches.exe` would block writes that are safe.

These rules are module data, so another app with the same shape needs no engine change.

For a web association, transfer an explicit claim on one URL scheme. Resolve the desktop entry or registered programme from the local module.
On Linux, retain the previous handler order privately and compare the effective desktop choice after writing.
On Windows, leave changes to protected defaults in the system UI.

For direct playback, keep the ALSA endpoint in destination choices and the previous route in the local journal.
Use the card ID and playback device number. Read the device list again before writing.
The catalogue names the output selector and device key. Update both in one file replacement.
Verify application preferences independently of physical signal quality.

**D5. Apply on Linux honours what the host already has.**
- Each target app carries `equivalents` copied from its module.
- Before the Nix and Flatpak lanes, apply checks them read-only with
  `rpm -q`, `dpkg-query -W` or `pacman -Q`, which also give the version. For
  a Flatpak app and an app with portable preferences it asks for the names in
  the local module too. The tool comes from
  `/etc/os-release` `ID` and `ID_LIKE`, a closed set the os-release
  specification fixes.
- It also checks every Flatpak installation (`flatpak info <id>`, user and
  system).
- An app found either way is `present`, with reason `host_provided`. Apply
  installs only absent apps, and verify, standalone or inside apply, reports
  such an app as satisfied, not missing.
- For an app that its module installs as a Flatpak it also looks for the copies
  in the module's `otherCopies`. Such a copy does not make the app `present`:
  apply installs the Flatpak beside it and names both in one warning (D4).
- An unknown distribution makes the check unavailable, and the envelope shows
  it. It is not an error. A query that fails is no error either (D4).

**D6. The Flatpak lane follows the Brew lane and the driver contract.**
- `driver/flatpak` implements these operations:
  - Detect: any installation.
  - Install: `--user --noninteractive` from Flathub, adding the Flathub
    remote `--user` when it is missing.
  - Uninstall: `--user`. Rollback composes the Flatpak lane beside Nix the
    same way as the Brew lane: one list of side lanes, each reverted through
    its own driver from its own recorded generations.
  - Enumerate: user and system installations. No installation field is
    recorded: install is always `--user`, and detect checks every
    installation.
- Flatpak apps are partitioned out before the Nix lane.
- The two lanes are independent:
  - A Flatpak failure does not roll back the Nix generation, and a Nix
    failure does not undo Flatpak installs.
  - The envelope reports each lane's result.
- Missing `flatpak` binary: each Flatpak app is skipped visibly, and the
  remediation names the distribution's install command. Installing Flatpak
  needs root, and Endstate never needs root. So this is a stated exception
  to the backend-bootstrap consent requirement, which covers user-level
  backends.
- Tests inject `ExecCommand`, as the winget tests do.

**D7. Unrealizable Nix attributes are filtered before the switch.**
- Before the atomic switch, apply evaluates each attribute to add with the
  realizer's own installable resolution and settings, in one evaluation, not
  one call per app.
- An attribute that does not exist, or is not available (unfree, broken,
  unsupported on the host), is reported `failed`, with the evaluation's
  reason. The rest are realized in one generation.
- The existing atomic-switch requirement is narrowed (MODIFIED): "any
  failure" means a failure of the realize operation itself. Attributes
  filtered before the switch do not stop it.
- Resolution does not check attributes. The target host is the authority,
  and this filter runs there.

**D8. Linux capture reads more sources and stays fail-closed where it
matters.**
- On Linux, capture unions these sources:
  - the Nix set;
  - Flatpak (written as apps with `driver: "flatpak"`);
  - the distribution manager's manual installs (`apt-mark showmanual`,
    `dnf repoquery --userinstalled`, `pacman -Qqe`).
- Distribution packages go into a top-level `sourceInventory` section, never
  into `apps[]`, so they never collide with `App.Source` or produce skip rows.
  At apply time, on any host, a package that a module's `equivalents` lists
  becomes an app with that module's install (D2), and the host check still
  reports it `present` when the distribution provides it. Apply warns
  `source_inventory_unmapped` once for the packages it cannot place.
- A Nix that is not installed (binary absent) is reported unavailable, and
  capture proceeds.
- An installed Nix that fails stays a top-level error. A silent empty Nix set
  could later prune the managed profile.

**D9. Use the existing installers and keep user state separate.**

Windows and Unix release archives include the executable and versioned catalogue resources.
Store writable state in the user state directory. Link managed executables into the user bin directory.
Record link ownership to preserve pre-existing commands and later replacements.
Record the previous profile generation even when a run both adds and prunes packages.

PackageKit supplies a single native transaction interface. It cannot map identities across distributions.
Catalogue data must specify the package, release and architecture. Show unresolved packages and transaction effects before any administrative action.
The caller must distinguish an unavailable backend from a missing package.
PackageKit cannot bind a write to its simulation. A separate native command uses DNF5 replay or the distribution's Python bindings to APT.
A user apply never elevates. The administrator reviews one transaction with all dependencies, then approves the exact digest.
A system-owned receipt limits undo to newly installed packages at their recorded versions.
On APT systems, use the system package cache under its package lock. Check the entire change set against the preview before committing that cache.
Require trusted origins and SHA-256 package digests. List residual configurations in the approval. Keep them on removal and accept them on reinstallation only at the same version.
Check the installed package version, installation file identity and automatic status before undo.
When a candidate needs an upgrade, replacement or additional removal, replay stops. The user keeps the existing system.
The caller must resolve such package conflicts outside this transaction.
System package scripts, mutable service state and installer history are outside package rollback.

## Deferred

A per-OS `drivers` map on one app is deferred. Resolution sets the driver
for the run, and `driver: "flatpak"` covers captured Linux apps.

Carrying preferences to and from a copy that Endstate does not manage is
deferred. It needs a sure sign of the copy and the place of its settings.

## Risks

- **Catalogue coverage is the real limit.**
  - A developer's distribution typically holds many manually installed
    packages. Most are libraries and build dependencies that need no module. Apply
    warns about them as unmapped source inventory.
  - Repology tracks Chocolatey and nixpkgs and can seed proposals. Its winget
    and Flathub coverage is unverified. A person reviews every row it seeds.
- **Flatpak config paths** live under `~/.var/app/<id>/`. Catalogue validation
  enforces this.

## Proof plan

The workflow is capture on one OS, then `apply` of the same bundle on
another. The highest-level check is an end-to-end Windows-to-Linux run:
1. Capture a Windows host.
2. Run `apply --dry-run` with the bundle on a Fedora host that has dnf and
   Flatpak.
3. Run `apply` with the bundle.

Expected results:
- Apps the host already holds report `present` with reason `host_provided`.
- No duplicate installs.
- `verify` shows no drift for `exact` apps.
- The dry run lists every unmapped app as `skipped` with its reason.

Unit tests cover each failure that only they catch:
- validator rules (D1, D2 conflict);
- host-independent resolution and its skip reasons (D2);
- the host config projection (D4);
- the `host_provided` check (D5);
- the lane split and the missing-binary skip (D6);
- the pre-switch filter with a stubbed evaluation at the realizer seam (D7);
- the source union and the two failure paths (D8).
