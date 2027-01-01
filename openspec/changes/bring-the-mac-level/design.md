## Goal for a person

Somebody who never opens a terminal moves to a Mac, keeps its save up to date and takes back what they do not want, with the same clicks as on Windows.

## Decisions

### 1. Kept saves need no new rule but one

The rules compare what a save says with what the computer says. They already know the sources of a Mac. One rule holds back a new program of the source `other`, because on Linux that source depends on the PATH of a run. On a Mac it is the folders of apps, the same for every run, so a new app there is new.

### 2. Updates

| Question | Answer |
|---|---|
| Which version? | The one that the person saw. The run asks Homebrew again without fetching a list. When the offer differs from the row, the row is `failed` with `not_offered`, and nothing starts |
| Who refreshes the lists, and Homebrew itself? | `updates`, with its first question. It lets Homebrew do what it does for anybody who types `brew outdated`: about once a day it updates itself and the lists of other taps. `HOMEBREW_FORCE_API_AUTO_UPDATE` also fetches Homebrew's own list when that is some minutes old. Nobody else would do it for a person without a terminal, and an old Homebrew can stop working after an update of macOS. Without a connection Homebrew uses what it has. After months, its own update can take longer than the two minutes that `updates` gives each source. Ended in the middle, it could stay broken. So Endstate lets it go on, answers `timed_out`, and the next look is quick. The same holds when the person stops the look. Another command of Endstate can then run beside it, and nothing keeps the two apart: a lock of Homebrew only stops a second update of itself. The same happens to a person who types `brew` in two windows. This risk is accepted, because it is short and comes about once a day |
| And a person who forbids that? | `HOMEBREW_NO_AUTO_UPDATE` stays in force. Endstate sees it in the environment and not in a `brew.env` file, which Homebrew reads too. Then the list of another tap can be old, so a package of it without an update is `list_not_refreshed` and not up to date |
| An open app? | Skipped with `app_open`. Homebrew puts new files under an app, and quits it first when the cask says so. Either can lose work |
| Which updates of a cask start at all? | Only one whose every kind of step Endstate knows. Endstate has a list of the kinds whose work is clear: Homebrew puts a part in its place, takes one away, changes a file of the cask, ends a service or a program, or starts a program of the cask. What such a program does is not in the list: it is the matter of the cask, as for anybody who uses Homebrew. A kind that is not in the list, a step in Ruby, which Homebrew does not show, an installer that Homebrew leaves to the person, and a cask without a note about what is installed start nothing: `update_by_hand`. Endstate asks this, and the question of the password, once more directly before the download and after it. So an answer that was missing in the plan starts nothing unsafe. So a new kind in a later Homebrew is safe before anybody has looked at it. What is installed comes from Homebrew's own notes: the receipt of the cask, and the definition that it kept. The list of `brew info` has the newest definition, and there the app can have another name already. For the steps of the installation that newest definition counts too |
| How does Endstate know that it is open? | Homebrew's notes name the apps of most casks, and macOS says what an installer package brought. macOS keeps a list of the open apps (`NSWorkspace.runningApplications`, which Homebrew reads too), and an app in it is open. A test on a hosted Mac showed there an app whose main program is a script, one whose launcher had become `java`, one in `Contents/Resources`, one without a window and one that a terminal had started. `ps` alone did not show the first two: it has the name that a program was started with. It comes as the second source, for the programs of other people and those without a window: an app is open too when its main program in `Contents/MacOS` runs. What macOS runs by itself does not count, because it would hold the update back for ever: login helpers, widgets and services. When any other part runs, when nobody knows the app, when the cask has an installer of its own and when macOS gives no answer, `open` is missing, and the message before the update says to close the app first |
| And an app that opens meanwhile? | The download takes the longest. So the run downloads first, looks again, and then updates. That look has a time of its own, however long the download took, and without an answer the update does not start. At the second look, a part that did not run before counts as the open app too. Some seconds stay. Since version 6, `HOMEBREW_NO_UPGRADE_QUIT_CASKS` keeps Homebrew from quitting the app in them. A script of a cask or of an installer package can still end an app, and Endstate does not see that before |
| The password of the Mac? | An update gets no terminal, so nobody can type it. Homebrew always asks for an installer package, a keyboard layout, a part of the system (`kext`), a certificate to delete, and a script or a step that runs as root. It also asks for a file to delete that is there, and when the person's account may not replace a part of the app: it belongs to somebody else, or lies in a folder of root. By then Homebrew has often taken a service or an app away, and it puts only some of them back. So such an update does not start, and its row is `needs_administrator`. It starts for a person whose `sudo` needs no password, or who has a `SUDO_ASKPASS`. For a cask that only ends services Homebrew asks when one belongs to root. There it goes on without the password, and the old service can stay until the next start of the Mac. Its `permission` is `unknown`. For the owner Endstate looks at the app and two levels below it, and it does not look for a folder to remove that nobody may read. When something fails after Homebrew began, whatever the reason, the message does not say that the app is still there, because Homebrew's list cannot know it: it asks the person to check |
| macOS refuses? | Since macOS 13, a program may change the apps of others only with the permission App Management. Homebrew names it in its error. The row is `needs_app_permission`, and its message says where the person allows Endstate |
| Packages that come along? | Homebrew also updates what the package needs, and what would break without it. `alsoChanged` names those of the save, as today |
| A pinned package? | `held_by_package_manager`, as `updates` already says |
| What proves it? | The list of installed versions after the run, never the exit code alone |

