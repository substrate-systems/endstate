## Why

Undo should leave Flatpak apps that the person installed and explain which apps stay. The user installation records when an app's folder was created.

## What Changes

- Remove a Flatpak app when its single user copy falls inside the recorded setup window.
- Name a Flatpak app that stays with a `package_left` warning in both preview and execution.
- Close a successful run undo even when all of its Flatpak apps stay.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `multi-driver-package-management`: check Flatpak ownership when undo selects a recorded package addition.

## Impact

The Linux Flatpak driver reads the user installation. The rollback command adds a warning code and records a completed undo with no removals.
