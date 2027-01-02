## Why

An undo on Windows starts the uninstaller of each app that the run added. That program decides alone what it deletes. It can delete files that the person made, and sign-ins, also from before the setup. Endstate cannot know this before. So the person has to decide, app by app.

## What Changes

- **Changed default**: on Windows, `rollback` removes no app that came through Winget or Chocolatey. It names each one and closes the run. Settings, extensions and tools go back as before.
- `rollback --remove-apps <source:ref[,...]|all>` removes the apps that the person picked, also after the run was undone. Its preview has the full caveat and says which apps are open.
- Endstate never stops an uninstaller. It ends its own wait after a time limit, and says "removed" only after it looked.
- Each command that starts such an uninstaller says first what it can delete, also without a preview. An undo on macOS says it too before it removes a Homebrew cask, because Homebrew can start the uninstaller of an app.

What an undo removes on Linux and macOS stays as it is.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `winget-best-effort-rollback`: apps stay unless they are picked; the pick, the wait and the look.
- `multi-driver-package-management`: what an undo of a mixed run does with Winget and Chocolatey apps.
- `provisioning-generation`: what an undo does after a run that was killed.

## Impact

The rollback command and its options, the Winget and Chocolatey drivers, the capabilities answer, the help, `readme.md`, the CLI contract and the event contract.

- **New warnings:** `app_running`, `removal_unknown`, `removal_failed` and `uninstaller_open`. `package_left` exists already and now also names these apps.
- **New text before the first uninstaller:** on `stderr`, or with `--events jsonl` in an `item` event with the new status `removing`.
- **New fields in `installer-running.json`:** `action` for a removal, and `earlier` for an update that was cut off before it.

A script that relied on the removal still gets `success: true`. But `removedRefs` is missing, each app is in `warnings[]` as `package_left`, and the apps are still there. It needs a second call with `--remove-apps`.

The desktop app must offer this undo only with an engine whose capabilities name `--remove-apps`. An older engine removes every app.
