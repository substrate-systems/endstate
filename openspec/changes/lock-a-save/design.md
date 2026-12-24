# Design

## 1. Two commands, one door

Only `unlock` decrypts. After it, `plan`, `apply` and all others work on an ordinary save. **Best alternative:** every command takes the password. It leaves no readable copy behind, but some ten commands and the app's reader would each need a password path. After a restore the same settings are on that computer anyway. `unlock` and the app say where the readable copy is.

The password is one line of UTF-8 on standard input, as for `backup login`. At a terminal the engine asks without showing it, and `lock` asks twice. No option or environment variable accepts it, and no output, event, error or log holds it. `lock` wants at least 12 characters, the rule of the Endstate account. The hint is: "Four ordinary words are good."

## 2. The format: `age`, not our own

| | For | Against |
|---|---|---|
| **[age](https://c2sp.org/age), chosen** | Public specification. A changed header or part and a cut end are errors. [The library](https://pkg.go.dev/filippo.io/age) reads any place of a file, as a ZIP reader needs. [Several programs](https://github.com/FiloSottile/age) open it. | New dependencies, and a second set of cryptography beside `internal/backup/crypto`. |
| **Our `internal/backup/crypto`** | Already here. Argon2id, a strong way to turn a password into a key. | It has building blocks, but no file format. We would have to invent header, end mark, specification and test vectors, and only Endstate could open the file. |
| **Encrypted ZIP** | Many programs know it. | [Names, sizes and dates stay readable](https://www.winzip.com/en/support/aes-encryption/), and each password guess is cheap (1,000 rounds of PBKDF2). [Go's library](https://pkg.go.dev/archive/zip) cannot do it, and [Windows 11 24H2 does not open it](https://support.microsoft.com/en-us/windows/zip-and-unzip-files-8d28fa72-f2f9-712f-67df-f80cf89fd4e5). |

`internal/backup/crypto` stays unchanged and in use for the Cloud. We use the library's default cost (scrypt, 2^18, about 256 MiB of memory) and refuse a file that asks for more. Nothing of our own is added to the format.

## 3. What a person sees

- **Before locking:** "Nobody can open this file without the password. Endstate cannot reset it or look it up. Write it down." The button stays off until the password is typed twice.
- **Wrong password:** "This password does not open the save. Check capital letters and the keyboard language. If you are sure, copy the file again: it may be damaged." A changed key part looks the same as a wrong password. No limit on attempts.
- **Forgotten:** "Without the password this save cannot be opened. If the old computer still works, make a new save there."
- **An older Endstate** says that the file is no valid save, and changes nothing. We cannot change that text. So reading comes one release earlier, and the app suggests the name `<name> (locked).endstate`.

The ending stays `.endstate`, so a double click still opens Endstate. The engine recognises a locked file by its first line, not by its name.

## 4. When a password is suggested

`capture` adds `privateContent[]`: each app with saved files that can hold private text, and a reason. It comes from a mark in the catalogue that a person sets for each module. All modules marked `high` get it; the `medium` ones are looked at once. Settings of an earlier save that Endstate cannot check count too. The app then says: "Settings of 3 programs can hold private text. We suggest a password." "Go on without one" stands beside it. An empty list never means "safe". **Best alternative:** search the files for secrets. It misses many, and silence would look like a promise.

Logins that were found are already left out, and the app says so. A password would not bring them back.

## 5. Every place that reads a save

| Place | A locked save |
|---|---|
| `plan`, `apply`, `restore`, `rebuild`, `verify`, `scan` (compare), `capture --update`, `schedule set`, icons | `SAVE_LOCKED`. Nothing is read or written. |
| `saves keep` | `SAVE_LOCKED`. The app keeps the ordinary capture first, then locks, and hands over the path of the locked file, so that the list of saves names the file that the person has. |
| Kept saves and the daily save | Stay unlocked in the person's own folder. They run without a person, on the computer that holds the same settings. |
| `backup push` | `SAVE_LOCKED`. The Cloud encrypts already, and could not show or restore this file. |
| `files copy --setup` | Copies the locked file to the disk as it is. The note about the documents cannot go into it; the list on the disk has it. |
| `files` for a disk with a locked setup | Shows the documents, and "locked" for the setup. |
| App: open, double click, drag and drop | Asks for the password, calls `unlock` into its own folder, goes on as today. |

## 6. Photos and documents stay as they are

The password covers only the save. The screen says so: "The password does not protect the documents on this disk. Anybody who has the disk can open them." For a disk that travels, it recommends the drive encryption of the system.

**Best alternative:** lock the folder too. The time for a large photo folder is not the main cost: the disk is normally the slow part (not measured). The price is that photos open only with the password and a program, that a forgotten one loses them, and that names, checks and going on after a break need a second format. If people ask for it, it is a change of its own.

## 7. Damaged, cut or changed files

`unlock` first reads the whole file, checks every part and the end, and checks that the content is a save within the size limits. Only then does it write, to a temporary file that gets its name at the end. So a failure leaves nothing behind. Damage in the content gives the existing "This save is damaged" error. `lock` opens its result again before it reports success. Neither command replaces an existing file.

## 8. What stays readable, and what is not protected

Readable from outside: the file name, date and size, and that it is locked with `age` and a password.

Not protected:

- an ordinary copy that still exists: the capture itself, kept saves, a file sent earlier. `lock` deletes nothing and names its source.
- a password that is easy to guess, or that travels with the file
- a computer that somebody else controls
- the origin: a stranger cannot change the file unseen, but can send another one with a password of their own. An unlocked save is checked like any received file.
- deletion or exchange of the file for an older one.
