## Why

An undo on Windows starts the uninstaller of each app that the run added. That program decides alone what it deletes. It can delete files that the person made, and sign-ins, also from before the setup. Endstate cannot know this before. So the person has to decide, app by app.

## What Changes

- **BREAKING**: on Windows, `rollback` removes no app that came through Winget or Chocolatey. It names each one and closes the run. Settings, extensions, tools and apps from a maker's link go back as before.
- `rollback --remove-apps <source:ref[,...]|all>` removes the apps that the person picked, also after the run was undone. Its preview has the full caveat and says which apps are open.
- Endstate never stops an uninstaller. It ends its own wait after a time limit, and says "removed" only after it looked.

Linux and macOS stay as they are.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `winget-best-effort-rollback`: apps stay unless they are picked; the pick, the wait and the look.
- `multi-driver-package-management`: what an undo of a mixed run does with Winget and Chocolatey apps.
- `provisioning-generation`: what an undo does after a run that was killed.

## Impact

The rollback command and its options, the Winget and Chocolatey drivers, the capabilities answer, the help, `readme.md` and the CLI contract.

A script that relied on the removal still gets `success: true`. But `removedRefs` is missing, each app is in `warnings[]` as `package_left`, and the apps are still there. It needs a second call with `--remove-apps`.

The desktop app must offer this undo only with an engine whose capabilities name `--remove-apps`. An older engine removes every app.
