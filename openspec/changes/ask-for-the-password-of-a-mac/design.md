## Goal for a person

Somebody presses `Set up`, types the password of the Mac for each app that needs it, or skips that app, and every app says how it went.

## What a hosted Mac showed before the code

| Question | Answer |
|---|---|
| How often does Homebrew ask? | Once in each run, with the right password, for an installation, an update and a removal |
| And after a no? | Again for each further call of `sudo`. The installation of a package has one. The update and the removal of an app with services have many |
| And after a wrong password? | `sudo` asks three times, always with the same text. Then Homebrew can go on to its next call |
| What does a no leave behind? | With an installer package the app and its entry in Homebrew stay as they were. The source of Homebrew shows one more case, which the test did not meet: it goes on without the password when only a service needs it, and then updates or removes the app |
| Does a variable of Endstate reach the window? | Only one whose name starts with `HOMEBREW_` |

## Decisions

### 1. The window

Homebrew passes `SUDO_ASKPASS` on and then calls `sudo -A`. `sudo` starts that program, shows nothing itself and reads the password from its output.

- The program is a short script of the system shell. It calls `/usr/bin/osascript` with a dialog that hides what is typed.
- For each run of Homebrew, Endstate makes a new folder with a random name that only the person can open, and writes the script into it. It takes the folder away after the run. Beside the script lie the name of the app and the text of the window, as data. They are never a part of a program.
- **A no holds.** The script leaves a mark in the folder when the person goes on without the password or ten minutes pass. With the mark, each later call ends at once without a window. A window that does not work is nobody's answer. It leaves no mark, and the row says that the right password did not come.
- **A wrong password.** All tries of one `sudo` have the same parent process. A second call from it means that the password before was wrong, and the window says so. After the third one the next call gets no window, as after a no.
- The window says: `Homebrew needs the password of this Mac to install Zoom.` and that Endstate does not see it. Its other button says what a no does: `Skip this app` for an installation, and `Go on without it` for an update or a removal, where Homebrew can go on.

### 2. When it comes

Only when all of this holds: macOS, `sudo` would find no terminal, the desktop session of the person, an account in the group `admin`, and no `SUDO_ASKPASS` of the person. The terminal that counts is the one of the Homebrew process. An update gives Homebrew none, also when Endstate itself has one, so the window comes there too.

**Not for an update where a no would take the app away.** For most apps Homebrew asks before it takes anything away. For a few it does not: it moves the app and then needs the password for a last step, such as a certificate or a keyboard layout, or it starts the app's own uninstaller first, or it moves what the person made to another folder. When the old version does not go as Homebrew planned, it puts nothing back. So an update starts only when no part of the app can go or move before the question. Endstate reads that from Homebrew's notes about the installed version, because that one goes first. Before the question only these steps may come: one that ends the app or its service, one that sets the rights of a file, and one that asks itself. In every other case the update does not start, and the row is `update_by_hand`. It starts for a person whose `sudo` needs no password. A setup has no such case, because there is no old app to lose. An undo has one: a person who removes an app and then says no has an app that is partly gone, and the row says so.

### 3. A Mac without Homebrew

A new Mac has no Homebrew, and its official installer needs the password. Endstate runs that installer already, after the person agreed, and until now it stopped without a terminal. The installer takes `SUDO_ASKPASS` as Homebrew does, so it gets the same window, with its own text and the button `Not now`.

- **It asks twice.** On a Mac with an Apple processor the installer writes its path into `/etc/paths.d` at the end, from a shell of its own, and `sudo` remembers a password only for the shell that asked. A hosted Mac showed this. A Mac without the command line tools of Apple loads them first too, which can take longer than `sudo` remembers. So the window says that Homebrew asks a second time after its download. It then waits twelve hours and not ten minutes, so that a person who went away does not lose the setup.
- **After a no** the apps of Homebrew are not installed in this run. What the installer brought until then stays: nothing at the first window, and the tools and files of Homebrew at a later one. The next setup goes on from there.

### 4. What a row says

The list of installed packages decides first. An app that has the new version is updated, and one that is not in the list is removed, whatever the person answered. An undo that did not get the password says that parts of an app can still be there. The table is for a run of Homebrew that failed.

| What happened | Row |
|---|---|
| Skipped, or no answer | `cancelled_by_user`, and it can be tried again |
| Three wrong passwords, which `sudo` says itself in the output of Homebrew. The number of windows proves nothing, because the third password can be right | `needs_administrator`, with a message that the right password did not come, and it can be tried again |
| No right to administer the Mac | The same, without a window. An update of an app with an installer package does not start then, because Homebrew would first take the services of the app away |

### Who can see the password

- It goes from `osascript` to `sudo` through a pipe. No file, log, event, argument or variable has it. Endstate reads only the output of Homebrew, and `sudo` does not print it.
- The script is new in each run of Homebrew, in a folder that did not exist before. So there is no lasting file that somebody could change beforehand, and nothing to check before a run.
- Another program of the same person could still write to the folder while Homebrew runs. Such a program can do everything that the person can, and could also show a window of its own. So the folder keeps out other accounts, and not a harmful program of the same one.

### Alternatives

- The window of macOS itself, `do shell script … with administrator privileges`, runs a command as root. Homebrew refuses to run as root.
- A helper that always runs as root would keep a right that is needed for minutes.
- To allow Homebrew everything for some minutes, in the files of `sudo`, would open the Mac for every other program in that time.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests run the real script with a pretended `osascript`, and with calls of several parent processes |
| The real window | A hosted Mac that asks for a password: a real installer package with a right password, a wrong one, `Skip this app` and no answer, with pictures |
| A Mac without Homebrew | The same Mac after its Homebrew was moved away: a no, and then the password |
| The password | The same run looks for it in each file of Endstate, in the events and in the list of processes |
| The code | Two reviews by others, both with the password first |

## What nobody knows yet

- The installer of Homebrew on a Mac without the tools of Apple. Hosted Macs have them, so the download and the second window were never seen there.
- Zoom and Office on a person's own Mac. The hosted Mac has neither an older version of them nor settings of a person.
- An administrator without a password. `sudo` does not take an empty one. The row then says that the right password did not come.

## When it is done

An app with an installer package came from the desktop app with a typed password, another was skipped, and a Mac without Homebrew got it and an app, each on a real macOS.
