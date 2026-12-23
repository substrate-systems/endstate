## Why

LibreOffice keeps every preference that a person sets in one XML file,
`registrymodifications.xcu`. The engine carries single preferences between
Windows and Linux only from INI and JSONC files and the registry, so a person
who moves gets none of their LibreOffice preferences. Copying the whole file is
no way out: it also holds recent files, names, paths, window places, macro
security and stored passwords.

## What Changes

- Add the target format `libreoffice-xcu` to `portableSettings`. It reads and
  writes single values of `registrymodifications.xcu` and leaves every other
  byte of the file as it is. It is not a reader for XML in general.
- A file that the reader does not understand in full gives none of the app's
  preferences, with the warning `setting_unreadable`.
- Catalogue validation accepts for this format only listed groups of
  preferences, the file of the normal user profile, the types `boolean`
  and `integer`, and a module that requires its app to be closed. Macro
  security, trusted places and passwords cannot be declared.
- The `libreoffice` module declares preferences of saving, help, AutoCorrect,
  Writer, Calc and Impress, and names the distribution packages of the app. So
  does the package catalogue, so that a capture knows them.
- The engine creates a missing file only for a distribution package. On Windows,
  for the Flatpak and for the Nix package the preferences wait for the first
  start of LibreOffice, and the warning names the copy to start.

## Capabilities

### New Capabilities

- `libreoffice-preferences`: single LibreOffice preferences move between Windows
  and Linux, with a strict reader, a writer that keeps the rest of the file, and
  an undo.

### Modified Capabilities

None. Capture, apply, verify and undo of portable settings keep their rules.

## Impact

- `go-engine/internal/configdoc`: the reader and the writer.
- `go-engine/internal/portable`: the format in capture, plan, apply and undo.
- `go-engine/internal/modules`: validation of the format.
- `modules/apps/libreoffice`: the preferences.
- `docs/contracts/cli-json-contract.md`: the format. No field, reason or warning
  code is new, so the desktop app needs no change.