A command-line package has no open program to lose work in, so it is never held back.

### 3. The daily run

- One file, `~/Library/LaunchAgents/com.substratesystems.endstate.daily.plist`, written whole from the intent. Endstate touches only a file that has this label and starts `schedule run`. A link, or a file of somebody else, stays, and the answer says so.
- `launchctl bootstrap` and `bootout` in the domain of the person's desktop session. The daily run needs no administrator.
- `launchd` makes up for a time that the Mac slept through, and not for one at which it was off. So the job also starts at each login, and every start has `--if-due`. Such a run ends at once when another one ended since the last planned time. Without any run yet, the time counts from the registration. So the first switch starts nothing, and one after some days without a run starts it at once. A weekly run is on Monday, as on Linux.
- The person can switch the background item off in the system settings. macOS then ends the job and leaves its file. `launchctl` does not know of this switch: a test on macOS 26 shows that `bootstrap` starts the job all the same, while macOS keeps it as not allowed.
- So Endstate asks macOS itself, with `SMAppService.statusForLegacyURL`. The test shows that it needs no administrator, and that it still gives the right answer after the file went and came back. While the answer is "requires approval", `daily` says `NOT_STARTED`, and the remedy names the place in the system settings. The switch in Endstate writes the file and starts nothing, also after it went off and on. When the person allows the item, macOS starts the job itself.
- macOS 12 has neither the switch nor the question. There, and for a job that did not load, the switch in Endstate starts the job again.

## What is checked, and by whom

| What | How |
|---|---|
| Each rule above | Tests with a pretended Homebrew, `ps`, list of open apps and `launchctl` |
| What macOS and Homebrew answer | A test on a hosted Mac, for `launchctl` and the system settings before the code was finished, and for an update after its first version |
| The real Homebrew and the daily run | The same Mac with the engine: an old version is updated, and a cask whose app has its version in its name is skipped while it is open and updated afterwards, one with a step in Ruby is not started, and a run is registered, started, seen in the kept save and ended |
| The app | A walk through the desktop app there, with pictures: save, set up, history, undo, updates |
| The code | A review by somebody else |

## What nobody knows yet

- How a person's own Mac differs from a hosted one: years of settings, other folders, an older macOS. A tester with their own Mac finds that out before the word "preview" goes.
- Whether Homebrew updates itself from `updates` on a real Mac. The test there forbids it, so that Homebrew does not change during the test. The rule follows Homebrew's source.
- When macOS asks for the permission App Management. The hosted Mac let Homebrew change an app without it, also after its permissions were reset. So only Homebrew's own words are known, and the release says so.

## When it is done

Pages that appear prove nothing. It is done when Homebrew replaced an installed version on a real macOS, an open app was left alone there, the daily run saved a new app, and the history took a change back. The installed version is made older for this test, so a real new version of an app is seen first by the tester.
