## ADDED Requirements

### Requirement: Apply resolves apps for the host OS through the catalogue

`apply`, `verify` and `plan` SHALL run a captured bundle unchanged on any OS. On host OS X, an app with `refs[X]` SHALL use it. Every other app SHALL match a catalogue module by package identity only, never by the host's disk. A module's `platforms.X` install SHALL give the run's ref and driver when its class is `exact` or `lossy`; on Windows the module's single `matches.winget` package stands in. Every other app SHALL be `skipped`.

#### Scenario: A mapped app installs through the host's channel
- **WHEN** a Windows capture is applied on Linux and an app's winget ref matches a module whose `platforms.linux` is `exact` with `install.driver: "flatpak"`
- **THEN** apply SHALL install the module's `install.ref` through the Flatpak lane
- **AND** the app's action SHALL carry a `mapping` with class `exact` and the module id

#### Scenario: An unmapped app is skipped, never guessed
- **WHEN** an app matches no module, or its module has no `platforms.linux` or declares it `unsupported`
- **THEN** apply SHALL report the app `skipped` with reason `unsupported_on_linux` and SHALL NOT install anything for it

#### Scenario: Identities that match
- **WHEN** an app has a winget, Chocolatey or `platforms.<os>.install` ref, or a `sourceInventory` name that a module lists in `platforms.<os>.equivalents`
- **THEN** resolution SHALL match the module through that identity only

#### Scenario: An app without package identity
- **WHEN** an app has no package ref (found only in the Windows uninstall list)
- **THEN** apply SHALL report it `skipped` with reason `no_package_identity`

#### Scenario: A lossy app carries the module's note
- **WHEN** an app resolves to a module whose `platforms.linux.class` is `lossy`
- **THEN** apply SHALL install it and its item events and its `mapping` SHALL carry the module's `note`

#### Scenario: An app with a ref for the host keeps it
- **WHEN** an app already declares `refs.linux`
- **THEN** apply on Linux SHALL use that ref and driver unchanged, without a `mapping`

#### Scenario: A Linux capture applied on Windows
- **WHEN** an app with only `refs.linux: "ripgrep"` is applied on Windows and the ripgrep module has no `platforms.windows` but one `matches.winget` entry
- **THEN** apply SHALL install `BurntSushi.ripgrep.MSVC` through winget
- **AND** a module with several `matches.winget` entries and no `platforms.windows.install` SHALL give a skip with reason `ambiguous_install`

#### Scenario: An existing Windows manifest on Windows
- **WHEN** a manifest whose apps all name `refs.windows` is applied on Windows
- **THEN** apply SHALL act on every app unchanged, without a `mapping`

#### Scenario: Two captures resolve to one package
- **WHEN** a Windows app and a WSL app in one manifest resolve to the same host package
- **THEN** apply SHALL install it once and SHALL report the later app `skipped` with reason `duplicate_package`
- **AND** a `sourceInventory` package that resolves to an already placed package SHALL add nothing

#### Scenario: Unmapped source inventory is visible
- **WHEN** a `sourceInventory` package matches no module's `equivalents` with an install for the host
- **THEN** apply SHALL warn `source_inventory_unmapped` and SHALL NOT install it

#### Scenario: The dry run previews the resolution
- **WHEN** `apply --dry-run` runs on the target host
- **THEN** it SHALL resolve the apps exactly as a real apply would and show each action's `mapping` and every skip
- **AND** it SHALL install nothing and write no separate report

### Requirement: Catalogue modules declare their cross-OS mapping as data

A module MAY declare `platforms.<os>` for `windows`, `linux` or `darwin`, with `class`, `install`, `equivalents`, `note`, `restore` and `verify`. Validation SHALL require `class`, and `note` for `lossy` or `unsupported`. `install` SHALL be optional. `platforms.windows` SHALL NOT declare `restore` or `verify`. An `install` driver SHALL be one its OS runs. `equivalents` SHALL be accepted only under `linux`.

#### Scenario: A lossy mapping without a note is rejected
- **WHEN** a module declares `platforms.linux.class: "lossy"` without `note`
- **THEN** catalogue validation SHALL fail and name the module

#### Scenario: A driver or entry the OS cannot run is rejected
- **WHEN** a module declares `winget` or `chocolatey` outside `windows`, `brew` outside `darwin`, `flatpak` outside `linux`, or a registry entry under another OS
- **THEN** catalogue validation SHALL fail and name the module

### Requirement: Install claims are unique and decide the class

An app's class SHALL come only from matched modules that declare `install`. Catalogue loading SHALL report an error diagnostic for two modules that declare `install` and claim the same source identity with different install refs for one OS. Apply SHALL skip such an app with reason `conflicting_install_claim` and SHALL NOT pick a winner. Validation SHALL require a Flatpak module's restore targets to sit under `~/.var/app/<ref>/`.

#### Scenario: A config-only module shares an identity
- **WHEN** `git` declares `install` and `git-bash` declares only `restore`, and both match `Git.Git`
- **THEN** validation SHALL pass and the app's class SHALL come from `git` alone

#### Scenario: Conflicting claims are reported and never decided at run time
- **WHEN** two modules match the same winget ref and declare different `platforms.linux.install.ref`
- **THEN** catalogue loading SHALL report a `conflicting_install_claim` error naming both modules
- **AND** apply on Linux SHALL skip the app with reason `conflicting_install_claim`

### Requirement: Host config replaces Windows config for mapped modules

On a non-Windows host X, apply and verify SHALL replace the schema-v1 restore and verify entries of each module that declares `platforms.X` with its `platforms.X` entries over the bundle's payload, removing the module's own verify entries by content. They SHALL drop every Windows-only entry: a registry type or a `%VAR%` path. Schema-v2 `configCaptures` SHALL NOT be projected: their restore entries come from the catalogue generation that the compatibility resolver picks for a host instance, and a generation chain describes one OS's layout.

#### Scenario: A module without host config entries
- **WHEN** a captured module has only Windows-path entries and no `platforms.linux.restore`
- **THEN** apply on Linux SHALL carry no settings for it and SHALL warn `config_not_carried` naming the module

#### Scenario: A registry module on Linux
- **WHEN** a captured module has a `registry-import` restore entry and a `registry-key-exists` verify entry
- **THEN** apply and verify on Linux SHALL drop both, SHALL name the module in `config_not_carried`, and verify SHALL report no registry failure

#### Scenario: A module's Windows verify does not survive on Linux
- **WHEN** a captured manifest holds the `command-exists code` verify entry of a module that declares `platforms.linux.verify`
- **THEN** verify on Linux SHALL check only the `platforms.linux.verify` entries for that module

#### Scenario: Restore stays safe
- **WHEN** a Linux restore entry targets an existing file
- **THEN** restore SHALL back it up first and SHALL run only with `--enable-restore`

#### Scenario: A schema-v2 config set from another OS is not projected
- **WHEN** a Windows capture with a schema-v2 `configCaptures` set is applied on Linux with `--enable-restore`
- **THEN** apply SHALL NOT rewrite the set's generation entries for Linux
- **AND** a generation target that does not resolve to an absolute host path SHALL NOT be written
