## Context

The JSON is in [answers.md](answers.md), and a full example of each case is in `samples/`. This page has the reasons.

What the code does today:

- **No driver updates an app.** `InstallSource` of Winget runs `winget install` for the newest version, and gives `present` for an installed app without an update. `Install` of Chocolatey and Flatpak stops when the app is there. `apply --repin` installs an older or newer version again, but only for a held app.
- **Nothing in the engine asks for administrator rights.** Winget lets its installers ask. `choco` starts without rights and never asks.
- `capture --update` keeps the entry of a gone app, but not its settings files. It reads all settings again and needs Winget.
- **The daily run starts Winget** through `verify`. It saves only with auto-push. Its capture then becomes the registered manifest.
- `schedule enable` needs a manifest and writes all options new. It refuses on a computer that cannot start a daily run.
- `package-managers.lock`, `computer-id` and the folder of both do not move with a setting. The desktop app moves the state folder.
- `updates` says what is offered, and changes nothing.
- **`scan` is not there yet.** It is slice 7 of `show-changes-since-a-save`, and says what differs from a save. The automatic saves and the start of Manage need it.

## Goals / Non-Goals

**Goals:** nobody gets an update that they did not see. A save never gets worse by itself. One set of answers, also when the way of asking for permission changes.

**Non-goals:** see "Out of scope" in the proposal, and "Not in the first version" below.

## Decisions

### A. `install-updates`

| Closest thing today | What it lacks |
|---------------------|---------------|
| `updates` | It promises to change nothing |
| `apply` | It installs what a save lists, not what the person saw. It has no versions of now, and it ends in a check of the whole save |
| `apply --repin` | Only for held apps, and to the version of the save |

- **The name** says what happens. `update` differs by one letter from `updates`. `upgrade` reads like an update of Endstate itself.
- **The file is the consent.** The client sends back the rows that it showed, and the run starts an update only for these. The engine asks for exactly those versions, so for Winget and Chocolatey a version that came out in between is never installed. There is no `--all` that looks for itself. In a terminal, `endstate updates --json > seen.json` comes first, and `install-updates --from seen.json` second.
- **A package manager can change more than one app.** Chocolatey also updates packages that the new version needs, and can update packages that depend on it (`NugetService.cs` 2.4.3). Winget installs missing packages that an app needs. The run never forbids that with `--ignore-dependencies` or `--skip-dependencies`: the app could then be broken. Instead `alsoChanged` names each other app whose recorded version the run renewed. `from` is the version in `compareWith`. An app that waits for an answer is not there; `scan` shows it.
- **Why no plan that the engine stores:** a second client would replace it, and the rows already say everything.
- **The dry run does not go to the internet.** So one press on the button can run it first without a wait.
- **References and offered versions that no package manager writes are refused** before anything starts, for every source: a quote, a dash in front or a space could become an option, and for Chocolatey also a slash in front. Only a version of Winget can have a space, which its manifests allow (`PackageVersion` in the schema 1.10). The installed version is never an argument, and Winget writes texts such as `< 2.0` there.
- **Order:** apps with `permission` `needed`, then `unknown`, then `not_needed`, each in the order of the file, and `chocolatey` last of all. An app that is skipped keeps its place, because it can be free when its turn comes. The person answers first and can then go away.
- **An app whose program is not known is updated, with a word before.** For many MSI apps and most Chocolatey packages the engine finds no program. Some installers close an open app: the help of Inno Setup says of a silent run that it "will always close and restart such applications". So the dry run says for each such row that Endstate cannot tell, and that the person saves their work first. To leave these apps out would leave out most of Chocolatey.
- **An app that waits for a restart waits.** Windows carries out waiting file moves at the restart, in their order (`MoveFileEx`). A file of 2.0 could then replace one that 3.0 has already written. This is derived from the page of Microsoft and was not seen. So the row is `failed` with `reboot_required` until the computer has started again. An unknown start time does not block the update: a record that nobody can check would block it for ever. A recorded time that lies in the future does not count either, because a wrong clock would block the app until that day. Switching off and on with the fast start is no restart, so the message says: "Choose Restart in Windows; switching off and on is not enough." An app that already has the offered version is `present`: there is nothing to start.
- **A failure says only what the engine saw.** An installer can report an error and have done its work. The row stays `failed`, because nobody knows what is missing. Its text says that the new version is there, and another try would find nothing to do.
- **No time limit for an installer.** Ending one halfway can break an app. After ten minutes the run says that it still waits, and since when. Section G has what other commands do then.
- **A closed output stops the run** like `--stop-file`. Otherwise permission windows would come from a program that is no longer on the screen. The engine sees it at the event before each app, so no window opens after that. On Linux it must ignore `SIGPIPE`, else it dies there before it wrote the save.
- **The output of an update goes to a file of the run, not to a pipe.** So the update also survives the end of the engine.

**How each source updates:**

