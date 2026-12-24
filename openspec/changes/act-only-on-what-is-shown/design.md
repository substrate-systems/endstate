## Inventory

What a manifest or bundle can make the engine do. "Filter" is `--restore-filter`, "on
restore" means only with `--enable-restore`. **New** marks what this change adds.

| A setup can ask for | System | Acts | In `plan` | Limited by |
|---|---|---|---|---|
| Package | all | `apply` | yes; `version` and `otherSource` **new** | `--only` |
| Source inventory, mapped to apps | Linux, macOS | `apply` | yes, as apps | `--only` |
| File entry, `delete-glob`, with a module name | all | on restore | **new** | filter and `--only` |
| `registry-set`, `registry-import` (HKCU only), with a module name | Windows | on restore | **new** | filter and `--only` |
| The same entries without a module | as above | on restore | **new** | filter and `--only` **new** |
| Entries of a schema 2 legacy lane | all | on restore | **new**, each entry | filter and `--only` |
| Config sets (`configCaptures`) | all | on restore | **new** | filter and `--only` |
| App and desktop `settings` | all | on restore | yes | filter and `--only` |
| `homeManager` | Linux, macOS | on restore | **new** | filter and `--only` **new** |
| `verify` | all | only reads, in `verify` and `rebuild` | paths on a network share, in a warning **new** | filter and `--only`, with its module or as the own part **new** |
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
- `sourceLeadsTo`, the place outside the setup that a link inside it leads to. The engine
  reads the links one by one and stops at one whose text names a network share;
- `folder` when the source is a folder inside the setup, because everything in it is written
  below the target. This is one look at each source, which follows no link out of the setup and
  leaves out a setup on a network share. For an archive it comes from the names of the
  entries, because an extraction gives exactly those files and creates no link. On Windows and
  macOS a file can be found under other names, so a source that only the extracted files settle
  counts as a folder;
- `pattern` for `delete-glob`; `key`, `valueName`, `valueType` and `data` for `registry-set`;
- `module`, or `claimedModule` when the setup names one that the catalogue does not confirm;
- `selected`, on `apply`, `restore` and `rebuild`, and in `plan` with `--only` or a filter.

`plan --target` answers for another computer and looks at nothing on this one, so it has neither
this list nor `networkPaths`.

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
value after an equals sign, as every option with a value does. The parser used to ignore that
form, and the run then selected everything.

### 5. Which entries a filter selects

Only a filter or `--only` asks for ownership. Without both, every entry runs as before, and
lanes keep the name that the entry gives. `restoreModulesAvailable` stays.

The name comes from `fromModule`, else from the folder in `source` (`configs/<module>/`).
With one of the two options it counts when the catalogue's module has, on this system, an entry with

- the same kind: file write; `delete-glob` with the same pattern; registry key; registry value;
- the same target, not one inside or above it;
- a `source` that stays inside the setup, after its links are followed, the source itself
  included.

Targets are compared after the restore's own expansion, with
`restore.FilesystemTargetIdentity`. Tried: `..`, a variable and the full path are the same;
another home folder is not; letter case follows the file system; the restore refuses a
target through a link, as before. A target that is not absolute after expansion is never the
same. Registry keys compare without case.

An entry that does not count needs `_manifest`. It stays in its lane, so a lane never
becomes empty. The warning `restore_entries_not_selected` gives the number of entries left
out and the modules they name, and says what a person can do without the command line.
Registry values of older saves without a module name need `_manifest`. Without a
catalogue no name counts.

**Older saves.** A save has the targets that its module had then. When a module gets
narrower, an entry of an older save would belong to no module, and a filter would leave it
out. So `catalog/former-targets.json` lists every target of a released module that the
module does not have now, by module, system, kind and target, with the last release that
had it. The rule for ownership stays the same and reads this list too: same kind, same
target, never one inside or above it, never a pattern.

- A target that another module has now belongs to that one, and a filter with either name
  selects it.
- An exception with a reason marks a target whose restore does harm on the computer that
  gets it. The entry belongs to no module, and the warning gives the reason. Without a
  filter it runs, as every entry does.
- An exception can name a registry key below a target that the module still has, if the
  module's `secrets` withhold it. Only this key stays behind then. The restore step takes it
  out of the `.reg` text that it writes anew anyway. `plan` and each run read the saved file
  first, and the warning of the module names the key when the file has it, or when the file
  cannot be looked at. The result of the entry says it too, where there is one.
- On Linux and macOS the entries of `platforms.<os>` replace those of the save. An entry
  with a former target of that system stays beside them.

`endstate-former-targets` writes the list from the tags of the releases. It keeps what it
found in `go-engine/testdata/released-targets.json`, and a test makes both files again from
that record, so it needs no tags. Whoever changes a target sees the test fail and gets the
command. A list in each module was the other choice: it needs a change of the schema, and
the person who removes a target would have to know to add it there.

