## Why

A person wants to see which apps are gone, new or changed since the last save, and which have an update. The engine cannot say it yet.

- **A save does not hold what it saw.** On Windows it holds a version only for apps with an uninstall entry. On Linux and macOS it holds one in `version`, the field for a version that the person asked for.
- **A save does not say what was left out.** So an app that the person left out would look new.
- **The check looks only at apps in the save.** It never finds a new app.
- **On Linux nothing says where an app came from.** The save names the package that a setup would install, not the one that is there.
- **Icons, makers and available updates have no source.**

## What Changes

- A save records the version and the source that it saw, and the apps that were left out. It also records the sources that it read, and a random ID of the computer.
- New command `scan`: the apps on this computer with icon and maker and, with `--manifest`, what changed since that save. It saves nothing.
- New command `updates`: what each package manager offers now, with the installed and the offered version. It installs nothing.
- Engine commands that run a package manager wait for each other. None of them waits for `updates`: they stop it.
- An app from Chocolatey no longer hides the apps that only the uninstall list of Windows knows.
- On macOS, another Homebrew version is no failure any more. The person could not choose the version.

## Out of scope

- What the daily check saves and uploads. The change `let-changes-wait-for-an-answer` holds it. This change can be built and released without it.
- Updating, removing, saving single changes, switching a version, and putting an app back.
- Icons and makers inside a save, and a record of the settings that a person left out.
- Making more packages from dnf, apt, zypper and pacman into apps.
- Snap, icons on macOS, and the layout of the screens.

## Capabilities

### New Capabilities

- `save-comparison`: what a save records for a later comparison, and the comparison itself.
- `app-scan`: the apps on this computer, with icon and maker.
- `available-updates`: what the package managers offer now.

### Modified Capabilities

- `multi-driver-package-management`: one run of the package managers at a time, and the uninstall entries of Chocolatey apps.
- `version-drift-enforcement`: which version differences count.
- `nix-package-version-capture`, `macos-brew-apply-wiring`: the fields that hold the version, and no failure for another Homebrew version.

## Impact

- **Contracts:** two commands, one event type, one error code, one warning code, and additive fields. No new schema version.
- **An older engine** ignores the new fields of a save.
- **An older save** still shows gone apps. New apps and versions read "not checked" until the next save.
- **An older desktop app** works as before.
- **`--pin` on Linux and macOS** writes no version any more and gives a warning. It had no effect on an installation there.
- **A `--only` save** now names the apps that were left out, unless it is made with `--share`.