| Source | Call | Result from |
|--------|------|-------------|
| `winget` | `winget upgrade --id <ref> -e --source winget --version <available> --silent --disable-interactivity --accept-package-agreements --accept-source-agreements` | Exit code, then the version again |
| `chocolatey` | `choco upgrade <ref> --version <available> --yes --no-progress --limit-output`, started with administrator rights | Exit code, then the version from its records. An elevated program gives no output |
| `flatpak` | `flatpak update <installation> --app --noninteractive -- <ref>/<arch>/<branch>`, for each copy that has an update | Exit code, then version and build |

- **`--accept-...-agreements`:** `apply` accepts them today. Pressing "Update" is the same act.
- **Flatpak takes the newest version of its source.** `flatpak update --commit` would take the one that the person saw, but for an app of everybody it needs root: "Can't update to a specific commit without root permissions" (Flatpak 1.18.6, run in a container as an ordinary user). The offered version also comes from local data that can be old. So each Flatpak row has `newest`, the screen says "newest version", and `installedVersion` says what it became. One rule for both kinds of installation is easier to explain than an exact version for some.
- **An update of a named app never removes a runtime.** Flatpak adds that only to an update without a name (`flatpak-builtins-update.c`), and `--noninteractive` would then agree to it. The engine always names the app.
- **Flatpak can replace an app whose support ended by another app.** The person did not see that one, so the row is `skipped` with `not_supported`.
- **The dry run of a Winget app never says that the app changed or is gone.** Winget has no local list. An entry of the uninstall list with another version, or one that is missing, can still be the old app: an installer can write another text or another key. So such a row is `to_update`. The entry gives only `permission` and `open`. The engine finds it through `listed`, else through the `fingerprint` in the kept save. Without an entry, `permission` is `unknown`. The run asks Winget directly before the app, and compares Winget's text with Winget's text.
- **For Chocolatey and Flatpak** the dry run reads the records of Chocolatey and the local list of Flatpak. There it can say `present`, `not_installed` and, for Chocolatey, `version_changed`.
- **Exit codes of Winget:**

| Code | Result |
|------|--------|
| `0x8A150101`, `0x8A150052`, `0x8A150103`*, `0x8A150111`* | `skipped`, `app_open`. `0x8A150052` is a portable program that runs |
| `0x8A150102`* | `installer_busy`: the installer ended, because Windows was busy with another one. This is no protection against an installer that does not end: Winget itself waits for another installation of Winget without a limit |
| `0x8A150105`* | `disk_full` |
| `0x80072EE7`, `0x8A15000F`, `0x8A150008`*, `0x8A150045`*, `0x8A15004B`*, `0x8A150086`*, `0x8A150107`* | `unreachable` |
| `0x8A15010A`* | `reboot_required` |
| `0x8A150109`*, `0x8A15010B`* | `updated` with `rebootRequired` |
| `0x8A150019`* | `needs_administrator` |
| `0x8A15010F`, `0x8A15003A`* | `blocked_by_policy` |
| `0x8A150068` | `skipped`, `held_by_package_manager` |
| `0x8A150017` | `not_offered` |
| `0x8A150014` | `skipped`, `not_installed`. With the app still there: `not_offered` |
| `0x8A15002B`, `0x8A15004F`* | `present` when the offered version is there, else `not_offered` |
| `0x800704C7` | `skipped`, `cancelled_by_user`: Winget itself asked Windows for the rights, got none and started no installer (`ShellExecuteInstallerHandler.cpp`) |
| `0x8A15010C`, and an installer that ends with 1602 or 1223 | `skipped`. An installer uses these codes for a closed window and for a missing permission: a no to Windows for an MSI package gives `0x8A15010C` with 1602. So `closed_or_not_allowed` for an app with `needed` or `unknown`, and `installer_closed` with `not_needed` and for Chocolatey, which had its yes before it started |
| `0x8A150030` | `update_by_hand`: the old version has to go first, and its uninstaller fails (1603), because `--silent` lets it ask nobody. With 1602 or 1223 from the uninstaller, somebody said no or closed it: as in the row above, and another try can work |
| `0x8A150006`, `0x8A150049` | An installer failed: `update_failed` |
| Any other | `update_failed` |

A `*` marks a code that was not seen in the real runs of 2026-12-23 with Winget 1.11.510 and 1.30.320. It is mapped by its description in `returnCodes.md`.

- **An older Winget:** `winget list --details` exists from version 1.28 on, and 1.11 ends with `0x8A150002`. Then the run reads the version from the plain table. That table does not name the entry in the uninstall list, so the entry is not known, which is not the same as unchanged. Winget names the source in it only when it asks more than one, so with `--source winget` the column is not there. The reader goes by the columns and compares the number of rows with the number that Winget writes below.
- **An answer that nobody can read costs only the apps with a pin.** Without the list with the pins, the other one still has every app that Winget would update, and the source says that its answer is a part. Without the other one, `winget pin list` says which apps have no pin. When that is unclear too, there is no list, because an update could then go past a pin.
- **`cancelled_by_user` is `skipped` here and `failed` in `apply`.** An app that was not updated still works. `apply` stays as it is.
- **App Installer** brings Winget, and an update can end the Winget that installs it. The Microsoft Store updates it anyway. So its row in `updates` has `neededByEndstate`, and `count` leaves it out.

