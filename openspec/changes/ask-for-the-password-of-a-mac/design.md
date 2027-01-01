## Goal for a person

Somebody presses `Set up`, types the password of the Mac for each app that needs it, or skips that app, and every app says how it went.

## What a hosted Mac showed before the code

| Question | Answer |
|---|---|
| How often does Homebrew ask? | Once in each run, with the right password, for an installation, an update and a removal |
| And after a no? | Again for each further call of `sudo`. The installation of a package has one. The update and the removal of an app with services have many |
| And after a wrong password? | `sudo` asks three times, always with the same text. Then Homebrew can go on to its next call |
| What does a no leave behind? | With an installer package the app and its entry in Homebrew stay as they were. The source of Homebrew shows one more case, which the test did not meet: it goes on without the password when only a service needs it, and then updates or removes the app. When that update fails later, for example because the disk is full, the row says that cause and has `checkApp`. Without a known cause it says `cancelled_by_user`, also with `checkApp` |
| Does a variable of Endstate reach the window? | Only one whose name starts with `HOMEBREW_` |

## Decisions

### 1. The window

Homebrew passes `SUDO_ASKPASS` on and then calls `sudo -A`. `sudo` starts that program, shows nothing itself and reads the password from its output.

- The program is a short script of the system shell. It calls `/usr/bin/osascript` with a dialog that hides what is typed.
- For each run of Homebrew, Endstate makes a new folder with a random name that only the person can open, and writes the script into it. It takes the folder away after the run. Beside the script lie the name of the app and the text of the window, as data. They are never a part of a program. A cask gives its name itself, so one that is not from Homebrew's own list appears with its whole name, such as `example/tools/helper`. Otherwise it could ask for the password as another app. When a run was cut off, the folder stays for a day, because Homebrew goes on and can ask again. A later run then removes it. The folder never has the password.
- **A no holds.** The script leaves a mark in the folder when the person goes on without the password or ten minutes pass. With the mark, each later call ends at once without a window. A window that does not work is nobody's answer. It leaves no mark, and the row says that the right password did not come.
- **A wrong password.** All tries of one `sudo` have the same parent process. A second call from it means that the password before was wrong, and the window says so. `sudo` itself stops after the third. The script cannot know whether the third one was right, so the next step of Homebrew asks again, as a later question. Somebody who forgot the password can therefore see more windows, and `Go on without it` ends them.
- **A package that is not on the Mac.** A cask can name the package of an installer that this Mac does not have, and need an administrator only in a later step. The row after a no can then say that the app stays as it is, when a part of it is gone. One public cask is so. This stays as a known limit.
- **A later question.** `sudo` forgets a password after about five minutes. So a large app on a slow Mac can bring a second window in the same run, when the old version is already gone. This window says that, and it waits twelve hours and not ten minutes, so that nobody loses an app because they went away. Who says no there can lose the app, because Homebrew needs the password to put it back too. The row then has `checkApp` and says to check that the app opens. The desktop app shows its own words for a reason, so it needs the field and not only the message. This stays as a known limit: to keep the password alive in between, Endstate would need it itself or a right that lasts.

What the window says, with `Endstate does not see it or keep it.` below it:

| For | First question | A later one | Other button |
|---|---|---|---|
| An installation | Homebrew needs the password of this Mac to install Zoom. | … once more to install Zoom. Without it, parts of Zoom can be on this Mac, and it may not open. | `Skip this app` |
| An update | … to update Zoom. Without it, Zoom can stay on the version that you have. | … once more to update Zoom. It can have taken the old version away already, so without the password Zoom can be missing. | `Go on without it` |
| A removal | … to remove Zoom. Without it, parts of Zoom can stay, and it may not open any more. | … once more to remove Zoom. Parts of it can be gone already, so without the password it may not open any more. | `Go on without it` |
| Homebrew itself | Endstate installs apps with Homebrew, and Homebrew needs the password of this Mac to set itself up. It can ask again, also after its download. | Homebrew is not finished yet. It needs the password of this Mac once more to set itself up. | `Not now` |

### 2. When it comes

Only when all of this holds: macOS, `sudo` would find no terminal, the desktop session of the person, an account in the group `admin`, and no `SUDO_ASKPASS` of the person. The terminal that counts is the one of the Homebrew process. An update gives Homebrew none, also when Endstate itself has one, so the window comes there too.

