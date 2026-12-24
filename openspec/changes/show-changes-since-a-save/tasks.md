Each slice fits one lane. In each, write the test of a scenario first and see it fail. The commit that changes a command, field, event, error or warning also changes the named contract section. For a command it also changes `readme.md`, the usage text and the advertised flags.

Slices 0 to 4 can start at the same time. Task 4.5 needs slice 2. Slice 5 needs 1. Slice 6 needs 5 and the answer of slice 0. Slice 7 needs 2, 3 and 6.

The uploads of the daily check stay as they are. No slice here touches them.

## 0. Slice: do two readings of an unchanged computer agree? (small)

- [ ] 0.1 On clean virtual machines with Fedora and Ubuntu, install a few apps from the distribution, Flatpak and Nix. Run `capture --json` twice, then again after a restart. Compare the apps, sources and versions in `discovery` of the answer. The save itself does not name the source.
- [ ] 0.2 Do the same on Windows with Winget, Chocolatey and one app with its own installer. Use `--pin`, because a save without it holds no version from the package manager. Use a clean machine in CI or a test computer. Never capture the apps of a person for this.
- [ ] 0.3 For each difference, decide with its cause: read it another way, or call that version unreadable. When an app itself comes and goes between two readings, stop and change the design.
- [ ] 0.4 Keep the outputs as fixtures with invented names, and a test that reads them twice.

## 1. Slice: the version that a save saw (small)

- [x] 1.1 On macOS, change `verifyPackageLane`: another version of a Homebrew app passes. Keep the test that a held Winget and Chocolatey version fails. For Flatpak on Linux, add a test that it passes already.
- [x] 1.2 Write `seenVersion` and `seenSource` in captures on Windows, Linux and macOS. On Linux take both from the evidence of the discovery. Test a dnf app that the catalogue maps to a Flatpak, and one that it maps to Nix.
- [x] 1.3 Stop writing `version` for Nix, Homebrew and Flatpak. Give the warning `pin_not_supported` for `--pin` there.
- [x] 1.4 Drop both fields with `--share`, `--portable` and `--sanitize`. Test the bytes of the finished file.
- [x] 1.5 Test that the manifest type of today loads a new save, and that `apply` ignores both fields.
- [x] 1.6 Contracts: `cli-json-contract.md` (`capture`, `verify`, warnings), `profile-contract.md` (app fields).

## 2. Slice: one run of the package managers at a time (medium)

- [x] 2.1 Add the lock in the fixed folder. Test two processes, a command inside another one, a killed process and a lock file that cannot be created.
- [x] 2.2 Test that the folder does not change with `ENDSTATE_STATE_ROOT` or an XDG variable.
- [x] 2.3 Take the lock once per command in `capture`, `apply`, `verify`, `plan`, `rebuild`, `restore`, `rollback` and `native`, before `machine-state.lock`. Test a second command between two installations, and `rollback` during `apply`.
- [x] 2.4 Send the `waiting` event after `phase`. Test that stopping a waiting `apply` changes nothing.
- [x] 2.5 In `schedule run`, take it before `run.lock` and before the result `running`, with the limit of one hour. Test that a busy run leaves the last result, that `schedule enable` works during the wait, and that an upload does not hold the package managers.
- [x] 2.6 Keep validation runs inside their own folders. Test that they do not touch the lock of the user.
- [x] 2.7 Contracts: `event-contract.md` (new event), `cli-json-contract.md` (error codes, `schedule`). Say that another user is not covered.

## 3. Slice: read an icon safely (medium)

- [x] 3.1 Add one function that takes a file and gives a PNG within the limits. Test PNG, `.ico` with PNG and bitmap pictures, `.exe` and `.dll`. Also test a cut file, a loop in the resources, a huge claimed size, a folder, a pipe and SVG.
- [x] 3.2 Add a fuzz test for the `.ico` and resource readers.
- [x] 3.3 Read `DisplayIcon` from the uninstall list. Test quotes, an index, variables and a missing file.
- [ ] 3.4 On Windows, test a network path, a link, a junction and a mapped drive that lead to a share. Prove that nothing contacts the share.
- [x] 3.5 Find the Flatpak and Nix icons and the Flatpak developer name. Test a link that leaves the folder, and compressed AppStream data with a size limit.

## 4. Slice: `updates` (medium)

