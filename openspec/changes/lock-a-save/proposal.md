# Lock a save with a password

## Why

A save (`<name>.endstate`) is an ordinary ZIP file. Whoever finds it on a USB stick or in a mailbox reads the list of programs, the name of the computer and all saved settings. Settings can hold private text, such as server names or a token in a script. Today Endstate promises never to encrypt a save.

## What changes

- **`endstate lock --from <save> --out <file>`** writes a locked copy. **`endstate unlock --from <file> --out <save>`** makes an ordinary save of it again. Both take the password from standard input, never from an option.
- A locked save is the same ZIP file inside the public `age` format. Other programs can open it with the password too.
- Commands that read the content of a save change nothing for a locked one and say that it is locked.
- A save that goes to another place gets the suggestion of a password. `capture` names the saved apps whose files can hold private text, and that adds names and urgency. The lock is off by default, and nobody has to use it.
- `backup signup`, `login`, `claim` and `recover` ask for a passphrase at a terminal through the same hidden question. From a pipe or a file they read as before. The terminal of Git Bash on Windows is the exception: it would show the passphrase, so they refuse it there and name another way.
- The app asks for the password and calls `lock` or `unlock`. It leaves no ordinary copy where the locked file is or in a synced folder.

## Not in this change

- **Carrying logins.** Endstate leaves a login that it knows out of a save, also out of a locked one. A way to keep one by choice comes with its own design. Such a save then gets the suggestion of this change.
- **Photos and documents on a disk.** The change `carry-files` comes later and brings `endstate files`. It copies them as ordinary files, and they stay ordinary files.
- **Endstate Cloud.** It encrypts on the computer before the upload already.
- A second password, a recovery key, or a change of password. To change it, unlock and lock again.

## Promises that change

`capture` still always writes a readable ZIP file. Only a person who asks for it gets a locked copy, and `unlock` gives back the same bytes. Task 1.9 lists every text that says otherwise today, the main ones being the requirement in `endstate-file-extension` and INV-BUNDLE-5.

A setup that is saved together with files will hold a record of the disk (`carry-files`, later). Nothing can write it into a locked one, so the app writes it before it locks.

## Impact

- **Engine:** two commands, eleven error codes, the field `privateContent[]` of `capture`, the option `saves keep --locked`, the hidden question of the four `backup` commands, and new dependencies: `filippo.io/age` 1.4.0 or newer, `golang.org/x/term`, `golang.org/x/text`, and what they need.
- **App:** one choice when saving, one password question when opening.
- **Release:** 2.49.0 of the engine brings the commands. The app follows with a later release, and offers a password only when its engine has both commands.
- **Builds on** two released changes: `read-a-save-as-an-archive` with the one function that reads every save within size limits, and `update-apps-and-keep-the-save-current` (kept saves, `scan`). `carry-files` comes later and builds on this one.
- **Size:** about 17 to 26 agent hours, see `tasks.md`.
