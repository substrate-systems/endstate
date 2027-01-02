# Restore Safety & Per-App Config Selection Contract

**Status:** Draft
**Version:** 1.0
**Last Updated:** 2026-12-24

## Purpose

This document defines the safety contract for configuration restore operations. It governs how the GUI presents restore choices, handles conflicts with existing files, and ensures reversibility.

This contract exists because config restore is the one area where Endstate can cause real damage to a working machine.

---

## Core Safety Rule

**A run changes no existing setting unless the person turned restore on, and it backs up every target that it changes.**

`apply` and `restore` run no restore entry without `--enable-restore`. `rebuild` asks for `--confirm` and restores unless `--no-restore` is given. No command writes to a target that is no place on this computer: one in which a variable stays, such as `%NAME%`, one with a variable that has no value, such as `$NAME`, one with the separators of Windows on Linux or macOS, or one that is no full path after every variable has its value. It judges the target as the setup has it, never the value of a variable or the name of the home folder. Text between two `%` is a variable when it is a whole part of the path, or when a variable can have this name. So a percent-encoded name, such as `caf%C3%A9`, holds none. Its item has the status `failed`. A target that differs from the saved setup is backed up and then changed, and `revert` brings the earlier state back. A target that has the saved state already stays as it is.

**Variables in a path.** A target or source of a restore entry can have `$NAME` and `${NAME}`, on Windows `%NAME%` too, and `~` at its start for the home folder. A capture, `export` and `manual.verifyPath` read the variables of a path in the same way. The engine reads the path once and puts the value of each variable in as it is: a `$` or a `%` in a value, such as in the name of a home folder, is a part of the name. A `$NAME` without a value gives nothing, and a `%NAME%` without a value stays. There is no sign that keeps the `$` of a `$NAME` as text. A path that a restore recorded is a path already, so `revert` replaces nothing in it.

---

## Engine Contract

### Compatibility Resolution Precedes Mutation

For every captured config set, the engine resolves compatibility before any target write as exactly one of:

| Resolution | Meaning |
|------------|---------|
| `direct` | Source and selected target use the same config generation |
| `migrate` | The pinned current catalog provides one explicit forward migration path |
| `incompatible` | The target is known but no supported direction/path exists |
| `unknown` | Required source, catalog, version, generation, or target knowledge is absent or ambiguous |
| `legacy_unverified` | Schema-v1 payload has no trustworthy generation provenance |

Application versions are evidence used to select config generations; they are not themselves compatibility. Schema-v2 modules may contain independently evolving config sets, so one application can restore `preferences/g2` while `presets/g1` is skipped.

Same-generation transfer is direct. Different generations require one explicit, uniquely resolvable forward migration path in the same config set. Generation `order` proves direction but never creates an edge; a lower-order target is an unsupported downgrade. No path, ambiguous path, changed/unaccepted source fingerprint, or missing current-catalog knowledge remains incompatible/unknown rather than guessed.

A restore never chooses the newest of several side-by-side targets. It auto-selects only one viable target, one unique exact-version target, or the one that belongs to the only installed version of the app. When a save holds several versions, only the newest of them goes into a target of another version, after a backup, and the answer names the others. Without a mapping, settings go only into the folder of the same version, or into that of the installed version. When the installed version is not known, settings of another version go into the newest folder only if no other free folder could take them. If several could, the reason is `ambiguous_target_instance`. When the installed version has no folder yet, they wait for its first start with the reason `first_start_needed`. The whole files of LibreOffice wait in the same way until its settings file has the sign of a first start, because that start would replace some of them. They also wait when the engine cannot read that file. What the setup itself writes there without a module does not wait, and gets the warning `restored_before_first_start`. A target of the installed or a newer version that gets nothing is named, with the option that fills it, because it can hold settings that are newer than the save (see *Explicit Target Mapping* in the CLI JSON contract). Otherwise it reports `ambiguous_target_instance` until the caller supplies `--restore-target <captureId>=<targetInstanceId>`. Module-level `--restore-filter` applies first. The word `_manifest` in the filter selects what belongs to no module: the manifest's own `homeManager` configuration, and restore entries that the engine's catalogue does not confirm for the module that they name, or that name none. A filter without the word leaves them out (see *Which restore entries a filter selects* in the CLI JSON contract). Invalid mapping syntax, duplicate capture mappings, and unknown/non-targetable capture IDs return `INVALID_RESTORE_TARGET` with engine-authored message and remediation before installation or config mutation; a mapped target absent/incompatible after final post-install detection skips only that set.