- [ ] 4.1 On Windows, record the real output and exit codes of Winget and Chocolatey. Cover updates, no updates, held, an `Unknown` version, a version range, offline and another display language. Replace all app names in the fixtures by invented ones.
- [x] 4.2 Add one reader for each manager behind an optional driver interface. Test held apps, an unreadable list and each reason of `notChecked`. Test each row of the table of versions, also a Flatpak without AppStream data and a Homebrew formula with two installed versions.
- [x] 4.3 Add the command with the answer of the design. Test that one failed manager leaves the others, and the two-minute limit. Test that Endstate, runtimes and Nix apps have no row, and that `msstore`, `dnf` and `apt` are `not_checked`.
- [x] 4.4 Test the exact arguments and environment of each call, so that no call can install, update Homebrew or ask a question. Run each call without a terminal.
- [x] 4.5 Take the lock of slice 2 and run the managers side by side. Add `package-managers.wanted` to the lock. Test with two processes that a save starts within two seconds, and that no package manager of `updates` is left running. Test that a manager without an answer is `failed` with `stopped`, and that `updates` never stops another command.
- [x] 4.6 Contracts: `cli-json-contract.md` (new command, `capabilities`), `gui-integration-contract.md`.

## 5. Slice: what a save records (medium)

- [x] 5.1 Add `leftOut` for apps. Test `--only`, `--exclude`, `--exclude-store-apps` and `--update` on Windows, Linux and macOS.
- [x] 5.2 Add `readSources`. Test a source that fails, one that is not installed, and an uninstall list that `capture` skips.
- [x] 5.3 Add `computer-id` and `computerId`. Test different state folders and XDG variables, two saves, a missing file, and two captures that create it at once.
- [x] 5.4 Test that no file made with `--share`, `--portable` or `--sanitize` holds a trace of these.
- [x] 5.5 Contracts: `profile-contract.md`, `cli-json-contract.md` (`capture`). Say for `--only` that the file names the apps that it leaves out, and point to `--share`.

## 6. Slice: one reading and one comparison (medium)

- [x] 6.1 Move the reading of the installed apps out of `capture` into one function, without another result. The capture tests of today must pass unchanged.
- [x] 6.2 In a commit of its own, read the uninstall entries of a Chocolatey package from Chocolatey's record. Test a package with an entry, a tool without one, a 32-bit and a user entry, and the package `chocolatey`. Test a broken file and a missing record. Test an app that was installed before its package, and one that updated itself: both have an entry and no `.registry`, and must be listed once. Test two apps whose names only begin alike: both must be listed. Test that an app with its own installer is in the save.
- [x] 6.3 Add the comparison as a function without input or output. Test each state, each reason, both directions and the sum of the counts.
- [x] 6.4 Test an older save, a save from another computer and one from another system. Also test a source that failed now or at the save, a source that is no longer installed, and an app that changed its source.
- [x] 6.5 Test a saved runtime, an app installed by hand, and Endstate itself.
- [x] 6.6 Use the readings of slice 0: two readings must give only `same` and `not_checked`.
- [x] 6.7 Find the apps that only a module knows, in the shared reading, and set `group`. It does not change a save. Test an uninstall entry, a program without one, a settings file alone, two matching entries and a new major version. Test `new`, `gone` and an uninstall list that was not read. Test that no program is started, and that `updates` names none of them.

## 7. Slice: `scan` (medium)

- [x] 7.1 Add the command with and without `--manifest`. Test that it names the same apps as `capture`, except those found only by their program, and that it changes no file except the lock.
- [x] 7.2 On Linux, test the source of a mapped distribution app, also without Nix and Flatpak.
- [x] 7.3 Add icons and makers from slice 3 with the limit for all icons.
- [x] 7.4 Add `sources` and `systemPackages`. Test that a failed count is absent and not 0.
- [x] 7.5 Contracts: `cli-json-contract.md` (new command, `capabilities`), `event-contract.md` (phase), `gui-integration-contract.md`.

## 8. Desktop repository (after the engine slice that each needs)

- [ ] 8.1 Mirror `profile-contract.md`. Update `ux-engine-contract.md` for `scan`, `updates` and `waiting`.
- [ ] 8.2 In an OpenSpec change there, update `flow-selector-entry` and `one-run-at-a-time`, and `ux-language.md` from "Missing" to "Gone".
- [ ] 8.3 Check `commands.scan` and `commands.updates` before use, and work without them.
- [ ] 8.4 Give `scan --manifest` the file in `scheduleManifestPath`. Start `updates` after `scan`, and again after a command that stopped it.

## 9. Proof on real computers (after 7)

- [ ] 9.1 On one Windows and one Linux computer: remove one app, add one and update one by hand. `scan` must show exactly these three.
- [ ] 9.2 Compare `updates` with each package manager itself. Only Endstate, runtimes and the apps in `notChecked` may be missing.
- [ ] 9.3 Set up a save on a second computer with newer versions. Its own check must pass.

## 10. Archive

- [ ] 10.1 `add-linux-product-parity` changes the same Nix requirement and is still open. The text here holds its scenarios. Whichever change is archived last must have the text of this one.
- [ ] 10.2 `durable-app-identity` is still open too. Its rule for the uninstall list stays as it is; this change only makes more Chocolatey packages known to it.
