# Design

## 1. Two commands, one door

Only `unlock` decrypts. After it, `plan`, `apply` and all others work on an ordinary save. **Best alternative:** every command takes the password. No readable copy, but a password path in some ten commands and the app's reader. We limit the copy instead:

- **Saving in the app:** it captures into its own folder and locks straight to the chosen place. No ordinary save is ever written there. The readable capture goes when the person leaves the save, at the end of the app, or after a crash at the next start, but not while a run still reads it. Until then it can serve another file or another try, because the page after a save leads back to it. For a disk with documents, `files copy --setup-record` first writes the record of the disk into the capture, and then the app locks it to the chosen place. That command is not there yet: the change `carry-files` brings it.
- **Opening in the app:** each opened save gets a folder with its logs below `opened-saves` in the app's local data, which the usual sync services leave out. A backup of the whole computer copies it. The unlocked ZIP goes after unpacking. When no setup was started, the folder goes too: when the person leaves the save, at the end of the app, or after a crash at the next start.
- **After a setup was started,** a readable copy stays, as with every ordinary save. A run, "Try again" or, on Linux, a later save can still need it. The result screen says where it is and has a button that removes it. The settings of the app list each such copy with the same button, also after a crash during a setup.
- **At a terminal:** `unlock` names the readable copy and leaves it.

The password is one line of UTF-8 on standard input. At a terminal the engine asks without showing it, and `lock` asks twice. The terminal of Git Bash is a pipe for a Windows program. The engine knows it by the name of the pipe and refuses it, because it would show the password. For every other pipe it says one line, so that nobody waits in front of a silent program. `lock` gives the warning about a forgotten password there too, because a person can have written the command with the pipe. No option or environment variable accepts it, and no output, event, error or log holds it. `lock` wants at least 12 characters, the rule of the Endstate account. It refuses control characters and U+FEFF: with a line ending or a mark that came along from a file, the typed password would not open the save. Spaces count, also at both ends, and the screens say so. The hint is: "Take four words that have nothing to do with each other."

The passphrases of `backup signup`, `login`, `claim` and `recover` come in through the same question, and Git Bash gets the same refusal there.

**Not the dialog of macOS:** `ask-for-the-password-of-a-mac` lets macOS ask for the password of a Mac account. That answer goes straight to `sudo`, and Endstate never has it. A save has a password of its own, which Endstate needs for its work. So the app asks in its own window, and the engine at the terminal.

## 2. The format: `age`, not our own

