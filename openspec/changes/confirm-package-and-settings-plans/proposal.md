## Why

An empty package list can make a package look unavailable. A missing Nix backend can also make a preview say that settings have no app to go to, even when the run can set up Nix and install the app.

## What Changes

- Confirm a missing native package by refreshing the lists once and looking it up again. If the refresh cannot finish, ask the local package list what is installed, and report an unknown result for the rest.
- In a preview and in `plan`, count the Nix app as expected when the run can do the one-time setup, also for the warning about a program of Windows in a settings file.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `platform-backend-selection`: confirmation of missing native packages.
- `cross-os-transfer`: preview of settings files before Nix setup.

## Impact

- The CLI keeps the current reason codes and output fields.
- A native package lookup can refresh the PackageKit cache, including in a preview.
