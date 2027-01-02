Agent hours are estimates for writing, tests and their runs together. All slices go into one release: a version that locks also unlocks. Each slice updates `readme.md`, `docs/contracts/`, the usage text and the advertised commands in the same commit. The app repository mirrors the contract.

## 1. Slice: open a locked save (6 to 8 hours)

- [x] 1.1 Wait for the changes that the proposal names, except `carry-files`, which only 1.8 needs. Let the function that opens every save also read from an open file, not only from a path.
- [x] 1.2 Add `filippo.io/age` 1.4.0 or newer: older versions do not limit the size of a header. Add `golang.org/x/term` for the hidden question. Record the licences and new indirect modules, and check the size of the program before and after.
  New modules: `filippo.io/age` (BSD-3-Clause), `golang.org/x/term` (BSD-3-Clause), and through age `filippo.io/hpke` (BSD-3-Clause). `c2sp.org/CCTV/age` holds the public test files and is used by tests only. One file of age names a further holder under the MIT licence, who has an entry of his own. `THIRD-PARTY-NOTICES` is made again. The size of the program was checked and grows little.
- [x] 1.3 Recognise a locked save by its first line before the ending of the name decides, and return `SAVE_LOCKED`. Give `schedule enable` a check of its own. Test every row of the table in the design. A test lists every command and option that takes a path of a save, and fails for a new one without a row.
- [ ] 1.4 Add `unlock`: password from standard input or a hidden question, letters brought to one form (Unicode NFC), full check first, then the file in one step. Test the permissions on Windows, Linux and macOS, and what is left after each end in the table of the design: with real signals, a killed run, and Ctrl-C and a closed window at a pseudo-terminal. On macOS a folder can pass on entries of its access list, which the mode 0600 does not stop. They are taken away before the first byte is written. The tests passed on all three systems.
  Open: the steps by hand below. The tests on Windows show these:
  - A killed run leaves nothing in the folder, and the place was told.
  - Ctrl-Break leaves nothing, gives `SAVE_STOPPED`, and the exit code is 0xC000013A.
  - The file gets its name through its open handle, also a long one, and a taken name is refused.
  - The rights of the file are those that it was made with.

  By hand on Windows: Ctrl-C at the question, after which the window shows again what is typed, Backspace after `ä` and after an emoji, a closed window during the writing, and the refusal in Git Bash. By hand on macOS: Ctrl-C and Ctrl-Z at the question, a closed window, and a network folder of the person (SMB): the refusal. By hand on Linux, the refusal on a network folder.

  A second account on macOS is part of the run `locked-save` (3.2), in `scripts/smoke/locked-save-two-accounts.sh`. It owns the folder, puts a disk image over it, takes each temporary folder, and waits for an inherited entry. It must read nothing. The same attacks must succeed against an engine that is built without the check. Then `unlock` has to refuse disk images of the person that ignore owners, also behind a link of the second account, and to work in the home folder, Documents, `/Users/Shared`, `/tmp` and on an image that heeds owners. The same run tries on Windows a disk with exFAT and one with FAT32, a junction to each and a share, and on Linux FAT and a link to it. All refusals have to come before the password.
- [x] 1.5 Test the format with the public age test vectors for passwords, and with files that independent age programs wrote, also with the costs 2^19 and 2^20. Test that 2^21 is refused before the work, and that a run without enough memory leaves no file.
- [x] 1.6 Test damage: change each byte of the header, one byte in each part, and swap two parts. Cut the file at each border and beside it. Add bytes at the end. After each case the folder is as before. These files use a low cost, so that a case takes no second.
- [x] 1.7 Search the arguments, output, events, errors, debug output and files of every run for an invented password.
- [x] 1.8 Test that `backup push` and `backup pull` return the same bytes of a locked setup.
  `files copy --setup` and `files` belong to the change `carry-files`, which comes after this one. It refuses a locked setup and writes the record before the lock.
- [x] 1.9 Change the texts that stand against a password:
  - the change `endstate-file-extension`, first requirement
  - `openspec/specs/capture-bundle-zip.md`, INV-BUNDLE-5 and the non-goal "No encryption or signing", also in `openspec/changes/capture-bundle-zip/proposal.md`
  - `docs/contracts/capture-artifact-contract.md`, INV-CAPTURE-5 (another document uses the same number for another rule)
  - `docs/contracts/profile-contract.md`, "opens in any archiver"
  - `docs/contracts/gui-integration-contract.md`, "never asks for, reads or forwards a password": this is about the password of the administrator
  - `docs/what-a-save-holds.md`: what a password covers

  `docs/workflows` speaks of plain folders and `export-config`, and stays.
  The requirement of `carry-files` changes in that change, which comes after this one.