### B. Permission on Windows

**Default: usually one window for each app.** Winget opens it when its installer needs it. It can also start an uninstaller and other packages that the app needs, and each of them can ask again. For Chocolatey the engine starts `choco` with the "run as administrator" request of Windows, once for each package.

| `permission` | When |
|--------------|------|
| `needed` | Every Chocolatey package. A Winget app whose uninstall entry (see A) is in the list of the computer |
| `not_needed` | A Winget app whose entry is in the list of the user. Every Flatpak app. Any app when Endstate already has the rights |
| `unknown` | A Winget app without an entry |

- **`asks` is the whole answer** to "once or for each app". The client says it before the start: "usually one window for each app", and never an upper limit. Only the window for Chocolatey is certain, because Endstate opens it. For Winget, `needed` says that a window is to be expected: an uninstaller can also fail without one (`0x8A150030` with 1603), and then the row says that the app has to be updated by hand, and not that the person refused.
- **One window for several apps** is not built now (see "Not in the first version"). `apps` is a list, so that it can come later without another answer.
- **`answer` is honest.** The engine sees the window only for programs that it starts itself. For Winget, `given` needs an update of an app with `needed`, and `refused` the exit code. All else is `unknown`.
- **A window that nobody answers** can stay open. In real runs, one closed after two minutes, which counts as a no, and another one was still open after twenty. So nothing relies on Windows here: after ten minutes the run and the other commands say what is in the way and since when (section G).
- **Flatpak never opens a password window here.** Both options that answer its questions, `--noninteractive` and `--assumeyes`, also forbid that window. A person at the computer may update the apps of everybody without one. In the rare case where Flatpak needs more, the row is `failed` with `needs_administrator`.
- **An account without administrator rights** sees a password window. A no there is the same no.

### C. New versions in the save

- **One function does it:** `Replace(base, source, apps)` takes a save and gives a new file, in which the parts of the named apps come from the source. All other entries of the archive are copied as they are, without unpacking. In `manifest.jsonc` it changes only the entries of these apps, and passes on every field that it does not know.
- **After an update** the only new parts are `seenVersion`, `seenSource`, the name, and version and key in `fingerprint`. The name can hold the version, and it finds the app under its next key. `refs`, `driver` and `source` change only with another source. Settings are not read.
- **The newest reading is the truth, for every app of the save.** The run reads the installed apps once after the last update. So a save that an earlier run could not write is healed, and `compareWith` shows no other version for an app that updated itself. An app that was not read keeps its recorded version.
- **Only a version that the engine saw goes in.** With a restart pending and "Save what changed" on, the next look after the restart saves it.
- **An app that waits for an answer waits on.** With `held`, `undone` or `may_be_left_out`, its recorded version stays in both saves, unless this run updated that app. Otherwise an update of one app would bring back what the person undid for another.
- **Each row says whether the save has it** (`inSave`). `save.status` is about the file, and one source can still have given no answer after the run.
- **Only apps that the save holds.** It adds none, removes none, and leaves settings and choices alone. An app that the person left out stays out, also after "Update all". New and gone apps still wait for the person.
- **Two files change:** `newest`, and the file in `compareWith`. They are the same file until an automatic save exists.
- **Written once, at the end.** After a kill, the apps are updated and the save is old. The next look finds them as `moved`. Nothing is lost, so there is no journal. The file of the running installer stays behind, so `scan` can still name the update that was cut off (section G).
- **Never the file of the person.** Their file is as old as they left it, and the history shows both places.

**A restart that is due** is remembered in a small file beside the saves, and not in a save: it is about this computer, and it must also survive a save that fails. Only an `updated` app goes in. A `failed` row with `reboot_required` was never installed, so its restart is one that something else wants. `scan` compares it with the start time of the computer. An update that Windows finishes only with a real restart is still due after a fast start, and Windows then still gives the old start time.

### D. The automatic save

| Closest thing today | What it lacks |
|---------------------|---------------|
| `capture --update` | It drops the settings of gone apps, replaces good ones with broken ones, writes to a given file and needs Winget |
| The capture of `schedule run --auto-push` | Whole computer, only with an upload, and it moves its own baseline |
| `report`, `generations`, `backup versions` | Runs, installations and uploads. None of them lists saves |

**Where:** the folder `saves` beside `computer-id`: `%LOCALAPPDATA%\Endstate\saves` or `~/.local/share/endstate/saves`. The folder has mode 0700 and its files 0600. On Windows the profile of the user already gives this. `index.json` names each file with its hash.

**When:** `saves refresh` when Manage opens, after `scan`. `saves refresh --local-only` once a day.

- **Two readings when Manage opens:** `scan` compares with the last state that the person answered, for the screen, and writes nothing. `refresh` compares with the newest save, and writes. The app starts `updates` after both.

**The local look on Windows** saves only other versions of apps that the save has:

