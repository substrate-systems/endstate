## Goal for a person

Somebody who never opens a terminal moves to a Mac, keeps its save up to date and takes back what they do not want, with the same clicks as on Windows.

## Decisions

### 1. Kept saves need no new rule but one

The rules compare what a save says with what the computer says. They already know the sources of a Mac. One rule holds back a new program of the source `other`, because on Linux that source depends on the PATH of a run. On a Mac it is the folders of apps, the same for every run, so a new app there is new.

### 2. Updates

| Question | Answer |
|---|---|
| Which version? | The one that the person saw. The run asks Homebrew again without fetching a list. When the offer differs from the row, the row is `failed` with `not_offered`, and nothing starts |
| Who refreshes the list? | `updates`, before it asks. `HOMEBREW_FORCE_API_AUTO_UPDATE` fetches the list and leaves Homebrew itself as it is. Without a connection Homebrew uses the list that it has, as today |
| An open app? | Skipped with `app_open`. Homebrew would end it, and unsaved work with it. The run also sets `HOMEBREW_NO_UPGRADE_QUIT_CASKS`, for an app that opens after the look |
| How does Endstate know that it is open? | The path of each app of a cask is in the list of installed casks. `ps` names the program of each process with its path. One that lies in the app is open. When either does not answer, `open` is missing and the event before the update says to close the app first |
| Packages that come along? | Homebrew also updates what the package needs, and what would break without it. `alsoChanged` names those of the save, as today |
| A pinned package? | `held_by_manager`, as `updates` already says |
| What proves it? | The list of installed versions after the run, never the exit code alone |

A command-line package has no open program to lose work in, so it is never held back.

### 3. The password window

Homebrew passes `SUDO_ASKPASS` on and then calls `sudo -A`. `sudo` starts that program, shows nothing itself and reads the password from its output.

- The program is a short script that calls `osascript` with a dialog that hides what is typed. The dialog names Endstate and the app.
- It stands in a new folder that only the person can read, and goes with the run. It holds no secret. What the dialog returns goes to `sudo` through a pipe. Endstate does not read it, write it or log it. The name of the app is an argument and never a part of the script.
- It is set only when all of this holds: macOS, no terminal, a desktop session, an account that may administer the computer, and no `SUDO_ASKPASS` of the person.
- `Skip this app` and ten minutes without an answer end the question. The app is `cancelled_by_user` and the others go on. After a wrong password the window says so, at most three times, because `sudo` stops then.
- An account that may not administer the computer gets no window, because its password would not help. The row says that an administrator has to install the app.

**Alternatives.** `do shell script … with administrator privileges` shows the window of macOS, but it would run Homebrew as root, which Homebrew refuses. A helper that runs as root all the time would keep a right that is needed for minutes. Opening a terminal is what this avoids.

**What it costs.** A window that is not from macOS asks for the password of the person. So it says which app it is for and that Endstate does not keep the password, and it never comes outside a run that the person started.

### 4. The daily run

- One file, `~/Library/LaunchAgents/com.substratesystems.endstate.daily.plist`, written whole from the intent. Endstate touches only a file that has this label and starts `schedule run`. A link, or a file of somebody else, stays, and the answer says so.
- `launchctl bootstrap` and `bootout` in the domain of the person's desktop session. The daily run needs no administrator.
- `launchd` makes up for a time that the Mac slept through, and not for one at which it was off. So the job also starts at login, with `--if-due`: the run ends at once unless the last one is from before the last planned time.
- The person can switch it off in the system settings of macOS. Then `registered` is false with `NOT_STARTED`, and Endstate does not switch it on again by itself.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests with a pretended Homebrew, `ps`, `sudo` and `launchctl` |
| The real Homebrew | The hosted Mac of each pull request: an old version is installed, updated and seen |
| The password window | A hosted Mac whose account gets a password and loses its free `sudo`: a real installer package with a right password, a wrong one and no answer |
| The daily run | The same Mac: registered, started, seen in the kept save, switched off |
| The app | A walk through the desktop app there, with pictures: save, set up, history, undo, updates |
| The code | Two reviews by others, one of them for the password alone |

## What nobody knows yet

- How a person's own Mac differs from a hosted one: years of settings, other folders, an older macOS. A tester with their own Mac finds that out before the word "preview" goes.
- Whether macOS shows its own note about a background item for a program without a signature, and with which name. The hosted Mac shows it.

## When it is done

Pages that appear prove nothing. It is done when an app with an installer package came from the desktop app with a typed password, an old version was updated, and the history took a change back, each on a real macOS.
