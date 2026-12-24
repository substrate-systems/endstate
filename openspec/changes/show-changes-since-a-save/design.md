## Context

This change only looks. It does not change what the daily check saves or uploads. The change `let-changes-wait-for-an-answer` does that, and needs this one.

What the code does today:

- `capture` on Windows writes `apps[].version` only with `--pin`. `capture_realizer.go` writes it for Nix, Homebrew and Flatpak in every save.
- `verifyPackageLane` in `verify_plan_realizer.go` counts another Homebrew version on macOS as `fail`, although Homebrew installs only the latest one.
- On Linux an installed Flatpak app does not reach that function. `checkHostProvided` in `linux_lanes.go` passes it first, without a look at the version. Nix ignores the version.
- `fingerprint.version` comes from the uninstall list of Windows. The version of an app row comes from its package manager. The two texts can differ for one app.
- `verify` skips a Windows app without a package reference and without a path, and gives it no row.
- On Linux the source in a save is a label. It says from where Endstate would install the app. An app from dnf that the catalogue maps has the label `flatpak` or `nix`. Only the evidence of the discovery says where the app came from.
- No lock covers the package managers. `apply` and `rollback` take `machine-state.lock` without waiting, and that file is in the state folder. The desktop app can use another state folder than the terminal.

## Goals / Non-Goals

**Goals:** one comparison for every caller, no claim without evidence, and no change to the computer by looking.

**Non-goals:** anything that changes an app, the daily check and its uploads, and any screen layout.

## Decisions

### 1. The version that a save saw has its own fields

`apps[].seenVersion` holds the installed version, and `apps[].seenSource` the package manager that reported it. `version` stays for a version that the person asked for.

- **Why not `fingerprint.version`:** it is another text from another place, and only Windows apps with an uninstall entry have it.
- **Why not `version`:** `apply` installs exactly that version, and fails when the source has dropped it.
- **Why the source too:** on Linux the reference in the save can name a Flatpak while the app came from dnf. A dnf version and a Flatpak version cannot be compared.
- An empty text, `Unknown`, or a text that starts with `<` or `>` counts as unreadable.
- Linux and macOS captures stop writing `version`. Nix ignores it, and Homebrew and Flatpak install the latest version anyway. So `--pin` has no effect there, and a warning says so.
- A capture with `--share`, `--portable` or `--sanitize` drops both fields.

**Old and new engines.** The manifest loader ignores unknown fields, so an older engine reads a new save. When an older engine rewrites a save with `--update`, the new fields go, and the save counts as an older one.

### 2. A save records what was left out, and what was read

`leftOut[]` lists the apps that this capture found and did not save because of `--only`, `--exclude` or `--exclude-store-apps`. It holds each by its source and reference, with the name, the key in the uninstall list and the publisher when they are known. With these a later look finds the app again after an update that changed its key.

- **No reason per entry.** The person made each choice, and the comparison treats them alike: `left_out`.
- **Runtimes are not listed.** `scan` uses the runtime filter of `capture`, so runtimes have no row.
- **Settings are not listed.** The comparison has no row for settings, so nothing would read such an entry yet.
- An app that the person installs after a `--only` save is new. The save could not have left it out.
- **`--update` keeps the choice.** An app of `leftOut` stays out, with its settings, until `--only` names it. Else a daily save would bring back what the person took out.
- **`--update --only` adds no entry.** The person chose one more app and left nothing out, so the others stay new.
- **One comparison.** `--update` asks the comparison of `scan` which app is which, with the same knowledge of the sources, and has no rule of its own. Two rules would disagree, and a daily save would then write what the next look calls gone or new.
- **No guess.** Where the comparison is not certain, the save stays as it was and a warning names both apps. The next look says the same.
- **A held version belongs to its package manager.** Another manager can use other numbers, so a version never moves there. A plain update keeps the entry. The person decides with `--only`.
- **Another computer.** `leftOut` is a wish for the save, so it stays. `seenVersion` and `seenSource` of an app that is not here are about the other computer, so they go.

**A `--only` save now names the other apps.** Without `--share`, the file is for the same person. The documentation of `--only` must say this, and point to `--share` for a file for others.

