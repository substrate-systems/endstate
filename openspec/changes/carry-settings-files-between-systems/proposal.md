# Carry settings files between systems

## Why

A person who moves from Windows to Linux keeps the apps and loses most of their
settings. Between two systems, only the single preferences of 16 modules cross.
Every whole file stays behind, also a file that both systems read in the same
way, such as the snippets of VS Code or the brushes of Krita.

A save on Linux holds few settings files at all. Most modules describe only
where an app keeps its files on Windows. So there is nothing to bring back.

## What changes

- A file or folder in `capture.files` gets one new field, `across`. It names the
  place of the same file on Linux.
- A file crosses only when it is proven that the app reads it at that place. A file
  without the field stays, as today, and is named.
- For VS Code, VSCodium and Cursor, the whole `settings.json` crosses. The single
  preferences of the module run only for a save that does not have this file.
- A file that names a place of the old computer comes unchanged, and a warning
  names it. Between two computers with Linux this counts only for what the new one lacks.
- `plan`, the preview and `apply` get `staying[]`, the list of what stays, with the reason.
  `plan --target` gets the value `partly`.
- What stays gives the outcome `partial` only when the person can still bring it. A file
  that stays by decision does not lower the outcome any more.
- Later in this change, Endstate on Linux saves and restores the files that have the
  field. Then a file crosses in both directions, and it comes to another Linux computer
  by the same steps as a file from Windows. `restore` looks at no app, so it leaves these
  files to `apply`.

The change ships in this order:

1. From Windows to Linux: Krita, Joplin, Kdenlive, Shotcut, VS Code, VSCodium, Cursor
   and bat.
2. The other modules with a proof. `modules.md` plans 51 modules, with the reason for
   each module that has files on Windows and an app on Linux.
3. The save on Linux, and the way back.

## What does not change

- What a save may hold, the backup before each write, the undo, and the switch
  that turns restore on.
- One file has one writer.
- `config_not_carried` keeps its meaning: nothing of this module comes. Only its effect on
  the outcome changes.
- Nothing is written that the preview did not show.
- A save on Linux holds no settings file that the catalogue names no place on Linux for. The
  answer of the save names the apps of which it has no settings or only a part for this reason,
  and so does each command that plans, applies or restores the save. The list can lack an app that
  the catalogue does not know. The answer of the save also names the apps with settings that no
  copy known to Endstate reads. The save lists all these apps in the new field
  `missingSettings`, so each of those commands names them again. More files for Linux alone
  are a later change.

## What a person has to do

A save of 2.35.0 to 2.38.1 can hold the whole folder of an app. Such a folder does
not cross. Its app is named, with the advice to make a new save on the old computer, when
the old folder has a file at a declared place.
Of the planned modules, `catalog/former-targets.json` gives this for Emacs and Krita up
to 2.38.1, and for Godot and Sublime Text up to 2.36.0.

After the restore of themes or syntaxes for bat, the person runs `bat cache --build`, as
after every new theme. The documentation says so.

## Impact

- Affected specs: `cross-os-transfer`, which the open change
  `add-cross-os-transfer` adds. This change replaces its rule that every whole
  file stays behind.
- Affected code: `go-engine/internal/modules`, `internal/portable`,
  `internal/bundle`, `internal/commands`, and the modules.
- The module schema gets one optional field, `across`. The format of a save stays as it is.
- An older engine opens a new save. Between two systems it carries single preferences only,
  as today. On Linux it runs the entries of a save from Linux as its own. For most of these
  modules it does look for the copy of the app that is there. It does not look whether the app
  runs or has to start first, and it does not follow a moved `XDG_CONFIG_HOME`.
- A script that reads the outcome gets `complete` where it got `partial`, when only files
  without a place on this system stay.
- Contracts: `docs/contracts/cli-json-contract.md`,
  `capture-artifact-contract.md` and `gui-integration-contract.md`, with the
  same change in endstate-gui.
