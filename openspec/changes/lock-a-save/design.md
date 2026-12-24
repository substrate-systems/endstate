# Design

## 1. Two commands, one door

Only `unlock` decrypts. After it, `plan`, `apply` and all others work on an ordinary save. **Best alternative:** every command takes the password. It leaves no readable copy behind, but some ten commands and the app's reader would each need a password path. We limit the copy instead:

- **Saving in the app:** it captures into its own folder and locks straight to the chosen place. No ordinary save is ever written there. For a disk with documents, it locks in its own folder, and `files copy` carries the locked file.
- **Opening in the app:** it unlocks and unpacks into a local folder of its own that no service syncs, and deletes the unlocked ZIP at once. The unpacked folder goes when the setup is finished or cancelled, or at the next start of the app. To go on after a restart, the person types the password again.
- **At a terminal:** `unlock` names the readable copy, which is the person's to delete.

The password is one line of UTF-8 on standard input. At a terminal the engine asks without showing it, and `lock` asks twice. No option or environment variable accepts it, and no output, event, error or log holds it. `lock` wants at least 12 characters, the rule of the Endstate account. The hint is: "Take four words that have nothing to do with each other."

## 2. The format: `age`, not our own

| | For | Against |
|---|---|---|
| **[age](https://c2sp.org/age), chosen** | Public specification. A changed header or part and a cut end are errors. [The library](https://pkg.go.dev/filippo.io/age) reads any place of a file, as a ZIP reader needs. [Several programs](https://github.com/FiloSottile/age) open it. | New dependencies, and a second set of cryptography beside `internal/backup/crypto`. |
| **Our `internal/backup/crypto`** | Already here. Argon2id, a strong way to turn a password into a key. | No file format. We would have to invent header, end mark, specification and test vectors, and only Endstate could open the file. |
| **Encrypted ZIP** | Many programs know it. | [Names, sizes and dates stay readable](https://www.winzip.com/en/support/aes-encryption/), and each password guess is cheap (1,000 rounds of PBKDF2). [Go's library](https://pkg.go.dev/archive/zip) cannot do it, and [Windows 11 24H2 does not open it](https://support.microsoft.com/en-us/windows/zip-and-unzip-files-8d28fa72-f2f9-712f-67df-f80cf89fd4e5). |

`internal/backup/crypto` stays unchanged and in use for the Cloud.

**Cost of one password try (scrypt):** we write 2^18, the library's default, which takes 256 MiB of memory. We accept up to 2^20 (1 GiB), because other `age` programs can choose more than we do, and so that a later Endstate can raise its own cost. Anything higher is refused before the work. Without enough memory the engine can end without an answer. That happens before a file is written, and the app then says: "There is not enough free memory. Close other programs and try again."

## 3. What a person sees

- **Before locking:** "Nobody can open this file without the password. Endstate cannot reset it or look it up. Write it down." The button stays off until the password is typed twice.
- **After locking:** "The other computer needs Endstate X or newer. Update it first. An older one says that the file is damaged." The result of `lock` says the same. We cannot change the older text, and the file is not damaged.
- **Wrong password:** "This password does not open the save. Check capital letters and the keyboard language. If you are sure, copy the file again: it may be damaged." A changed key part looks the same. No limit on attempts.
- **Forgotten:** "Without the password this file cannot be opened. If the old computer still works, make a new save there, or use one that Endstate kept there. If you use Endstate Cloud, open the save from there."

`lock` writes only names that end in `.endstate`, so a double click still opens Endstate. The app suggests `<name> (locked).endstate`. A locked file is recognised by its first line, whatever its name.

## 4. When a password is suggested

`capture` adds `privateContent[]`: each app with saved files that can hold private text, and a reason. It comes from a mark in the catalogue. The marks start from "What can still hold a login" in `docs/what-a-save-holds.md`, whatever the `sensitivity` of the module, because most apps there are `low`. A test keeps page and marks equal. Then a person looks once at each `high` and `medium` module. Settings of an earlier save that Endstate cannot check count too.

The app says: "Settings of 3 programs can hold private text. We suggest a password." "Go on without one" stands beside it. An empty list never means "safe". **Best alternative:** search the files for secrets. It misses many, and silence would look like a promise.

Logins that were found are already left out. A password would not bring them back.

## 5. Every place that takes a save

| Place | A locked save |
|---|---|
| `plan`, `apply`, `restore`, `rebuild`, `verify`, `scan` (compare), `capture --update`, `export-config`, `validate-export`, `profile validate`, `profile inspect`, icons | `SAVE_LOCKED`, nothing changes. |
| `schedule enable`, `schedule run` | `SAVE_LOCKED`. `enable` only looks whether the file exists today, so it gets its own check. The app never makes a locked file the baseline of the checks. |
| `saves keep` | `SAVE_LOCKED`. The app keeps the ordinary capture and hands over the path of the locked file, so that the list names the file that the person has. |
| Kept saves, daily save | Stay unlocked in the person's own folder on the old computer. They run without a person. |
| `backup push`, `backup estimate` | Work as today: they carry any file unchanged. After a download it still needs its password. The app uploads the ordinary capture. |
| `files copy --setup`, `files` | Copy the locked file as it is and show "locked". The list on the disk still names the documents. |
| App: open, double click, drag and drop | Asks for the password, then section 1. |

## 6. Photos and documents stay as they are

The screen says: "The password does not protect the documents on this disk. Anybody who has the disk can open them. Keep it with you, and delete the copy after the move." Drive encryption is a hint only: [Windows Home cannot turn on BitLocker](https://learn.microsoft.com/en-us/windows/security/operating-system-security/data-protection/bitlocker/), and such a disk may not open on another system.

**Best alternative:** lock the folder too. Time is not the main cost for a large photo folder: the disk is normally the slow part (not measured). But photos would open only with the password and a program, a forgotten one would lose them, and names, checks and going on after a break would need a second format.

## 7. Damaged, cut or changed files

`unlock` first reads the whole file, checks every part and the end, and checks that the content is a save within the size limits. Only then does it write, to a temporary file that gets its name at the end. After a power cut that file can remain, unencrypted. The next `unlock` into the same folder removes it, and the app clears its own folder at each start. `lock` opens its result again before it reports success. Neither command replaces an existing file.

## 8. What stays readable, and what is not protected

Readable from outside: the file name, date and size, and that it is locked with `age` and a password.

Not protected:

- an ordinary copy that still exists: kept saves, a file sent earlier, the source of `lock` at a terminal
- a password that is easy to guess, or that travels with the file
- a computer that somebody else controls
- the origin: a stranger cannot change the file unseen, but can send another one with a password of their own. An unlocked save is checked like any received file.
- deletion or exchange of the file for an older one.