`readSources[]` lists the sources that the capture read. An app from another source cannot be called new. A source counts as read in two cases:

- It answered.
- It is not installed, and the save holds no app from it.

`unreadApps[]` names each app that its source left out although it is there: a Flatpak or a package of Chocolatey with a folder and without a row, and a closed entry of the uninstall list. The source still counts as read, because one damaged app says nothing about the others. An update keeps the old entry of such an app. Later the app is not new.

An empty list from Winget or Chocolatey does not count as an answer. Winget gives one when it cannot open its data. The engine asks Winget once more, and then the source has failed. An empty list of the Store counts as "not available" while Winget names apps, because a person can remove every app of the Store.

`--share`, `--portable` and `--sanitize` drop `leftOut`, `readSources`, `unreadApps` and `computerId`.

### 3. The ID of the computer

New apps and moved versions mean something only on the computer that was saved. `computerId` proves that.

- It is one random ID of 128 bits per user, and the same in each save. It says nothing about the computer. An ordinary save already holds the host name, so a hash would hide nothing.
- The engine keeps it in the file `computer-id` in one fixed folder: `%LOCALAPPDATA%\Endstate` on Windows, `~/.local/share/endstate` on Linux and macOS.
- No setting moves that folder: not `ENDSTATE_STATE_ROOT`, and no XDG variable. A scheduled run does not have the variables of the terminal, and must find the same ID.
- Only `capture` creates the ID. `scan` only reads it.
- **Why not the host name:** two computers can have the same one, and a person can change it.
- **Limit:** a home folder that the person copies to another computer brings the ID. That computer then shows real differences, never a failure.
- **Limit:** a lost ID turns new apps and versions into "not checked" until the next save.

### 4. One comparison, with states that add up

Each row of `scan --manifest` has exactly one `change`:

| `change` | Meaning | On the screen |
|----------|---------|---------------|
| `gone` | In the save, not on the computer | Gone |
| `new` | On the computer, not in the save | New |
| `moved` | Another version than in the save | Newer version, when `direction` is `newer` |
| `same` | The version of the save | As you saved it |
| `left_out` | Left out of the save | Not in your save |
| `not_checked` | No comparison was possible | not checked |

- `direction` is `newer` or `older`. It is present only when both versions are plain numbers with dots. A person can also have gone back, so the app must not say "Newer version" without it.
- **In doubt, no claim.** `gone`, `new` and `moved` are there only when the engine knows them. In every other case the row is `not_checked`.
- `reason` says why a row is `not_checked`: `source_failed`, `other_computer`, `older_save`, `no_version`, `other_source`, `uncertain_match` or `other_system`.
- **Only a source that could have the app decides.** `gone` needs a complete list of the app's own source, and no failure of another source that could have it. `new` needs the same of the save. On Windows each source can have any app. On Linux the package catalogue names them, so a failing Snap says nothing about a Flatpak that only Flatpak knows.
- **The uninstall list is a second witness.** Most installers write an entry there. When the whole list was read and the entry is not there, a failure of another source does not matter. The app's own source must still answer, because a package can stay in it after its program left.
- `gone` needs no ID. On another computer an installed app is `not_checked`, not `same`.

**Which saved app is it?** `scan` finds a saved app as `verify` does today. On Windows that is by its package, else by its uninstall entry. On Linux it is by its Flatpak, its distribution package or its Nix package. The row then names the source that the app came from. The reference of the save stands in `saved`.

- **A Nix reference in a save holds a locked source.** An upgrade changes it. So the comparison takes the name in the profile or the attribute, never the whole reference. An upgrade is then `moved`, not gone and new.
- **An update can change the key in the uninstall list.** The app is then the one entry with the same publisher and the same name without the version, when the old key is gone and nothing else fits. With two that fit, their rows are `not_checked`, `uncertain_match`.
- **One app can stand twice.** Discovery reports a mapped Flatpak as itself and as the app of the catalogue. Two entries with the same package of the same source give one row.

**Special apps in a save:**

