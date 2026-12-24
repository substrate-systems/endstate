## Why

A person decides from `plan` and from the preview what a setup may change. Both have to
name everything that the setup can change, and a filter has to limit all of it.

## What Changes

- `plan`, `apply`, `restore` and `rebuild` return `restoreEntries`: one row for each
  thing that the command can write, with what it does, where, and for which module. App
  preferences stay in `settings[]`, the second list.
- `--restore-filter` limits everything that a restore writes. The word `_manifest`
  selects what belongs to no module, the Home Manager configuration included.
- With a filter, an entry counts for a module only when this engine's catalogue gives
  that module the same target on this system.
- Package rows always hold the reference and the requested version, and `otherSource`
  when the package does not come from the standard collection of its driver.
- The Nix package check evaluates purely.
- A manifest cannot include a file from a network share that it does not lie on.
- `--restore-filter=<value>` and `--only=<value>` are accepted. They used to be ignored.
- `plan` lists the network paths that it does not check in `networkPaths`, and reads what a
  source is from the archive when the setup is one.
- An id in `--only` selects exactly the rows that have it. Apps can share an id, and each keeps
  its own version and source in its row. With a filter too, a restore writes only what both select, and
  `_manifest` counts for both.
- `plan` takes `--restore-filter` and selects as `apply` does.
- `capabilities` gives the word in `features.restoreFilter`.

Without a filter and without `--only` a restore writes the same as before, also for older saves,
except for what the list below names.

**Changed on purpose:**

- A command with a filter no longer runs entries without a module, nor entries whose module
  no longer has their target in the catalogue. Add `_manifest` to the filter to keep them.
- `apply` and `rebuild` with `--only` alone no longer run restore entries of no confirmed module,
  nor `homeManager`. They used to. A warning says so. To bring them, add `--restore-filter` with
  the wanted modules and `_manifest`.
- A filter that names nothing is an error. It used to select everything.
- A manifest that includes a file from another network share no longer loads.
- `verify` and `rebuild` with `--no-restore` no longer check the manifest's own `verify` entries
  on a network share. They report them as not checked. With a filter without `_manifest`, or
  with `--only` alone, they leave out every `verify` entry that belongs to no selected module.
- A package reference that starts with `-` fails the load. So does the reference `all` for the
  driver `chocolatey`.
- `--only` fails when an app of the manifest has an empty id, or one with a comma or outer
  whitespace. Without `--only` that manifest still loads.
- An app with `manual` and no package reference for this system is manual in every command. On
  Windows a reference for another system used to go to the package manager. On macOS an app that
  names the driver of another system is manual too, but starts no setup of Nix, and `--prune`
  removes nothing for it. `plan` lists manual apps on Linux and macOS too.
- An app without a reference for Windows, with references for several other systems, gets the
  first by the name of the system. It used to be any of them.
- A `registry-import` file is imported as the engine read it, in an older save too: the engine
  writes a new file with the keys and values that it found, without the comments. The text of a
  UTF-8 file is imported as that text, whatever the code page of the computer is. An entry whose
  file can be read in more than one way now fails before anything is written:
  - A file whose first line is not the header `Windows Registry Editor Version 5.00` or
    `REGEDIT4` is refused.
  - A file with the header `REGEDIT4` is refused when it is not plain ASCII text.
  - A file that is not UTF-16LE is refused when it holds a zero character.
  - A line that is no key, value, comment or blank line is refused, and so is data of a form that
    `reg.exe` does not write.
  - A value before the first key, or below a key that the file removes, is refused.
  - A carriage return without a line feed is refused anywhere but in a text in quotes.
  - A comment or a blank line inside bytes that go on in the next line is refused.
  - A text or a name without a closing quote is refused, and so is one with a backslash before a
    character other than a quote or a backslash, such as `"C:\Tools"` in place of `"C:\\Tools"`.
  - A key with a blank before its hive, with an empty name in its path, or with `/` in place of
    `\` is refused.
  - A key or a value with a line break or a similar character in its name is refused.
  - A key with `/` in its name is refused when the target names that key, because a slash in a
    target separates two names.
  - A key that differs from the target only in a blank at the end of a name is refused.
- A `registry-import` entry fails before it writes, in a preview too, when `revert` could not put
  back the key that it replaces:
  - A name in the key has a line break or a similar character.
  - The key changes while the restore copies it.
- A `registry-import` entry fails when a name in its target, or in a key of its file, has more than
  254 characters, when the last name of the target has more than 214, or when the path of the target,
  with `HKEY_CURRENT_USER`, has more than 255. `reg.exe` does not export a longer key, and `revert`
  gives two longer names beside the target.
- A `registry-import` entry fails when a name in its target is empty or has a blank at an end, or
  when the target is `HKCU\Software` or `HKCU\Software\Classes` as a whole. When an earlier engine
  replaced such a key, `revert` leaves it as it is and names the copy.
- When a `registry-import` entry of a module fails its check, the module's other settings are not
  restored either. The settings of other modules are.
- An archive in which two entries are its manifest, or its metadata, is refused by every command.
  `rebuild` used to take the last of them, and the other commands one with the plain name. The
  other commands now also load an archive whose only manifest is named `/manifest.jsonc`, as
  `rebuild` did.
- On Windows an archive with a name of only dots and spaces, such as `...`, is refused, because
  Windows gives no file that name.
- Output for people shows a replacement character for each control character. JSON is the same
  as before.
- An entry without `backup: true` now fails when the content that it replaces cannot be
  copied. Its row in the result now has `backupCreated` and `backupPath`. Both come from the
  change `undo-every-restore`.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `restore-filter`: the filter limits every write; results list every write.
- `config-forward-migration`: a direct restore checks the files that the save holds.
- `config-capture-provenance`: a save has no check for a settings file that it lacks.
- `config-generation-resolution`: a retired config set stays behind with its reason.
- `multi-driver-package-management`: rows name another package source; the Chocolatey word for
  every package is no reference.
- `platform-backend-selection`: one reference for one app on one system; manual apps.
- `capture-app-subset`: what an id in `--only` selects in a manifest.
- `registry-values`: a `registry-import` file is imported as it was read.
- `apply-restore-envelope`: the result names a registry file that failed its check, and the cause.
- `cli-source-of-truth`: output for people has no control characters.
- `nix-package-backend`: the package check is pure.
- `nix-home-manager-config`: the filter governs the configuration stage.

## Impact

- `go-engine/internal/commands`, `planner`, `realizer/nix`, `releaseinputs`, `modules`,
  `manifest`, `registryfile`, `restore`, `terminal`, and `cmd/endstate`.
- Contracts cli-json, event, gui-integration and restore-safety; `readme.md`.
- endstate-gui reads the new fields. All are additive; the schema stays 1.0.
- `2026-03-10-restore-filter-cli-wiring` is archived. It was built long ago, and still modified
  the requirement that this change replaces.
- `undo-every-restore` copies what a restore replaces. This change relies on it.
