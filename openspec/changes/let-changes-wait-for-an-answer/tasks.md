Each slice fits one lane. In each, write the test of a scenario first and see it fail. The commit that changes a field, an outcome or an error also changes the named contract section.

**Before slice 1:** the fix of the upload queue is in. **Before slice 2:** slice 5 of `show-changes-since-a-save`, for the ID. **Before slice 4:** its slices 1, 2 and 6.

The slices run in this order, and each is safe to release alone.

## 1. Slice: a fake service and the real push code (medium)

- [ ] 1.1 Build a fake service for tests over HTTP. It keeps six versions of each backup after a commit, and one shared limit that also counts a version on its way. Its list has the last changed backup first.
- [ ] 1.2 Give it faults: no connection, a lost answer after each kind of request, an expired sign-in, no room, and no `version-create-operation-replay-v1`.
- [ ] 1.3 Run today's `schedule run` against it through the real push code. Write down as a test that automatic saves push out a save of the person today. Slice 3 turns that test around.

## 2. Slice: the copy of the last save by hand (medium)

- [ ] 2.1 Add `automatic.json` and the copy. Test this computer, another one, and an older save with and without the name of this computer. Test an automatic save, a manifest that somebody wrote, and one that needs a folder beside it. Test each before and after the first copy.
- [ ] 2.2 Test a registered file that is missing or overwritten, and an older engine in between, down and up again.
- [ ] 2.3 Mark each automatic save with `automatic`. Report `baselineFile`, `needsSave` and `dailyBackup`, which is always `as_before` in this slice.
- [ ] 2.4 Contracts: `cli-json-contract.md` (`schedule`), `profile-contract.md` (`automatic`).

## 3. Slice: automatic saves get their own backup (medium)

- [ ] 3.1 With a copy, upload automatic saves only to the automatic backup, and report `own_backup`. Never write its ID into `backupId` of `config.json`. The baseline still moves as today.
- [ ] 3.2 Create the backup in the run of its first upload. Test a lost answer, a failed upload after it, a deleted and a renamed backup.
- [ ] 3.3 Add `no_room`. Test a service without a limit, and a save that fits on the next day.
- [ ] 3.4 Keep pushes by hand and `--backup-id` away from automatic backups. Leave these out of "the only existing backup" too.
- [ ] 3.5 Test through the real push code, also with each fault of 1.2: ten automatic saves leave the six versions of the person.
- [ ] 3.6 Contracts: `cli-json-contract.md` (`schedule`, `--backup-id`, `backup push`, error codes), and section 9 of `hosted-backup-contract.md`: the first automatic upload may create a backup, and the engine plans for six versions.

## 4. Slice: the change waits, and the check finds more (large)

- [ ] 4.1 Compare with the copy, and never change it in a run. In the same commit, put gone, new and moved apps into the set. Keep five automatic saves, in a folder that one constant names.
- [ ] 4.2 Store the uninstall key with an app of the set. Test each row of the table in decision 2. Also test an app that `verify` and the comparison both report, a setting that changes twice, and an entry that is not checked for one day.
- [ ] 4.3 Store in `backup push` what went up. Test a dropped upload with a save by hand that went up, and with one that did not.
- [ ] 4.4 Fail the run with `CAPTURE_FAILED` when a source fails, also only during the capture. Test that waiting uploads still go up. A removed package manager and a skipped uninstall list must not fail it.
- [ ] 4.5 Leave out the apps in `leftOut`, also one that is no longer installed.
- [ ] 4.6 Add `unanswered`. Test each row of the table in decision 5, and each line under "What happens to" that the engine decides.
- [ ] 4.7 Contracts: `cli-json-contract.md` (`schedule`), `gui-integration-contract.md`.

## 5. Desktop repository

- [ ] 5.1 At the first start with this engine, register the file in `scheduleManifestPath` once. Needs slice 3.
- [ ] 5.2 After each full save by hand, also one that goes only to the cloud, keep the file and register it. Never register a file made to share or to move to another system. Show a failed registration, and never register the older file after it.
- [ ] 5.3 In `driftStateFromStatus`, keep the open changes and the upload apart, and show both. Test open changes with an expired sign-in, a missing subscription, no connection, `no_room`, an error and a failed run.
- [ ] 5.4 Show a last run that is older than the interval, `needsSave`, and `as_before` with its remedy: save once by hand.
- [ ] 5.5 Give `baselineFile` to `scan --manifest`.
- [ ] 5.6 Say in the backup list and the restore window which backup holds automatic saves. Do not select one without versions.
- [ ] 5.7 Mirror `hosted-backup-contract.md`. Update `ux-engine-contract.md`, and the specs `engine-drift-detection` and `automatic-backup`.

## 6. Proof

- [ ] 6.1 With an account for tests on the running service: two backups keep their versions apart, and six stay after a commit.
- [ ] 6.2 On one Windows and one Linux computer, run the check on two days with automatic backup on. Remove one app, add one and update one. All three must still wait on the second day. The save by hand must still be in the cloud, and the automatic one beside it.

## 7. Archive

- [ ] 7.1 `add-linux-product-parity` also changes "Drift checks are scheduler-invoked, not resident" and is still open. Whichever change is archived second takes over the scenarios of the other. Its scenario "Scheduled Cloud delivery selects a backup" then follows `automatic-saves`.