| App in the save | Row |
|-----------------|-----|
| It has no package for this system | `not_checked`, `other_system` |
| It came from another source than now | `not_checked`, `other_source`; `source_failed` when the save did not read the source of now, or its own does not answer now |
| It was found only by its program, on the search path or by a menu entry (`other`) | `not_checked`, `no_version`; never `gone`, and never `new` |
| It has a Nix reference in a save of an older engine from Linux, and is missing | `not_checked`, `older_save`, because it could have been only a program |
| Its source was not read: it failed, was skipped or is no longer installed | `not_checked`, `source_failed` |
| Its source left it out, and its folder or its closed entry is still there | `not_checked`, `source_failed` |
| The person installs it by hand, and the save has a path to check | `gone` without the path, else `not_checked`, `no_version` |
| A runtime, for example from `--include-runtimes` or an import | none |
| Endstate itself | none |

**`verify` does not get these fields.** It answers another question: does this computer meet the save? Every setup ends in it. In `verify`, a version difference stays a failure only for a held version. That is `apps[].version` with Winget or Chocolatey, the two managers that install an exact version.

### 5. Two commands, `scan` and `updates`

- `capture` writes a file, and `verify` ends each setup. Neither fits a look at the computer.
- `updates` needs the internet. `scan` starts no request of its own. Two commands keep that rule visible, and the daily check can use the comparison alone.
- The app shows the apps after `scan`, and adds the updates when they arrive. That needs no event for each row.
- An error of `updates` leaves the apps on the screen.
- **Which save:** the app gives `scan --manifest` the file in its setting `scheduleManifestPath`. That is the last save to a file on this computer. The change `let-changes-wait-for-an-answer` later names the file in `baselineFile` of `schedule status`.
- `scan` and `capture` share one reading of the package managers. Two readings would disagree, and an app would look new or gone without a reason.

**Limit:** Winget itself can contact its sources when it lists apps, as in the daily check of today. If Winget has a way to list apps offline, `scan` uses it.

### 6. One run of the package managers at a time

A lock on the file `package-managers.lock`, in the folder of decision 3, covers every command that can start a package manager. These are `capture`, `apply`, `verify`, `plan`, `rebuild`, `restore`, `rollback`, `scan`, `updates` and `schedule run`. `native` takes it too, but it runs as root and with the home folder of root. So it excludes only other runs of root.

- **Once per command.** A command takes the lock before its first package manager and holds it until its last. A lock for each call would let a scan slip between two installations. A command inside another one, as in `rebuild`, does not take it again.
- **Before `machine-state.lock`.** That lock does not wait. In the other order, an undo would fail at once while a setup only waits.
- A command that waits sends one `waiting` event. It has no time limit, and the person can stop it.
- `schedule run` waits at most one hour, before it touches its own files. Then it ends with `PACKAGE_MANAGER_BUSY`, and the last completed result stays.
- `schedule run` never holds `run.lock` or the package managers while it waits for the other one. It frees the package managers before an upload.
- **No command waits for `updates`.** It runs the managers side by side, and holds the lock like the others. When another command wants the lock, `updates` ends its package managers and frees it within two seconds. Managers that had not answered count as `failed` with the reason `stopped`.
- The system frees the lock when a process ends. When the engine cannot use the lock file, the command goes on, because a broken lock must not stop a setup.
- **Not covered:** a package manager that the person starts elsewhere, and another user of the same computer. The retries of today stay for that.
- **Limit:** a `sudo` that keeps `HOME` can create the lock file in the folder of the person, with root as its owner. Later runs of the person cannot open that file and go on without the lock.

**Why `updates` stops, and does not run without a lock.** Winget can fail or give an empty list when two calls run at once. So Winget needs the lock, and a save would wait for it. One rule for all managers is simpler than a rule for each. Every call of `updates` only looks, so ending it leaves nothing half done.

A command that wants the lock first takes a second lock file, `package-managers.wanted`. `updates` tries that file twice a second and stops when it is taken. So no command needs the process of another one. The app starts `updates` after `scan`, and again when a save has stopped it.

What a wrong lock costs: one command waits for another one. The person who started it sees that and can stop it. A setup that waits a whole night at a question of the system costs one daily check.

### 7. Icons and makers

