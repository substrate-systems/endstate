## Inventory

What a manifest or bundle can make the engine do. "Filter" is `--restore-filter`, "on
restore" means only with `--enable-restore`. **New** marks what this change adds.

| A setup can ask for | System | Acts | In `plan` | Limited by |
|---|---|---|---|---|
| Package | all | `apply` | yes; `version` and `otherSource` **new** | `--only` |
| Source inventory, mapped to apps | Linux, macOS | `apply` | yes, as apps | `--only` |
| File entry, `delete-glob`, with a module name | all | on restore | **new** | filter |
| `registry-set`, `registry-import` (HKCU only), with a module name | Windows | on restore | **new** | filter |
| The same entries without a module | as above | on restore | **new** | filter **new** |
| Entries of a schema 2 legacy lane | all | on restore | **new**, each entry | filter |
| Config sets (`configCaptures`) | all | on restore | **new** | filter |
| App and desktop `settings` | all | on restore | yes | filter |
| `homeManager` | Linux, macOS | on restore | **new** | filter **new** |
| `verify` | all | only reads, in `verify` and `rebuild` | paths on a network share, in a warning **new** | filter, for paths on a network share **new** |
| `manual.verifyPath` | all | only reads, in `apply` and `verify` | in the row of its app, where `plan` has one | `--only` |
| `includes` | all | only reads, on load | - | bundles refuse them; network shares **new** |
| `manual` address and instructions | all | never; text for the app | no | - |
| Bundled module definitions | all | never; evidence only | - | - |

Config sets and settings take target and writer from the engine's own catalogue. The
targets of a legacy lane come from the manifest, so each of its entries is a row of its
own. `rebuild` acts through `apply`. `restore` never activates `homeManager`, so its list has
no such row. No manifest reaches the `native` command.

## Decisions

### 1. Rows

`restoreEntries` comes from the manifest and the catalogue. The setup itself adds only whether
a source is a folder. A row has:

- `type`: the entry type, `config-set` or `home-manager`;
- `target`, expanded as the restore expands it, and `source` as written;
- `otherTarget`, the place that the entry writes instead when a Flatpak app of its module is
  installed as another package (`~/.config/…` for `~/.var/app/<id>/config/…`); `restore` never
  writes there, so its rows have none;
- `folder` when the source is a folder inside the setup, because everything in it is written
  below the target. This is one look at each source, which follows no link out of the setup and
  leaves out a setup on a network share. `plan` on an archive reads it from the names of the
  entries, because an extraction gives exactly those files and creates no link. On Windows and
  macOS a file can be found under other names, so a source that only the extracted files settle
  counts as a folder;
- `pattern` for `delete-glob`; `key`, `valueName`, `valueType` and `data` for `registry-set`;
- `module`, or `claimedModule` when the setup names one that the catalogue does not confirm;
- `selected`, on commands that take a filter.

`module` confirms the place that is written, never the content. The type `home-manager` says
that an activation runs a program that the configuration builds and replaces the active
configuration. Its `source` is the flake or the file. The files that `settings` declares get
rows of their own, with the target that Home Manager itself uses: it does not read the
`XDG_*` variables of the shell.

App `settings` are not rows of this list. `settings[]` is the second list of what a restore
writes; preferences that the filter leaves out are absent from it.

Package rows always hold `ref` and `version`, because `displayName` is text of the setup. Apps
can share an id, because existing setups have that. Their rows keep the order of the apps, so
each row takes the version of the next app that fits its id, reference and driver.

One app has one reference on one system. A manual app has no reference of another system: it
would be installed under a name that only the other system knows. For other apps on Windows
the fallback stays for older saves, in the order of the system names.

### 2. Standard package sources

