## Why

The portable-settings lane reads an INI value only by a section and a key. Some apps keep their preferences before the first section, or in a file without any section. Krita is one: KDE's KConfig writes the preferences of an unnamed group at the top of `kritarc`. The same file holds lines that the strict INI reader refuses, such as `[DockWidget][Layers]` and `File1[$e]=$HOME/...`, so no value of it can be carried today.

## What Changes

- An `ini` target may leave out `section`. It then names a key before the first section header. A key in a section never matches it, and the reverse.
- A new target format `kconfig` reads and writes the INI files of KDE's KConfig, with or without a section. It knows nested groups, key markers and translated keys, and refuses every line that it does not know.
- A marked or translated key, a key in a locked group and a key in a locked file are not read and not written. Marks on other lines do not stop the keys beside them.
- The `krita` module declares preferences for Windows and Linux and asks for Krita to be closed during a write.
- Apply creates a `kconfig` file only for a distribution package. On Windows and for the Flatpak the preferences wait for the first start, with the mechanism and the text of LibreOffice.
- The `krita` module names the distribution's package, the snap and the Nix program, so a second copy gets `two_copies_installed`.
- `docs/contracts/cli-json-contract.md` describes all of this.

The `ini` format of a target with a section reads what it read before, except that a file whose last line ends in a carriage return alone is now refused, as such a line elsewhere in the file always was. The manifest schema, the envelope and the events do not change.

## Capabilities

### New Capabilities

- `portable-ini-settings`: addressing, reading and writing single preferences in INI files without a section and in KConfig files.

### Modified Capabilities

None. The lane itself is specified by the open change `add-cross-os-transfer`.

## Impact

- `go-engine/internal/configdoc`: the section-less address and the KConfig reader.
- `go-engine/internal/modules/portable.go`: validation of both target shapes.
- `go-engine/internal/portable/jsonc.go`: the reader of the target's format.
- `go-engine/internal/modules/portable.go`, `internal/portable` and `internal/commands`: the wait for the first start asks the format and no longer LibreOffice alone.
- `modules/apps/krita`: preferences, process names and other copies.
- A desktop client that shows module formats sees one more word, `kconfig`. It needs no change to run a transfer.