| System | Icon | Maker |
|--------|------|-------|
| Windows | `DisplayIcon` of the uninstall entry: an `.ico`, or the first icon group of an `.exe` or `.dll` | `Publisher` of the uninstall entry |
| Flatpak | PNG in the AppStream data of the installed app, else its exported PNG | `developer` in the same data |
| Nix | PNG in `share/icons` of the package, when there is exactly one name | none |
| All others | none | none |

- **No icon and no maker are normal.** The field is absent, and the app draws a letter tile.
- **Format:** `icon` is a data address with a PNG of at most 128 pixels on each side and 64 KiB. All icons of one answer have at most 8 MiB. Later icons are absent.
- **Where the bytes go:** only into the answer of `scan`. It writes no icon file, so there is nothing to clean or to leak.
- **Safe reading:** an icon file is untrusted data. The engine never runs it or loads it as a program. It reads only regular files on a local drive. It never opens a network path, because that can send the login of the person.
- **A local path can lead to the network** through a link, a junction or a mapped drive. The engine checks each part of the path without following it, and also the type of the drive. It opens the file only when all parts passed.
- Flatpak and Nix use links themselves. There, each link must end inside the folders of that package manager.
- The engine reads at most 1 MiB for one icon. It checks the size of the picture before it decodes, and refuses more than 1,024 pixels on a side. It never decodes SVG. It writes a new PNG, so no foreign byte reaches the app.

### 8. Updates that are offered now

| Manager | Command | Notes |
|---------|---------|-------|
| Winget | `winget list --upgrade-available --include-unknown --source winget --disable-interactivity`, up to three times: with `--include-pinned --details`, with `--details`, and without both | Winget has no JSON output. With `--details` the output has the ID in brackets, and the offered versions as `<source> [<version>]`. So its language does not matter. The second call shows which apps are held. `--details` names the newest version of the source, also when a pin does not let it in. So the third call, only when an app is not held, reads from the table which version Winget would install. Winget before 1.28 does not know `--details`. There, both calls give only the table. It never accepts an agreement for the person: a source that wants one is `needs_answer`. |
| Chocolatey | `choco outdated --limit-output` | A row is the ID, the installed version, the offered version, and `true` for a pinned package, with a vertical bar between them. A package that no source has comes with the same version twice, and is "not checked". Exit code 2 can mean that updates exist. |
| Flatpak | `flatpak remote-ls --updates --app --all <remote>` for each remote that an installed app comes from, and `flatpak list` for the name and the installed version | The offered version comes from the AppStream data on the computer, which this call does not refresh. So it is often absent. The engine runs it without a terminal, so it cannot ask for a password. The list includes masked apps, so `flatpak mask`, which belongs to one installation, gives the held ones. The engine asks the remotes one by one, because one call for all of them fails when one of them does. |
| Homebrew | `brew outdated --json=v2` with `HOMEBREW_NO_AUTO_UPDATE=1`, once without and once with `--cask --greedy-auto-updates`, `brew list --installed-on-request --full-name` and `brew list --cask --versions` | Without the variable, the command can update Homebrew itself. The answer can be as old as the last `brew update`. The second call names the Casks that update themselves. `--greedy` would download whole installers of Casks without a version, so the list gives those. A formula that was installed only because another one needs it has no row. When the save holds it, it is not `gone` while Homebrew still has it. |
| Nix apps from Endstate | none | They update with Endstate, because a release pins them. The status is `with_endstate`. |
| dnf, apt, zypper, pacman, and the person's own Nix profile | none | The status is `not_checked`. |

**Which versions a person sees:**

| Source | Installed version | Offered version |
|--------|-------------------|-----------------|
| `winget` | yes, except when Winget reports `Unknown` or a range such as `< 2.0` | yes |
| `msstore` | not checked | not checked |
| `chocolatey` | yes | yes, except for a package that no source offers |
| `brew` | yes; the newest one when several are installed | yes |
| `flatpak` | normally | only when the AppStream data names it |
| `nix` | none: `with_endstate` | none |
| `dnf`, `apt`, `zypper`, `pacman`, `nix_user` | not checked | not checked |