| Driver | Standard | Otherwise `otherSource` is |
|---|---|---|
| Nix | a plain attribute name (the engine's pin); `nixpkgs#name`; `github:NixOS/nixpkgs/<rev>#name` at a pin of this or an earlier release, whose `narHash`, if given, agrees | the part before `#` |
| winget | `winget`; `msstore` stays in `source`, and the loader accepts no third one | - |
| Chocolatey | a plain package id, from the sources that this computer has configured | the reference |
| Homebrew | a plain name, `homebrew/core/…`, `homebrew/cask/…` | the tap, or the reference |
| Flatpak | always; the engine passes `flathub` | - |

An unknown form is named, never assumed. That includes another nixpkgs revision, since an
address does not prove which branch holds it. A save records the revision
(`realizer.PortableRef`), so `releaseinputs` keeps the earlier pins. A reference that starts
with `-` fails validation. The value is that of the final reference, after the catalogue
placed the app.

### 3. The pure package check

`--impure` had two uses: `builtins.currentSystem`, and `getFlake` on references that are
not locked. Unfree packages do not need it: the check reads their metadata. The install is
already pure, so a package that needs `--impure` never installed.

The check now runs `nix eval <source>#. --apply <check>` once for each source, with
`nixSystem()`. Tried with Nix 2.35: this is pure, gives one answer for many packages, and
accepts a local flake with uncommitted edits, which `getFlake` refuses. Only the release's
own pin gets the release's `narHash`, never an `ENDSTATE_NIXPKGS_PIN`. It writes no lock
file.

When the check of a source fails, `nix flake metadata` tells whether the source answers. By
the source of Nix 2.35 it fetches the source, reads `flake.nix` and completes the locks, but
evaluates no output. So its success proves that the source answers, whatever its packages do.
Its failure can also mean a faulty `flake.nix`, or an input without a lock that does not
answer; the warning therefore names both causes and quotes Nix. A locked input that does not
answer shows only when a package needs it, as `eval_failed`.

- It does not: its apps fail with the reason `source_unreadable`, and the message names the
  source. A warning holds the cause. The other apps install.
- It does: each of its apps is checked by itself, with the reference that the install uses.
  A package that cannot be evaluated answers `eval_failed` and costs no other app.

A default package (`github:owner/repo` without an attribute) is always checked by itself.
The engine's pin is no exception. Only when Nix itself does not work, by `nix store info`, or
gives no usable answer is the check an error, and the install reports it, as now.

### 4. The word `_manifest`

A module id is lowercase and starts with a letter, so an id or its short form never starts
with `_`. The loader will refuse such an id for schema 1 too, and a test reads the whole
catalogue. The word needs no quotes in sh, cmd or PowerShell.

A filter that names nothing is an error, like an empty `--only`. Both flags also accept their
value after an equals sign. The parser ignores an argument that it does not know, so that form
would otherwise select everything.

### 5. Which entries a filter selects

Only a filter asks for ownership. Without one, lanes, `--only` and result rows keep the
name that the entry gives, and everything runs as before. `restoreModulesAvailable` stays.

The name comes from `fromModule`, else from the folder in `source` (`configs/<module>/`).
With a filter it counts when the catalogue's module has, on this system, an entry with

- the same kind: file write; `delete-glob` with the same pattern; registry key; registry value;
- the same target, not one inside or above it;
- a `source` that stays inside the setup, after links in its parent folders are followed.

Targets are compared after the restore's own expansion, with
`restore.FilesystemTargetIdentity`. Tried: `..`, a variable and the full path are the same;
another home folder is not; letter case follows the file system; the restore refuses a
target through a link, as before. A target that is not absolute after expansion is never the
same. Registry keys compare without case.

An entry that does not count needs `_manifest`. It stays in its lane, so a lane never
becomes empty. The warning `restore_entries_not_selected` gives the number of entries left
out and the modules they name. This concerns older saves whose module changed its targets
since; their registry values without a module name need `_manifest` as well. Without a
catalogue no name counts.

`verify` follows the same filter. It still checks the manifest's own `verify` entries, except
those on a network share (section 8). `--only` does not limit entries without `fromModule`.

### 6. Home Manager

With a filter without `_manifest`, nothing of `homeManager` is prepared, evaluated,
activated or verified, in a preview too. Selected config sets that Home Manager places still
run. An activation removes the files of the active configuration that it does not hold. So with
any filter the engine refuses an activation that holds only config sets when the active
configuration has files that the new one lacks. It mentions `_manifest` only when the setup has
a `homeManager` that the filter left out; otherwise the word would not keep the files. Without a
filter an activation does what it did before.

A client that shows a setup from someone else calls `plan` first, and starts a preview only
with the filter that the person chose: a preview with restore on can fetch and evaluate the
configuration. The word is one switch for `homeManager` and all entries without a module, so a
client offers one choice for them. A person's own save runs without a filter.

### 7. Registry files

Programs differ in where a line, a quoted text and a file end. A check of the source cannot
settle that, because `reg.exe` then reads the source once more in its own way. So the engine
imports only what it read: `registryfile` has one parser, and one writer that gives a new file
from the parsed document.

The written file is UTF-16LE with a byte order mark. A key comes from its parsed names, and a
value from its parsed name and bytes. Text is written as `hex(1):`, so nothing in a value can
look like a key. Only names stay text, because the format has no other form for them. The writer
refuses a name with a line break or a character that some program takes for one.

The parser takes a form when it can be read in one way only. It knows two spellings: the exact
one of `reg.exe`, for the filter of a capture, and a wider one for files that a person wrote.

- **Restore.** It reads the source once, writes the new file into the folder for the copies of
  its run, imports it, and removes it. A preview stops before the write.
- **Copy.** The restore keeps the file that `reg.exe` exported. Before it writes, it reads that
  copy with `legacyRegistryKeyCopy`, the function that `revert` and its preview use. A second
  list of checks could differ from the first.
- **Revert.** It writes the file to import from the copy in the same way, with another key name.
- **Digests.** A stopped `revert` compares exports with exports. They keep text as text, and
  their digests are those of 2.37.0, so this version finishes a `revert` of that one.

A copy that 2.37.0 made reads like any other. One with a name that has a line break counts as
lost: `revert` keeps that key, names the copy, and undoes the rest.

### 8. Network shares

On Windows, opening `\\server\share` contacts the server. An include from a share fails
validation, unless the including manifest lies on that share. `plan` and a preview do not
look up other manifest paths on a share; they answer `network_path_not_checked`.

A path on a share in the manifest's own `verify` entries belongs to no module. So a filter
without `_manifest` leaves it unchecked, with that same reason, and so does `--no-restore`.
`plan` names it in a warning and in `networkPaths`. The share of the manifest itself is no exception. `manual.verifyPath` belongs to an
app: `--only` limits it, and `apply` and `verify` look at it as before.

### 9. Support

`"restoreFilter": { "manifestEntries": "_manifest" }` in `features` stands for this whole
change. It ships last, after `undo-every-restore`. A client that does not find it asks for
an update of the engine.

## What this change expects from `undo-every-restore`

Every target that an entry replaces or deletes gets a copy, also with `backup: false`, and
`revert` returns it, whether or not the entry has a module.

## Risks

- A script that uses a filter and needs entries without a module has to add `_manifest`.
  The warning and the release note say so.
- A manifest that includes a file from a share has to move next to it, or keep a copy.
- An older engine shows a newer engine's pin as `otherSource`. True, and only text.
