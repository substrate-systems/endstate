Each group starts with its failing tests. The contracts and `readme.md` change with the code.

## 1. Packages

- [ ] 1.1 Pure check of each source by its own reference; a source that does not answer fails only its apps, with its own reason
- [ ] 1.2 `version` and `otherSource` on rows and item events, for each driver
- [ ] 1.3 Earlier pins in `releaseinputs`; a test that a changed pin keeps the old one
- [ ] 1.4 Refuse a reference that starts with `-`

## 2. What a person can see

- [ ] 2.1 `restoreEntries` in `plan` for restore entries and legacy lanes, with both places of a Flatpak app
- [ ] 2.2 Rows for config sets and `homeManager`; the list in apply, restore and rebuild
- [ ] 2.3 Refuse includes from a network share
- [ ] 2.4 Plan and preview look up no other network path

## 3. Filter

- [ ] 3.1 Without a filter: the same writes as before, for saves of every earlier shape
- [ ] 3.2 With a filter: ownership for each entry, in v1 manifests and v2 lanes
- [ ] 3.3 `_manifest`, the empty filter, the warning, ids that start with `_`
- [ ] 3.4 `homeManager` in apply, preview, rebuild and verify; refuse config sets that would drop files

## 4. Corrections after the design review

- [ ] 4.1 A filter without `_manifest` leaves `verify` entries on a network share unchecked, in `verify` and `rebuild`; `plan` names their paths
- [ ] 4.2 `folder` on rows of `restoreEntries`; the rows of `homeManager` say what they do by their type alone
- [ ] 4.3 `--restore-filter=<value>` and `--only=<value>`
- [ ] 4.4 Contract: `settings[]` as the second list, what `target` and `module` confirm, and `--only` with entries without `fromModule`
- [ ] 4.5 Client contract: `plan` before a preview of someone else's setup, one choice for `_manifest`, no filter for the person's own save
- [ ] 4.6 Proposal, design and specs without the package lookup in `plan`, with every change on purpose

## 5. Corrections after the second review

- [ ] 5.1 `--only` selects exactly the rows of an id; rows with one id keep their own version and source
- [ ] 5.2 A `registry-import` file hides no key section, in the restore, the preview and the staging of a revert
- [ ] 5.3 One package reference for an app on one system; manual apps in every lane
- [ ] 5.4 `folder` and the check of a source from the entries of an archive
- [ ] 5.5 `--no-restore` leaves network paths unchecked; `networkPaths` in `plan`
- [ ] 5.6 The target of a Home Manager file, and no `otherTarget` in `restore`
- [ ] 5.7 No control characters in output for people; `all` is no Chocolatey reference
- [ ] 5.8 An extraction holds the manifest and the metadata that a reader of the archive gets
- [ ] 5.9 No setup of Nix for a list with only manual apps on macOS
- [ ] 5.10 Tests: a stopped restore that ends with another filter, a revert after a filter, an older save whose module changed its target

## 6. Release

- [ ] 6.1 With `undo-every-restore`: an entry without a module and with `backup: false` is undone
- [ ] 6.2 `features.restoreFilter`, as the last commit
