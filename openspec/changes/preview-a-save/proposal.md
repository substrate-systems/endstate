## Why

The desktop app already captures into its cache folder, shows the result, and saves that same capture. So the preview is exact. But the result leaves four questions open:

- **What arrives on another system?** `plan` answers only for the system it runs on.
- **Is everything that was saved restored?** No. Six catalogue modules save files or registry values and restore none, and four editors save an extension list that nothing restores.
- **Why were some settings not saved?** The cause is raw text, which can hold a path of the computer.
- **How does a person leave something out?** `--only` also drops everything that nobody named.

## What Changes

- `configModules[].reason` gives a code for settings that were not saved. `configModules[].byHand` lists the saved files that nothing restores.
- A skipped app carries its reason code in `plan` too, and a distribution package gets a readable name.
- `plan --target <windows|linux|darwin>` answers for a computer with that system. It says which apps install, which do not and why, and which settings arrive. The file can be new, earlier or received.
- `capture --exclude <ids>` leaves out an app, or only its settings, and keeps everything else.
- `appsIncluded[].names` says how to find an app again in a later answer, and `keepsSettingIds` which preferences of another app stay with this one. `features.captureNames` announces them.
- `plan` without `--target` says more too: it warns about restore entries that belong to no module, lists distribution packages that nothing maps, and on Linux and macOS shows apps that the person installs, which raises its install count there.
- The engine no longer advertises `--discover`, which no code reads.

The layout of the Save screen stays open.

## Out of scope

- A capture that writes nothing (`--dry-run`). Decision 1 in the design gives the reason.
- Leaving out a single file or a single preference.
- Whole configuration files on another system. The Save screen says plainly what stays behind, from the data of this change.
- More preferences that work on several systems. They are added app by app.

## Capabilities

### New Capabilities

- `plan-target`: what of a file arrives on a named system.

### Modified Capabilities

- `capture-app-subset`: leave out named apps or settings.
- `capture-config-metadata`: what was not saved, and what nothing restores.
- `cross-os-transfer`: reason and name of a skipped app.

## Impact

- **Contracts:** one option on `plan`, one on `capture`, and additive fields and codes. No new command, event or schema version.
- **Older engines** ignore unknown options. An older `plan` would answer for this computer, and an older `capture` would save an excluded item. So the app must check the advertised flags first.
- **Desktop app:** decision 1 in the design lists what it must do.
