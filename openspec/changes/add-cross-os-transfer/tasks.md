## 1. Schema and validation
- [x] 1.1 Module `platforms.<os>` schema (`class`, `install`, `equivalents`, `note`, `restore`, `verify`) and validation, `install` optional for config-only modules, including the duplicate-claim rule over modules that declare `install` and the Flatpak target rule
- [x] 1.2 Manifest: app `equivalents`, accept `driver: "flatpak"` with `refs.linux`, top-level `sourceInventory`

## 2. Flatpak driver and host equivalents
- [x] 2.1 `internal/driver/flatpak`: Detect (any installation), Install/Uninstall (`--user`), enumerate (user and system); Flathub remote `--user`
- [x] 2.2 Register in the Linux registry; partition flatpak apps before the Nix lane; missing binary is a visible skip with a remediation (no root, an exception to bootstrap consent)
- [x] 2.3 Read-only host check, used by apply and by verify, of `equivalents` (rpm/dpkg/pacman by os-release) and Flatpak installations -> `present`/`host_provided`
- [x] 2.4 Mixed-backend rollback: remove the Flatpak apps a run added, beside the Nix rollback (today rollback composes only the Brew lane)

## 3. Nix pre-switch filter
- [x] 3.1 One evaluation of the attributes to add; report unavailable ones as `failed` with the reason; realize the rest atomically

## 4. Linux capture sources
- [x] 4.1 Union Nix, Flatpak and the distro manager's manual installs (`sourceInventory`); Nix absent -> unavailable; installed Nix failing -> top-level error

## 5. Apply-time resolution for the host OS
- [x] 5.1 `platforms.<os>` for windows, linux and darwin; resolve apps without `refs[<host>]` through the catalogue in apply, verify and plan, by package identity only; skips with `unsupported_on_<os>`, `no_package_identity`, `conflicting_install_claim`, `duplicate_package`; `mapping` on actions and the lossy note in item events; `apply --dry-run` is the preview; `apply --only` per `apply-app-subset`
- [x] 5.2 For legacy inputs with no source OS on a non-Windows host, replace captured config entries with `platforms.<os>.restore`/`verify` over the bundle's payloads; drop Windows-only entries (registry types and `%VAR%` paths); replace the module's own verify entries; warn `config_not_carried`; the expander uses the same entries
- [x] 5.3 On Windows, a module without `platforms.windows.install` installs its single `matches.winget` package; several packages skip with `ambiguous_install`
- [x] 5.4 Decide schema-v2 generation config sets (`configCaptures`) across OS: not projected; a per-OS generation chain is a module schema change (design D4, spec carve-out)
- [x] 5.5 Document the command, capture and rollback contracts.

## 6. Catalogue data
- [x] 6.0 Nix refs in `platforms.<os>.install` are bare attribute names; validation rejects a flake reference
- [x] 6.1 Add `platforms.linux` to the modules a typical developer capture needs; seed candidates from Repology for review only

## 7. Proof
- [x] 7.1 Unit tests named in design "Proof plan"
- [x] 7.2 Prove a Windows app capture on Fedora. Record the preview, apply a selection, verify host packages, repeat without duplicates and undo.
- [x] 7.3 Repeat with a Windows portable bundle containing a supported preference. Check the return transfer under 8.6.

## 8. Destination choices and reversible state
- [x] 8.1 Require consent for lossy matches and alternatives and keep the decision outside the source capture.
- [x] 8.2 Restore a bounded editor preference, verify drift and undo the latest run while preserving unrelated edits.
- [x] 8.3 Install the catalogue with the Unix CLI and expose managed executables without replacing existing commands.
- [x] 8.4 Prove native package selection, simulation, authorization and undo across distribution families.
- [x] 8.5 Verify device and desktop preference ownership, including missing targets.
- [x] 8.6 Prove both transfer directions with installed clients and verify the desktop workflow.

## 9. Editor preferences
- [x] 9.1 Add the `choice` value type and the editor preferences of VS Code, VSCodium, Cursor and Zed, with unit and command tests.
- [x] 9.2 Allow a `choice` on INI targets, keep an INI byte order mark, and add the preferences of Flameshot, KeePassXC and OBS Studio, with their Linux package mappings and unit tests.
- [x] 9.3 Leave a running app that writes its settings file from memory unchanged in apply, plan and undo, with unit and command tests.
- [x] 9.4 Give INI files back byte for byte on undo, create no settings file beside an older one that the app still moves, and read a Flatpak settings file only from an installed Flatpak, with unit and command tests.
- [x] 9.5 Decide every state of a preference in one table (design D4). Read and write the settings file of the installed copy, name the distribution packages of the editors, follow each app's own condition for moving an older file, keep an undo open over a file that does not parse, and give each unread preference one notice with a next step, with unit and command tests.
- [x] 9.6 Ask the destination for the packages that its own module names and for their versions. Install the Flatpak beside a copy that Endstate does not manage and name both in one warning, let preferences and whole files follow the outcome of the install step, tell a failed package query from an absent package, never repeat an undone change, name an app that Windows lists without a package, read the copy that has a settings file, keep an earlier value when there is no settings file, and let a file that cannot be read hold back only its own app in an undo, with unit and command tests named in the table of design D4.