A config set that its module no longer has is listed there too. A restore skips a saved set of
that name with the reason `config_set_missing` and says why.

**Checks of an older save.** The files that a save holds depend on the source computer and on
the module of that time. The checks of today's module are for the files of today. So a
direct restore, and the capture before it, pass over the check for a file that the save does
not hold. The digests of the payload still find a file that was lost later. To mark each
check as optional was the other choice: it changes the fingerprint of every generation, and
the next module would need the mark again.

What a setup from someone else gains: it can name a module and write a place that a released
version of this module already allowed. It gains no place beyond those. The row names the
module and the place, and the source rule holds. The catalogue refuses a former target that
is a home folder, a folder or a registry key that many apps share, or one that holds such a
place, both when the list is written and when it is read.

`verify` follows the filter and `--only`. An entry of `verify` belongs to each module of the
catalogue that has the same check, and comes with it. An entry that no module has is of the
setup's own part, and so is one on a network share (section 8).

`--only` limits entries too, by the module that the catalogue confirms. A run with both options
writes only what both select. Everything else is the setup's own part: entries of no confirmed
module, and all of `homeManager`. No ID stands for it, so a run with `--only` leaves it out and
says so, unless the filter contains `_manifest`: the word then counts for both. A client that
shows apps, settings and the setup's own part as three choices can so say exactly what the
person chose, and "the setup's own files are in this run" has one answer. An entry that only
claims a module does not follow it, because the claim proves nothing about where it writes. An empty
`--only` stays an error with the word too: a client that lost its list must not run anything.

`plan` takes the filter, because only then can it say what a run with the same options writes.
`plan --target` refuses it: the rule above compares targets on the computer that restores.

### 6. Home Manager

With a filter without `_manifest`, nothing of `homeManager` is prepared, evaluated,
activated or verified, in a preview too. Selected config sets that Home Manager places still
run. An activation removes the files of the active configuration that it does not hold. So with
any filter, and with `--only`, the engine refuses an activation that holds only config sets when
the active configuration has files that the new one lacks. It mentions `_manifest` only when the
setup has a `homeManager` that the options left out; otherwise the word would not keep the files.
Without both options an activation does what it did before.

`homeManager.secrets` alone activate nothing: their files come with a configuration of
`homeManager`, or with a config set that Home Manager places. Without either, the rows would
name files that do not come. So there are none, and a warning says it. Whether the rows are
there depends on the setup alone, never on the filter, so a client can still compare lists.

A client that shows a setup from someone else calls `plan` first, and starts a preview only
with the filter that the person chose. A preview evaluates no Nix code that the setup brings: a
`flake` or a `config` can fetch from any address and read any file, and a person starts a preview
to decide whether to trust the setup. So the row says that the configuration would be activated
and was not checked, and one warning repeats it. The configuration that the engine renders from
`settings` uses only its own pinned inputs, so a preview still evaluates that. For this, a name
below `settings.programs` can be an option path and nothing else. The word is one switch for `homeManager` and all entries without a module, so a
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
validation, unless the including manifest lies on that share. `plan` and a preview do not look
up other manifest paths on a share; they answer `network_path_not_checked`. `plan --target`
looks up no path, so a manual app has its ordinary row there.

One function (`safepath.LeadsToShare`) answers for every path. It takes the path as written,
gives it the form in which the system opens it, and follows the links by their text. So `..`,
an absolute path, a stream name and a link are no separate cases for a caller. On Windows it
takes the text from the data of the link, which is the same for every kind of link. A text that
is no drive and no relative path counts as another computer.

A path on a share in the manifest's own `verify` entries belongs to no module. So it comes and
goes with the setup's own part, and `--no-restore` leaves it unchecked with that same reason.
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

- A former target can be a folder where the module of today has only single files, because
  that is what the older save holds. A restore of an older save is as wide as it was.
- A script that uses a filter and needs entries without a module has to add `_manifest`.
  The warning and the release note say so.
- A manifest that includes a file from a share has to move next to it, or keep a copy.
- An older engine shows a newer engine's pin as `otherSource`. True, and only text.

## Later

**A hash of the saved files.** `manifest.hash` covers the text of the setup file and its
includes. A saved file beside it can change between the plan that a person saw and the run,
and the hash stays the same. `manifest.filesHash` would close that: a SHA-256 over the
relative path and the content of each file inside the setup that the manifest names. `plan`
sends it, and `apply` takes the expected value and stops when it differs, as it does for the
text. It costs one more read of each saved file per command.

Two conditions. The run has to hash the copy that it then restores from, or a file can still
change in between. And a source outside the setup stays out of the hash: `sourceLeadsTo` and
the row already say that it is not part of the setup. Not built here, because no client needs
it yet.
