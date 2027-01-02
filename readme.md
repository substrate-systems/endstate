# Endstate

**Set up a new Windows PC in minutes.** Endstate scans your current machine for installed apps and settings, saves them to one portable file you control, then reinstalls the apps and restores your settings on a fresh Windows install. Free, open source, local-first — no account, no telemetry. Windows captures Winget community and Microsoft Store apps by default, with optional Chocolatey lanes; Linux and macOS use Nix, with Homebrew available per app on macOS.

![Endstate demo: scan this PC, then set up from a real 95-app profile — preview, apply](docs/media/endstate-demo.gif)

Website: <https://substratesystems.io/endstate> · Download: <https://substratesystems.io/download>

**Moving to a new PC?** Install the Endstate app from the [download page](https://substratesystems.io/download). It is one installer, and it includes the engine, so you do not need anything from this repository. This repository is the engine and its command-line interface, for developers and for automation.

**Author:** Hugo Ander Kivi
**Primary Language:** Go
**Status:** Stable — [latest release](https://github.com/substrate-systems/endstate/releases/latest)

[![CI](https://github.com/substrate-systems/endstate/actions/workflows/go-ci.yml/badge.svg)](https://github.com/substrate-systems/endstate/actions/workflows/go-ci.yml)

---

## Starter setups

Ready-to-apply manifests for common machine types. Each one installs a curated set of mainstream apps via WinGet — no configuration is written, so they are safe to apply on a compatible Windows PC.

| Pack | What's inside | File |
|------|--------------|------|
| Full-stack dev | Git, VS Code, Cursor, Zed, Windows Terminal, WSL, Docker, Node.js LTS, GitHub CLI, Postman, DBeaver, lazygit, ripgrep, zoxide, Starship, 7-Zip, Claude | [starter-fullstack-dev.jsonc](manifests/examples/starter-fullstack-dev.jsonc) |
| Streamer | OBS Studio, Elgato Stream Deck, Voicemeeter, Chatterino, Discord, Spotify, CapCut, Audacity, HandBrake, VLC | [starter-streamer.jsonc](manifests/examples/starter-streamer.jsonc) |
| Photo & video | Adobe Creative Cloud, darktable, GIMP, Krita, Inkscape, Kdenlive, CapCut, HandBrake, Audacity, Blender, OBS Studio, VLC | [starter-photo-video.jsonc](manifests/examples/starter-photo-video.jsonc) |
| Gaming | Steam, Epic Games, GOG GALAXY, Discord, MSI Afterburner, Playnite, RetroArch, Sunshine, VLC, 7-Zip | [starter-gaming.jsonc](manifests/examples/starter-gaming.jsonc) |
| Privacy-first | Brave, Tor Browser, KeePassXC, Signal, Mullvad VPN, WireGuard, VeraCrypt, Cryptomator, Gpg4win, simplewall, Thunderbird, 7-Zip | [starter-privacy.jsonc](manifests/examples/starter-privacy.jsonc) |
| Student | Notion, Obsidian, Anki, Zotero, Zoom, Teams, LibreOffice, Acrobat Reader, Discord, Spotify, VLC, Claude | [starter-student.jsonc](manifests/examples/starter-student.jsonc) |

To apply a pack:

```bash
# GUI: drag the .jsonc file onto the Endstate window → Preview → Apply

# CLI:
endstate apply --profile manifests/examples/starter-fullstack-dev.jsonc
```

### Share your own setup

The loop that works today:

1. Capture and sanitize your current machine: `endstate capture --sanitize --out my-setup.jsonc`
2. Post the file anywhere (GitHub Gist, a repo, a message).
3. The recipient drags it onto the Endstate GUI (or runs `endstate apply --profile my-setup.jsonc`) → previews the plan → applies.

The sanitized manifest contains only app IDs and package-manager references — no machine-specific paths, timestamps, or credentials.

---

## Why This Exists

Rebuilding a machine after a clean install is tedious, error-prone, and mentally draining. Configuration drift accumulates silently. Manual steps get forgotten. The result is machines that cannot be reliably reconstructed.

Endstate exists to eliminate this **clean install tax**.

A machine should be:

- **Rebuildable** — from a single manifest
- **Auditable** — with clear records of what was applied
- **Deterministic** — same inputs produce same outcomes
- **Safe to re-run** — at any time, without side effects

---

## Who This Is For

Endstate is designed for developers, power users, and small teams who:
- Reinstall or migrate machines regularly
- Care about reproducibility and auditability
- Want automation without sacrificing safety or control

---

## Core Principles

- **Declarative desired state** — describe *what should be true*, not *how to do it*
- **Idempotence** — re-running converges to the same result without duplicating work
- **Non-destructive defaults** — no silent deletions, explicit opt-in for destructive operations
- **Verification-first** — "it ran" is not success; success means the desired state is observable
- **Separation of concerns** — install ≠ configure ≠ verify

---

## Architecture

```
Spec → Planner → Drivers → Restorers → Verifiers → Reports/State
```

| Stage | Responsibility |
|-------|----------------|
| **Spec** | Declarative manifest describing desired state (apps, configs, preferences) |
| **Planner** | Resolves spec into executable steps, detects drift, computes minimal diff |
| **Drivers** | Install software via platform-specific package managers (winget, apt, brew) |
| **Restorers** | Apply configuration files, registry keys, symlinks, preferences |
| **Verifiers** | Confirm desired state is achieved (file exists, app responds, config matches) |
| **Reports/State** | Persist run history, enable drift detection, provide human-readable logs |

---

## Directory Structure

```
endstate/
├── go-engine/          # Go engine (sole CLI implementation)
│   ├── cmd/endstate/   # CLI entrypoint
│   └── internal/       # Core packages (manifest, commands, driver, restore, verifier, etc.)
├── modules/            # Config module catalog (apps.git, apps.vscodium, etc.)
├── payload/            # Staged configuration files referenced by modules
├── bundles/            # Named module groupings (JSONC)
├── manifests/          # Desired state declarations
│   ├── examples/       # Shareable example manifests
│   ├── includes/       # Reusable manifest fragments
│   └── local/          # Machine-specific captures (gitignored)
└── tests/              # Test fixtures and shared test data
```

---

## Quickstart

### Install on Linux

This installs the command line version of the [latest release](https://github.com/substrate-systems/endstate/releases/latest). No administrator password is needed. On an ARM computer, write `arm64` instead of `amd64`.

```bash
mkdir endstate-download && cd endstate-download
curl -fLO https://github.com/substrate-systems/endstate/releases/latest/download/endstate-linux-amd64.tar.gz
curl -fLO https://github.com/substrate-systems/endstate/releases/latest/download/endstate-linux-amd64.tar.gz.sha256

# Check the download: this must print "OK"
echo "$(cat endstate-linux-amd64.tar.gz.sha256)  endstate-linux-amd64.tar.gz" | sha256sum -c

tar xzf endstate-linux-amd64.tar.gz
./endstate bootstrap
```

`bootstrap` copies Endstate to `~/.local/share/endstate` and links the command as `~/.local/bin/endstate`. If the terminal does not find `endstate`, `bootstrap` prints the line to type. Then open a new terminal. You can delete `endstate-download` afterwards. To update, repeat these steps.

Most Linux programs come through Nix, which has to be set up once, with the administrator password. `endstate apply --bootstrap-backends` does it, or gives the command. On openSUSE the setup gives your account two lasting rights to use the service of Nix: the group `nix-users` and an access entry on one folder. They stay until you take them back, for example when you remove Nix:

```bash
sudo /usr/bin/gpasswd --delete "$(/usr/bin/id -un)" nix-users
sudo /usr/bin/setfacl --remove "user:$(/usr/bin/id -un)" /var/lib/nix/nix/daemon-socket
```

### Build from source

```bash
# Clone the repo
git clone https://github.com/substrate-systems/endstate.git
cd endstate

# Build the CLI
cd go-engine && go build -o endstate.exe ./cmd/endstate

# Or run directly without building
cd go-engine && go run ./cmd/endstate bootstrap
```

After bootstrap completes, the `endstate` command is available globally from any directory.

### Basic Workflow

```bash
# 1. Capture current machine state
endstate capture

# 2. Preview what would be applied (dry-run)
endstate apply --manifest manifests/local/my-machine.jsonc --dry-run

# 3. Apply the manifest
endstate apply --manifest manifests/local/my-machine.jsonc

# 4. Verify end state is achieved (add --no-restore after a setup that left
#    settings restore off, or --restore-filter <modules> after a partial restore)
endstate verify --manifest manifests/local/my-machine.jsonc

# 5. Check environment health
endstate doctor

# 6. See which installed apps have an update (installs nothing)
endstate updates

# 7. See what changed since a save (changes nothing)
endstate scan --manifest my-machine.zip
```

A run that you start on the command line does not ask before it applies code for Home Manager that a setup names, and it installs apps from other sources without asking. To look first, add `--dry-run`. Endstate does not look for commands in the settings of a save.
`capture`, `plan`, `apply`, `rebuild`, `restore`, `verify`, `doctor` and `bootstrap` print text: what was saved, installed or put back, what stays out and why, and the command that is left to run. Add `--json` for a program. The text can change in any version.

`endstate capture --json` also says what became of each app's settings. In `configModules[]`, `reason` tells why some or all of them were not saved, and `byHand` lists the saved files that Endstate does not put back for you. The codes are in the [contract](docs/contracts/cli-json-contract.md#why-settings-were-not-saved). In `appsIncluded[]`, `moduleIds` names the settings modules of each app, and `modulesWithoutApp[]` lists the settings that belong to no app in the save. See [Which settings belong to which app](docs/contracts/cli-json-contract.md#which-settings-belong-to-which-app).

A save also records which version of each app was installed, as information only: `apply` installs the current version. To install the same version again, capture on Windows with `--pin`. A file made with `--share`, `--portable` or `--sanitize` does not have these versions.

A save made with `--only` or `--exclude` names the apps that it leaves out, so that Endstate does not call them new later. An older Endstate that does not know this kind of save refuses it, and says that the version is not supported. With `--update` they stay out until you name them with `--only`. `--update --only` changes only the apps that you name: the settings files of all others stay in the save as they were. When the save has older settings that Endstate does not save any more, for example because a file can hold a login, a warning names them. An update without `--only` leaves those out. What you wrote into the save by hand stays, except an entry that reads a file from outside the folder of the save; a warning names it. Use `--share` to make a file for somebody else: it names only what you selected. `--share` and `--sanitize` take nothing from an earlier save, so neither works with `--update`.

A personal save keeps the graphics card profiles that MSI Afterburner saved. Setup leaves them in the save for reference. Use `endstate capture --without-kept apps.msi-afterburner` to leave the card files out and keep the other settings. A save made with `--share` always leaves the card files out. If an update replaces a card file with different bytes, a warning says that the new save does not have the earlier values. An earlier save that you kept still has them. An update that does not read MSI Afterburner, for example because `--only` names another app, keeps the card files as they were.

To read the values yourself, make a copy of the save and change its ending to `.zip`. A card file opens in a text editor. Clock numbers are in thousandths: 165000 is 165 MHz. If you shaped a curve of your own, do not type in the core clock number, because it does not show the curve. There is no tested way yet to copy the files back into MSI Afterburner. An undo of a setup puts back the folder from before it, so it can take back profiles that you saved in MSI Afterburner after it.

### Fresh machine (one command)

Handed a profile bundle (`.zip`) or a manifest? `rebuild` does the whole fresh-machine flow — install apps, restore configuration, then verify — in a single step:

```bash
# 1. Preview the rebuild (changes no app and no setting)
endstate rebuild --from MyProfile.zip --dry-run

# 2. Do it (restore is on by default, so a live run needs --confirm)
endstate rebuild --from MyProfile.zip --confirm
```

Overwritten files are backed up first and can be undone with `endstate revert`, also when the computer stopped during the restore. Use `--no-restore` to install and verify without touching configuration.

### Move a setup between operating systems

1. Run `endstate capture --portable --out setup.endstate` to save apps and supported preferences. Leave out `--portable` to save the settings files as well.
2. Copy `setup.endstate` to the destination.
3. Run `endstate plan --manifest setup.endstate` to see what will be installed, and what stays out and why.
4. Save any [destination choices](docs/contracts/cli-json-contract.md#cross-os-bundles) in a local JSON file.
5. Run `endstate rebuild --from setup.endstate --choices choices.json --dry-run --json` to preview those choices.
6. Replace `--dry-run` with `--confirm` to install, restore supported preferences and verify the result.

To see this before you leave the source computer, run `endstate plan --manifest setup.endstate --target linux` (or `windows` or `darwin`). The answer is for a new computer on which none of the apps is installed. It says which apps install, which preferences arrive, and what happens to the saved files. It changes nothing on this computer. See [Plan for Another System](docs/contracts/cli-json-contract.md#plan-for-another-system-plan---target).

To set up only a part, name the rows that you want: `endstate rebuild --from setup.endstate --only example-notes,example-tool --confirm`. The IDs are those that `plan` lists, also for apps that come from the source computer's list of packages. Only these apps install, and only their settings arrive. Desktop settings belong to no app, so name them too when you want them, for example `--only example-notes,desktop.clock`. What the setup writes itself belongs to no app: a restore entry that you wrote by hand, and the whole `homeManager` configuration. With `--only` all of it comes when `--restore-filter` has the word `_manifest`, as in `--only example-notes --restore-filter apps.example-notes,_manifest`, and none of it without the word. A warning lists what stays behind. `plan`, `apply` and `verify` take the same option. See [App-Subset Selection](docs/contracts/cli-json-contract.md#app-subset-selection---only).

A save also names the extensions of your editors and the command-line tools that you installed with npm, pipx or uv. `plan` lists them, and `apply` and `rebuild` install only those that you ask for: `endstate apply --manifest setup.jsonc --install-added vscode:example.linter,npm:example-tool`, or `--install-added all`. They are programs of their makers and can do what you can do, so take only what you know. For a tool of npm, pipx or uv, Endstate first asks the public shop whether it has the saved version, and only for those that you ask for, so leave a private one out. `endstate rollback` removes them again. See [the contract](docs/contracts/cli-json-contract.md#what-a-person-added-to-an-app-additions).

To see what your lists leave out as well, add `--show-left-out` to `plan` or `apply --dry-run`. The answer then has every row of the setup, says of each whether it is selected, and gives the rows that are not the status that they would have. An empty list, such as `--only ""`, selects nothing there.

To run exactly the file that you looked at, take `manifest.hash` from the answer of `plan --json` and pass it on: `endstate apply --manifest setup.jsonc --expect-manifest-hash 0123456789abcdef`. When the setup file or a file that it includes is another one by then, the run stops with `MANIFEST_CHANGED` before it changes anything. The hash does not cover the saved settings beside the file. See [the contract](docs/contracts/cli-json-contract.md#hold-a-run-to-the-file-that-was-shown---expect-manifest-hash).

To leave something out of a save, name it: `endstate capture --exclude example-notes,apps.example-editor`. An app ID leaves out the app and the settings that only this app uses. A module ID leaves out only the settings and keeps the app. To name exactly one app, also when its ID has a comma, use the `excludeId` that `capture --json` gives it, for example `winget:Example.Notes`. Everything else is saved as usual, also an app with a similar name. A warning says when settings stay because another app uses them too, and when an app leaves too because it is the same installation. The choice applies to this one save: a scheduled save captures the whole computer. See [Leaving Items Out](docs/contracts/cli-json-contract.md#leaving-items-out-capture---exclude).

Omit `--choices choices.json` for exact matches only.
A save from Windows brings the settings files of 58 apps to Linux, for example keyboard shortcuts, snippets, themes and brushes. [What a save holds](docs/what-a-save-holds.md#from-windows-to-linux) lists the files. On KDE Plasma 6.6 or later it also brings how long a key waits before it repeats, and how fast it repeats. A save made on Linux brings the same files to another Linux computer and to Windows. Endstate leaves every other file behind and names it in `staying[]` with the reason. When a file names a place of the old computer, such as `C:\Tools`, or starts a program of Windows that is not there, such as `powershell`, it comes unchanged. One warning for each app gives the number of these files, and the first file and line.
For VS Code, VSCodium, Cursor and Zed, the supported preferences cover indentation, line wrapping, line numbers, font size, format on save and auto save, among others, and for Zed also the theme, the base keymap and Vim mode; each editor's module under `modules/apps/` lists them all. Flameshot, KeePassXC, OBS Studio, VLC, Audacity, LibreOffice, Krita, DBeaver, MKVToolNix, digiKam, Kdenlive, LosslessCut, Transmission, Moonlight, MarkText, Joplin and mGBA also carry a few preferences from Windows to Linux, such as theme, tray and capture behaviour, how LibreOffice saves and corrects, the cursor and canvas of Krita, the SQL editor and the result table of DBeaver, how MKVToolNix handles added files and jobs, how digiKam saves pictures, the timeline and the proxies of Kdenlive, how LosslessCut exports, the speed limits of Transmission, the picture size and bitrate of Moonlight, the theme and the editor of MarkText and Joplin, or the picture and sound of mGBA. While OBS Studio, VLC, LibreOffice, Krita, DBeaver, MKVToolNix, digiKam, Kdenlive, LosslessCut, Transmission, Moonlight, MarkText, Joplin or mGBA runs, Endstate leaves its preferences unchanged and tells you to close it, because the app writes its settings back from memory. On Windows, as a Flatpak and as a Nix package, LibreOffice has to make its settings file first: start the copy that Endstate names once, close it and apply again. The same holds for Krita, digiKam and Kdenlive on Windows and as a Flatpak. On Linux the preferences go to the copy of the app that is installed: the Flatpak, or else the distribution's own package. Endstate does not read or change the preferences of a snap, a program in a Nix profile or a vendor's own copy: it installs the Flatpak beside it, puts the preferences there and tells you. To keep only the app that you have, set `"skip": true` for it in the choices. OBS Studio needs version 31 or later for its preferences.
If a preference requires local hardware, choose a listed device on the destination.
A rebuild that changed something ends with its run ID and the commands that undo it. If Endstate could not write its history, it says so and names what you would have to remove yourself. With `--json` the ID is `data.apply.stateRunId`. Check the item results for partial or skipped work.
Use `endstate rollback --run-id <stateRunId> --enable-restore --dry-run` to preview undo for the latest outstanding run.
Replace `--dry-run` with `--confirm` to undo that run.
This undoes the preferences and the packages. On Windows, the apps of Winget and Chocolatey stay, because only their uninstallers know what they delete. The answer names each app. `endstate rollback --remove-apps winget:Example.Notes --dry-run` says what the removal can delete, and `--confirm` in place of `--dry-run` removes the app. The removal says the same before it starts. If the rebuild also restored settings files or desktop settings, run `endstate revert` after it to undo those. To undo more than one run, start with the newest.

### Inspect a save

To view the saved app and settings inventory without evaluating or changing the current machine, inspect the save itself or a manifest:

```bash
endstate profile inspect ./workstation.endstate --json
endstate profile inspect ./my-setup/manifest.jsonc --json
```

When multiple installed app versions are valid configuration targets, `apply`, `restore`, and `rebuild` accept repeatable `--restore-target <captureId>=<targetInstanceId>` mappings. `--restore-filter` still selects modules first. For an app with a settings folder for each version, such as a JetBrains IDE, a capture saves every version. A restore puts the same version back into its folder, or else the newest one into the folder of the installed version. If the installed version has no folder yet, it asks you to start the app once and to restore again. It names the other saved versions and gives the option that brings one of them instead. It also names the folder of the installed app when that one got nothing. When several folders fit and neither the version nor the installed app decides, it writes nothing and asks you.

A restore filter limits everything that a restore writes. Restore entries that belong to no module, and the `homeManager` configuration of the manifest, run only when the filter contains the word `_manifest`, as in `--restore-filter apps.git,_manifest`. An entry belongs to the module that it names when that module has the same target in Endstate's own catalogue, or had it in a released version. So a filter also brings back the settings of an older save; the few that would do harm on the new computer stay behind, and a warning gives the reason. With `--only` too, only what both options select is written, and `_manifest` counts for both: `--only` without a filter brings nothing that needs the word. `plan` takes the filter as well and marks what a run with the same options writes. The result warns about entries that were left out for this reason. Without both options every entry runs; a filter that names nothing is an error. The filter does not limit what Endstate does about an earlier restore that was interrupted: it undoes the settings that it can undo by itself, and names the files that wait for `endstate revert`. `--restore-filter` and `--only` also take their value after an equals sign, as in `--restore-filter=apps.git`. With a filter or with `--only`, Endstate does not activate captured settings alone when that would remove files of your active Home Manager configuration.

### Take documents and photos along on a disk

`endstate files` copies your files to an external disk on the old computer and brings them into the matching folders on the new one, between Windows, Linux and macOS.

```bash
endstate files places                          # disks, copies on them, and the proposed disk
endstate files scan                            # what comes along, what does not, and why
endstate files copy --disk /media/Backup       # copy, then compare each file with its original
endstate files copy --disk /media/Backup --setup my-computer.endstate   # and take the save along

# On the new computer
endstate files restore --from "/media/Backup/Endstate/Old laptop"
endstate files undo                            # move what was brought into one folder
```

- `--disk` also takes a second disk inside the computer, but Endstate never proposes one. Such a copy does not help when the computer is lost or replaced as a whole. A second volume on the disk of the system is not a second disk: when that disk fails, the original and the copy are gone.
- When Linux opens a disk of Windows only for reading, or not at all, Windows mostly left it in use. In Windows, turn off Fast Startup and choose Restart. Endstate does not mount or repair a disk.
- The originals never change, and nothing on the new computer is replaced: if a name exists with other content, both files stay.
- A run says `complete` only when every chosen file was read back and is equal to its original (SHA-256). It names the files that cannot come along, for example those that are only in the cloud.
- `complete` also counts the files and places of earlier runs for the same copy: each run reads those files back too, and names what is not there any more. Run `copy` again with the named place to close it. A usual folder that lies on another drive and is not there now is named too, already in the first run. On Linux this includes an empty folder on which a drive is mounted that is off.
- When the system cannot bring something to the disk, `copy`, `restore` and `undo` say `disk_not_flushed` and not `complete`. Then connect the disk again before the next `copy`, and restart the computer before the next `restore` or `undo`. Without that, the next run can say `complete` from the memory of the system. Do not erase the old computer or the disk before that.
- Where the system cannot tell whether the bytes came from the disk, `copy` still compares every file but does not say `complete`. On Linux it can then ask to connect the disk again. On macOS it says `check_not_possible`. `restore` compares each file in any case, but on macOS nobody can say whether the bytes came from the disk.
- When a cable is pulled or a run stops, the same command goes on. An `undo` goes on with the `--run-id` of its answer; without it, the next `undo` can take back an older `restore`.
- Another disk can get the path of the one that you chose. With `--disk-id <id>`, the `id` that `files places --json` gives, `copy` and `restore` compare the disk right before they write, and write nothing when it is another one.
- `--dry-run` shows what `copy`, `restore` and `undo` would do. `--only documents,pictures` chooses places, `--add <folder>` adds one, and Downloads come along only when you name them.
- For a save with a password, use `--setup-record <file>` in the place of `--setup`. It only writes into the save which disk has the files, and puts no readable save on the disk. Then `lock` the save to the disk. Keep the save outside of the folders that you copy until then. A save that an earlier run with `--setup` put on the disk stays there without a password. See [A password on a save](#a-password-on-a-save).
- **The files on the disk are not locked. Anybody who has the disk can read them.** A file that was copied stays there, also after you deleted it on the old computer. Before you give the disk away, erase the whole disk. To delete the folder `Endstate`, or a quick format, is not enough.
- Owner, access rights and the tags of a Mac do not come along. Programs, mail and sign-ins are not part of it; `scan` lists the mail programs that it finds.

### Import from UniGetUI

Already tracking your apps in [UniGetUI](https://github.com/marticliment/UniGetUI)? Export a bundle (or grab a local backup `.ubundle`) and turn it into an Endstate manifest:

```bash
# Convert a UniGetUI backup into a manifest (pure transform: no installs, no network)
endstate import --from unigetui --path "MY-PC installed packages.ubundle"

# Record versions too (a package's pinned version wins over the observed one)
endstate import --from unigetui --path backup.ubundle --pin
```

The default output is `manifests/local/imported-unigetui.jsonc` (gitignored); outside a repo checkout it lands next to the input bundle instead. Use `--out` to choose another path. From there, `endstate plan`/`apply` installs the apps and Endstate's module catalog lights up config restore for the apps it recognises.

**Scope — the honest version:** import moves the **package list only**. UniGetUI's own settings are *not* imported (UniGetUI's backup doesn't include them either). Winget-source packages become manifest apps; everything else is reported, never silently dropped — non-winget managers (chocolatey, scoop, pip, ...) and UniGetUI's own incompatible entries are listed with a reason. Config restore comes from Endstate's module catalog after import, not from the bundle.

### CLI Commands

| Command | Description |
|---------|-------------|
| `bootstrap` | Install endstate command to user PATH for global access |
| `capture` | Capture current machine state into a manifest |
| `native` | Preview a DNF5 or APT transaction or undo its recorded additions. Changes require approval of the preview digest. APT needs the distribution's `python3-apt` package. |
| `catalog-plan` | Resolve one tracked catalog bundle into read-only module actions (no package installation or manifest composition) |
| `plan` | Generate execution plan from manifest without applying |
| `apply` | Execute the plan (with optional `--dry-run`) |
| `rebuild` | Rebuild a machine from a bundle/manifest in one step (install + restore + verify; live run needs `--confirm`) |
| `import` | Import an external package list into a manifest (`--from unigetui`; winget packages in, non-winget reported) |
| `files` | Take documents, photos and other files along on a disk (subcommands: places, scan, copy, restore, undo) |
| `restore` | Restore configuration files from a manifest or a saved setup (requires `--enable-restore`) |
| `export-config` | Export config files from system to export folder (inverse of restore) |
| `validate-export` | Validate export integrity before restore |
| `revert` | Revert last restore operation by restoring backups, after copying each target it replaces to `state/backups/<revert-run>/` (`--dry-run` lists what it would undo without changing anything). A desktop setting that you changed after the restore stays as it is. One that cannot be undone now, such as a locked one, stays pending for a later revert; `--skip-pending` goes past it to the restore before. A restore that stopped halfway, or whose write failed, is undone too. A file or folder that became a link stays as it is, and so does, on Windows, a folder in which somebody made a link; the result names the copy of the earlier content. When the copy of a change is missing, or a registry copy is damaged, that change is not undone, and the result says why; the rest is undone, also an older change of the same target. For a restore from a module with config sets, such a link, a change to a restored file, or a missing copy stops the revert instead; the message names the copy or the folder that you need to go on |
| `verify` | Check current state against manifest without modifying |
| `scan` | List the installed apps as `capture` would find them, without saving. With `--manifest`, compare them with that save: gone, new, another version or the same. An app without a certain answer is `not_checked` with a reason. It changes nothing |
| `updates` | List the updates that Winget, Chocolatey, Flatpak or Homebrew offer now, without installing anything. With `--events jsonl`, each package manager's updates come as soon as it answers. A package manager that gives no answer is named. Another command that needs the package managers, such as a save, stops it |
| `install-updates` | Install the updates that you saw, for one app, several or all (`--from <answer of updates>`), with Winget, Chocolatey, Flatpak or Homebrew. `--dry-run` first says which apps get a new version, which stay and why, and how often Windows asks for permission. An app that you keep on its version, and on Windows and a Mac one that Endstate sees open, stays as it is. Endstate does not know the program of each app, so save your work first. `--stop-file <file>` ends the run after the app at work |
| `saves` | Endstate's own copies of the saves of this computer: `saves keep --from <file>` takes a file that `capture` made here (`--locked <file>` names the copy with a password that you have), `saves list` shows the last ones, `saves refresh --by-hand` puts new apps and versions into the save (`--local-only` does so without a package source), and `saves undo --id <newest> --to <id>` goes back to an earlier one (`--dry-run` shows what would change in the save). They change no app and no setting |
| `lock` | Make a copy of a save that opens only with a password (`--from <file> --out <new file>`). See [A password on a save](#a-password-on-a-save) |
| `unlock` | Make an ordinary save of a locked one (`--from <file> --out <new file>.endstate`) |
| `doctor` | Diagnose environment issues (missing drivers, permissions, etc.) |
| `version` | Print the version, also as `endstate --version` |
| `report` | Show history of previous runs and their outcomes |
| `schedule` | Save what changed once a day (`schedule set --save-changes on`), configure drift checks, inspect registration and results, run checks, or discard an uncertain upload |
| `profile inspect <path> --json` | Read the inventory of a save or a manifest without machine evaluation |

### A password on a save

A save opens without a password. You can lock a copy of it before it goes to a stick or into a cloud folder:

```bash
endstate lock --from my-computer.endstate --out my-computer-locked.endstate
endstate unlock --from my-computer-locked.endstate --out my-computer.endstate
```

Endstate asks for the password and shows nothing while you type. Ctrl-Z does nothing at this question, and Ctrl-C ends it. It has at least 12 characters. Take four words that have nothing to do with each other.

**Nobody can open the locked file without the password. Endstate cannot reset it or look it up.** Write it down. If you forget it and the old computer still works, make a new save there.

- `lock` leaves your save as it is, and `unlock` the locked file. Delete the readable copy yourself when you no longer need it, and keep it out of cloud folders and off sticks: a deleted file can often be brought back from there. Neither command replaces a file that exists.
- The password protects only the save. Photos and documents beside it on a disk stay readable for anybody who has the disk.
- `plan`, `apply` and all other commands need the ordinary save, so unlock it first. For a locked one they say `SAVE_LOCKED` and change nothing. `backup push` uploads it as it is.
- The other computer needs an Endstate that has `unlock`. An older one cannot read the file.
- `unlock` writes only where this computer keeps the new file from other accounts: into a folder of yours on its own disk, and not on a stick with FAT or exFAT or in a network folder. On Linux and macOS, `sudo` makes your own folders count as those of somebody else, so leave it out.
- Ctrl-C or a closed window removes the unfinished file, and Ctrl-C also ends a script around the command. When a run is killed or the power goes during `unlock`, a readable copy can stay in the folder of the new file, below a name that starts with `.endstate-unlock-`. `unlock` tells you the place before it writes, wherever that can happen. Delete that copy. Another `unlock` into the same folder also removes it.
- A script gives the password as one line on standard input. There is no option and no environment variable for it. Do not type the password inside a command, as in `echo words | …`: the shell can keep it in its history, often in a file. Take it from your password manager, or from a file that only you can read: `endstate lock … < password.txt`, and in PowerShell `Get-Content password.txt | endstate lock …`. Every character of the line counts:
  - In the Windows Command Prompt (`cmd`), `echo words | endstate lock …` adds a space to the password, and quotation marks count too.
  - A pipe in Windows PowerShell 5.1 turns letters outside ASCII, such as `ä`, into `?`. Use PowerShell 7, or type the password.
- The terminal of Git Bash cannot hide what you type, so Endstate asks for no password there. Use PowerShell or Windows Terminal, or write `winpty` before the command.
- The locked file is an [`age`](https://age-encryption.org/v1) file, so other `age` programs open it with the password too.

### The daily run

`endstate schedule set --save-changes on` saves new apps and versions into your save once a day, and `off` ends it.
It is off until you turn it on, works on this computer alone, and never saves settings: a save by hand does that.
On Windows, a new app of Winget comes into the save with the next `endstate saves refresh`, which the daily run leaves to you or to the desktop app.
On a Windows computer with several accounts, the daily run works for the account that turned it on first.

### Scheduled drift checks

Windows, Linux and macOS share manual drift checks and the durable upload queue.
Native registration uses Windows Task Scheduler, a Linux systemd user timer with a usable existing user manager, or launchd on macOS.
Manual `run` and `discard-upload` do not require native registration to be available.
A manual run checks only while the drift check is enabled.

`status` reports saved intent, native registration observations, and the last run separately.
`disable` retains the configuration, run history, and pending uploads. The daily run stays while it saves what changed.
A run waits at most one hour while another run of Endstate uses the package managers.
For example, register the tracked developer manifest, inspect the schedule, run a check, and disable registration:

```bash
endstate schedule enable --manifest manifests/examples/example-developer-workstation.jsonc --interval daily --time 09:00
endstate schedule status --json
endstate schedule run --json
endstate schedule disable
```

The [CLI contract](docs/contracts/cli-json-contract.md#command-schedule) describes availability, recovery, and result fields.

---

## Manifest Format

**Humans author manifests in JSONC** (JSON with comments). Plans, state, and reports are emitted as plain JSON.

Supported formats: `.jsonc` (preferred), `.json`, `.yaml`, `.yml`

### Basic Example

```jsonc
// my-machine.jsonc
{
  "version": 1,
  "name": "dev-workstation",

  // Applications to install
  "apps": [
    {
      "id": "vscode",
      "refs": {
        "windows": "Microsoft.VisualStudioCode",
        "linux": "code",
        "macos": "visual-studio-code"
      }
    },
    {
      "id": "git",
      "refs": {
        "windows": "Git.Git",
        "linux": "git",
        "macos": "git"
      }
    }
  ],

  // Configuration restore (opt-in)
  "restore": [
    { "type": "copy", "source": "./configs/.gitconfig", "target": "~/.gitconfig", "backup": true }
  ],

  // Verification steps
  "verify": [
    { "type": "file-exists", "path": "~/.gitconfig" }
  ]
}
```

### Modular Manifests with Includes

Large manifests can be split into reusable modules:

```jsonc
// main.jsonc
{
  "version": 1,
  "name": "dev-workstation",

  // Include other manifest files (resolved relative to this file)
  "includes": [
    "./includes/dev-tools.jsonc",
    "./includes/media.jsonc",
    "./includes/dotfiles.jsonc"
  ],

  // Local apps are merged with included apps
  "apps": [
    { "id": "custom-tool", "refs": { "windows": "Custom.Tool" } }
  ]
}
```

**Include rules:**
- Paths are resolved relative to the including manifest
- Arrays (`apps`, `restore`, `verify`) are concatenated
- Scalar fields in the root manifest take precedence
- Circular includes are detected and rejected with a clear error
- An include on a network share is refused, unless the manifest lies on that share too. So is an include that leads to such a share through a link; the engine does not open it

`plan` and a dry run do not look at a `verifyPath`, a restore source or a restore target on a network share, however the manifest writes the place. They report `network_path_not_checked`. With `--no-restore`, `verify` and `rebuild` report the same for an entry in `verify` whose path leads to a network share. With `--only` or a restore filter they check such an entry, and every other one that belongs to no module, only when the filter contains `_manifest`. `plan` lists these paths in `networkPaths` and in a warning. A dry run gives the same list and warning. `plan --target` looks at no path of this computer and lists none.

`--only` takes every app with exactly the given `id`; apps can share one. The run fails when an app of the manifest has an `id` that is empty, or that has a comma or spaces around it. An app with `manual` and no package reference for the current system is a manual app there.

---

## Safety Defaults

Endstate prioritizes safety over speed:

| Default | Behavior |
|---------|----------|
| **Backup before overwrite** | Existing files are backed up before restoration |
| **Non-destructive** | No deletions unless explicitly configured |
| **Dry-run support** | `apply`, `rebuild`, `restore`, `revert`, `rollback`, `native`, `export-config` and `files` (`copy`, `restore`, `undo`) take `--dry-run` to preview changes; the other commands that write refuse it |
| **No guessing** | A command refuses an option that Endstate does not know, such as a misspelt one, before it changes anything. Only `capabilities` and the daily `schedule run` go on without it |
| **Explicit destructive ops** | Destructive operations require explicit flags |
| **Atomic operations** | Failed operations roll back where possible |
| **Checksum verification** | Restored files are verified against expected hashes |

**Backup location:** `state/backups/<timestamp>/`

---

## Endstate Cloud (optional, paid tier)

Endstate Cloud is the managed service Endstate operates: end-to-end
encrypted profile backups you can push from one machine and pull on
another. It is entirely optional — backing up to a location you control
is free, and always will be. The same protocol is open, so you can run
your own backend instead (see
`docs/contracts/hosted-backup-contract.md`).

The engine derives keys client-side via Argon2id, encrypts each chunk
with AES-256-GCM, ships the chunks to Cloudflare R2 via short-lived
presigned URLs, and persists the refresh token + the unwrapped DEK in
the OS keychain so subsequent `push` / `pull` operations don't re-prompt
for the passphrase.

**Endstate cannot decrypt user data uploaded to Endstate Cloud.** This
is a structural property: only the user's passphrase and recovery key
can unlock the data. See contract §1 for the trust model.

### Configuration

| Variable | Default | Purpose |
|---|---|---|
| `ENDSTATE_OIDC_ISSUER_URL` | `https://substratesystems.io` | OIDC issuer / backend URL |
| `ENDSTATE_OIDC_AUDIENCE` | `endstate-backup` | JWT audience claim |
| `ENDSTATE_BACKUP_CONCURRENCY` | `4` | Upload/download worker pool size (clamped 1–16) |

### End-to-end workflow

```bash
# 1. Create an account. Endstate asks for a new passphrase, twice, and for a
#    recovery phrase. Press only Enter there to get a new one.
#    The 24-word BIP39 recovery mnemonic is generated client-side and
#    written to --save-recovery-to before the network call. Save this
#    file somewhere offline — it is the only second-factor recovery
#    path if you forget your passphrase. If you lose both the
#    passphrase and the recovery file, your data is unrecoverable.
endstate backup signup \
    --email you@example.com \
    --save-recovery-to ~/endstate-recovery.txt

# 2. Push a profile. The first push to a fresh account auto-creates a
#    backup named "default" if --backup-id is omitted.
endstate backup push --profile <path-to-profile> --name "primary"

# 3. Pull on a different machine. After `backup login`, the engine
#    caches the unwrapped DEK in the OS keychain so push/pull don't
#    re-prompt.
endstate backup login --email you@example.com
endstate backup list --json
endstate backup versions --backup-id <id> --json
endstate backup pull --backup-id <id> --to ~/restored-profile

# 4. Forgotten passphrase: Endstate asks for the recovery phrase, then for a new passphrase.
endstate backup recover --email you@example.com

# 5. Sign out — clears refresh token AND DEK from the keychain.
endstate backup logout

# 6. Destructive operations require --confirm.
endstate backup delete --backup-id <id> --confirm
endstate backup delete-version --backup-id <id> --version-id <id> --confirm

# 7. GDPR account deletion (hard-delete: account, subscription, all data).
endstate account delete --confirm
```

### Commands

At a terminal, `backup signup`, `login`, `claim` and `recover` ask for each
passphrase or phrase and do not show it while you type. They ask for a new
passphrase twice. From a pipe they read the lines of the last column, each once.
In the terminal of Git Bash these four commands stop and read nothing, because it
would show what you type. Use PowerShell or Windows Terminal, write `winpty` before
the command, or give the lines on standard input, from a file or a password manager.
Do not type a passphrase or phrase inside a command, as in `echo words | …`: the shell
can keep it in its history, often in a file.

| Command | Purpose | Stdin |
|---|---|---|
| `backup signup --email <addr> --save-recovery-to <path>` | Create account, write recovery file; an existing file stays, and the answer names the new one. When the server refuses the account, the new file goes. After any other failure it stays, and the error names it in `detail.recoveryKeySavedTo`; `detail.accountMade` is `true` when the server had already named the account | passphrase (line 1); optional mnemonic (line 2) |
| `backup login --email <addr>` | Sign in; cache DEK in keychain | passphrase |
| `backup logout` | Clear refresh token + DEK from keychain | — |
| `backup status [--json]` | Report session state | — |
| `backup push --profile <path> [--backup-id <id>] [--name <label>]` | Encrypt and upload | — |
| `backup pull --backup-id <id> --to <path> [--version-id <id>] [--overwrite]` | Download and restore. `leftOut` names the files that this system cannot have because of their names, such as `a:b.txt` on Windows; the others are written | — |
| `backup list [--json]` | List backups | — |
| `backup versions --backup-id <id> [--json]` | List versions of one backup | — |
| `backup delete --backup-id <id> --confirm` | Permanently delete a backup | — |
| `backup delete-version --backup-id <id> --version-id <id> --confirm` | Soft-delete a version (purged after 7 days) | — |
| `backup recover --email <addr>` | Reset passphrase using recovery phrase | line 1: phrase; line 2: new passphrase |
| `account delete --confirm` | Hard-delete account + subscription + all data | — |

`--events jsonl` enables NDJSON event streaming on stderr for `push` and
`pull` so the GUI can render per-chunk progress.

The capabilities response (`endstate capabilities --json`) advertises
the configured issuer and audience under `data.features.hostedBackup`,
so the GUI can gate its Endstate Cloud UI on a single handshake. The
`hostedBackup` key name is a locked wire identifier and does not change
with the public naming.

---

## Prerequisites

| Requirement | Version | Purpose |
|-------------|---------|---------|
| Go | 1.26+ | Build and development |
| Winget | Latest | Default app installation (Windows) |
| Chocolatey | Current, optional | Additional Windows app catalog; with your consent, `apply --bootstrap-backends` sets it up through Winget |

---

## Testing

The `endstate-catalog-ids` tool compares every package ID of the catalog with the
public lists: Winget, Flathub, nixpkgs at the pinned revision, Homebrew and
Chocolatey. Run it with `cd go-engine && go run ./cmd/endstate-catalog-ids`. For
each ID it says whether the list has it, has ended it, has dropped it, or has it
in another spelling or for a program with another name. For a Chocolatey package
it also gives its age and the sites that it loads from. It fails only for an ID
that is gone. The few that the catalog keeps on purpose are in
`go-engine/internal/catalogids/kept.json`. A list that cannot be read is "not
checked". The tool reads the network, needs Nix for the nixpkgs part, and is no
part of the released program. A weekly workflow runs it and only reports.

The release-only `endstate-hm-registry` tool checks the frozen Home Manager
registry against pinned source and option metadata. Each pure target evaluation
has a two-minute deadline. Set `--probe-timeout` to a positive Go duration, such
as `5m`, for a slower environment. Interrupt or termination cancels the active
evaluation. A failed or cancelled refresh does not write the registry.
Runtime capture reads the frozen registry without running this tool or Nix
evaluation. Checks report confirmed metadata changes without accepting review
fingerprints. Reports show at most 128 change rows and 256 bytes per displayed
value, with explicit omission and shortening notices. Incomplete refreshes retain
observed changes and identify where observation stopped; failed reads do not
mean removal. The registry does not track every upstream option, so docs hash
drift can include additions that the report cannot localize. Only a complete
refresh with `--write --accept-reviews` validates and publishes new fingerprints.

Endstate uses Go's standard `testing` package for deterministic, offline-capable testing.

```bash
# Run all tests
cd go-engine && go test ./...

# Run a specific package's tests
cd go-engine && go test ./internal/manifest/...

# Run tests with verbose output
cd go-engine && go test -v ./...
```

---

## Status

Endstate is stable and actively released — see [Releases](https://github.com/substrate-systems/endstate/releases) for the latest version. The CLI contract (JSON schema 1.0) is locked. Capture, apply, verify, restore, and drift detection are production-ready. Endstate Cloud generations are durable only after their explicit commit succeeds; the managed recovery claim remains gated on a recorded clean-Windows recovery-drill receipt. The engine runs on Windows (winget, with optional Chocolatey lanes), Linux and macOS (Nix, with an opt-in Homebrew lane on macOS); the desktop app runs on Windows only.

> A desktop GUI is available as a separate free, open-source app built on top of Endstate's core, with an optional paid Endstate Cloud tier — [substratesystems.io/endstate](https://substratesystems.io/endstate)

---

## License

Endstate is licensed under the Apache License, Version 2.0.

See the [LICENSE](LICENSE) file for details. The licences of the works by others that a release holds are in [THIRD-PARTY-NOTICES](THIRD-PARTY-NOTICES), which is also in every release archive.

Copyright © 2025–2026 Substrate Systems OÜ

Created by Hugo Ander Kivi at Substrate Systems OÜ.