Source provenance comes from the bundle and remains immutable. Target discovery, current generation definitions, and migration edges come only from the trusted catalog snapshot pinned for the run. Bundle-supplied module snapshots are inspectable but never executable or authoritative.

Every result preserves a portable, non-secret `sourceInstance` and a non-null `targetCandidates[]` containing portable target identity and version evidence. Host-local target roots and locators remain internal engine data. The engine authors `label`, `message`, nullable `remediation`, and all technical detail; GUI consumers render those values verbatim and never reconstruct them from application versions, candidates, module rules, or bundle data. The one exception is the summary line for rows that need no decision, defined in `gui-integration-contract.md`, "Locked Default Labels".

Stable per-set reasons include compatibility causes plus `restore_filtered`, `restore_not_enabled`, `target_detection_failed`, `staging_validation_failed`, `backup_failed`, `journal_intent_failed`, `commit_failed`, `target_validation_failed`, `journal_completion_failed`, `settings_strategy_unavailable`, `home_manager_import_required`, `home_files_would_be_removed`, `desktop_change_refused`, `setting_conflict`, `linked_app_protected`, `app_running`, `process_observation_failed`, and `already_up_to_date`. A missing reason or remediation is serialized as `null`.

Preflight rejects selected config sets whose concrete target paths are equal or overlap by parent/child containment, and rejects multiple captured sets competing for one target instance/config set. Neither colliding set mutates its target.

The same check covers flat modules and restore entries that name no module. Such an entry never stops a
module. When it meets a place of a module that the run restores, only the entry is held back: at the
same place, in it or around it, also when the entry or the module only deletes files. The run restores
the module, writes nothing of the entry, and gives the warning `restore_entry_beside_module`. The item of the entry
is `failed` with the reason `target_collision`, and the warning has the same `target`. The entry
stays in the setup. `--restore-filter _manifest` restores it, with every other entry that names no module;
that can write over the settings of a module. What the run refuses to restore of a module, such as a file
that is too large or missing, holds back no entry. Two modules that meet stop each other as before, and so do
two entries that name no module.

On Windows no restore writes into an app from a link, because the engine trusts what it checked. A target
is left out when it is the folder `%LOCALAPPDATA%\Programs\Endstate Apps`, an entry in the start menu that
Endstate made for one of these apps, or `links.json` in the state folder, and also when it is in one of them
or around it. When `links.json` cannot be read, no restore writes into the programs of the start menu. The
config set is `skipped`, and an entry that names no module is `failed`, both with the reason
`linked_app_protected`. A warning names the target of the entry. The app itself installs. This holds before the first such app too. A dry run compares a target on a network share by its text and asks no server.
The run itself compares the identity of the folders that are there, not the text. So another spelling of such a
place is left out too: a device path, a share of this computer, a short name or another letter case. A path into
a Linux of WSL that leads back to a drive counts as the place on the drive: each folder with a name of one letter
can be a drive, such as `c` in `\\wsl.localhost\Ubuntu\mnt\c`. A folder above the drives, such as `/mnt` or the
root of that Linux, counts as every drive. Other places in WSL stay open. A target of which Windows does not
tell where it is counts as one of these places, and so does a server without the name of a share, such as
`\\localhost`.

The engine joins flat Home Manager placements and direct targets in that same
collision check. It compares lexical paths and resolved ancestor aliases before
any settings writer runs. Home Manager placements form one atomic owner;
independent direct sets and committed package work retain their own outcomes.
An inactive import request makes no activation claim.

The declared writer controls target validation. Home Manager reapply permits
its existing symlink leaves without treating their referents as placement
targets. Direct mutation retains its stricter symlink checks. Compatibility
`direct` does not authorize changing a `home-manager` writer into direct copying.

Host-path validation canonicalizes fixed operating-system root aliases before walking path components. In particular, macOS `/var` is validated and compared through its standard `/private/var` identity; links below that canonical root remain rejected.

On Linux and macOS, a link that is a proper ancestor of the user's home directory, such as `/home` linking to `/var/home` on image-based desktops, is the user's own layout. The home directory is the lexical `$HOME` that `os.UserHomeDir` returns, never a resolved path. Portable settings, capture, restore, verify, undo and the state directory accept the ancestor link. The home directory itself and every link below it remain rejected. Windows rejects every reparse point.

### Existing Targets