- A version that is not known is absent. So is an offered version with the same text as the installed one: a Flatpak can have a new build without a new version.
- **An update that nobody can prove is not counted.** It goes to `notChecked`. That is a Winget app with the installed version `Unknown`, which Winget offers each time. It is also a Cask that updates itself or has no version, and a Flatpak without an installed version.
- The engine never asks for administrator rights here. When a manager refuses without them, that becomes a reason.
- Endstate itself never has a row in `scan` or `updates`.
- Runtimes have no row either. So the list can be shorter than that of the package manager.
- A held app is listed with `held` and is not in `count`.
- When one manager fails, its apps are "not checked". The others still answer.
- Each manager gets two minutes.
- Only a person starts `updates`: they open the screen or type the command. The daily check never does.

### 9. Packages of the distribution

A package from dnf, apt, zypper or pacman that the catalogue maps is an app already, with that manager as its source. For the rest, `scan` gives one number in `systemPackages`. They have no row and are in no other count. The screen says "not checked".

### 10. Apps that only a module knows

Some apps are in no package manager, but a module saves their settings. An example is `modules/apps/davinci-resolve`. The person updates them by hand. Their row has `group` `manual`.

**Which modules:** those of the apps tier that save settings on this system and name no package for it.

| System | How the app is found, without running it |
|--------|------------------------------------------|
| Windows | An entry of the uninstall list whose name matches `uninstallDisplayName` of the module. Without one, a program that the module names in `pathExists`: a path that ends in `.exe`. |
| Linux, macOS | No module of today qualifies, so there is no such row. A later one needs a path to its program. |

- **A settings file is no proof.** Many modules name one in `pathExists`, and it stays behind when the app is removed. Such a module alone gives no row.
- **One row for each module.** When several entries match, the one with the shortest name is the app. The others keep their own rows.
- **The module says which saved app it is.** So a new major version with another uninstall key is `moved`, not gone and new.
- **Version:** only from the uninstall list. A program found only by its path has none.
- **`new`:** the app has an uninstall entry, the save read the uninstall list, and it names neither the app nor its module. When the save holds only the settings, the row is `not_checked` with `no_version`. **`gone`:** the save has the app with its uninstall entry, and now neither the entry nor the program is there. When the uninstall list was not read, a missing app is `not_checked`.
- **Limit:** for an app found only by its path, a save holds the settings and no app. So `scan` never calls it `new` or `gone`. The row is `not_checked` with `no_version`, and absent when the program is removed.
- **Updates:** these apps are nowhere in `updates`, also not in its `notChecked`. In `scan` they are `not_checked` only for the reasons of every other app.

## New fields

All examples are invented.

**In a save**

| Field | Meaning | Example |
|-------|---------|---------|
| `apps[].seenVersion` | The installed version when the save was made. | `"2.4.1"` |
| `apps[].seenSource` | The source that the app came from. | `"dnf"` |
| `leftOut[]` | An app that the person left out of this save. | `{"source":"winget","ref":"Example.Mixer","name":"Example Mixer"}` |
| `readSources[]` | The sources that this save read. | `["winget","chocolatey","uninstall_list"]` |
| `computerId` | A random ID, the same in each save of this user on this computer. | `"5f1c09ab7be2d4"` (shortened) |

The words for a source are `winget`, `msstore`, `chocolatey`, `flatpak`, `snap`, `brew`, `dnf`, `apt`, `zypper` and `pacman`. There are four more:

- `uninstall_list`: an app that only the uninstall list of Windows knows. Its `ref` is the key of the entry.
- `nix`: an app that Endstate installed through Nix.
- `nix_user`: an app from the person's own Nix profile.
- `other`: an app that was found without a package manager or an uninstall entry. Its `ref` is its ID in the catalogue, or the ID of its module.
- `by_hand`: an app of a manifest without a package, for which the manifest says how a person installs it. Its `ref` is its ID, and the engine looks only for the path that proves the app.

**In the answer of `scan`**

