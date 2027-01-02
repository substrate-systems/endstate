## 1. Contract

- [x] 1.1 Describe `--remove-apps`, `package_left`, `app_running`, `removal_unknown`, `removal_failed`, `action` in `installer-running.json` and the closing of a run in the CLI contract, the help, `readme.md` and the capabilities answer. Name the changed default.
- [x] 1.2 Let `set-up-chocolatey-through-winget` say the same about an undo.

## 2. Engine

- [x] 2.1 Leave and name Winget and Chocolatey apps in every undo of a run, and close the run, also with `--to`.
- [x] 2.2 Add `--remove-apps`: its checks, its search in all runs, its preview with the caveat and the open apps, and its record.
- [x] 2.3 Follow each removal with the code of `install-updates`, so that `installer-running.json` names it. End the wait after the time limit and leave the file. Look before "removed".
- [x] 2.4 Give Chocolatey only the picked apps for its one call.
- [x] 2.5 Say before the first uninstaller what it can delete, and in the answer. Keep an update that was cut off. Name an uninstaller that is still open. Offer no undo that takes nothing back.

## 3. Proof

- [x] 3.1 Hermetic tests: an undo starts no uninstaller; the run before can be undone next; a pick after the undo; `all` without `--run-id`; an unknown name; a second pick of a removed app; an uninstaller that does not end, and an `apply` and a second pick after it; `all` with an app that a later run added again; `--to` into the middle of a run; several versions of one app; an app that disappears late; the Chocolatey list; Linux and macOS as before.
- [x] 3.2 Change the proofs that expect a removal: `scripts/smoke/windows-undo.py`, `scripts/smoke/cross-os-transfer.ps1` and `internal/windowsproof/chocolatey_setup_test.go`.
- [x] 3.3 On hosted Windows: after the undo, every app and every file of the person is there. Then remove one app by a pick, one open app, and one Chocolatey app.
- [ ] 3.3a The tests of 2.5 on all three systems, and every test of the commands on Windows.
- [ ] 3.4 Change the desktop app: undo, then the choice with nothing picked, only with an engine that names `--remove-apps`.
- [ ] 3.5 On a real computer, without administrator rights: agree and refuse in the permission window of Windows, and remove two Chocolatey apps in one call. Hosted Windows runs as an administrator and cannot show this.