- [x] 1.10 Add the error codes `SAVE_LOCKED`, `SAVE_NOT_LOCKED`, `SAVE_PASSWORD_WRONG`, `SAVE_PASSWORD_TOO_SHORT`, `SAVE_OUTPUT_EXISTS`, `SAVE_COST_TOO_HIGH`, `SAVE_STOPPED` and `SAVE_READABLE_COPY_LEFT` to the contract. The last one holds the places in its detail, and the reason of the failure. `SAVE_PASSWORD_NOT_TEXT` stands for characters that nobody types, `SAVE_PASSWORD_NOT_HIDDEN` for a terminal that would show the password, `SAVE_PASSWORD_MISSING` for an input that ends without one. A damaged file and a content that is no save keep `MANIFEST_PARSE_ERROR`.

## 2. Slice: the app opens it (4 to 6 hours)

- [ ] 2.1 Recognise a locked file in the app's own reader, for opening, double click, and drag and drop. Check that the engine names `unlock`, and ask for an update if it does not.
- [ ] 2.2 Unpack into `opened-saves`, with the logs that go to `Setups/Runs` for an ordinary save. Delete the ZIP, set the mark, and add the line and the button of the result screen. Test:
  - close the app during a setup on Windows and start it again: all settings arrive
  - only look, cancel, or stop the app before a setup: nothing of the save and no log is left
  - finish a setup with Home Manager settings, then save that computer: the settings are in the save. After a removal, the engine warns as today
  - an undo works after the removal
- [ ] 2.3 Show the texts for a wrong password, a forgotten one, too little memory, and a readable copy that could not be removed.
- [ ] 2.4 Test keyboard, screen reader, a wrong password followed by the right one, and closing the window in between.

## 3. Slice: lock a save (3 to 5 hours)

- [x] 3.1 Add `lock`: the warning at a terminal and before a pipe is read, the question asked twice, at least 12 characters, NFC as in `unlock`, only the ending `.endstate`, and in the result the sentence that the other computer needs an Endstate with `unlock`. Open the result again before success. Test that a full disk or a stop in between leaves no file that looks finished.
- [x] 3.2 Open the result with an independent age program on Windows, macOS and Linux.
  This is the run `locked-save` of the workflow `cross-os-transfer.yml`, started by hand. It passed on all three systems, with the second account on macOS. On macOS it uses `rage`, which shares no code with Endstate. On Linux and Windows it uses `age`, which is made with the same library. On Windows `age` gets the password through its plugin `batchpass` and not at its own question.
- [x] 3.3 Keep a list of the apps in whose settings people write a login, and keep it equal to "What can still hold a login" by test, in both directions. Each module with the sensitivity `medium` or `high` counts too, without an entry of its own. Home Manager settings belong to no module, so they get a rule of their own. Add `privateContent[]` to `capture`, and name the apps in the answer at a terminal, which suggests a password after every save.
- [x] 3.4 Let `saves keep` take the path of the locked file beside the ordinary capture.
- [x] 3.5 Give the released older engine a locked save. Compare what it says with the sentence that stands after locking.
  An older engine says that it could not parse the manifest file, or that the file is no valid ZIP file. It does not say "damaged", so the sentence is now: "an older one cannot read the file".

## 4. Slice: the app offers it (2 to 3 hours)

- [ ] 4.1 When the engine names `lock`, add the choice when saving, the suggestion, the warning, the sentence about the version, and the one about documents. Capture into the app's folder, keep the capture, then lock to the chosen place.
- [ ] 4.2 Watch the chosen place during a save with a password, also with a full disk and a failed locking: no ordinary save ever appears there. The locked file never becomes the baseline of scheduled checks, and the screen says so.
- [ ] 4.3 Have somebody who does not know this design read each screen text and say what it means. Rewrite what they get wrong.

## 5. Proof (2 to 4 hours)

- [x] 5.1 One run from end to end on Windows and one on Linux: save, lock, copy to a disk, unlock on a clean computer, apply.
  This is the same run. The locked saves travel between the hosted machines as files of the run and not on a disk.
- [ ] 5.2 Two independent reviews of the password path and the file handling, by reviewers who did not write it. The second one starts from the code and not from this design.

The long parts are the damage tests, the opened copies, the look at each module and the runs on three systems. The encryption itself is short, because the library does it.
