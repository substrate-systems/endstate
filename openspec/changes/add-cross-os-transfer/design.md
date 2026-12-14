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
- On host OS X, an app with `refs[X]` uses it unchanged. Every other app is
  matched to a module through its winget ref, its Chocolatey ref, another
  OS's `platforms.<os>.install` ref, or its `sourceInventory` package names
  against any `platforms.<os>.equivalents`. The inventory was written on the
  source OS, so its names are matched against that OS's equivalents.
- A module whose `platforms.X` is `exact` or `lossy` and declares `install`
  gives the run's ref and driver. The bundle is never rewritten.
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

**D4. Host config replaces Windows config at run time.**
- On a non-Windows host X, apply and verify replace the captured restore and
  verify entries of each module that declares `platforms.X` with its
  `platforms.X.restore` and `verify` entries. They read the payload the
  bundle already carries, under the captured payload layout.
- The module's own verify entries are written into the manifest without a
  module mark, so they are found by content (type, command, path, value
  name and type) and removed. A Windows `command-exists code` does not
  survive on Linux.
- Only schema-v1 config entries are projected: the `restore` and `verify`
  lists, including schema-v2 legacy lanes.
- Schema-v2 generation config sets (`configCaptures`) are not projected, by
  decision (task 5.4). Three facts in the code rule it out:
  - A v2 capture holds no restore entries to replace. Restore reads the
    entries of the matched generation from the catalogue module, after the
    compatibility resolver has picked that generation for a target instance.
  - A generation chain records one OS's on-disk layout history, and its
    migrations move payloads between that OS's layouts. A Windows
    `%LOCALAPPDATA%` to `%APPDATA%` move has no Linux meaning.
  - The module's `instanceDetectors` find the target instance on the host.
    Their paths are Windows paths, and on a realizer host the package
    detector reads only the Nix set.
- Carrying a v2 set to another OS therefore needs a per-OS generation chain
  and per-OS detectors. That is a module schema change, not catalogue data,
  and is left to a later change.
- A v2 set from another OS stays safe without projection. Restore plans it
  only against an instance that the module's detectors find on the host. A
  generation target that does not resolve to an absolute host path, such as
  a literal `%APPDATA%` path on Linux, fails the existing host-path check
  (`unsafe_path`), so nothing is written.
- Every Windows-only entry is dropped on a non-Windows host: a registry
  restore or verify type, or a Windows `%VAR%` path. Both type sets are
  closed, fixed by the manifest schema. A module left with no entries carries no settings, and
  apply warns `config_not_carried` with the module's name.
- The config expander follows the same rule through
  `Module.PlatformEntries`.
- Restore keeps backup-before-overwrite and stays opt-in
  (`--enable-restore`).
- One app or a few move with `apply --only <id[,id...]>`, as change
  `apply-app-subset` specifies. Source inventory is not resolved under
  `--only`, because its ids name manifest apps.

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