**Not for an update where a no would take the app away.** For most apps Homebrew asks before it takes anything away. For a few it does not: it moves the app and then needs the password for a last step, such as a certificate or a keyboard layout, or it starts the app's own uninstaller first, or it moves what the person made to another folder, or it deletes the file in the person's own `LaunchAgents` folder that starts a helper of the app. When the old version does not go as Homebrew planned, it puts nothing back. So an update that cannot finish without the password starts only when no file of the app or the person can go or move before the first question. When only a service of the app belongs to root, Homebrew goes on without the password, so a no costs nothing there. Endstate reads that from Homebrew's notes about the installed version, because that one goes first. Before the question only these steps may come: one that ends the app or its service, one that sets the rights of a file, and one that asks itself. In every other case the update does not start, and the row is `update_by_hand`. It starts for a person whose `sudo` needs no password. A setup has no such case, because there is no old app to lose. An undo has one: a person who removes an app and then says no has an app that is partly gone, and the row says so.

### 3. A Mac without Homebrew

A new Mac has no Homebrew, and its official installer needs the password. Endstate runs that installer already, after the person agreed, and until now it stopped without a terminal. The installer takes `SUDO_ASKPASS` as Homebrew does, so it gets the same window, with its own text and the button `Not now`.

- **It asks more than once.** The installer works in several shells, and `sudo` remembers a password only for the shell that asked. On a Mac with an Apple processor it asks at the start, and again at the end, when it writes its path into `/etc/paths.d`. A Mac without the command line tools of Apple loads them in between, in one more shell, so more windows can come there. So no text names a number: the first window says that Homebrew can ask again, and each later one says that it is not finished yet. Each of them waits twelve hours, so that a person who went away does not lose the setup.
- **After a no** the apps of Homebrew are not installed in this run. What the installer brought until then stays: nothing at the first window, and the tools and files of Homebrew at a later one. The next setup goes on from there. A warning says that the password did not come, and no error is reported.

### 4. What a row says

The list of installed packages decides first. An app that has the new version is updated, and one that is not in the list is removed, whatever the person answered. An undo that did not get the password says that parts of an app can still be there. The table is for a run of Homebrew that failed.

| What happened | Row |
|---|---|
| Skipped, or no answer | `cancelled_by_user`, and it can be tried again |
| Three wrong passwords, which `sudo` says itself in the output of Homebrew. The number of windows proves nothing, because the third password can be right | `needs_administrator`, with a message that the right password did not come, and it can be tried again |
| No right to administer the Mac | The same, without a window. An update of an app with an installer package does not start then, because Homebrew would first take the services of the app away |

### Who can see the password

- It goes from `osascript` to `sudo` through a pipe. No file, log, event, argument or variable has it. Endstate reads only the output of Homebrew, and `sudo` does not print it.
- The script is new in each run of Homebrew, in a folder that did not exist before. This takes the place of a check before each run: there is no lasting file that somebody could change beforehand.
- Another program of the same person could still write to the folder while Homebrew runs. Such a program can do everything that the person can, and could also show a window of its own. So the folder keeps out other accounts, and not a harmful program of the same one.

### Alternatives

- The window of macOS itself, `do shell script … with administrator privileges`, runs a command as root. Homebrew refuses to run as root.
- A helper that always runs as root would keep a right that is needed for minutes.
- To allow Homebrew everything for some minutes, in the files of `sudo`, would open the Mac for every other program in that time.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests run the real script with a pretended `osascript`, and with calls of several parent processes. No answer in ten minutes is tested only there |
| The real window | A hosted Mac that asks for a password: a real installer package with a right password, wrong ones, a no for an installation, an update and a removal, with pictures |
| A Mac without Homebrew | The same Mac after its Homebrew was moved away: a no, and then the password |
| The password | The same run looks for it in each file of Endstate, in the events and in the list of processes |
| The code | Two reviews by others, both with the password first |

## What nobody knows yet

- The installer of Homebrew on a Mac without the tools of Apple. Hosted Macs have them, so nobody saw that download, or how many windows come there.
- A second window in an update. It follows from the source of Homebrew and `sudo`, and no test met it: the package there is small.
- Zoom and Office on a person's own Mac. The hosted Mac has neither an older version of them nor settings of a person.
- An administrator without a password. `sudo` does not take an empty one. The row then says that the right password did not come.

## When it is done

An app with an installer package came from the desktop app with a typed password, another was skipped, and a Mac without Homebrew got it and an app, each on a real macOS.
