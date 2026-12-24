Agent hours are estimates for writing, tests and their runs together. Each slice updates `readme.md`, `docs/contracts/`, the usage text and the advertised commands in the same commit. The app repository mirrors the contract.

## 1. Slice: open a locked save (6 to 8 hours, first release)

- [ ] 1.1 Wait for the change that reads every save through one function with size limits. Let that function also read from an open file, not only from a path.
- [ ] 1.2 Add `filippo.io/age`. Record its licence and the new indirect modules, and check the size of the program before and after.
- [ ] 1.3 Recognise a locked save by its first line in that one function, and return `SAVE_LOCKED`. Test every command in the table of the design. A test lists all callers that open an archive another way, and fails for a new one.
- [ ] 1.4 Add `unlock`: password from standard input or a hidden question, letters brought to one form (Unicode NFC), full check first, then the file in one step, readable only by the person.
- [ ] 1.5 Test the format with the public age test vectors for passwords, and with files that an independent age program wrote.
- [ ] 1.6 Test damage: change each byte of the header, one byte in each part, and swap two parts. Cut the file at each border and beside it. Add bytes at the end. After each case the folder is as before.
- [ ] 1.7 Search the arguments, output, events, errors, debug output and files of every run for an invented password.
- [ ] 1.8 Let `files copy --setup` and `files` handle a locked setup.
- [ ] 1.9 Change the texts that forbid a password: the change `endstate-file-extension`, INV-BUNDLE-5 and the non-goal in `capture-bundle-zip.md`, INV-CAPTURE-5, and `docs/workflows`.

## 2. Slice: the app opens it (3 to 4 hours, first release)

- [ ] 2.1 Recognise a locked file in the app's own reader. Ask for the password, then call `unlock` into the app's folder. This covers opening, double click, and drag and drop.
- [ ] 2.2 Show the texts for a wrong and a forgotten password. Say where the readable copy is.
- [ ] 2.3 Test keyboard, screen reader, a wrong password followed by the right one, and closing the window in between.

## 3. Slice: lock a save (3 to 5 hours, second release)

- [ ] 3.1 Add `lock`. Open the result again before success. Test that a full disk or a stop in between leaves no file that looks finished.
- [ ] 3.2 Open the result with an independent age program on Windows, macOS and Linux.
- [ ] 3.3 Mark the modules that can hold private text: all with `high`, and the `medium` ones after one look at each. A test fails when a `high` module has no mark. Add `privateContent[]` to `capture`.
- [ ] 3.4 Let `saves keep` take the path of the locked file beside the ordinary capture.
- [ ] 3.5 Give the released older engine a locked save. It must fail and change nothing.

## 4. Slice: the app offers it (2 to 3 hours, second release)

- [ ] 4.1 Add the choice when saving, the suggestion, the warning, and the sentence about documents. Capture first, keep the capture, then lock.
- [ ] 4.2 Have somebody who does not know this design read each screen text and say what it means. Rewrite what they get wrong.

## 5. Proof (2 to 4 hours)

- [ ] 5.1 One run from end to end on Windows and one on Linux: save, lock, copy to a disk, unlock on a clean computer, apply.
- [ ] 5.2 Two independent reviews of the password path and the file handling, by reviewers who did not write it. The second one starts from the code and not from this design.

The long parts are the damage tests, the look at each `medium` module and the runs on three systems. The encryption itself is short, because the library does it.
