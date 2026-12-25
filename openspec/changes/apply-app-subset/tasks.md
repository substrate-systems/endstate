# Tasks: apply-app-subset

## 1. Engine

- [x] 1.1 `apply.go`: parse/normalize the id list; validate against manifest apps (unknown ids named in the error, zero-selection rejected); reject `--only` + `--prune`; filter the manifest app set before planning
- [x] 1.2 `cmd/endstate/main.go`: `--only` flag parsing + help text (protected area — this change is the explicit instruction)
- [x] 1.3 `capabilities.go`: add `--only` to `commands.apply.flags`
- [x] 1.4 Tests: subset plan/execution counts, dry-run subset, restore scope follows subset, unknown-id error, empty-selection error, only+prune rejection, capabilities flag advert — hermetic, table-driven

## 2. Contract docs

- [x] 2.1 `docs/contracts/cli-json-contract.md`: apply synopsis + `--only` flag documentation

## 3. Verification

- [x] 3.1 `cd go-engine && go test ./...`
- [x] 3.2 `npm run openspec:validate`

## 4. GUI (separate endstate-gui change, after engine ships)

- [ ] 4.1 Per-app checkboxes in setup-flow preview (reuse the save-flow capture-curation checkbox pattern), gated on `commands.apply.flags` containing `--only`
- [ ] 4.2 Pass `--only` with the checked ids on apply

## 5. Every planned row can be selected

- [x] 5.1 Accept the IDs of rows from the source inventory in `apply`, `rebuild` and `verify`, and add `--only` to `plan`, also with `--target`
- [x] 5.2 Name the row that carries a shared package in `mapping.carriedBy`
- [x] 5.3 Limit saved files to the modules of the selected apps, also for apps without a Windows package, and not by a path on the computer
- [x] 5.4 Test over random files and choices: for each set of rows, the run has exactly these rows
- [x] 5.5 Bring exactly the settings of the selected apps, by the file and the catalogue only. Accept the IDs of the file's modules for settings of no app, and warn about what stays out. Test it over random files
- [x] 5.6 Send `manifest.hash` from `plan`, `apply` and `verify`, with included files in the hash
- [x] 5.7 List the rows of `configModules` in `plan` with the code of `apply` and `verify`, also with `--target`
- [x] 5.8 Count a module of no app that `--restore-filter` names as named by `--only`, for the released desktop app
- [x] 5.9 Decide with one function which app the settings of a module belong to: by its package, else by its name. Test it over the catalogue, for each package and a variant of it
- [x] 5.10 Test over the catalogue, for every kind of file on every system: a run that names all rows and modules is the run without both flags, and a run without one app differs only in its row and in the settings that it alone owns
- [x] 5.11 Name the module in `standsFor` of a row that stands for the settings of an app that the file does not list
- [x] 5.12 Bring the own part of a setup whole, and with a list only with `_manifest`: entries that no module of the catalogue confirms, and all of `homeManager`
- [x] 5.13 Add `--show-left-out` to `plan` and `apply --dry-run`. Test over generated files and lists on three systems: the selected rows are those without the option, the reasons are the same for all lists, and no row is missing
- [x] 5.14 Add `--expect-manifest-hash` to `apply`, with the error code `MANIFEST_CHANGED`
- [x] 5.15 Test that the rows of the `homeManager` configuration, its events and what the run does say the same, for filters and lists, in `plan`, a dry run and `apply`; `verify` checks what `apply` brings
- [x] 5.16 Work out `selected` once, from the lists and the setup, for all four lists. Test it against the text of the contract over generated setups, with every app installed and with none
- [x] 5.17 Select the entries of `verify` as the restore entries: with their module, or as a part of the own part, in `verify` and `rebuild`
- [x] 5.18 Say `target_collision` for a set that the lists leave out, by the text of the setup alone
- [x] 5.19 Take `--show-left-out=true` in `plan` and `apply` alike, and refuse it and `--expect-manifest-hash` in every command that does not follow them