With restore turned on, a selected entry brings its target to the saved state, also when the target exists already:

| Target | What the engine does | `status` |
|--------|----------------------|----------|
| Does not exist | Writes it | `restored` |
| Exists with the saved content | Writes nothing and makes no backup | `skipped_up_to_date` |
| A file for which its module has a rule in `secrets.withoutLogin`, and a save made from it now would hold the saved content. It differs only in what the rule leaves out of a save, such as a password | Writes nothing and makes no backup, so the file keeps its login | `skipped_up_to_date` |
| Exists with other content | Copies it to `state/backups/<runID>/`, then writes it | `restored`, with `targetExistedBefore`, `backupCreated` and `backupPath` |

`copy` replaces the content of a file. In a folder it writes the files that the setup has and leaves the others there. A merge or an append changes the existing file and keeps the rest of it. No entry can ask for another rule, and no mode overwrites without a backup. A person who wants to keep the file of this computer leaves the settings out with `--restore-filter` or `--only`, or takes the run back with `revert`.

**Ordinary files only.** An entry of the type `copy`, `append`, `merge-json` or `merge-ini` whose target is a folder where a file has to be, a pipe, a device or a socket is `failed`, also in a preview, and nothing is read from it or written to it. An entry of the type `copy` for a folder is `failed` when its target is in that folder. A manifest that `includes` names, and each file of an unpacked save, has to be an ordinary file too.

**No name of a stream.** A target that is spelled as a stream, such as `settings.json::$DATA`, is refused on every system, because it is another spelling of a file that no comparison of targets sees. On Windows this counts for each `:` behind a name. The entry is `failed`, a config set gets the reason `staging_validation_failed`, and nothing is written.

**The rights of a file (Linux and macOS).** These are the rights that `chmod` sets; an access list of a file does not come back with them. A file that is there never allows other people more after a restore than before. After `append`, `merge-json` and `merge-ini` it has the rights that it had. After `copy` other people have only the rights that both the file and the saved one give them, and the owner also keeps the rights that they had. A new file has the rights of the saved one after `copy`, and `0644` after the other three. Config sets keep the rights of an existing file.

**A byte order mark.** Some editors of Windows begin a file in UTF-8 with this mark. `merge-json`, `merge-ini` and `append` read the file behind it. When the file of this computer has the mark, it keeps it, and the mark of the saved file is never added to a file that exists.

**`merge-ini`** changes only the keys that the setup has:

- A line of this computer goes only as a line of the old value of such a key. Each other line keeps its bytes, its place in the order and its section; only the line end of the last line can change. The encoding stays. A key whose value is already the one of the setup keeps its lines.
- The value of a key is what stands beside it, and the lines below that are further in than the key when nothing stands beside it or when at least one of them has no name before `=`. An address and an option such as `--name=1` count as lines without a name here. A value is replaced whole, with the comments and the empty lines between its lines.
- A key that repeats in its section is one list: the lines of the setup replace all lines of that key, in the order of the setup. Names that differ only in case are two keys, because some apps tell them apart.
- A line that is no key is added to its section, unless the file of this computer has it there already. New lines stand at the end of their section, and new sections at the end of the file.
- One line `name: value` without `=`, or with an address as its value, in either file, says that `:` separates the keys of both files, as `=` does. A line `name:value` without the space and without `=` is a line that is no key.
- When this computer has no such file, the file of the setup comes as it is. A file of the setup that has only comments and section names changes nothing in a file that exists.

A merge is never refused when the two files are identical, when this computer has no such file or an empty one, or when the file of the setup can be read as text and has only comments and section names, without a lone carriage return as named below. Otherwise the entry is `failed` and writes nothing when one of the files:

