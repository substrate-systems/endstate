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
  the app is skipped with reason `ambiguous_install`.
- An app with no package identity (ARP-only Windows apps) is skipped with
  reason `no_package_identity`. ARP display-name matching is out of scope.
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
  mistake the project rules forbid.

**D3. Desktop applications go through Flatpak; tools go through Nix.**
- A desktop application built by Nix misses the host GL/Vulkan driver on a
  non-NixOS host. Flathub's GL extensions follow the host driver.
- Each module's data decides the channel through `install.driver`. There is
  no code-level guard, because every module carries `matches.exe`.

**D4. Transfer only declared preferences between operating systems.**

A capture identifies its source OS. For a different destination, retain package identities and bounded setting values.
Drop source commands, paths, manual checks, pinned versions, raw payload operations and Home Manager activation.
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
`capture --update` drops an earlier value when it read the source and found none it can carry. Only a preference that it could not read keeps the earlier value.

Four facts decide what happens to one preference: which copy of the app is installed, what its settings file holds, whether the app runs, and whether an earlier capture holds a value.
`portable.place` alone decides which file a copy reads. Capture, plan, apply and verify all ask it, and undo finds the file by the binding in its record.

| State | Capture | Plan and verify | Apply | Undo |
|---|---|---|---|---|
| **Installed copy** | | | | |
| The file is not in a Flatpak's directory (Windows, a default handler, Cursor) | reads it for any installed copy | compare it | writes it | uses the recorded file |
| The Flatpak, alone or beside another copy | reads the file in the Flatpak's directory | compare that file | writes that file | uses the recorded file |
| Only a distribution package that the module names, or the Nix package | reads the same file below the person's configuration directory | compare that file | writes that file | uses the recorded file |
| Only a package that the module does not name, such as Code - OSS as `code` on Arch | reads nothing and warns `setting_owner_unavailable` | `setting_owner_unavailable` | writes nothing | not in the record |
| A copy is there, and the Flatpak apps were not listed | reads nothing, warns and says which list is missing | uses the distribution package that the host check finds | the same | uses the recorded file |
| No copy found, which includes an unpacked vendor download | reads nothing, and warns only when an earlier value stays | `setting_owner_unavailable` | writes nothing | uses the recorded file |
| **Settings file** | | | | |
| Holds a value that the type allows | carries it | `present` or drift | writes a different value | puts the previous value back when the file holds the applied one, else keeps the person's value and closes the run |
| Absent, or without the key | carries nothing | drift | adds the key, or creates the file | nothing to undo when there was no value before, else keeps and closes |
| Emptied, or a value outside the type | carries nothing; a value outside the type warns `setting_unreadable` | `setting_unreadable` | writes nothing | the person changed it: keeps and closes |
| Cannot be opened or parsed | reads nothing and warns `setting_unreadable` | `setting_unreadable` | writes nothing | changes nothing, says so and keeps the run open |
| Became a link, a special file or too large | reads nothing and warns `setting_unreadable` | `setting_unreadable` | writes nothing | the person changed it: keeps and closes |
| **Older settings file, while the settings file is absent** | | | | |
| The app will still move it | reads nothing and warns `app_migration_pending` | `app_migration_pending` | writes nothing | takes back only what apply wrote |
| The app will not move it, or it is absent | as for an absent file | as for an absent file | as for an absent file | as for an absent file |
| Neither file is there, the module names an older one and the copy is not the Flatpak | carries nothing | `app_migration_pending` | writes nothing, because the installed version is not known | takes back only what apply wrote |
| It cannot be read, and its content decides | as for a file that cannot be parsed | `setting_unreadable` | writes nothing | takes back only what apply wrote |
| **App that must be closed** | | | | |
| Runs | reads the file as it is | `app_running` in the plan; verify compares the file as it is | writes nothing | leaves the preference and keeps the run open |
| The process list cannot be read | reads the file as it is | no effect | writes | leaves the preference and keeps the run open |
| **Earlier value, with `--update`** | | | | |
| This capture read the preference | replaces or drops it | | | |
| This capture did not read it | keeps it, and one warning per module and cause names what stays | | | |
| The module no longer places it on this system | drops it and warns `setting_unavailable` | | | |
| The catalogue cannot be loaded | keeps all of them and warns once | | | |

Flatpak sets `XDG_CONFIG_HOME` to `~/.var/app/<app>/config`, and a copy without a sandbox uses the person's own. One rule therefore gives the second file from the first, and no module repeats it.
A distribution package counts only when the module's `equivalents` name it. The package catalogue also joins programs that share a name and not a settings file, such as Code - OSS on Arch.
With both copies installed the Flatpak wins everywhere, because capture and apply must mean the same file.
A legacy capture without a source OS restores whole files. Those entries follow the same rule, so they too reach a distribution copy.

`portableSettingsOlderFiles` names the older file that an app moves, and optionally the number in it that decides the move.
OBS Studio 31 and later copies `global.ini` to `user.ini` only while `[General] LastVersion` in `global.ini` is above zero and below 31.0.0. libobs packs a version as major, minor and patch in 8, 8 and 16 bits, so the bound is 520093696.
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

Flameshot, KeePassXC and OBS Studio use the same lane with their INI files. libobs starts its files with a byte order mark on Windows, so the INI lane reads past it and writes it back.
Their preferences cover appearance, tray behaviour, snapping and the capture overlay. No path, recent file, account, key, network, update or security setting crosses.
Three apps stay out of this lane:

- VLC writes a description after every section name, which the strict INI reader rejects.
- qBittorrent treats a settings file that exists before its first run as an upgrade and then changes a default.
- Krita keeps its preferences in the file's headerless first group, which an INI address cannot name.

OBS Studio writes its whole settings file from memory, so a value written while it runs is lost. Its module sets `portableSettingsRequireAppClosed`, and apply, plan and undo use the process check of the config restore lane with the names in `matches.exe`. Apply leaves the running app's preferences unwritten. Undo reverts the other apps and keeps its record, because a closed run would leave no way back for the app's preferences. Qt apps merge the keys that they did not change into the file, so Flameshot and KeePassXC have no check; a check for every module with `matches.exe` would block writes that are safe.

OBS before 31 keeps the same preferences in `global.ini`, and a later version moves them on its first start. OBS shows an error and does not start when `user.ini` is already there at that moment, and KeePassXC skips its move. So the engine creates no settings file while the move is due.
A distribution can ship an OBS that still writes `global.ini`, and its update would then meet a `user.ini` from Endstate. A fresh distribution copy therefore gets its preferences after its first start. Flathub ships a version that writes `user.ini`, so the Flatpak gets them at once.
The rule is module data, so another app with the same shape needs no engine change.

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
  `rpm -q`, `dpkg-query -W` or `pacman -Q`. The tool comes from
  `/etc/os-release` `ID` and `ID_LIKE`, a closed set the os-release
  specification fixes.
- It also checks every Flatpak installation (`flatpak info <id>`, user and
  system).
- An app found either way is `present`, with reason `host_provided`. Apply
  installs only absent apps, and verify, standalone or inside apply, reports
  such an app as satisfied, not missing.
- An unknown distribution makes the check unavailable, and the envelope shows
  it. It is not an error.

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
