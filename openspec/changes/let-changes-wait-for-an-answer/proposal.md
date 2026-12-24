> **Wait with this change.** `update-apps-and-keep-the-save-current` is built first. It brings the engine's copy of the save, the five automatic saves, the rule for a new one and the answers. Slices 2 and 4 of this change are then done in another form. Slices 1 and 3, the backup of their own in Endstate Cloud, stay. Rewrite the proposal, the design and the requirements around these two before anybody builds them.

## Why

The daily check finds a change and then forgets it. With automatic backup on, it saves the computer by itself, and that save becomes the baseline. The next check finds nothing, although nobody answered.

- **The question is lost** on the second day.
- **It misses changes.** A new app and a newer version start no save.
- **A person's saves can go.** Automatic saves share their backup in Endstate Cloud, which keeps only the newest versions.
- **One package manager that fails looks like many removed apps,** and starts a save without them.

## What Changes

- The engine keeps its own copy of the last save by hand, and the daily check compares with it. No automatic save replaces it.
- The daily check also finds gone, new and moved apps, and saves only when something changed. The last five automatic saves stay on the computer.
- Automatic saves go to a backup of their own in Endstate Cloud. The engine removes nothing there.
- This starts after a save by hand on this computer. Until then the daily backup goes on as today, and `schedule status` says so.

## Out of scope

- Automatic saves outside the daily check with automatic backup, a switch for them, answers for single apps, and undo.
- A change of the Endstate Cloud service, and the upload of a save made by hand.
- Two faults with fixes of their own: a day without internet can block the queue of uploads, and a registration can fail during a long upload.

## Capabilities

### New Capabilities

- `automatic-saves`: when the engine saves by itself, what it keeps, and where that goes.

### Modified Capabilities

- `scheduled-drift-check`: what the check compares, which uploads may create a backup, and what `--backup-id` means.

## Impact

- **Needs:** `show-changes-since-a-save` and the fix of the upload queue.
- **Contracts:** additive fields in `schedule status` and in an automatic save, one new outcome of an upload and one new error code. Section 9 of the backup contract changes: the first automatic upload may create a backup.
- **An older desktop app** shows the open changes each day until a save by hand. Its backup list has one more entry.
- **An older engine** goes back to its own behaviour, with the backup of the person.
