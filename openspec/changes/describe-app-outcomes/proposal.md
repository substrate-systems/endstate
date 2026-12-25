## Why

A saved setup can be opened on another system, and for each app the person must see what becomes of it there. The engine knows most of this, but it says it in one code and one note.

- Three answers share the code `unsupported_on_<os>`: the app exists but not through Endstate, nothing is needed here, and Endstate has nothing.
- A suggestion that is the same app under another package looks like a different app.
- What a person loses, needs, must do or risks stands in one note of up to 343 characters, too long for a list.

## What Changes

- An app that the catalogue places or skips gets `mapping.outcome`, one of seven codes.
- An app and each suggestion get `facts`: what it is, and what the person loses, needs, must do or risks, each as a short text of its own.
- `plan` marks a suggestion that is already on the computer.
- Two apps of a file count as one only when they become the same package on the target, now also while it waits for consent.
- The catalogue can name an app without a module, and can explain an app that stays behind on Windows.
- Mullvad Browser and npm are no longer `lossy`, because the whole app arrives.

The texts live in one new file, `catalog/app-facts.json`. A text never installs, blocks or approves anything.

## Out of scope

- Translated texts, new suggestions, and the layout of the screens.
- A plain word for each of the other 347 modules. That is later catalogue work.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cross-os-transfer`: outcome and facts of an app, suggestions that are already here, and when two apps count as one.

## Impact

- **Contract:** new optional fields. `duplicate_package` now means that the app shares the fate of the row that its note names. That row may still wait for consent.
- **Older desktop apps** ignore the new fields and show the note.
- **Order:** after slices 1 and 2 of `preview-a-save`.
- **Catalogue:** 122 entries to write and check.
