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
- [x] 5.2 On a non-Windows host, replace captured config entries with `platforms.<os>.restore`/`verify` over the bundle's payloads; drop Windows-only entries (registry types and `%VAR%` paths); replace the module's own verify entries; warn `config_not_carried`; the expander uses the same entries
- [x] 5.3 On Windows, a module without `platforms.windows.install` installs its single `matches.winget` package; several packages skip with `ambiguous_install`
- [x] 5.4 Decide schema-v2 generation config sets (`configCaptures`) across OS: not projected; a per-OS generation chain is a module schema change (design D4, spec carve-out)
- [ ] 5.5 Apply the contract additions listed in the proposal's Impact to `docs/contracts/` once the operator approves the protected edit

## 6. Catalogue data
- [x] 6.0 Nix refs in `platforms.<os>.install` are bare attribute names; validation rejects a flake reference
- [ ] 6.1 Add `platforms.linux` to the modules a typical developer capture needs; seed candidates from Repology for review only

## 7. Proof
- [x] 7.1 Unit tests named in design "Proof plan"
- [ ] 7.2 End-to-end: capture a Windows host, then run `apply --dry-run` and `apply` with the bundle on a Fedora host; no duplicates, `host_provided` where expected, no drift for exact apps; record the dry-run output as evidence
