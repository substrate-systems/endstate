Each slice ships alone, in this order. Each has a test for every scenario of its spec, and updates `readme.md`, `docs/contracts/cli-json-contract.md`, the usage text and the advertised flags in the same commit. The GUI repository mirrors the contract.

## 1. Slice: reasons, names and what nothing restores (small)

- [x] 1.1 Add `configModules[].reason` for all module schemas. Test that no existing cause is left without a code.
- [x] 1.2 Compute `configModules[].byHand` from the finished bundle. Test that the eight Windows settings modules do not get it.
- [x] 1.3 Fill `actions[].reason` in `plan` for apps that the catalogue skips, as `apply` does.
- [x] 1.4 Name a skipped distribution package by its module, then by the package catalogue, then by the package name without the manager.
- [x] 1.5 Remove `--discover` from the advertised flags and the usage text. Keep parsing it.

## 2. Slice: what arrives on another system (medium)

- [x] 2.1 Pass the target to the loading and the placement of a file. Keep the saved modules before the loading step drops them.
- [x] 2.2 Add `plan --target`. Turn off the queries that placement makes on Linux, skip native packages there, and return after placement.
- [x] 2.3 Add to `plan`: `unmapped`, `dependencies`, the warning about restore entries without a module, and the row for manual apps on Linux and macOS. Count only the entries that `apply` keeps for the system. Add `modules[]` for `--target`.
- [x] 2.4 Fill `settings[]` as if the apps that install were there and had no saved values.
- [x] 2.5 Test all nine pairs of systems against `plan` on that system, with working installers, a playback device, the native packages on offer and none of the apps. Only `mapping.native`, the reason `handler_unavailable` and the list `settings[].playbackDevices` may differ. The test must fail when one of the four native apps shows as installing. Repeat it for a file that names no source system and holds a manual app.
- [ ] 2.6 In the GUI repository, after 4.1: check the advertised flag, then call once for each system shown.

## 3. Slice: leave out by name (small)

- [x] 3.1 Add `--exclude` with the token rules of `--only`, after `--only` and after the merge of `--update`.
- [x] 3.2 Test on Windows, Linux and macOS, and read the bundle itself for files and preferences of an excluded module.
- [x] 3.4 Find the owners of a module with the one function of `apply --only`: by the package, else by the whole name. Take out a module when all its owners are left out, and warn when it stays.
- [x] 3.6 Test over the whole catalogue on each system, with every kind of package and two copies of one app: a save with `--exclude` is the save without it, minus the left-out apps, minus the modules of which all owners are left out. Test that a restore on each system brings the same for the rest.
- [x] 3.5 Add `configModules[].neverShared`, so that the app can say before sharing what a shared file never holds.
- [x] 3.7 Add `appsIncluded[].names` and `keepsSettingIds`, and `features.captureNames`. Test that `--exclude` does with each app what `keepsSettingIds` says, on each system, and that a name of two apps is at neither.
- [ ] 3.3 In the GUI repository: check the advertised flag, then capture again with `--exclude`. Test that the result starts no automatic upload and no question about it. Test that it cannot be saved over the file of the scheduled checks (the baseline), and that saving it elsewhere does not change the baseline. Test that the manual upload button is absent for this result.

## 4. GUI repository, before 2.6 (small)

- [ ] 4.1 Keep and delete the cached file as decision 1 says. Test that it survives a save, a change of page, and an upload or confirmation that still holds it.
