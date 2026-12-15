## Why

Endstate's direction is to move a person's machine state between machines and
operating systems, and Windows-to-Linux moves are the stated next step. Today
the engine cannot do it. Package identity never crosses package-manager
boundaries. Capture on Linux reads only the Nix set and fails when Nix is
absent. The module catalogue matches and restores only Windows paths. The
manifest has no Linux channel for desktop applications.

This change makes a Windows or WSL machine's captured state apply on any
Linux distribution. It uses two distribution-neutral channels: Nix for
command-line and developer tools, which is the shipped Linux realizer, and
Flatpak for desktop applications. Nix-built desktop applications do not load
the host's GPU driver on a non-NixOS host. Flathub's GL extensions follow the
host driver. So desktop applications go through Flatpak.

## What Changes

- **Apply runs a capture from another OS as-is.** There is no conversion
  step and no target bundle. On host OS X, `apply`, `verify` and `plan`
  resolve each app that has no `refs[X]` through the catalogue, by package
  identity only. A mapped app takes the module's install ref and driver for
  that run. An unmapped app is reported `skipped` with reason
  `unsupported_on_<os>` or `no_package_identity`, never guessed. A lossy app
  requires explicit approval. The preview shows the module's note and available alternatives. `apply --dry-run` on the target is the preview.
  `apply --only <id[,id...]>` (change `apply-app-subset`) moves one app or a
  few.
- **Cross-OS mapping as catalogue data.** A module may declare a `platforms`
  block, keyed by `windows`, `linux` or `darwin`. Each entry gives the install
  ref there (for Linux, a nixpkgs attribute or a Flathub application ID with
  `driver: "flatpak"`), the mapping class, and any portable settings. Each setting declares the permitted values and local target for each supported system. The mapping lives in
  `modules/apps/<id>/module.jsonc`, not in code. This change fills Linux data
  only.
- **New Flatpak driver on Linux.** It is an additive per-package lane beside the
  Nix realizer, the same shape as the Brew lane on macOS. It detects, installs
  (`--user`, Flathub) and enumerates for capture.
- **Apply on Linux respects what the host already has.** An app the host
  already provides is reported `present` and not installed again. The host
  provides it when a distribution package named in the app's catalogue
  `equivalents`, or any Flatpak installation, already holds it.
- **More Linux capture sources.** Linux capture also reads Flatpak installs and
  the manually installed packages of the host's distribution manager (apt,
  dnf, pacman). The distribution packages are recorded in a separate
  `sourceInventory` section. On any host, apply resolves each package that a
  catalogue module's `equivalents` lists to that module's install, and the
  host check reports it present where the distribution already holds it.
  When Nix is not installed but another source answers,
  capture no longer fails. An installed Nix that fails still fails capture.
- **Unrealizable Nix attributes are filtered before the switch.** Nix apply is
  all-or-nothing, so one missing or unfree attribute would otherwise install
  nothing. Apply evaluates each attribute's availability with the realizer's
  own settings first. It reports each failure as a visible `failed` item, and
  realizes the rest in one generation.

- **Reversible preferences.** A capture carries selected values with package ownership.
  Apply records previous values or absence before writing. Verify reports drift and rollback checks for later edits.
- **Native packages.** The installed catalogue selects a distribution package.
  PackageKit checks availability and previews the transaction. An application choice grants no administrative permission.

## Out of scope

- Unattended administrative changes and automatic adoption of vendor repositories.
- Translating settings between different applications, for example Lightroom
  presets to another raw editor. Such an app is `unsupported`, or `lossy` with
  the reason stated.
- macOS and Windows mapping data. The data shape and the resolver cover them;
  only Linux entries are filled now.

## Impact

- Specs:
  - New `cross-os-transfer`.
  - `multi-driver-package-management` adds the Flatpak lane and host
    equivalents.
  - `nix-package-backend` adds the pre-switch availability filter.
  - `nix-package-capture` adds Linux capture sources and narrows the no-Nix
    failure.
- Code:
  - `internal/manifest`: the app `equivalents` field, the `sourceInventory`
    section, and the validator.
  - `internal/driver/flatpak`: the new driver.
  - `internal/commands`: the backend registry, the apply lanes, capture, and
    host-OS resolution in apply, verify and plan.
  - `internal/modules`: the `platforms` schema, its validation and the
    host-OS resolver.
  - `internal/bundle`: the host config projection.
  - The catalogue data under `modules/apps`.
- CLI JSON contract additions in `docs/contracts/`
  - Drivers on item events and actions: `catalog` (an app the catalogue
    could not place on the host), `flatpak`, and `apt`, `dnf` or `pacman`
    for a host-provided app.
  - Reasons: `no_package_identity`, `unsupported_on_<os>`,
    `conflicting_install_claim`, `duplicate_package`, `ambiguous_install`,
    `host_provided`, and the Nix availability reasons `not_found`, `unfree`,
    `broken`, `insecure`, `unavailable` and `eval_failed`.
  - The `mapping` object (`class`, `moduleId`, optional `note`) on apply
    actions, verify results and plan actions.
  - Warnings: `source_inventory_unmapped`, `config_not_carried`,
    `module_catalog_unavailable`, `host_check_unavailable`,
    `availability_check_failed` and `capture_source_unavailable`.
  - Manifest: the app `equivalents` field, `driver: "flatpak"`, the
    top-level `sourceInventory`, and the validation codes
    `FLATPAK_DRIVER_REQUIRES_LINUX_REF` and `UNSUPPORTED_PACKAGE_MANAGER`.
  - Catalogue diagnostics: `invalid_platform` and
    `conflicting_install_claim`.
- The desktop client reads engine results and saves destination choices in a dependent delivery.