```json
{
  "apps": [
    { "source": "winget", "ref": "Example.Notes", "name": "Example Notes",
      "maker": "Example Software", "version": "2.5.0", "icon": "data:image/png;base64,AAAA", "installed": true,
      "change": "moved", "direction": "newer",
      "saved": { "id": "example-notes", "version": "2.4.1", "held": true } },
    { "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer",
      "version": "1.0", "installed": true, "change": "not_checked", "reason": "no_version",
      "saved": { "id": "example-mixer" } }
  ],
  "changes": { "savedAt": "2031-05-04T09:00:00Z", "sameComputer": true,
    "counts": { "gone": 0, "new": 0, "moved": 1, "same": 0, "leftOut": 0, "notChecked": 1 } },
  "sources": [ { "source": "winget", "status": "succeeded" } ],
  "systemPackages": 12
}
```

On Linux, the `saved` part of an app from dnf can name another place: `{"id":"example-paint","version":"3.1","source":"flatpak","ref":"org.example.Paint"}`.

| Field | Meaning |
|-------|---------|
| `apps[].source`, `apps[].ref` | Where the installed app came from, and its name there. A gone app has the values of the save. `updates` uses the same pair. |
| `apps[].name`, `apps[].version` | The name, and the version on this computer. A gone app has no version. |
| `apps[].group` | `manual` for an app that no package manager knows and whose settings a module saves, for example `{"source":"uninstall_list","ref":"Example Studio","group":"manual"}`. Absent for all others. Tools and settings are no groups: the catalogue has no such mark, and only Homebrew separates formulas from Casks, which is not the same thing. |
| `apps[].maker` | Who makes the app. |
| `apps[].icon` | A small PNG as a data address. |
| `apps[].installed` | `true` when the engine found the app on this computer, `false` for a gone one, and absent when it cannot say. So the rows with `true` are the apps on this computer. |
| `apps[].neededByEndstate` | `true` for the package managers that Endstate works with: App Installer, which has Winget, and Chocolatey. Absent for all others. The app offers neither "Remove" nor "Install again" for them. |
| `apps[].change`, `apps[].direction`, `apps[].reason` | See decision 4. |
| `apps[].saved` | The app in the save: its ID and version, and `held` when the person asked for that version. It has `source` and `ref` when a setup would install the app from another place. |
| `changes.savedAt` | When the save was made. Absent when the file does not say it, such as a manifest that a person wrote. |
| `changes.sameComputer` | Whether the save was made on this computer. Absent when the save names no computer. |
| `changes.counts` | One number for each `change`. The sum is the number of rows. |
| `sources[]` | The status of each source: `succeeded`, `not_available`, `not_checked` (the engine skips it by its own rule) or `failed`, with a `reason` when it failed: `command_failed` or `unreadable`, as in `updates`. |
| `systemPackages` | The number of packages of the distribution that nobody checked. |

**In the answer of `updates`**

```json
{
  "checkedAt": "2031-05-04T09:00:00Z",
  "count": 1,
  "updates": [
    { "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "version": "2.5.0", "available": "2.6.0" },
    { "source": "flatpak", "ref": "org.example.Mixer", "name": "Example Mixer", "version": "1.1", "held": true }
  ],
  "notChecked": [
    { "source": "chocolatey", "ref": "example-tool", "reason": "not_offered" },
    { "source": "winget", "ref": "Example.Paint", "name": "Example Paint", "reason": "no_version" }
  ],
  "sources": [ { "source": "chocolatey", "status": "succeeded" }, { "source": "nix", "status": "with_endstate" } ]
}
```

| Field | Meaning |
|-------|---------|
| `checkedAt` | When the package managers answered. |
| `count` | The number of updates that are not held and not marked with `neededByEndstate`. |
| `updates[].name`, `notChecked[].name` | The name, for an app that `scan` does not have. Winget and Flatpak say it. |
| `updates[].version` | The installed version, when the manager knows it. |
| `updates[].available` | The offered version, when the manager gives one. |
| `updates[].held` | The person told the package manager to keep this app as it is. |
| `updates[].neededByEndstate` | As in `scan`. The app offers no update for these rows, because Endstate works with them. |
| `notChecked[]` | An installed app without a certain answer. The `reason` is `not_offered` (no source has it), `no_version` (the installed version is not known), `updates_itself` (Homebrew leaves the update to the app) or `remote_failed` (the Flatpak remote of the app gave no answer). |
| `sources[]` | As in `scan`, with one more word: `with_endstate`. `remotes` names the Flatpak remotes that gave no answer. |

