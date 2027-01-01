## Goal for a person

Somebody who never opens a terminal moves to a Mac, keeps its save up to date and takes back what they do not want, with the same clicks as on Windows.

## Decisions

### 1. Kept saves need no new rule but one

The rules compare what a save says with what the computer says. They already know the sources of a Mac. One rule holds back a new program of the source `other`, because on Linux that source depends on the PATH of a run. On a Mac it is the folders of apps, the same for every run, so a new app there is new.

### 2. Updates

| Question | Answer |
|---|---|
| Which version? | The one that the person saw. The run asks Homebrew again without fetching a list. When the offer differs from the row, the row is `failed` with `not_offered`, and nothing starts |
| Who refreshes the list? | `updates`, before it asks. `HOMEBREW_FORCE_API_AUTO_UPDATE` fetches Homebrew's own list when it is some minutes old, and leaves Homebrew itself as it is. Without a connection Homebrew uses the list that it has |
| Other taps? | Only `brew update` fetches their lists, and that also updates Homebrew. So a package of another tap is offered when its list names an update, and is `list_not_refreshed` otherwise |
| An open app? | Skipped with `app_open`. Homebrew puts new files under an app, and quits it first when the cask says so. Either can lose work |
| How does Endstate know that it is open? | The list of installed casks names the apps of most casks, and macOS says what an installer package brought. `ps` names the program of each process with its path. Only the main program in `Contents/MacOS` of the app counts: a helper or a widget can run while the app is closed, and would hold the update back for ever. When nobody knows the app, `open` is missing and the event before the update says to close the app first |
| And an app that opens meanwhile? | The download takes the longest. So the run downloads first, looks again, and then updates. Some seconds stay. `HOMEBREW_NO_UPGRADE_QUIT_CASKS` keeps Homebrew from quitting the app in them. A script of a cask or of an installer package can still end an app, and Endstate does not see that before |
| macOS refuses? | Since macOS 13, a program may change the apps of others only with the permission App Management. Homebrew names it in its error. The row is `needs_app_permission`, and its message says where the person allows Endstate |
| Packages that come along? | Homebrew also updates what the package needs, and what would break without it. `alsoChanged` names those of the save, as today |
| A pinned package? | `held_by_package_manager`, as `updates` already says |
| What proves it? | The list of installed versions after the run, never the exit code alone |

A command-line package has no open program to lose work in, so it is never held back.

### 3. The daily run

- One file, `~/Library/LaunchAgents/com.substratesystems.endstate.daily.plist`, written whole from the intent. Endstate touches only a file that has this label and starts `schedule run`. A link, or a file of somebody else, stays, and the answer says so.
- `launchctl bootstrap` and `bootout` in the domain of the person's desktop session. The daily run needs no administrator.
- `launchd` makes up for a time that the Mac slept through, and not for one at which it was off. So the job also starts at each login, and every start has `--if-due`. Such a run ends at once when another one ended since the last planned time. Without any run yet, the time counts from the registration, so the switch itself starts nothing. A weekly run is on Monday, as on Linux.
- The person can switch the background item off in the system settings. macOS then ends the job and leaves its file. `launchctl` does not know of this switch: a test on macOS 26 shows that `bootstrap` starts the job all the same, while macOS keeps it as not allowed.
- So Endstate asks macOS itself, with `SMAppService.statusForLegacyURL`. The test shows that it needs no administrator, and that it still gives the right answer after the file went and came back. While the answer is "requires approval", `daily` says `NOT_STARTED`, and the remedy names the place in the system settings. The switch in Endstate writes the file and starts nothing, also after it went off and on. When the person allows the item, macOS starts the job itself.
- macOS 12 has neither the switch nor the question. There, and for a job that did not load, the switch in Endstate starts the job again.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests with a pretended Homebrew, `ps` and `launchctl` |
| What macOS and Homebrew answer | A test on a hosted Mac, for `launchctl` and the system settings before the code was finished, and for an update after its first version |
| The real Homebrew and the daily run | The same Mac with the engine: an old version is updated, and a run is registered, started, seen in the kept save and ended |
| The app | A walk through the desktop app there, with pictures: save, set up, history, undo, updates |
| The code | A review by somebody else |

## What nobody knows yet

- How a person's own Mac differs from a hosted one: years of settings, other folders, an older macOS. A tester with their own Mac finds that out before the word "preview" goes.
- When macOS asks for the permission App Management. The hosted Mac let Homebrew change an app without it, also after its permissions were reset. So only Homebrew's own words are known, and the release says so.

## When it is done

Pages that appear prove nothing. It is done when an old version was updated, the daily run saved a new app, and the history took a change back, each on a real macOS.
