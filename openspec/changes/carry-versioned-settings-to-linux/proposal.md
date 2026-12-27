# Bring versioned settings from Windows to Linux

## Why

A Windows save can hold settings tied to an app version. Linux needs both a compatible definition for those settings and a profile the installed app will actually use. A profile left by an older installation can look valid long after the app stops reading it.

## What Changes

- Use platform variants and explicit compatibility mappings for GIMP 3 and the versioned Windows settings modules that have a proven Linux counterpart.
- The first release brings GIMP 3: the brushes and palettes of the 3.2 profile. The JetBrains IDEs, Android Studio and ownCloud come later, each when a run of the real app shows that it reads the settings (tasks 2.1 to 2.3).
- Resolve the destination from the selected Linux installation and its active configuration layout. Report when the app has to create its profile before restore.
- Keep existing Windows saves restorable. Carry named settings and assets whose formats are shared, with a round trip and an undo check for each added module.

## Capabilities

### New Capabilities

### Modified Capabilities

- `config-generation-resolution`: target discovery and reporting for supported versioned Linux profiles.
- `config-forward-migration`: validate directory payloads whose members have names chosen by the user.

## Impact

Module definitions, installed-version evidence, config resolution, catalogue validation, and synthetic cross-system fixtures. The existing config resolution result carries the restore outcome and instructions for the person.
