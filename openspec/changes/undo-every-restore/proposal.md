## Why

When the computer stops during a restore, the next command recovers a config
set. It does nothing for the other settings that a restore writes:

- An inline `restore` list and the module entries of an older bundle write all
  their files first and their journal at the end. A stop between two files
  leaves changed files that no record names. The next restore says nothing.
  `revert` says that nothing is left to undo, or undoes an older restore.
- A folder copy that fails halfway stays half-written. `revert` skips it, because
  the journal calls it `failed`.
- An entry without `backup: true` replaces a file and keeps no copy. `revert`
  succeeds and the earlier file is lost, although the safety contract says that
  a backup is always created when a restore overwrites.
- When one target of a run became a link later, or an app made a socket in a restored
  folder, `revert` undoes nothing of that run, and no older run can be undone either.
- The copy of a folder gets its modes through the umask. After a `revert`, a folder that
  a group could write has lost that right, or the `revert` fails.

Config sets have gaps of their own. After a stop, every later restore and revert
fails when one file was edited or replaced by a link, when an app added a file to a
restored folder, when the stop left a temporary file there, or when the undo itself
was stopped halfway through a folder. A stopped `revert` of a finished config set leaves
the same mix, and no later `revert` accepts it. And a `revert` that keeps a desktop
setting because the person changed it can change that setting a moment later, when it
goes on to an older restore.

## What Changes

- Every restore entry copies what it replaces, writes a durable record, and only
  then writes the target. This holds for `copy`, `merge-json`, `merge-ini`,
  `append`, `delete-glob`, `registry-set` and `registry-import`.
- After a stop, the next command that restores or reverts turns the records of the
  stopped run into that run's journal. It says that the restore stopped early and
  names each target that may be unfinished. It writes none of these targets.
  `revert` undoes the stopped run, and a new restore writes the targets again.
- A write that fails is still reported as `failed`, and `revert` now undoes it.
- `revert` keeps a target that became a link or holds something that it cannot copy or
  compare, undoes the rest and closes the run. When no usable copy
  of the content before a change is left, it reports that change as `kept`, says why, and
  undoes the rest, also an older change of the same target.
- Recovery of a config set leaves a target that it does not recognise, names it and
  goes on. The targets that it left get a journal of their own, under the run ID of the
  stopped run, so `revert` undoes them and keeps a copy of what was there.
- A `revert` of a finished config set that was stopped is finished by the next one.
- `revert` gives folders their exact modes.
- `revert` never changes a desktop setting after it reported it as `kept`.
- Endstate removes its own temporary files after a stop, and no others.

## Capabilities

### Modified Capabilities

- `apply-restore-envelope`: records for every restore entry, the report of a
  stopped restore, and the rules for kept targets.
- `config-forward-migration`: recovery hands an edited target to `revert` instead of
  failing.

## Limits

- **A new refusal.** An entry without `backup: true` now fails when its target
  cannot be copied, and changes nothing. Such targets are a file that the person
  cannot read, a file that an open Windows program locks, a folder with a socket or
  pipe in it, and on Windows a folder with a link that Endstate cannot create again.
  With `backup: true` these entries fail today. Only manifests written by hand are
  concerned: no module in the catalog sets `backup` to `false`. On Linux and macOS,
  folders with links now work with both settings.
- **Two kinds of earlier registry values are not brought back by `revert`.** The first is
  a value that somebody changed after a config set was interrupted, when a journal cannot
  hold its earlier state: one of a type that `registry-set` cannot write, such as binary, a
  text value that was stored without its normal ending, or a copy that an older engine
  made. The recovery leaves it, and the warning names it and its copy. The second is a value
  of such a type that an engine before 2.32 replaced. That engine made no copy of the data,
  so `revert` reports the value as `kept`. The `revert` of a finished config set brings
  back a value of any type, and an inline entry refuses such a type before it writes.
- **A `revert` of a finished config set still refuses** an edited file, a file that an
  app added to a restored folder, a link or a socket inside such a folder, and a link in
  the place of a file or folder. Every `revert` then fails, and the older restores wait,
  until the target holds what the restore wrote or its earlier state again. The message
  names the place of the copy that holds the earlier state. For a change inside a folder,
  it names the folder and not the file. A stopped `revert` of such a set can go on after an
  edit or an added file, but not with a link or a socket.
- **A config set with a copy that is missing, has changed or cannot be parsed** is refused as a
  whole. The message names the folder that holds its records. When the person has no backup of
  the copy and moves that folder away, Endstate can no longer undo that set. The next `revert`
  undoes what is left, first the other config sets of the same restore.
- **A registry key that no restore may replace** is left alone. A journal of an engine up to
  2.37.0 can name one, such as `HKCU\Software\Classes`. `revert` changes no registry key for
  that entry, also not what a stopped `revert` of 2.37.0 left beside the target. It reports
  the entry as `kept` with the place of the copy, and undoes the rest.
- **`kept` closes the undo of one restore, and leaves no record.** That restore does not try
  the target again, also when the link or the socket is gone by then. When an older restore
  wrote the same target, its undo can still replace it, after a copy. The message names the
  copy of the earlier content.
- **A copy that changed but is still there** is not recognised, because a journal holds no
  digest of it. The copy can be cut off, edited or emptied, and a folder can have lost some
  of its files. `revert` puts back what the copy holds now, also when an earlier `revert` was
  stopped before the change, and reports `restored from backup`. What the stopped `revert` had
  made of a registry copy before the change is saved first. Only a registry copy that cannot
  be parsed counts as lost. A config set compares its copies and is refused.
- **A preview after a stopped `revert`** can report `kept` for a target whose copy is lost,
  where the live `revert` finishes with the earlier content that the stopped one put beside
  the target.
- **A `revert` that another version left half-done.** This version finishes one of
  2.37.0 for a restore without a config set. For a config set it refuses, because 2.37.0
  left no mark: the target must first hold what the restore wrote or its earlier state
  again, and the message names the copy. In the other direction, 2.37.0 refuses the names
  that this version gives to what it moves aside. It checks them before its recovery, so
  each command of 2.37.0 that restores or reverts fails, until this version or a newer one
  has finished the `revert`.
- **A folder that contains the Endstate state folder** cannot be a target. The entry fails
  before anything is copied, because the copy would be a part of what it copies.
- `revert --dry-run` still refuses while a config set is interrupted.
- Two implementations of undo remain. `design.md` says why.
- The new warning is `restore_stopped_early`. `revert` gets an optional `warnings`
  list for it. `backupCreated` and `backupPath` are now also set without
  `backup: true`.
- Files that a stop left behind before this change have no record. They stay.
- Files that Home Manager replaces have the same gap. They are a change of their
  own, `undo-home-manager-replacements`.

## Follow-ups Outside This Change

- `endstate-gui`: show the `warnings` of `revert`, and mirror the changed contract
  text and the reason `setting_conflict`.
- Three messages about records that this change does not make wrong: a name in the
  form of a record ID that is called foreign, a record of a newer version, and a stray
  file in the work folder of a revert.
- A `revert` flag that gives up an interrupted restore which can never be undone.
- A digest of each copy in the restore journal, so that `revert` notices a copy that was
  changed, cut off or emptied.
- A copy of a registry key that holds a name with a line break cannot be put back. A new
  restore refuses to replace such a key. For a copy of an older engine, `revert` keeps the
  key and names the place of the copy.
