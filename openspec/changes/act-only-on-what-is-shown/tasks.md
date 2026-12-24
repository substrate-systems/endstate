Each group starts with its failing tests. The contracts and `readme.md` change with the code.

## 1. Packages

- [x] 1.1 Pure check of each source by its own reference; a source that does not answer fails only its apps, with its own reason
- [x] 1.2 `version` and `otherSource` on rows and item events, for each driver
- [x] 1.3 Earlier pins in `releaseinputs`; a test that a changed pin keeps the old one
- [x] 1.4 Refuse a reference that starts with `-`

## 2. What a person can see

- [x] 2.1 `restoreEntries` in `plan` for restore entries and legacy lanes, with both places of a Flatpak app
- [x] 2.2 Rows for config sets and `homeManager`; the list in apply, restore and rebuild
- [x] 2.3 Refuse includes from a network share
- [x] 2.4 Plan and preview look up no other network path

## 3. Filter

- [x] 3.1 Without a filter: the same writes as before, for saves of every earlier shape
- [x] 3.2 With a filter: ownership for each entry, in v1 manifests and v2 lanes
- [x] 3.3 `_manifest`, the empty filter, the warning, ids that start with `_`
- [x] 3.4 `homeManager` in apply, preview, rebuild and verify; refuse config sets that would drop files

## 4. Corrections after the design review

- [x] 4.1 A filter without `_manifest`, or `--only` alone, leaves out the `verify` entries of the setup itself, in `verify` and `rebuild`; `plan` names their paths on a network share
- [x] 4.2 `folder` on rows of `restoreEntries`; the rows of `homeManager` say what they do by their type alone
- [x] 4.3 `--restore-filter=<value>` and `--only=<value>`
- [x] 4.4 Contract: `settings[]` as the second list, what `target` and `module` confirm, and what `--only` does with entries that name no module
- [x] 4.5 Client contract: `plan` before a preview of someone else's setup, one choice for `_manifest`, no filter for the person's own save
- [x] 4.6 Proposal, design and specs without the package lookup in `plan`, with every change on purpose

## 5. Corrections after the second review

- [x] 5.1 `--only` selects exactly the rows of an id; rows with one id keep their own version and source
- [x] 5.2 A registry file is checked in the restore, the preview and the staging of a revert
- [x] 5.3 One package reference for an app on one system; manual apps in every lane
- [x] 5.4 `folder` and the check of a source from the entries of an archive
- [x] 5.5 `--no-restore` leaves network paths unchecked; `networkPaths` in `plan`
- [x] 5.6 The target of a Home Manager file, and no `otherTarget` in `restore`
- [x] 5.7 No control characters in output for people; `all` is no Chocolatey reference
- [x] 5.8 One name for an entry of an archive in every reader and in the extraction; two manifests are refused
- [x] 5.9 On a Mac, the route and the setup of Nix stay as they were
- [x] 5.10 Tests: a stopped restore that ends with another filter, a revert after a filter, an older save whose module changed its target
- [x] 5.11 The result and an event of `restore`, `apply` and `rebuild` name an entry whose registry file is refused, and the line
- [x] 5.12 A restore takes the steps of a revert before it writes a registry key; keys directly below the hive are put back
- [x] 5.13 `plan` takes `--restore-filter`, and `_manifest` brings what a setup writes itself into a run with `--only`
- [x] 5.14 One answer of `plan` and `apply --dry-run`, compared over the fixtures of the older tests
- [x] 5.15 A row for each file that `homeManager.secrets` places, without a source
- [x] 5.16 `sourceLeadsTo` for a source that a link takes out of the setup, junctions included. No look behind a link to a network share
- [x] 5.17 No rows for `homeManager.secrets` that no configuration would place, and the warning `home_manager_secrets_not_placed`
- [x] 5.18 An include that leads to a network share is not opened
- [x] 5.19 One function answers for each path of a setup whether it leads to a network share; sources, includes, metadata, `verifyPath` and `verify` entries ask it
- [x] 5.20 A preview of a `copy` whose source is a link gives the refusal of the run
- [x] 5.21 Name the module of an entry in an archive by the archive alone, and read no source behind a link beside it
- [x] 5.22 Look up no path of an export on a network share in `export-config --dry-run` and `validate-export`
- [x] 5.23 A dry run evaluates no `homeManager.flake` or `homeManager.config`, and says so in the row, the result and one warning
- [x] 5.24 `validate-export` reports a source outside the export folder as an error, also for an optional entry
- [x] 5.25 Name in one warning the files that includes bring from outside the folder of the setup
- [x] 5.26 Refuse `--target` for every command but `plan`, and read a value after an equals sign for each option that has one

- [x] 5.27 Count an entry of an older save for the module that had its target in a released version, with a list that a tool writes and a test checks
- [x] 5.28 Give the reason for each setting of an older save that a restore leaves alone
- [x] 5.29 Check a config set and a restored computer only for the files that the save holds
- [x] 5.30 Leave a registry key alone that an exception names below a target of today

## 6. Release

- [x] 6.1 With `undo-every-restore`: an entry without a module and with `backup: false` is undone
- [x] 6.2 `features.restoreFilter`, as the last commit