| Question | Rule |
|----------|------|
| Which saved app is this entry? | The key and publisher of `fingerprint`. Many installers get a new key with each version. So an entry with a new key also fits, when its publisher and its name without version are those of the app, no entry has the key of the app any more, only this one entry fits, and no second saved app of that name lost its key too. So version 3.12 of a program beside 3.11 is another app. Two such entries: nothing is saved until Winget has looked |
| Which version? | When the text of the entry and the one of Winget were equal in the save, both get the new text. Otherwise nothing is saved and nothing is named until Winget has looked, because the two can differ for one app |
| Microsoft Store apps | Not in the list, so not checked. The look when Manage opens finds them |
| A new entry | Not saved. It can be an app, a runtime, or an app that the person left out and that got a new key. It waits as `needs_full_look`, and the look when Manage opens decides |
| Which entry is new? | One that is not in the save and that the last look with Winget did not see. `index.json` keeps the keys and publishers that this look saw and did not save, so a runtime does not count every day. `saves keep` writes them too, so the first daily run already knows the runtimes |
| Could a new entry be an app that the person left out or undid? | A wide rule, because it only lets the entry wait. The entry of that app is gone, and one of these holds: the same publisher, the same name without each word that has a digit, or the same key with another publisher. Some names have a date, or the version in another text than the entry. It waits as `may_be_left_out` or `undone`, in both looks. `Save them` leaves it waiting. A save by hand decides |
| An entry without a publisher | Its key alone names it, as long as nothing else has that key. It takes the place of no app under another key |
| A new package in the records of Chocolatey | Saved: its name is known |
| What waited in the look before, and nobody asks its source | It is still named, with its `since`, while the save and the lists do not say that it is over |

**The local look is not `scan`.** On Windows, `scan` starts `winget list`, also for missing Store names, and Winget can then contact its sources. So the local look is a function of its own. It reads the uninstall list and the records of Chocolatey, and compares them with the save by the table above. The daily run uses it, and so does `scan` while an installer is in the way (section G).

**The proof of "no network":** a test puts a stand-in for each package manager and shell into `PATH`, which writes down its command, and compares that with a list of allowed commands. On Windows the list is empty: the look starts no program at all. On Linux, `dnf` without `--disable-repo=*` is not on it. On Linux the look also has to work in a network namespace without any network. `Host.UserInstalled` in `internal/distro` calls `dnf repoquery` without that option today, so the look must not use it.

**Settings are saved only by hand.** An app can reset its own settings to a file that is whole and still wrong. Five automatic saves later the good ones would be gone, and nothing limits the size of a settings folder. So an automatic save carries the settings of the save before, byte for byte. Automatic settings come with a later change, which needs a rule for size and for thinning by age. `saves list` says `settings` `by_hand`, so that the screen does not promise more.

**A save by hand while a source fails:** `capture` warns and goes on. The kept copy must not lose the apps of that source without a word:

- The apps of the failed source come from the save before, through the same `Replace`. `notChecked` names the source and the apps, in the answer and in the history.
- `readSources` and `leftOut` of that source come along. Otherwise the next look would take an app that the person left out for a new one.
- **No app comes in twice.** When Winget fails, its apps are still in the uninstall list, under their own names. An entry is left out when it has the key and publisher of a carried app. Its publisher and its name without version count too, but only under the conditions of the table above. `notKept` then names that entry, because nobody can be sure. A save by hand takes every other entry that the file of the person has: they saw it and saved it. An automatic save takes no new entry while Winget or Chocolatey fails, also in a look with Winget. It names the entry with `needs_full_look`.
- **When the source answers again,** the look finds the same app under its own source. The key and publisher in `fingerprint` say that it is the one that came in from the uninstall list, so it changes its source in the save and does not come in a second time.
- **An app that the person left out can come back this way.** `leftOut` names an app of Winget by its `ref`, and its entry in the uninstall list has another name. So `leftOut` also gets the `key` and `publisher` of the entry, and an entry with both stays out. An older save has no `key`: there the app comes in, and the person sees it in their file.
- **The person can take such an app in without knowing it.** Their file has the entry of the uninstall list, and the kept save leaves the app out as before. `notKept` names it, so that nothing of their file is missing in the kept save without a word.
- **A part of Winget can fail too.** Winget asks its community source and the Store one by one. When only the community source fails, `capture` goes on (`winget_source_unavailable`), and today it takes the apps of that source for apps of the uninstall list. For the kept save, `winget` has then failed like any other source: its apps come from the save before. The same holds for `msstore` (`store_source_unavailable`).
- Settings that could not be read are named at once, with the save that still has them (`savedIn`), and not carried. Carrying them needs the replacement of settings, which waits. Each save that a `savedIn` names keeps its file, also when the limits would let it go. This holds for the newest save and for the last three that the person chose (section F). The engine looks for the settings in the same order: first in the saves that the person chose last, then in the others, the newest first. So after going back to good settings it does not name the broken ones. An earlier save by hand that itself lacks the settings is not named. An older save can be there only because a newer one names it. When it names a save itself that is gone by now, its `savedIn` is absent, and the settings stay named as missing. So there are at most as many of these files as modules with settings that could not be read.
- The file of the person stays what `capture` wrote.