**Event:** `{"event":"waiting","for":"package-managers"}` says that another run of Endstate uses the package managers.

**Warning:** `pin_not_supported` says that `--pin` has no effect on this system.

## What happens to

| Person | What they see |
|--------|---------------|
| Opens Endstate for the first time, without a save | The apps with icons, without a `change`. On Linux each app names the source that it came from. |
| Has a new or second computer | A missing app is gone, and an installed one is "not checked". In a save from another system, an app without a package for this system is "not checked", not gone. |
| Went back to an older version | `moved` with `direction` `older`. |
| Installed the same app from another source | "Not checked", because the two versions cannot be compared. It is neither gone nor new. |
| Removed an app and installed it again | `same` when the version is the same. Nothing remembers the time between. |
| Has a save from an older engine | Gone apps show. The rest is "not checked" until the next save. |
| Left apps out | They are `left_out`, not new. With an older save they are "not checked". |
| Uses an older engine with a new save | It works as before. A save that it rewrites loses the new fields. |
| Saves while Endstate looks for updates | The save starts at once. The update check stops, and the app runs it again after the save. |
| Has apps from Chocolatey on Windows | Apps with their own installer are in the save and in `scan`. The first scan after this change shows them as "not checked", because the older save did not read the uninstall list. |
| Is offline | `scan` answers from this computer. `updates` says which managers failed. |

## What the next steps need

- **Update an app:** `source` and `ref` of a row are enough for a command. `held` says which apps to skip. The lock is the same.
- **Save changes:** `change` names what to write.
- **Switch a version, or put an app back:** `saved.id` and `saved.version` say to what.
- **Icons in a save:** the same function gives the PNG.

## Risks / Trade-offs

- **Two readings of an unchanged computer could differ**, for example when Winget changes a version text. The comparison would then show false changes. The first slice tests exactly this, before anything else is built.
- **The reading of the apps moves out of `capture`.** The move is a slice of its own, with the captures of today as tests.
- **Winget can change its output.** A list that the engine cannot read is "not checked", never "no updates".
- **Today any Chocolatey package hides other apps on Windows.** The reader of `choco list` never says which uninstall entry belongs to a package. `capture` then skips the whole uninstall list. So an app with its own installer is missing in the save, although nothing failed. Slice 6 corrects this with one small reader:
  - Chocolatey keeps a record for each package in `.chocolatey\<id>.<version>` of its own folder. The file `.registry` there names the uninstall entries that the package made. Chocolatey writes that file only when an entry changed during its run.
  - The engine reads that file, and then only these entries belong to the package.
  - **No file does not mean no entry.** The app can have been there before, or it updated itself and replaced the entry of the record. Then an uninstall entry with the same name as the package belongs to it. The names are compared without version, architecture, spaces and punctuation. So the person sees the app once, from Chocolatey. The name only prevents a second row, and gives the app no fingerprint.
  - Without a readable record, the rule of today stays: the list is skipped with a warning. `scan` gives `uninstall_list` the status `not_checked`, because the engine skipped it and nothing failed.
  - **Limit:** without the file and with another name, the app shows twice, in the save and in the scan alike.
- **A look at Nix can create a link and a folder.** `nix profile list` makes `~/.nix-profile` and the folder of the profiles in a home that has neither. It installs nothing there.
- **A person who works without a pause never gets an update check.** Each command stops it. The app starts it again after the command, and a check takes at most two minutes.

## Migration

No stored file changes its version. An older save gains the new fields at the next save.

## Facts to confirm before the slice that needs them

- Whether two readings of an unchanged computer agree, on Linux and on Windows.
- Winget: the lowest version with `--details`, its exit code without updates, and its output for held packages. `capture` already needs `--details`, and its parser was written for version 1.29.
- Winget: whether it can list apps without contacting its sources.
- Chocolatey: the record of a package on a real computer: its folder, the registry view of an entry, and what the package `chocolatey` has.
- Chocolatey: whether `outdated` works without administrator rights, and its exit code when a source fails.
- Homebrew: whether `outdated` still downloads package data with `HOMEBREW_NO_AUTO_UPDATE=1`.
