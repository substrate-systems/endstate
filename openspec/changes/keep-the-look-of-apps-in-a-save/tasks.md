In each slice, write the test of a scenario first and see it fail. The commit that changes a field also changes the contract.

## 1. Slice: the answer of a capture (small)

- [x] 1.1 Let `capture` use the icon and maker readers of `scan`, on Windows, Linux and macOS.
- [x] 1.2 Add `version`, `maker` and `icon` to `appsIncluded[]`, with the rules for `--share`, `--sanitize`, `--portable` and `--update`.
- [x] 1.3 Update `cli-json-contract.md` and `gui-integration-contract.md`.

## 2. Slice: the save (medium)

- [ ] 2.1 Write makers and icons into the bundle, with a limit for one icon and for all.
- [ ] 2.2 Keep those of the earlier save in `--update`, for apps that stay.
- [ ] 2.3 Read them back as the data of a stranger. Test a wrong, a huge, a linked and a doubled entry, also with `apply`.
- [ ] 2.4 Give them in `plan` and `profile inspect`.
- [ ] 2.5 Update `profile-contract.md`, `cli-json-contract.md` and `gui-integration-contract.md`.
- [ ] 2.6 Open such a save with the last released engine: `plan`, `apply --dry-run` and `verify`.
- [ ] 2.7 Measure the size and the time of a save with 100 apps.

## 3. Release

- [ ] 3.1 Make a save on a Windows computer and look at its icons in `plan`.
- [ ] 3.2 Get an independent review of the whole diff.