**People who already use the daily run with automatic upload:**

- Their registration, manifest, queue, backup and results stay. No file of them moves.
- The run puts its queue in order (`prepareScheduledPending`) only when the daily check is on, as today. For the switch alone, it does not touch the queue.
- With "Save what changed" on as well, the run first saves here, without Winget. Then it goes on as today, with Winget and the upload. "No Winget" is a promise for people who did not turn on the daily check.
- Somebody who turned the check off, and had the upload on before, gets neither back through the switch.
- The upload still sends its own full capture, not the kept save. So a gone app is missing in that upload, as today. The kept save on the computer has it.
- Without a save by hand with the new version, `refresh` answers `no_save`. The app offers to save once.

### E. The switch and the daily run

"Save what changed" turns on `saves refresh --local-only` once a day, and `saves refresh` when Manage opens.

| What | Stored | Turned on by | Turned off by |
|------|--------|--------------|---------------|
| Save what changed | `switches.json` in the folder `saves` | `schedule set --save-changes on` | `schedule set --save-changes off` |
| The daily check | `enabled` in `schedule/config.json`, as today | `schedule enable` | `schedule disable` |
| Its upload | `autoPush` there, and only while `enabled` is true | `schedule enable --auto-push` | `schedule disable` |

- **One daily run does both.** It is registered while one of them is on. `disable` leaves it registered while the switch is on, and `set --save-changes off` leaves it while the check is on.
- **`enabled` no longer means "registered".** The registrar sets it today when it registers; for the switch alone, the stored value stays `false`. `daily.registered` answers the other question.
- **Not in `config.json`,** because an older engine rewrites that file and drops what it does not know. The app also has its own state folder, so a command in the terminal would read another file. `switches.json` also has the state folder of the daily run.
- **Why `schedule set` and not `enable`:** `enable` needs a manifest, sets every option new and fails where no daily run is possible. The switch must also work in an AppImage.
- **Off by default in the engine.** "On after the first save by hand" is what the screen shows. "Done" is the choice of the person, and only then does the app call `schedule set`.
- **The spec that says "opt-in"** is `scheduled-drift-check`, in its purpose. A change cannot edit a purpose, so the slice that builds `schedule set` changes the line to: "Defines the daily run of Endstate, which a person turns on, on the screen after a save or with a command. It runs through the scheduler of the system, saves what changed on this computer, and delivers queued backups without a resident process."
- **One daily run, two state folders.** Windows has one task of Endstate, and the app and the terminal can have different state folders. So the engine first asks the system for the registered command: `schtasks /Query` with `/FO CSV /NH` says whether the task is there, and with `/XML` its command. Both answers have no translated words that the engine needs. On Linux the user manager says the same. The state folder follows from `--state-root` or `--root` of that command, as the daily run itself finds it.
  - `on`: an existing daily run stays, with its folder, time and interval, and its state folder goes into `switches.json`. A new one is registered only when there is none.
  - The program in the command can be an older engine, which does not know the switch. Nobody starts that program to ask: it could be any one. An engine with the switch notes in `switches.json` which program it registered. When the task has neither that one nor the calling engine, the engine registers itself with the same state folder, time and interval. When it cannot, `daily.registered` is `false` with a reason.
  - A daily run that somebody turned off beside Endstate, in the Task Scheduler or with `systemctl`, counts as none in `daily`. Only the switch turns it on again, never `saves refresh`.
  - On Windows the engine writes each task new, from its own values, with the time, the interval and the weekday of the one before. It never gives the exported XML back: the console can have lost letters in it. `/Change` can ask for the password of the person.
  - A task that is right already stays. The app calls `enable` at each start, and a new task would not make up for a run that was missed that morning. When letters are lost, the notes of Endstate (`switches.json` and `config.json`) have to name the same command.
  - **Whose task it is.** Windows does not record who made a task, and the name alone proves nothing. So a task counts as the one of Endstate only by its content: one action, a full path to a program called `endstate` or to the engine that asks, and the options of the daily run in the order that the engine writes. The folders in them decide nothing: earlier versions wrote an empty root, a drive and relative ones, and a console can lose their letters. A stricter rule disowned those tasks, and then nobody could turn them off. Because the engine never starts the program of a task, a wrong answer here starts nothing. Every other task stays, for `set`, `enable`, `disable` and `saves refresh`, with the reason `OWNERSHIP_CONFLICT`. On Linux the recorded hashes decide about a change.
  - **Whose check it is.** The state folder follows from the command only when it is a full path that is there and has all its letters. Else the folder in `switches.json` counts, then the one of the caller. Before `off` removes such a daily run, it looks at the check of both.
  - **Notes can be out of date.** A new installation, a moved folder or a drive that is away can make `switches.json` name something that is gone. So a note counts only while its program is a file and its state folder is a folder. The engine looks before it takes a lock, because the lock makes the folder. The file keeps the note, for a drive that comes back. A daily run whose folder cannot be made saves nothing, so the status has a reason for it (`STATE_DIRECTORY_UNAVAILABLE`).
  - **A root that is gone.** Settings of another root are refused, because a copy must not change the daily run of the original. When that root is gone, the settings are taken over. A drive that is only away counts as gone too: the settings on it stay as they are, and when it comes back, `schedule enable` of the engine there takes the daily run back on Windows, and on Linux only after the other engine ended it. On Linux the recorded hashes can be gone with the state folder. Then the engine writes the units once more in memory, from the command, interval and time that the user manager has. Files with the same bytes are the ones of Endstate.
  - **Known limit.** When somebody puts an older engine at the noted path, the note still counts, and the daily run saves nothing. Nobody starts that program to ask. `schedule enable`, and `on` after a removal, register the calling engine.
  - **The task comes from XML,** because the options of `/Create` start it neither on battery nor after a missed time. Its first start is always in the future: Windows would make up for a past one and start at once. An existing task keeps its conditions until the next `schedule enable` or until its program is replaced.
  - **No window that stays.** Windows opens a console for a program that the Task Scheduler starts. `schedule run` sees that it is alone in it, starts itself once more with a hidden one, and lets go of the first, which closes. It can flash for a moment. A logon type without a desktop would need rights that a person does not have, and `conhost --headless` is not documented.
  - A weekly run stays weekly. `daily.interval` says so, and the screen does not say "every day".
  - `off`: the daily run is deleted only when `enabled` is false in that folder.
  - `daily.registered` comes from the same question.
  - `schedule enable` replaces the daily run, as today, and then writes its own folder into `switches.json`.
