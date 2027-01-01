# Lock a save with a password

## Why

A save (`<name>.endstate`) is an ordinary ZIP file. Whoever finds it on a USB stick or in a mailbox reads the list of programs, the name of the computer and all saved settings. Settings can hold private text, such as server names or a token in a script. Today Endstate promises never to encrypt a save.

## What changes

- **`endstate lock --from <save> --out <file>`** writes a locked copy. **`endstate unlock --from <file> --out <save>`** makes an ordinary save of it again. Both take the password from standard input, never from an option.
- A locked save is the same ZIP file inside the public `age` format. Other programs can open it with the password too.
- Commands that read the content of a save change nothing for a locked one and say that it is locked.
- `capture` names the saved apps whose files can hold private text, so that the app can suggest a password. The lock is off by default, and nobody has to use it.
- The app asks for the password and calls `lock` or `unlock`. It leaves no ordinary copy where the locked file is or in a synced folder.

## Not in this change

- **Carrying logins.** Endstate leaves a login that it knows out of a save, also out of a locked one. A way to keep one by choice comes with its own design. Such a save then gets the suggestion of this change.
- **Photos and documents on a disk.** `endstate files` copies them as ordinary files, and they stay ordinary files.
- **Endstate Cloud.** It encrypts on the computer before the upload already.
- A second password, a recovery key, or a change of password. To change it, unlock and lock again.

## Promises that change

`capture` still always writes a readable ZIP file. Only a person who asks for it gets a locked copy, and `unlock` gives back the same bytes. Task 1.9 lists every text that says otherwise today, the main ones being the requirement in `endstate-file-extension` and INV-BUNDLE-5.

One promise gets an exception: a setup that is saved together with files holds a record of the disk (`carry-files`). A locked one cannot. Without the disk, the new computer cannot say how many files were chosen or name the disk.

## Impact

- **Engine:** two commands, eight error codes, one result field, and new dependencies (`filippo.io/age` 1.4.0 or newer and what it needs).
- **App:** one choice when saving, one password question when opening.
- **Depends on** three changes that are not released at the time of writing: the one that reads every save through one function with size limits, `update-apps-and-keep-the-save-current` (kept saves, `scan`), and `carry-files`.
- **Size:** about 17 to 26 agent hours, see `tasks.md`.