| | For | Against |
|---|---|---|
| **[age](https://c2sp.org/age), chosen** | Public specification. A changed header or part and a cut end are errors. [The library](https://pkg.go.dev/filippo.io/age) reads any place of a file, as a ZIP reader needs. [Several programs](https://github.com/FiloSottile/age) open it. | New dependencies, and a second set of cryptography beside `internal/backup/crypto`. |
| **Our `internal/backup/crypto`** | Already here. Argon2id, a strong way to turn a password into a key. | No file format. We would have to invent header, end mark, specification and test vectors, and only Endstate could open the file. |
| **Encrypted ZIP** | Many programs know it. | [Names, sizes and dates stay readable](https://www.winzip.com/en/support/aes-encryption/), and each password guess is cheap (1,000 rounds of PBKDF2). [Go's library](https://pkg.go.dev/archive/zip) cannot do it, and [Windows 11 24H2 does not open it](https://support.microsoft.com/en-us/windows/zip-and-unzip-files-8d28fa72-f2f9-712f-67df-f80cf89fd4e5). |

`internal/backup/crypto` stays unchanged and in use for the Cloud.

**Cost of one password try (scrypt):** we write 2^18, the library's default, which takes 256 MiB of memory. We accept up to 2^20 (1 GiB), because other `age` programs can choose more than we do, and so that a later Endstate can raise its own cost. Anything higher is refused before the work. Without enough memory the engine can end without an answer. `lock` works on the password twice, and `unlock` once, all before a file is written. The app then says that the work stopped before it was done and that too little free memory is often the reason, and offers another try.

## 3. What a person sees

- **Before locking:** "Nobody can open this file without the password. Endstate cannot reset it or look it up. Write it down." The button is always on. Who presses it too early gets the focus in the field that needs something, and the reason below it.
- **After locking:** the app says that the file opens with the password and names the oldest Endstate that can do it. The result of `lock` says that the other computer needs an Endstate with `unlock`, that it has to be updated first, and that an older one cannot read the file.
- **Wrong password:** "This password does not open the save. Check capital letters and the keyboard language. If you are sure, copy the file again: it may be damaged." A changed key part looks the same. No limit on attempts.
- **No password:** an empty line or an empty standard input is no wrong password: "No password came in."
- **Forgotten:** "Without the password this file cannot be opened. If the old computer still works, make a new save there, or use one that Endstate kept there. If you use Endstate Cloud, open the save from there."

`lock` writes only names that end in `.endstate`, so a double click still opens Endstate. The app suggests `<name> (locked).endstate`. A locked file is recognised by its first line, whatever its name.

## 4. When a password is suggested

`capture` adds `privateContent[]`: each app with saved files that can hold private text, and a reason. An app counts when one of these holds:

- An address with a login was found in its saved files. The reason is then `login_found`, and the app comes first.
- It is in a list of the engine, which has the apps of "What can still hold a login" in `docs/what-a-save-holds.md`. Most of them have a `low` sensitivity. A test keeps page and list equal.
- Its module has the sensitivity `medium` or `high`.
- Its settings come from an earlier save, and Endstate cannot check them.

**Best alternative:** a mark in each module. It would change the revision of some seventy modules, and a save records that revision.

**Every save that goes to another place gets the suggestion,** also with an empty list. The app asks before it writes such a file, and the person can go on without a password. A no counts only for files that stay on this computer. At a terminal nobody can tell where a file goes, so `capture` says after each save that it opens without a password, and how to lock a copy. The list only adds names, and a `login_found` adds urgency: the app then asks again after a no. An empty list never means "safe". **Best alternative:** search the files for secrets. It misses many, and silence would look like a promise.

## 5. Every place that takes a save

| Place | A locked save |
|---|---|
| `plan`, `apply`, `restore`, `rebuild`, `verify`, `scan` (compare), `capture --update`, `export-config`, `validate-export`, `profile validate`, `profile inspect`, icons, and the extensions and tools that a save names | `SAVE_LOCKED`, nothing changes. |
| `schedule enable`, `schedule run` | `SAVE_LOCKED`. `enable` only looks whether the file exists today, so it gets its own check. The app never makes a locked file the baseline, and says after saving: "The scheduled checks do not use this file." |
| `saves keep` | `SAVE_LOCKED` for `--from`. The app keeps the ordinary capture and names the locked file with `--locked`, so the history shows that one as the person's file. |
| Kept saves, daily save | Stay unlocked on the old computer: they run without a person. |
| `backup push`, `backup estimate` | Work as today: they carry any file unchanged. After a download it still needs its password. The app uploads the ordinary capture. |
| `files copy` with `--setup` or `--setup-record` (not there yet, comes with `carry-files`) | `SAVE_LOCKED` before the first file: the record of the disk cannot go into it. The app writes the record before it locks. |
| App: open, double click, drag and drop | Asks for the password, then section 1. |

## 6. Photos and documents stay as they are

An app that also copies photos or documents, or shows them beside the save, says: "The password does not protect the documents on this disk. Anybody who has the disk can open them. Keep it with you, and delete the copy after the move." Drive encryption is a hint only: [Windows Home cannot turn on BitLocker](https://learn.microsoft.com/en-us/windows/security/operating-system-security/data-protection/bitlocker/), and such a disk may not open on another system.

**Best alternative:** lock the folder too. Time is not the main cost for a large photo folder: the disk is normally the slow part (not measured). But photos would open only with the password and a program, a forgotten one would lose them, and names, checks and going on after a break would need a second format.

## 7. Damaged, cut or changed files

`unlock` first reads the whole file, checks every part and the end, and checks that the content is a save within the size limits. Only then does it write, to an unfinished file that gets its name at the end.

**No end leaves a readable file unnoticed.** A removed file is not erased: on a stick its bytes stay until the space is used again. For an end that the program notices, it removes the file itself. For one that it cannot notice, the system removes the file where it can. Else Endstate has written the place to standard error before the first byte, and the app shows it.

| End | Linux, disk with nameless files | Windows | macOS, and other disks on Linux |
|---|---|---|---|
| An error | nothing stays, or the error names the place | the same | the same |
| Ctrl-C, closed window, logoff, SIGTERM and the like | nothing stays, `SAVE_STOPPED` | the same | the same |
| Killed | nothing stays | nothing stays, and the place was told | the unfinished file, and the place was told |
| Power cut | nothing stays | the unfinished file, and the place was told | the same |

- **Linux:** the file is made with `O_TMPFILE` and is in no folder. `linkat` gives it the name at the end and refuses a taken one. When a disk makes such a file and gives it no name later, `unlock` tells the place and copies the content into an ordinary unfinished file.
- **Windows:** the open file is marked for removal, so it goes with its last handle, also when the program is killed. At the end the mark goes and the file gets its name through the same handle. `FILE_FLAG_DELETE_ON_CLOSE` does the same, but not every Windows can take it back.
- **macOS and other disks:** an ordinary file, below a folder of its own that only the person can enter. **Best alternative:** a second program that watches the first and cleans up after a kill. It does not help after a power cut, and it can be killed too.
- **A place in another folder:** `unlock` removes a leftover only in the folder of its new file. To find others it would need a record of where each run wrote, and such a record says where readable copies are. The texts name the place instead.

**What a script sees:** after the clean-up and the answer, the program ends by the same signal. A shell stops a script or loop only when it sees that, and the next line can be the one that deletes the readable save. SIGQUIT and SIGABRT are the exception. For them Go prints a long trace of the program, and only with `GOTRACEBACK=crash` the system also writes the memory to the disk, with the password in it. Both are watched from before the question on, and end with the code that a shell shows for them, without a trace. For every other crash on Linux and macOS, the engine sets the size of such a copy to zero. On Linux it also forbids the copy, because a system that hands it to another program ignores the size. Windows writes such a copy only when somebody has set that up, and the engine does not stop it there. **Best alternative:** exit code 130 for Ctrl-C. A shell takes it for an ordinary failure and goes on.

### What a signal does at each step

One watch hears the signals from before the question until the program ends. It handles one signal after the other, so a signal never comes between two parts of a clean-up. What it does depends only on what the run holds at that moment: a hidden terminal, an unfinished file, or nothing.

From the first signal to the end:

| Step | What it does | A second signal |
|---|---|---|
| Hear | The first signal decides how the program ends. | waits |
| Close | The unfinished file is closed, because Windows removes no open file. | waits |
| Remove | The file and its folder go. What cannot be removed is remembered. | waits, and has its answer with the first one: a closed window sends two |
| Answer | `SAVE_STOPPED`, or `SAVE_READABLE_COPY_LEFT` with the places. | ends the program at once: nothing is left to remove, and the place of a file that stays was told before the first byte |
| End | The program ends by the first signal. | ends it at once |

A run can hang between the removal and the answer, for example in a write to a disk that does not answer. The second signal ends it there. When the removal itself hangs, only a kill ends the program.

Every step and every event, for `lock` and `unlock`. In each cell no readable content stays without its place being told, the password is never visible, the terminal is as before, and the caller learns the truth.

| Step | INT, TERM, HUP, QUIT, ABRT | A second one | TSTP, then CONT | Output closed | Terminal closed | Input at its end |
|---|---|---|---|---|---|---|
| Before the question | ends at once by the signal, no answer | the run is over | pauses, goes on | ends by SIGPIPE: nobody sees the question | as HUP | `SAVE_PASSWORD_MISSING` |
| At the question | shows the terminal again, forgets the half password, ends at once | the run is over | see below | goes on hidden, then as below | as HUP | `SAVE_PASSWORD_MISSING` |
| After the password | ends at once by the signal, no answer | the run is over | pauses, goes on | the file is complete, ends by SIGPIPE. Where the place must be told, nothing is written | as HUP | no effect: the line was read |
| Password work | the same | the run is over | the same | the same | as HUP | no effect |
| Writing | removes the file, `SAVE_STOPPED`, ends by the signal | ends at once after the removal, also without an answer | pauses, goes on | the file is complete, ends by SIGPIPE | as HUP | no effect |
| Closing, removing, after a failure | the removal goes on, the answer names the failure, ends by the signal | waits like the first | pauses, goes on | the removal goes on, ends by SIGPIPE | as HUP | no effect |
| Closing, removing, after a signal | this is the second one: the removal goes on, `SAVE_STOPPED`, ends by the first signal | waits like it | the same | the removal goes on, ends by the first signal | as HUP | no effect |
| Answering | the file is complete and stays, ends at once by the signal, no answer | the run is over | pauses, goes on | the file is complete, ends by SIGPIPE | as HUP | no effect |
| Ending | the file is complete, the answer is out, ends by the signal | the run is over | pauses, goes on | the answer is out, ends as usual | as HUP | no effect |

QUIT and ABRT end with 131 and 134. A signal that comes during the last look at a failed run can end the program before the answer. The program still ends by the signal then, and nothing is left.

**Ctrl-Z at the question:** the key does nothing there. Endstate says so, throws away what was typed and asks again. A pause would give the terminal to the shell, which shows again what is typed, and after `fg` the first keys can come before Endstate has hidden them again. With the key off there is no such moment, and no other program of a script stops either. The key comes back with the visible letters, by the same single call, on every way out. **Best alternative:** let the key pause and hide the terminal again after `fg`.

**Backspace at the question:** one Backspace takes one letter away, with its accents, on all three systems. On Windows Endstate therefore takes each key at once too, and handles Backspace, Ctrl-Backspace for a word and Esc for the line. The passphrases of the `backup` commands come in through the same question. **Best alternative:** let Windows handle the keys. It counts parts of 16 bits, so half of an emoji or a letter without its accent can stay, and nobody sees that.

**A pause from another program at the question:** Endstate takes each key at once, so no half password waits in the terminal for a shell, also when a whole script is paused. Because of this, Endstate itself handles the keys that change a line: Backspace, Ctrl-H, Ctrl-W, Ctrl-U and Ctrl-D. After `fg` it throws away what was typed, hides the terminal again and asks again. It does the same whenever it finds the terminal changed, and looks fifty times a second. The system stops the program, and the shell sets its own terminal then, as after any program that uses the whole window. **Best alternative:** notice the signal and give the terminal back first. The program must then stop itself, and in a script that stop can come after `fg`, when no shell notices it.

**A pipe:** in `endstate unlock … | cat` the same Ctrl-C ends the other program too, and the answer finds no reader. While Endstate holds a file, and after a stop, such a write fails and does not end the program. So the clean-up is complete, and the shell still sees the end by the signal.

**The test** `TestWhatHappensAtEachStep` runs the program at a real terminal and holds it at each step. It covers each of the nine steps with each of fifteen events: the six signals, two of each, and the three closed ends. It runs `lock`, `unlock`, and `unlock` on a disk that needs a name for the file. It does not cover:

- **The time inside a step.** The run is held at its beginning, for example before the work on the password and not in it.
- **SIGKILL and SIGSTOP at the question.** No program hears them, so the terminal stays hidden until the shell changes it. What was typed until then is not in the terminal. After SIGSTOP and `fg`, Endstate asks again. A very simple shell does not set its own terminal, and then shows nothing that is typed until `stty sane`.
- **A removal that never ends.** Only a kill helps there.
- **macOS.** The test needs a terminal of Linux. The code is the same, with other calls for the terminal, and needs a look by hand: Ctrl-C, Ctrl-Z and Ctrl-Y at the question, and a closed window.
- **Windows.** It has no TSTP, QUIT, ABRT or SIGPIPE. Ctrl-C at the question, Ctrl-Break and a closed window need a run there. Windows itself ends a program a few seconds after its window is closed, also during a removal that is slower.

An unfinished file of `lock` is locked. It goes in the same ways, but nobody is told of one.

**The unfinished file cannot be removed:** the disk goes away during the writing, or its rights change. Then a part of the save, or all of it, can stay there unencrypted. `unlock` fails with the reason and names each place where a readable copy can still be. Any removal that failed counts, also with "not found", because a disk that went away answers that. A disk can also give the last name and go away before it says so, so that name is then told too. The app shows the place and says: "Connect the disk again and delete this file."

`lock` opens its result again and checks that the content is a save before it reports success. It reads what the system gives back, before the disk has confirmed it. So the result tells the person to open the locked save once on the other computer. An unfinished file of `lock` is locked, so it needs no such message.

Neither command replaces an existing file. The disk itself refuses a taken name, in a rename or when the file gets a second name. A disk that can do neither leaves a very short moment between the look at the name and the rename, in which another program could take it.

**Where the readable copy may go:** `unlock` writes only where the system keeps the file from other accounts. It asks that of the folder and the file that it has made, through their open handles, and not of the way there. So no link, no mount and no other path to a place changes the answer. It makes an empty file and removes it before it asks for the password, and it looks again at the real one before the first byte. A run that is killed in that moment can leave an empty one, which the next `unlock` removes.

| System | What the open file and its disk must show |
|---|---|
| Linux | This account owns it, and the mode gives others nothing. The disk is no FUSE disk and has a device of this computer, or is one of the kinds that have none: btrfs, bcachefs, ZFS, overlayfs, eCryptfs, tmpfs and ramfs. |
| macOS | The same owner and mode. The disk is local, heeds owners, is not FAT or exFAT, and this account or root mounted it. |
| Windows | The volume keeps access lists, and the file has a path that starts with its volume, which no network folder has. The file gets its access list in the step that makes it. |

This refuses sticks with FAT or exFAT, network folders, disks of Windows below Linux, and the disk images and external disks for which a Mac ignores owners, as it does for most. With FUSE a program of some account says who gets in, and Linux does not say whether the files are on another computer. So encrypted folders such as those of gocryptfs, and NTFS through `ntfs-3g`, are refused too. FAT and exFAT on Linux pass when they are mounted so that only this person gets in. `lock` has none of these rules: a locked file goes anywhere.

**What can still go wrong in a place that passes:**

- **The folder of another account on Windows.** That account cannot read the file, but it can delete it and put another save there. So the app opens a save only into its own folder.
- **A FUSE disk on macOS that this person connected.** When it calls itself local and keeps owners, it passes, although its files can lie on another computer. macOS does not tell.

**Best alternative:** allow such places and tell the person. There each way to the place needs a rule of its own, and the one that is missing shows the save to somebody else. The person can still copy the finished file wherever they want.

**The folder around it, on Linux and macOS:** the owner of the target folder can take away what comes into it, and put something else there. So `unlock` opens that folder first and refuses one that belongs neither to this account nor to root. Every later step starts at the open folder. What remains for each way to get at the file:

| What another account has | What stops it |
|---|---|
| It owns the target folder | The owner of the open folder must be this account or root. |
| It owns a folder above it | It can move the target folder, but not get at the file in it. When the path leads elsewhere before the last name, `unlock` fails. |
| It mounted the disk, before the look or after it | The look is at the made file, and asks who mounted its disk. |
| It may change the access list of the target folder | The folder of its own, as the next paragraphs say. |
| A link on the way | It is followed once, when the folder is opened. |

**Who mounted a disk:** on macOS each account may mount over a folder of its own, and the owner of a disk image can read all that is in it. The system notes who mounted it: root for a disk that somebody plugs in, and for a disk image or a network folder the account that opened it (the sources of `DiskArbitration` and `xnu`). On Linux only root can mount, except with FUSE, which is refused. **What Linux does not tell:** when a service of the desktop mounts a disk or an image for an account, the system says root. Then only the owner of the folder counts.

**A run as root** has the folders of root only. The folder of the person who used `sudo` is refused, because the file would belong to root there and the person could not read it. The way on is to leave `sudo` out.

**macOS:** a folder can pass on entries of its access list, which the modes 0600 and 0700 do not stop. Such an entry can also give another account the right to take a new folder, and then to change its list and its mode at any moment. So `unlock` makes a folder of its own. While that is empty, `unlock` takes the entries away, sets the mode 0700 and looks at the open folder, and then does all three once more. The order matters: only root can give a folder to another account. When the list was emptied and the folder is then still of this account, nobody else has a right to it or can get one. The file is made inside, so another account never had a way to it. `unlock` empties the list of the empty file too before the first byte.

**The folder of its own, on macOS and on other disks of Linux:** another account that may rename in the target folder can put a link or another folder in its place. So `unlock` opens its folder once, and makes, names and removes the file through the open folder, wherever that is by then. It does not follow a link at the path. `chmod` and `ls` know only paths. On macOS they run inside the folder, and only after its number is the same as that of the open one. **Best alternative:** ask the system for the access list of an open file without another program. Go has no call for that, and we would have to copy the form of the data from the system.

## 8. What stays readable, and what is not protected

Readable from outside: the file name, date and size, and that it is locked with `age` and a password.

Not protected:

- an ordinary copy that still exists: kept saves, a file sent earlier, the source of `lock` at a terminal, the opened copy after a setup
- the folder `endstate-apply-…` in the system's place for temporary files: a run that reads a save unpacks it there and removes it at its end. After a power cut the settings stay there until the system clears that place.
- a password that is easy to guess, or that travels with the file
- a password that somebody typed inside a command, as in `echo … | endstate lock`: the shell can keep the command in its history, which is often a file
- the memory of the running program, which holds the password and parts of the save. The system can write it to the disk: for swap, for hibernation, and on Windows for a crash when somebody has set that up.
- a computer that somebody else controls
- the origin: a stranger cannot change the file unseen, but can send another one with a password of their own. An unlocked save is checked like any received file.
- deletion or exchange of the file for an older one.