- **The daily run can disappear,** for example through an older engine that calls `disable`. With the switch on, `saves refresh` registers it again when Manage opens, with the state folder in `switches.json`. When that fails, the refresh still goes on.
- **An older engine** finds `enabled` `false`, records `SCHEDULE_DISABLED` each day and changes nothing.

### F. Undo, history and two runs at once

- **`index.json` is a list of states.** Each entry has the file of `newest`, the file of `compareWith`, and the entry that it was built on. Undo goes to that one, not to the one above it in the list: after an undo, those two differ. When its file is gone, `canUndo` is false. No file is written, so undo cannot fail halfway.
- **`index.json` has a version number.** An engine that meets a higher one reads what it knows and writes nothing.
- **"Save them" is an entry of its own** (`answer`), also when the newest save held the changes already. Then `newest` keeps its file, and only `compareWith` moves. Without that entry, a change that was saved by itself would be shown for ever.
- **What stays:** the last three saves by hand, in the order in which the person made them or went back to them, five automatic ones, and five of `update` or `answer`. Going back counts like making the save: otherwise a person who went back to the last good one would lose it with their next save. The newest save that they made by hand stays in any case. Of the other kinds, the last one that they went back to stays too, and it never takes the place of a save by hand. An undone one of the last two groups takes no place and loses its file with the next save. The file that an undo needs always stays. So does the save that the person last went back from, until the next save by hand. So does each save that a `savedIn` names (see D).
- **`saves keep` takes a finished file.** The app captures first to show what it found, and the person presses Save later, or never. An option of `capture` would make a save by hand out of that look. So the file has all that the kept save needs: the sources that were read, the settings that were not, what was left out, and the time. A change that came after the capture stays open. A file older than the last save by hand goes into the history and does not become the newest save.
- **Two steps, for two wishes.** `undo` takes back one change that a program saved, and that change then waits for the person. `undo --to` goes back to a save by hand that the person picks by its date, and is the way out when broken settings were saved by hand. It works behind any number of automatic saves. Undoing one change in the middle needs a rule for an app that changed twice, which comes with the answers for one app.
- **Going back is no trap.** The dry run says first which apps and settings change in the save. The save that was the newest has `canGoBack` until the next save by hand or the next step back, also when it is an automatic one.
- **An undone change blocks the app, not the version.** Otherwise the next small change would bring the undone one along. The block also has the key, the publisher and the name without version, so that an app with an installer of its own does not come back under a new key. They count as for a saved app (section D). Going back to a save by hand blocks nothing and lifts no block: the next look brings the versions up to date again, and the older settings stay.
- **A damaged list:** `saves keep` moves it and its files into a folder beside, and starts a new list. It deletes no save. Every other command fails until then, also `install-updates`: it could not know which apps the person holds. A list that is missing beside its files is damaged too. So that a stop during the very first save does not look like that, the engine writes an empty list before the first copy.
- **What the person left out stays out, also after going back.** An older save cannot know what they left out later. So the list of saves has the `leftOut` of the last save by hand, and each look reads it too. An app there that the chosen save does not have waits as `may_be_left_out`. The other way round it is the same: the chosen save leaves an app out that the last save by hand has. Nobody knows which of the two still holds, so each look names it with `may_be_left_out`, until a save by hand decides.
- **Going back changes what is held and what is left out.** The dry run names each app that gets or loses its hold. An app that the chosen save leaves out has the word `left_out` there, and not `gone`: the person left it out once, and it did not go away.
- **Places:** this computer, and the file that the person made. The app shows the date in Endstate Cloud from its own backup answers. The word `endstate_cloud` is free for later.

