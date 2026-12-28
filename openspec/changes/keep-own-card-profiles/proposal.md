## Why

Today a save leaves out the files in which MSI Afterburner keeps a person's overclock, and nobody is told. After a reinstall the overclock is gone. The files fit only the card that they were made on, so setup must not write them by itself either.

## What Changes

- Keep the card files of MSI Afterburner in a personal save and explain where they stay during setup.
- Let people leave out those files while saving the rest of the app's settings. Always leave them out of a share.
- Leave these files alone in every restore, also when the save does not say so.
- Keep the files of an earlier save in an update that does not read the app. Warn when an update replaces a kept file with different bytes or no longer finds it.
- Offer LACT as an optional Linux alternative.

## Capabilities

### New Capabilities

### Modified Capabilities

- `capture-config-metadata`: Report files kept for reference and let capture omit them.
- `restore-opt-in`: Leave kept-only files in the save and report that during setup.

## Impact

The module catalogue, capture command, and setup results change. The save format stays at its existing version.

The app has to show the new answers. It takes this engine only together with that part (task 3.1).

This change covers MSI Afterburner alone. EVGA Precision X1 also keeps tuning profiles of a graphics card, and its module still saves, restores, and shares them. That is later work.
