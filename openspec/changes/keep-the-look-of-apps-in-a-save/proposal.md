## Why

After a save, the desktop app can show only a letter for each app. On a new computer it cannot show an app at all that is not there yet. `scan` reads icons and makers, but only for its own answer.

## What Changes

- The answer of `capture` has the version, the maker and the icon of each app, as `scan` gives them.
- A save holds the makers and the icons in the bundle, beside the manifest.
- `plan` and `profile inspect` give the maker and the icon of each app from the save.
- A file for others holds them only for apps that a package manager knows. A transfer file holds none.

## Out of scope

- Icons of settings, and of apps that neither the save nor this computer has a picture of.
- More sources of icons. The ones of `scan` stay: Windows, Flatpak and Nix.
- Icons in the list of Cloud backups.

## Capabilities

### New Capabilities

- `saved-app-look`: what an answer and a save hold to show an app.

## Impact

- `capture`, `plan` and `profile inspect`: new optional fields.
- The bundle: one more folder, which an older engine ignores.
- A save and its Cloud backup grow by the size of the icons.
