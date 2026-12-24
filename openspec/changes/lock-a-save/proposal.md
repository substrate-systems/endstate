# Lock a save with a password

## Why

A save (`<name>.endstate`) is an ordinary ZIP file. Whoever finds it on a USB stick or in a mailbox reads the list of programs, the name of the computer and all saved settings. Settings can hold private text, such as server names or a token in a script. Today Endstate promises never to encrypt a save.

## What changes

- **`endstate lock --from <save> --out <file>`** writes a locked copy. **`endstate unlock --from <file> --out <save>`** makes an ordinary save of it again. Both take the password from standard input, never from an option.
- A locked save is the same ZIP file inside the public `age` format. Other programs can open it with the password too.
- Every other command that is given a locked save changes nothing and says that it is locked.
- `capture` names the saved apps whose files can hold private text, so that the app can suggest a password. The lock is off by default, and nobody has to use it.
- The app asks for the password, calls `lock` or `unlock`, and does everything else as today.

The first release can only `unlock`. `lock` and the choice in the app come one release later, so that a person's other computer has had a chance to learn it.

## Not in this change

- **Logins.** Endstate leaves files that it knows to hold logins out of a save, with or without a password. Carrying them needs its own design and approval.
- **Photos and documents on a disk.** `endstate files` (change `carry-files`) copies them as ordinary files, and they stay ordinary files.
- **Endstate Cloud.** It encrypts on the computer before the upload already.
- A second password, a recovery key, or a change of password. To change it, unlock and lock again.

## Promises that change

These texts forbid a password today: the requirement about the extension in the change `endstate-file-extension`, INV-BUNDLE-5 and the non-goal "No encryption or signing" in `capture-bundle-zip.md`, INV-CAPTURE-5 in `capture-artifact-contract.md`, and three sentences in `docs/workflows`. The new promise: `capture` always writes a readable ZIP file. Only a person who asks for it gets a locked copy, and `unlock` gives back the same bytes.

## Impact

- **Engine:** two commands, one capability, two error codes, one result field, and new dependencies (`filippo.io/age` and what it needs).
- **App:** one choice when saving, one password question when opening. Its own ZIP reader must recognise a locked file.
- **Depends on** the change that puts all reading of saves behind one function with limits on the unpacked size.
- **Size:** about 16 to 24 agent hours, see `tasks.md`.
