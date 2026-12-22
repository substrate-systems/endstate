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

## 4. Release

- [ ] 4.1 With `undo-every-restore`: an entry without a module and with `backup: false` is undone
- [ ] 4.2 `features.restoreFilter`, as the last commit