**The rule for two runs: who changes the computer or the saves holds `package-managers.lock` for the whole command. Who only reads the list of saves takes no lock.** Only `updates` gives way.

| Runs already | `scan` | `updates` | `install-updates` without `--dry-run` | `saves refresh`, `undo` | `capture`, `apply` | Daily run |
|--------------|--------|-----------|-------------------|-------------------------|--------------------|-----------|
| `updates` | stops it | waits | stops it | stops it | stops it | stops it |
| Any other | waits | waits | waits | waits | waits | waits at most one hour |

- An installer that is ten minutes old ends each wait of this table, also the hour of the daily run (section G).
- **The dry run takes no lock.** It changes nothing and only reads lists. It still fails with `INSTALLER_RUNNING` (see G), because the run would.
- **When the file of the lock cannot be used, nothing is written to the saves.** The answer says `lock_unavailable`. The package managers still run without it, as today, because a broken lock must not stop a setup. `index.json` also has a number that each writer raises, and a writer that finds another number starts again.
- `run.lock` stays inside this lock, as today. The upload runs after the lock is free.

### G. An installer that does not end

A large app can take an hour. Windows can also show an installer window behind another one, and an installer can wait there for ever. The engine cannot tell the two apart. Nothing useful could start beside it: Winget waits for the other installation without a limit, and a second installer can break both. So nobody can stop waiting. Instead everybody hears at once what is in the way.

- The run writes `installer-running.json` beside the lock directly before it starts the program of the package manager, first with its own process and then with that of the program. It deletes the file when that program has ended. It has the app, `since`, the process ID and the start time of the process.
- **For a permission window that Endstate opens itself, the file comes before the window.** Windows gives a process for `choco` only after the answer. So the file first has the process of the run, and then that of `choco`. The ten minutes count from the window on. Otherwise a window that nobody saw would block every command without a name.
- **An installer can outlive its package manager.** Some installers start a second program and end. While the package manager runs, the run looks at the list of processes and remembers each program that belongs to it. After its end the run waits for those that are still an installer: a program in a folder for temporary files or in a store of installers, or Windows Installer. Any other program can be the app itself, which an installer often opens at its end, and does not count. A program whose folder cannot be read does not count either, unless it is `msiexec.exe`: else the run would wait until the person closes their own app. **Limit:** a program that Windows no longer shows as a part of the tree, and one that starts and hands over between two looks, is not seen. The same holds for an installer that works from any other folder, for example an updater in `Program Files`. The next installer can then start beside it.
- **A file whose processes are gone names an update that was cut off,** by a kill or by a computer that switched off. `scan` says so in `interrupted`, until the next update starts. When only the permission window was open, no update had started, and `scan` says nothing.
- Every command that needs the lock reads this file first and while it waits. When the process is there and `since` is more than ten minutes ago, the command fails with `INSTALLER_RUNNING` and has started nothing. Before that it waits as today, and `waiting` names the app.
- This also holds when the run was killed and its lock is free. So no Chocolatey package starts beside an old installer either.
- A process that is gone, or that has another start time, does not count. When the start time cannot be read, a process with that ID counts as the installer: waiting for nothing is better than two installers. The start time comes from the list of processes of the system, which also has those with administrator rights.
- `scan` goes on with the local look and starts neither Winget nor `choco`. `saves list` needs nothing. So Manage opens, and says which installer is in the way.
- **Ten minutes are no fault.** A large app can take much longer. So the text says that the app is still being updated and since when, and that a window for permission or of the installer wants an answer. A Flatpak has no such window. A restart is only the last way out, when nothing has changed for hours. After it the file does not count. The look when Manage opens finds the new versions, and with the switch on it saves them.
- Chocolatey ends a program itself after its own limit, which is 45 minutes when nobody changed it.
- `apply` writes no such file. A command that waits for a long `apply` waits as today.

## What the client does

1. Manage opens: `scan --manifest <compareWith.file>`, then `saves refresh`, then `updates`.
2. "Update N apps": the rows without `held` go into a file. Then the dry run. The screen shows the number of windows, the apps that it cannot update, and the `message` of each app that can be open.
3. The run, with the file for stopping. "Stop" creates it, and the screen says "Stops after this app". After the event for a long installer, and for the error `INSTALLER_RUNNING`, it shows the text of `answers.md`: the app, since when, and that Windows can ask for permission or an installer can show a window.
4. "Undo" at the newest change is one press. "Go back to this save" at a date first shows the answer of the dry run, and then asks.
5. "Ask again": the same file, with `--only` for the rows that have `canRetry`.
6. Afterwards the screen shows `alsoChanged`, and says "Your save has the new version" only where `inSave` says so and no restart is needed. Then `saves list` and `scan` again. `restartDue` and `interrupted` of `scan` get a line of their own. The person can close the line of `interrupted`.

## What happens to