- cannot be read as text, for example because it has zero bytes;
- has a lone carriage return inside a line, or in a comment before a name or a section;
- has a value that starts with `"`, has an odd number of these marks, and does not end with one or has nothing else, such as `text="` or `size="5`, also when no line below belongs to it;
- has a value that starts with `<<<`, so a file with a text between `<<<TAG` and `TAG` is refused for every change;
- has a line that ends with `\`, and right below it a line of text that is no key, is no section and does not belong to the same value. An option and an address count as no key here;
- has a section name, or another line that starts with `[` and has no `=`, that is further in than a line above it in its section, such as the command `[ -f file ]`. A comment is no such line above.

It is also `failed` when:

- only one of the files is in UTF-16, or one is UTF-8 throughout, with letters outside ASCII, and the other is not UTF-8 throughout;
- a value of this computer would be replaced or go, a line below its first one can have a name before `=`, or before a `:` that stands before it, with or without a space, and the setup does not set the same setting. It does only when it has a line, in its value for the key or as a key of the section, with the same names separated in the same way: the text before `=`, before the first `:`, before the first `:` with a space behind it, and before the last `:` when none has a space. So `x=1`, `x: 1` and `x:1` are three settings here, and `editor: vim` and `editor:size: 10` are two. At the start of a line, a drive letter as in `C:\folder`, and the scheme and the port of an address as in `https://host:80/folder`, are no names before `:`. A comment, an option, a time such as `12:30`, a host with a port, a folder in quotation marks, and an address with `=` or after other text count too;
- `:` separates the keys, and a line `name: other=value` would go, or would be replaced by a line with other text before `=` or without `=`, or the other way round; an address after `:` is no such line;
- the result, read again, would not have the values of the setup and all other values of this computer.

Every refusal of a `merge-ini` step has the same text. It says that this step left the file as it is and wrote nothing, and it names the next step: without its file on this computer, the app gets the file of the setup as it is. It names no cause, because the lines that cannot be told apart can have more than one. The preview gives the same status and the same text as the run, for the same two files. A refusal that was not necessary costs the settings in this file: the file stays as it was, none of them is carried, and the person sets them in the app or takes that step. A merge that should have been refused can cost a setting of the person that nobody notices, so a doubtful file is refused.

The merge knows no other way to continue a value, such as a quotation with `'` or one that starts later in the value. It reads the lines below as if there were no quotation, and the rules above hold for them. A line `name:value` of this computer stays beside a line `name: value` of the setup, and an app that allows a name only once can refuse such a file. An address with `=` that is no part of a value, such as `https://one.example/feed?id=1`, is a setting with the name `https://one.example/feed?id`: several of them are one list, and the lines of the setup replace it.

A config set has the same text, with the name of the file before it. None of its files is written then.

### Value-level `registry-set`

A `registry-set` action (Windows OS-settings tier) targets exactly one named value under an HKCU key and follows the same rule. It:

1. Records the prior value — its `REG_*` type and data, or the fact that it was
   absent — to `state/backups/<runID>/` **before** any write. This backup is
   mandatory and unconditional (it is not gated on a `backup: true` flag).
   When the prior value cannot be read, `registry-set` records no backup and
   writes nothing; the item is `failed` in a live run and in a preview alike.
   The same holds when the prior value has a type outside the supported set, or
   when its text does not give back each byte of it, such as a text with more
   bytes after its first zero.
2. Skips the write only when the named value already equals the desired
   type+data (idempotency); in that case no backup is written because nothing
   changes.
3. Otherwise creates the key if missing and writes the desired value.

Reversibility is guaranteed by construction: `revert` restores the exact prior
value, or **deletes** the value when it was absent before the write. The scope
is HKCU-only and Windows-only; non-HKCU targets and unsupported value types are
rejected before any registry access. `registry-set` performs no uninstall,
debloat, service, or scheduled-task changes — it is a reversible single-value
write.

### `registry-import`: imported as it was read

The engine reads a `registry-import` file once and checks that each key in it lies inside the
declared target. It then writes a new file from what it read and imports that one, never the
source. Comments are left out. Text is written as bytes, so each program that reads the new file
finds the same keys and values.

A file that can be read in more than one way fails, in a preview too, before anything is written.
The engine takes:

- UTF-16 little endian with a byte order mark, or UTF-8 without a zero character;
- the header `Windows Registry Editor Version 5.00`, or `REGEDIT4` in a plain ASCII file;
- keys, values, comments and blank lines, also entries that remove a key or a value inside the
  target;
- names of keys and values without a line break or a similar character;
- text in quotes with any character in it. A quote and a backslash in it have a backslash before
  them. A return and a line feed in it stand for one line feed, because Windows exports a line feed
  that way. In a file whose own lines end with a line feed only, it stands for itself.

The target names one key below `HKEY_CURRENT_USER`, directly below it too. The hive is `HKCU` or
`HKEY_CURRENT_USER` in any case, and directly after it there is a backslash: a target with a slash or
a colon there fails. Later in the path a slash separates two names as a backslash does, and
backslashes at the end do not count. A target fails when one of its names is empty or has a blank at
an end. `HKCU\Software` and `HKCU\Software\Classes` fail as a whole, because Windows keeps `Classes` as
a hive of its own. A target also fails when a name in its path has more than 254 characters, its last
name more than 214, or its path, with `HKEY_CURRENT_USER`, more than 255, also when there is no key
yet: `reg.exe` exports no name of more than 254 and no path of more than 295, and `revert` gives two
longer names beside the key. A file fails when a name in one of its keys has more than 254 characters.

The restore keeps the export of the key that it replaces. Before it writes, it takes the steps of
`revert` with that copy, up to the state that the copy gives back, which must be the state that the
key has now. If a step fails, the entry fails, and nothing is written. This happens when a key or a
value has a line break or a similar character in its name, and when the key changes during
the copy. A preview decides in the same way, with a temporary copy that it removes.

`reg.exe` can leave a key or a value out of a copy and still say that it succeeded, for example a key
below the target whose name has 255 characters. So after each export, a restore, its preview and
`revert` compare the copy with the names of all keys and values that Windows lists below the key. When
one is missing, or when Windows does not list them all, the copy does not count: a restore writes
nothing, and `revert` deletes no key that only this copy would hold. The message names what is missing.
`reg.exe` can also write other data than Windows holds: it ends a text at the first zero in it.
Endstate compares the bytes of each value and corrects the copy. A text or a list that has no zero at its
end gets one, which Windows also adds when a program writes such a text.
Endstate up to 2.37.0 kept such a cut text in its copies. A `revert` puts that copy back, names the text in
`reason`, and has all of it in its own copy of the key. When this `revert` stops on the way, the next one
does not name it.
A `revert` that stops at a name says to revert again, and when that does not help, to rename or delete that
key or value. The dry
run of `revert` does not make this comparison, so it can show an entry that the `revert` then refuses.

`revert` exchanges the key by two renames beside it. When Windows refuses a step, `revert` fails
and names the key, the copy and the two ways to go on. When Windows refuses to rename the replaced
key back, the message says to rename that key instead, or only to revert again when there is a key
at the target again. A key is the earlier one, or one that is saved already, only when each value
has the same type and bytes. `revert` deletes a key beside the target only after it read the key,
and after it saved what no other place has. Once the earlier key is back, a key beside it that
`revert` cannot read, save or delete stops nothing: the entry is undone, and the result names that
key. When the copy is lost and a stopped `revert` left the whole earlier key beside the target, that
key stays, and the result names it. The target then counts as undone only when it has every byte of
that key.

A journal of an earlier engine can have a target that a restore refuses now. `revert` then changes
no registry key for that entry, also none that a stopped `revert` left beside the target. It
reports the entry as `kept`, names the place of the copy and the keys that are there, and says when
there is none at the target.

### Restore Result Per Entry

Each restore entry emits a result with:

| Field | Type | Description |
|-------|------|-------------|
| `source` | string | Source of the entry. For an archive it is the path as the setup has it, for a manifest file the path on this computer. A file of a saved set has the path below the `payloadRoot` of the set, or that root when a migration made the file |
| `target` | string | Target path on system |
| `status` | string | `restored`, `skipped_up_to_date`, `skipped_missing_source`, or `failed`. `cli-json-contract.md` defines each meaning under "Restore item status meanings". |
| `reason` | string | Optional. `target_collision` for a `failed` entry that names no module and met a place that another part of the setup writes, `linked_app_protected` for one that would change an app from a link. In a dry run only: `network_path_not_checked` when the source leads to a network share or the target names one, where a dry run does not look |
| `targetExistedBefore` | boolean | Whether target existed before restore |
| `backupCreated` | boolean | Whether a backup was created |
| `backupPath` | string or null | Backup location if created |

### CLI Flags

- `--enable-restore` — required to activate restore (existing, unchanged)
- `--restore-target <captureId>=<targetInstanceId>` — repeatable explicit target selection for side-by-side generation-aware captures
- No flag exists to overwrite without a backup. Backup is always created when overwriting, also for an entry without `backup: true`. When the target cannot be copied, the entry is `failed` and its target is unchanged. This includes a folder that contains the folder where Endstate keeps its state.

### Generation-Aware Staging and Config-Set Transactions

Before host mutation, the engine verifies the payload manifest, copies one config set to fresh staging, applies only allowlisted forward migration operations inside staging, validates every migration edge, and validates the final target generation. Captured bytes are read-only. The initial operation allowlist is `file-copy`, `file-move`, `file-delete`, `json-set`, `json-delete`, `json-move`, `ini-set`, `ini-delete`, and `ini-move`; validation is limited to `file-exists`, `json-parse`, `json-path-exists`, `ini-parse`, and `ini-key-exists`. Unsupported formats are reported; modules and bundles cannot run shell, PowerShell, batch, executables, dynamic plugins, generic regex replacements, or host-absolute migration writes.

After staging succeeds, each config set commits transactionally:

1. Create all required backups.
2. Atomically persist a `pending` journal intent with concrete actions and backup locations.
3. Commit the resolved restore actions.
4. Validate the committed target generation.
5. Atomically mark the intent `committed`.

Staging validation uses `staging_validation_failed`; backup failure uses `backup_failed`; a desktop backend that refuses a change, whether when targets are detected or when the set is prepared, is no backup failure, because nothing was written to any target, and the set reports `skipped` with `desktop_change_refused`, or `target_detection_failed` when the desktop could not be read, and the refusal as its cause; intent persistence failure occurs before mutation and uses `journal_intent_failed`. Commit, final target validation, or completion-record failure uses `commit_failed`, `target_validation_failed`, or `journal_completion_failed` respectively and triggers immediate rollback of that config set after mutation. A verified rollback allows safe non-overlapping sets to continue. Incomplete rollback stops all later config-set mutation. Before any future restore-capable mutation, pending intents are recovered idempotently; unrecoverable state fails the new run with `recovery_required` before new writes.

If a generation requires its application closed, a running app produces `app_running`; the engine never stops or kills it.

### Config-Set Terminal Status

Envelope status is independent from compatibility resolution and is exactly one of:

| Status | Contract meaning |
|--------|------------------|
| `planned` | Dry-run only: selected set passed compatibility, integrity, preflight, staging, and validation |
| `restored` | Live transaction reached and validated desired state and durably recorded completion |
| `skipped` | No mutation was attempted because non-execution was intentional or safely required, including filtering/consent, unknown/incompatible resolution, absent/incompatible mapped target, `app_running`, or already-up-to-date state |
| `failed` | Selected set failed before any target mutation, so rollback was unnecessary |
| `rolled_back` | Mutation began, failed, and rollback durably restored and verified complete pre-run state |
| `rollback_failed` | Mutation began and complete restoration could not be proven; later config-set mutation is blocked |

For failure statuses, `reason` retains the primary integrity, staging, backup, journal, commit, or validation failure. Rollback outcome is represented by `status`, not by replacing that cause.

When restore-capable input contains config payloads, command data includes `configResolutions[]`, `configResolutionSummary`, and `restoreItems[]`; every result's `targetCandidates[]`, `migrationPath[]`, and `resolvedTargets[]` is also present. These arrays serialize as `[]`, never `null`, when empty. Config-free input omits the config fields, unless a restore entry of `apply` or `rebuild` failed. Rebuild's canonical config fields are top-level command data; its nested apply result may mirror them.

---

## GUI Default Flow

### Per-App Restore Toggle

The default flow presents one toggle per app:

```
┌─────────────────────────────────────┐
│ Restore Settings                    │
├─────────────────────────────────────┤
│                                     │
│ ○ Claude Desktop                    │
│   3 config files · 2 already exist  │
│                                     │
│ ● Lightroom Classic                 │
│   26 config paths · 0 already exist │
│                                     │
│ ● VSCodium                          │
│   3 config files · 1 already exists │
│                                     │
│ ● Windsurf                          │
│   3 config files · 1 already exists │
│                                     │
└─────────────────────────────────────┘
```

**Rules for default flow:**

1. Toggle is OFF by default for all apps (unchanged)
2. Each app shows: number of config paths, how many targets already exist
3. When toggled ON with existing targets: brief inline note that these are backed up and replaced, and that Advanced has the choice
4. The engine backs up and changes every selected target that differs (see *Existing Targets*). It has no mode that leaves an existing target alone
5. No jargon, no file paths, no technical detail

For generation-aware payloads, the engine may expose multiple config sets or side-by-side target choices beneath one app. The GUI renders those engine-provided rows, labels, messages, remediation, technical details, and mappings verbatim; it does not inspect module rules, compare app versions, select generations, infer compatibility, or author replacement copy. The one exception is the summary line for rows that need no decision, defined in `gui-integration-contract.md`, "Locked Default Labels".

Engine-authored default compatibility labels are locked:

- `direct` → **Compatible**, or **Other version** when the target is of another version than the settings
- the reason `other_version_chosen`, `only_another_folder_fits` or `first_start_needed` → **Not restored**
- `migrate` → **Will be upgraded**
- `unknown` or `legacy_unverified` → **Compatibility unknown**
- `incompatible` → **Not supported**

### Default Restore Behavior

When user enables restore for an app without entering advanced mode:

- Files that don't exist on the machine → restored
- Files that already have the saved content → unchanged
- Files that exist with other content → backed up, then changed
- Result screen shows what was restored, what was already up to date, and where the backups are

`revert` brings the earlier state back.

---

## GUI Advanced Flow (Per-App)

### Entry Point

Each app with restore entries shows an "Advanced" button or expand control. This is progressive disclosure — never required, never prominent.

### Per-Path Selection

```
┌─────────────────────────────────────────────────┐
│ Lightroom Classic — Restore Details             │
├─────────────────────────────────────────────────┤
│                                                 │
│ ☐ Select all                                    │
│                                                 │
│ NEW — safe to restore                           │
│ ☑ Develop Presets                               │
│ ☑ Export Presets                                 │
│ ☑ Filter Presets                                │
│ ☑ Filename Templates                            │
│ ☑ Import Presets                                │
│ ☑ Keyword Sets                                  │
│ ...                                             │
│                                                 │
│ EXISTS — will overwrite (backup created)        │
│ ☐ Preferences ⚠                                │
│   Current: 33.5 KB · Bundle: 31.2 KB           │
│ ☐ CameraRaw Defaults ⚠                         │
│   Current: 1.1 KB · Bundle: 0.9 KB             │
│                                                 │
│ MISSING FROM BUNDLE                             │
│   Color Profiles (not captured)                 │
│   Watermarks (not captured)                     │
│                                                 │
│ [Cancel]  [Restore Selected]                    │
└─────────────────────────────────────────────────┘
```

**Rules for advanced flow:**

1. Paths are grouped by safety:
   - **NEW** (target doesn't exist) — checked by default, green indicator
   - **EXISTS** (target exists) — unchecked by default, yellow indicator with ⚠
   - **MISSING FROM BUNDLE** (source not in bundle) — shown as informational, not selectable
2. Existing files are NEVER checked by default in advanced mode
3. User must explicitly check each existing file they want to overwrite
4. When an existing file is checked, backup is always created (non-negotiable)
5. File sizes shown for existing targets to help user decide
6. No file paths shown unless Advanced Mode (global setting) is enabled

### Advanced Mode (Global) Integration

When the user has global Advanced Mode enabled:
- Show full file paths for source and target
- Show last-modified dates
- Show config format (JSON, XML, INI, etc.)

When global Advanced Mode is disabled:
- Show friendly names only (derived from module displayName and path component)
- No paths, no technical detail

---

## Result Screen

### After Restore

```
┌─────────────────────────────────────────────────┐
│ Restore Complete                                │
├─────────────────────────────────────────────────┤
│                                                 │
│ Lightroom Classic                               │
│   ✔ 12 settings restored                       │
│   — 2 already up to date                        │
│   — 12 not in bundle                            │
│                                                 │
│ VSCodium                                        │
│   ✔ 2 settings restored                        │
│   ✔ 1 overwritten (backup created)             │
│                                                 │
│ Backups stored at:                              │
│ state/backups/20260221-143052/                  │
│                                                 │
│ [Close]  [Revert All Restores]                  │
└─────────────────────────────────────────────────┘
```

**Rules:**

1. Show per-app summary, not per-file (unless Advanced Mode)
2. Distinguish between "restored" (new), "overwritten" (existed, backup created), and "skipped"
3. Backup location always visible
4. One-click revert prominently available
5. Never show raw file paths in default mode

### Revert

Revert uses the journal-based revert system (see config-portability-contract.md). Generation-aware journals record concrete target actions and generation lineage; revert restores concrete pre-run state and never tries to reverse the migration graph. Before revert replaces or deletes a target, it copies the target as it is then into `state/backups/<revert-run>/`, so a revert never overwrites without a backup (INV-RESTORE-SAFETY-2); the CLI reports that folder as `backupLocation`. The GUI surfaces the engine-provided outcome prominently.

Revert button available from:
- Result screen (immediately after restore)
- Profile context menu: "Revert last restore"
- App settings/history (future)

---

## Invariants

### INV-RESTORE-SAFETY-1: No Silent Overwrites

Existing files are never overwritten unless the person turned restore on: with `--enable-restore` on `apply` and `restore`, with `--confirm` on `rebuild`, or with the choice in the app that sets one of them. The result names each target that was changed and its backup.

Violation of this invariant is a critical bug.

### INV-RESTORE-SAFETY-2: Backup Before Overwrite

When an existing file is overwritten, a backup is always created. There is no mode that overwrites without backup.

### INV-RESTORE-SAFETY-3: Revert Always Available

After any non-dry-run restore, the revert action is immediately available. If journal creation fails, the restore itself must fail.

### INV-RESTORE-SAFETY-4: Default is Backup and Replace

With restore turned on, a selected target that exists and differs from the saved setup is backed up and then changed, without a further question. This is the engine default for every strategy, `registry-set` included. A target that has the saved state already is not written and gets no backup.

### INV-RESTORE-SAFETY-5: Advanced Never Required

All core restore functionality works without entering advanced mode. Advanced mode reveals detail and control — it never unlocks behavior that should be default.

### INV-RESTORE-SAFETY-6: No Mutation Before Resolution and Integrity

Every selected generation-aware config set has a final resolution, verified payload, collision-free concrete targets, and validated staging output before its first target mutation. Unknown/incompatible sets are skipped without undoing successful application installation or blocking safe independent sets.

### INV-RESTORE-SAFETY-7: Config-Set Atomicity and Recovery

All backups and a durable pending intent precede target mutation. A partially committed set is rolled back immediately; `rollback_failed` blocks later set mutation. Pending intents are recovered before any later restore-capable mutation.

### INV-RESTORE-SAFETY-8: No Hidden Target or Migration Choice

No declaration order, lexically newest path, highest app version, implicit generation order edge, bundle snapshot, or GUI heuristic may choose a target or migration. Ambiguity remains explicit until the engine can resolve it uniquely or the caller supplies a valid target mapping.

---

## Module Integration

### How Modules Feed the GUI

For schema-v1 lanes, existing module-derived restore metadata may populate the per-app advanced view. For schema-v2 lanes, the GUI consumes engine preflight/envelope data only:

1. Engine `configResolutions[]` → compatibility, portable source instance, non-null target candidates, generations, reasons, presentation, and migration path
2. Engine `restoreItems[]`/preflight → concrete path actions and conflict state
3. Engine target candidates → side-by-side choices keyed by target instance ID
4. GUI renders the supplied data and passes user selections back through documented CLI flags

The GUI never loads a capture-time module snapshot as rules and never recomputes a generation, migration path, target evidence, technical detail, or presentation copy.

Every explicit schema-v1 module lane uses `configSetId: "legacy"` and the deterministic, domain-separated capture ID returned by `bundle.LegacyCaptureID(moduleId)`. Anonymous inline restore actions without a module-lane association remain ordinary restore items; they do not receive fabricated config-resolution rows, instances, versions, or generations.

### Module Display Names

Config paths shown to users derive from:
- Module `displayName` for the app name
- Last path component of `target` for the config name (e.g., "Preferences", "Develop Presets")
- No raw paths in default mode

---

## Terminology

| Term | Meaning |
|------|---------|
| Restore | Copy config from bundle to system |
| Skip | Target has the saved state already, or the person left it out |
| Overwrite | Target exists, backup created, then replaced |
| Revert | Undo last restore using journal backups |
| New | Target doesn't exist, safe to restore |
| Exists | Target already on system, backed up before it is changed |

---

## What This Contract Does NOT Cover

- Capture flow (separate concern)
- The copies that Endstate keeps of the saves of a computer. They hold what a person can set up again, and no backup of a target. `saves undo` changes which of them counts, and nothing on the computer (see [cli-json-contract.md](cli-json-contract.md#command-saves))
- Export/bundle creation (see config-portability-contract.md)
- Module curation and discovery (engine concern)
- Selective capture (future: capture only specific paths)

---

## Stability Rule

Any change that alters:
- What a restore does with an existing target
- Overwrite confirmation requirements
- Backup guarantees
- Revert availability

**must update this document in the same commit.**

---

## References

- [Config Portability Contract](config-portability-contract.md) — restore journaling and revert semantics
- [UX Guardrails](../../endstate-gui/docs/ux-guardrails.md) — forbidden behaviors (no silent restore)
- [UX Principles](../../endstate-gui/docs/ux-principles.md) — progressive disclosure, safety defaults
- [UX Engine Contract](../../endstate-gui/docs/ux-engine-contract.md) — GUI ↔ engine alignment
