## Goal for a person

Somebody presses `Set up`, types the password of the Mac for each app that needs it, or skips that app, and every app says how it went.

## What a hosted Mac showed before the code

| Question | Answer |
|---|---|
| How often does Homebrew ask? | Once in each run, with the right password, for an installation, an update and a removal |
| And after a no? | Again for each further call of `sudo`. The installation of a package has one. The update and the removal of an app with services have many |
| And after a wrong password? | `sudo` asks three times, always with the same text. Then Homebrew can go on to its next call |
| What does a no leave behind? | The app and its entry in Homebrew stay as they were |
| Does a variable of Endstate reach the window? | Only one whose name starts with `HOMEBREW_` |

## Decisions

### 1. The window

Homebrew passes `SUDO_ASKPASS` on and then calls `sudo -A`. `sudo` starts that program, shows nothing itself and reads the password from its output.

- The program is a short script of the system shell. It calls `/usr/bin/osascript` with a dialog that hides what is typed.
- For each run of Homebrew, Endstate makes a new folder with a random name that only the person can open, and writes the script into it. It takes the folder away after the run. Beside the script lie the name of the app and the text of the window, as data. They are never a part of a program.
- **A no holds.** The script leaves a mark in the folder when the person skips or ten minutes pass. With the mark, each later call ends at once without a window.
- **A wrong password.** All tries of one `sudo` have the same parent process. A second call from it means that the password before was wrong, and the window says so. After the third one the next call gets no window, as after a no.
- The window says: `Homebrew needs the password of this Mac to install Zoom.` and that Endstate does not see it.

### 2. When it comes

Only when all of this holds: macOS, `sudo` would find no terminal, the desktop session of the person, an account in the group `admin`, and no `SUDO_ASKPASS` of the person. The terminal that counts is the one of the Homebrew process. An update gives Homebrew none, also when Endstate itself has one, so the window comes there too.

### 3. What a row says

| What happened | Row |
|---|---|
| Skipped, or no answer | `cancelled_by_user`, and it can be tried again |
| Three wrong passwords | `needs_administrator`, with a message that the password was not right, and it can be tried again |
| No right to administer the Mac | `needs_administrator`, and an administrator has to do it |

### Who can see the password

- It goes from `osascript` to `sudo` through a pipe. No file, log, event, argument or variable has it. Endstate reads only the output of Homebrew, and `sudo` does not print it.
- Another program of the same person could write to the folder in the moment before `sudo` starts the script. Such a program can do everything that the person can, and could also show a window of its own. So the folder keeps out other accounts, and not a harmful program of the same one.

### Alternatives

- The window of macOS itself, `do shell script … with administrator privileges`, runs a command as root. Homebrew refuses to run as root.
- A helper that always runs as root would keep a right that is needed for minutes.
- To allow Homebrew everything for some minutes, in the files of `sudo`, would open the Mac for every other program in that time.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests run the real script with a pretended `osascript`, and with calls of several parent processes |
| The real window | A hosted Mac that asks for a password: a real installer package with a right password, a wrong one, `Skip this app` and no answer, with pictures |
| The password | The same run looks for it in each file of Endstate, in the events and in the list of processes |
| The code | Two reviews by others, both with the password first |

## What nobody knows yet

- Zoom and Office on a person's own Mac. The hosted Mac has neither an older version of them nor settings of a person.
- An administrator without a password. `sudo` does not take an empty one. The row then says that the password was not right.

## When it is done

An app with an installer package came from the desktop app with a typed password, and another was skipped, each on a real macOS.