| Person | What happens |
|--------|--------------|
| First time, no save | They can update. `save.status` is `no_save`, and the app offers a first save |
| Upgrades and saved before | The old file stays theirs. One new save by hand starts the kept save |
| New or second computer | Each computer has its own kept save. A set up starts none |
| Saves from the terminal | As today. `saves keep --from <file>` makes the file the save of this computer |
| Uses a Mac | As today. No kept save and no history yet |
| Offline | Updates fail with `unreachable`. Looks and saves on this computer work |
| Has no administrator rights | Apps of the user update. The others are asked for a password, and a no leaves them |
| Goes back to an older engine | It leaves the folder `saves` alone, also the switch. After the next upgrade the next look catches up |
| Removes a package manager | Its apps stay in the save |

## Decisions that somebody may contest

1. The client hands back the rows that it showed. There is no `--all`.
2. App Installer is never updated. `updates` marks it with `neededByEndstate` and does not count it. A file that names `chocolatey` updates it, as the last one.
3. An app that is open is skipped on Windows, not closed. An open Flatpak is updated.
4. A no is `skipped`, not `failed` as in `apply`.
5. Apps that need permission come first.
6. Only `saves keep` starts a kept save. People with an older save must save once more.
7. A failed source does not stop the other changes. The earlier plan stopped the whole save.
8. An automatic save keeps gone apps. The earlier plan let them go.
9. Settings are saved only by hand in the first version.
10. An undone change blocks its app until the person answers.
11. Undo takes back only the newest change. Going back is only for a save by hand.
12. On Windows the daily run saves no new app from the uninstall list. The look when Manage opens does.
13. With the daily check on, the daily run still starts Winget.
14. `let-changes-wait-for-an-answer` waits, and loses the parts that are here.
15. A Flatpak gets the newest version, not the one that was shown.
16. "Save them" answers everything that is unanswered, not only what the screen showed.
17. Nobody can stop waiting for an installer. After ten minutes the other commands say what is in the way and start nothing.
18. Going back to a save by hand blocks no app.
19. A damaged list of saves also stops updates, until a save by hand.
20. While a source fails, a save by hand takes the entries of the uninstall list, and an automatic one does not.
21. An app whose program is not known is updated, after a word to the person. It is not left out.
22. An app that waits for a restart is not updated again before it.

## Not in the first version

- Uploading automatic saves, and the date of Endstate Cloud in `places`.
- Answers for one app, "Put back", removing an app, and undo of an older save.
- One window for several apps. It is a slice of its own, under these conditions: `winget configure` with DSC v3, never with its PowerShell processor, which left apps out when the network failed. A small first unit that asks for the rights. Only apps of the computer, and at most 50. Never several IDs in one elevated `winget upgrade`: one refusal stops all of them.
- Settings in automatic saves, and the replacement of settings in a save.
- "Look for updates" in the daily run. Manage asks when it opens.
- A kept save on macOS.
- Homebrew, the Microsoft Store, the distribution, and Endstate itself.
- Progress in percent for a download.
- The list of distribution packages that are no app.
- Chocolatey is in, and is the next to go when time is short. Its rows then say `not_supported`.

## Risks / Trade-offs

- **Two accounts on one computer** share the name of the task on Windows. The daily run works for the account that turned it on first. Another account gets `NATIVE_OPERATION_FAILED`, or `OTHER_ACCOUNT` when it is an administrator and Windows shows it the task, and Endstate then saves when that person opens it. A name for each account would need a move of every task that exists. An account that Windows gives by its name and not by its ID counts as the own one.
- **Uninstall entries are written by each installer.** A wrong match would put a version on the wrong app. So key, publisher and name must agree, and two candidates save nothing.
- **`winget upgrade --version`** can fail for a package where the plain command works. The row then fails with `not_offered` or `update_failed`, and nothing else is installed.
- **A silent installer can restart the computer.** The save is written at the end, so the next look saves what was updated.
- **Space:** at most 16 saves and their `compareWith` files. To these come the save that the person last went back from, and the saves that a `savedIn` names: for each of the last three saves that the person chose, the newest one and the one last gone back from, at most as many as modules with settings that could not be read. An automatic save carries the settings of the save before, so a large settings folder counts each time.
- **A lost `computer-id`** makes every app `not_checked` until the next save by hand. The look then answers `computer_unknown`.

## Facts to confirm before the slice that needs them

- That an entry in the list of the computer means a window, and one in the list of the user means none.
- That `choco` started with administrator rights gives its exit code back.
- The exit codes with a `*` in section A.
- That an update for everybody works without a password on the desktops of the tested distributions.
- That the start time of Windows stays the old one when the computer was switched off and on with the fast start.
- That `schtasks /Query /XML` gives the command of the task as it was written, also with a user name outside ASCII, and also when its output goes to a pipe.
- That `schtasks` can put another program into the command and leave the rest, for a task that runs only while the person is signed in.
- That the list of processes of Windows gives the start time, the parent and the path of a program with administrator rights.
- That two readings of an unchanged Windows computer agree. Slices 9 and 10 both write such a reading into the save.
- On two Windows computers, how often the key of an entry changes with an update.
