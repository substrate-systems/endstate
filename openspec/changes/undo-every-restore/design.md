## Context

A config set writes an intent before it changes a target, and always keeps a copy.
Inline entries and the module entries of an older bundle write one journal after
the last entry, and keep a copy only with `backup: true`. This change gives them a
record before each write. It adds no automatic undo: a later command must not
guess whether a file is still what the restore wrote, or already the person's work.

## Sequence For One Entry

An entry that is up to date, has no source or is refused gets no copy and no
record. For the others:

1. **Copy** what is there to `state/backups/<run>/`. Sync each file, then its
   folders, up to the first folder that existed before. Today the bytes of a file
   are synced, but not its folder entry. A file that does not exist needs no copy.
   Folders in the copy get their exact modes, whatever the umask is.
   `registry-set` always saves one, because its journal entry needs a saved value
   or a saved "did not exist".
2. **Record.** Write `state/config-restore/open/<restore run>/<number>.json`. Sync
   the file and its folder. For the first record, also sync `open` and the folder
   that holds it, so that the new names are on the disk before the first write. On
   Windows, a record gets its name with `MoveFileEx` and `MOVEFILE_WRITE_THROUGH`, which
   returns after the move is on the disk, so its folder gets no sync after that. This
   holds for the journal and its registration too. A record holds its format version,
   the identity and start of the run, the place of the journal in the run's order, and
   the journal entry as `revert` needs it. It never changes.
3. **Write** the target.
4. **Mark.** After a successful write, create the empty file `<number>.done`. It is
   not synced. If it is lost, the next command names a target that was finished.

If 1 or 2 fails, the entry is `failed` and its target is unchanged. If 3 fails, for
example on a full disk halfway through a folder, the command reports `failed` as
today, and there is no mark. `delete-glob` does this for each file it deletes.

`open` is beside the store (`v1`), not in it, because the store check of an older
engine refuses an unknown folder there.

## Finish

The running command does this after its last entry, also when it ends with an
error. After a stop, the next command does it.

1. **Journal.** Build it from the records, in their order. Every record is an entry
   with action `restored`, so that `revert` undoes it. A failed write keeps its
   error text beside that. Entries without a record are added as today. Write the
   file, sync it, rename it, and sync `logs`.
2. **Register** it under the identity in the records, not that of the command.
3. **Close.** Rename the folder to `<restore run>.done`, then delete it. The restore is
   finished by then, so a close that fails is no error. When the rename fails, the records
   are deleted in place, so that the next command does not take the run for a stopped one.

The journal comes from the records, not from the results. So no record can be
removed whose write the journal does not have.

## The Next Command

This is the next `apply`, `restore`, `rebuild`, `rollback` or `revert` that takes
the lock of the restore store. It first recovers config sets, as today. Then it
looks at each folder in `open`, the oldest first. Each folder becomes one journal:

| It finds | It does | It says |
|----------|---------|---------|
| `<restore run>.done` | Deletes the folder | Nothing |
| No record | Deletes the folder. Nothing was written | Nothing |
| Records, journal not registered | Finish 1 and 2, and 3 when it ends | The restore stopped early, and which targets have no mark |
| Records, journal registered under any run | Only 3. It never writes a registered journal | The same, unless the journal is undone already |
| A damaged record | Finishes the run with the other records, if there are any, and moves the damaged one to `state/config-restore/damaged/` | Also the new path, and that the target of that record is not known |
| Records of a newer version | Leaves the folder as it is | A newer Endstate wrote them and can undo them. The other way out is to move the folder away |

- **It writes no target.** What it finds never stops the command. Only a journal that
  cannot be written does, for example on a full disk: the command fails with the
  cause, and the records stay for the next one.
- **A crash in here** changes nothing in the table: each step looks at what is on
  the disk, so the next command goes on from there, any number of times. Step 3
  comes last, so a command that dies early leaves the message to the next one.
- **An older engine** that runs between 1 and 2 takes the journal for a restore of
  its own, and registers and undoes it under another run. That is why "registered"
  asks for the path of the journal and not for the run.
- **Two commands at once** are excluded by the lock. A running restore holds it
  from its first record to its close, and a preview waits for it.
- **A preview** reads the records, says the same and writes nothing.
  `revert --dry-run` lists the stopped run as a live `revert` would undo it. It
  cannot remove the temporary files of the stop, so it ignores them. While a config set
  is interrupted, `revert --dry-run` refuses with `recovery_required`, as today.

The message is the warning `restore_stopped_early`, one for each run. It gives the
next step that is true for the command. The stopped run is the newest run only
until something else is restored. After a new restore, the first `revert` undoes
the new restore and gives the unfinished state back. The second one gives the
state from before the stopped run.

## Targets That Revert Cannot Copy Or Compare

Today the check before a revert refuses some targets
(`scanDurableLegacyFilesystemStatePath`), so nothing of the run is undone and it
stays the newest run for good. These are a target, or a folder above it, that
became a link, and a folder in which an app made a socket, a pipe or, on Windows, a
link or junction. Now `revert` reports each entry of such a target as `kept`, with the
reason and the path of the copy, undoes the other targets and closes the run. A
`revert` that was stopped decides the same way. A file that cannot be read or is in
use still stops the revert, because the person can correct that and run it again.

`kept` closes the undo of that restore, also when the socket was only there because its app
was open. The item names the copy in `backupUsed`, so the person can still put the content
back by hand. It leaves no record. When an older restore wrote the same target and the
link or socket is gone, the next `revert` replaces the target, after a copy. A record that
prevents this would need a rule for its end, and the copy already keeps what is replaced.

**A target whose earlier content is lost** is `kept` too, without `backupUsed`. Its copy is
missing, the copy of a registry value or key cannot be parsed, the target of a
`registry-import` is no key that Windows lets `revert` put back, or the engine that replaced
the target made none. The reason names the place of the copy. No later try can bring that
content back, so an error would only block the older runs. This concerns the content before
one entry: an older entry of the same target still brings its own content back. A
stopped `revert` that already has the whole earlier content beside the target still
finishes, also where a preview says `kept`. A copy that is there and cannot be read is an
error that names the target and the copy, because the person can correct that. A journal
holds no digest of its copies, so any other change of a copy goes unnoticed. A config set is refused as a whole: it changes back completely or not at all.

**A link inside a folder on Linux and macOS** is no such case. The copy holds the
link itself, `revert` puts it back, and the comparison counts its text. A restore
never writes through it. On Windows, creating a link needs a right that most
accounts do not have, and a junction or a cloud placeholder is no link that
Endstate can create. There a restore entry fails before its write and names the
link, and a `revert` keeps a folder in which a link was made later. An older engine refuses to undo a run whose copy holds a link.

## A Revert That Was Stopped

A `revert` of a journal moves the target aside, puts the earlier content in its place and
then removes what it moved aside. The name beside the target comes from the run, the
number of the entry and the entry itself. Up to 2.37.0 it came from the entry alone, so
two runs that created the same file had one name, and the leftover of one stopped the
other. A record keeps the names that it has, so a half-done `revert` of 2.37.0 can be
finished. The other direction does not work: 2.37.0 refuses the new names, and it checks
them before its recovery, so its restores fail too. The way out is to run this version or a
newer one.

The next `revert` needs no proof of who made a change since. It copies what it finds
aside, copies what is at the target, and puts the earlier content back. This holds for
files, folders and registry keys. After the swap it compares what it moved aside with the
copy, because an app that has the file or key open goes on writing to it there. When the
app made a socket there, Endstate cannot copy the folder. The folder then stays, the
result names it, and the `revert` finishes.

This holds for a restore without a config set. A target that became a link, or that holds a
socket, is `kept`, as the section before says. "Config Sets" has the rule for a config set.

A registry key is exchanged by two renames beside it, so a stop never leaves a part of it.
Windows renames a key inside one parent, and the hive itself can be that parent, so
`HKCU\Environment` needs no rule of its own. A record of 2.37.0 keeps its names, so the next
`revert` can finish the exchange.

A new restore refuses a key whose exchange cannot work, before it writes. A journal of an
earlier engine can still name such a key. `revert` then leaves the registry as it is, also
the keys that a stopped `revert` put beside the target: Endstate cannot tell which key such a
name stands for in Windows, or which of the keys is the last one with some content. The reason
says only what is known without that: where the copy was put, and which of the keys in the
record are there. It does not say that a key can be deleted, or that content is lost or back.

One comparison says whether two keys have the same content: each value must have the same type and
bytes. The digest in the record of a stopped `revert` leaves out lines of a text that look like a
comment or are empty, and blanks at the ends of a line. A later release must still read it, so it
stays as it is, and it decides only when the copy is lost or when a stopped exchange is finished.
Then the `revert` compares again with the copy, and exchanges the key once more if they differ.
Without the copy, a whole stage has the lines that the digest leaves out. So the target is back only
when it equals that stage. If it does not, the entry is `kept`, and the stage stays and is named.

`reg.exe` exports a line feed of a text as a return and a line feed, and each other character as it
is. The engine reads this pair as the line feed that it stands for. A stage of an earlier release can
have another line break, or no text, so the `revert` imports it again from the copy.

`reg.exe` leaves out what it cannot write and says that it succeeded. A list of its limits would never
be known to be complete, so the engine trusts no export by itself. One function exports a key for the
restore, the preview and the `revert`, and then looks in the export for the name of each key and value
that Windows lists. It also compares the type and the bytes of each value, and writes those that Windows
holds where they differ, because `reg.exe` ends a text at its first zero. This is not the parser of a restore, because a `revert` also saves a key whose copy
that parser refuses. It reads the export once and goes over the data of each value, so a line of a text
is never a name, and the time follows the size of the copy. A list with one name twice is refused,
because Windows cuts a name off at a zero character and the copy can lack one of the two. The limits of names stay for the target, which a preview on any
system can check, and for the keys that the engine names itself.

When Windows refuses to rename the replaced key back, a move of the copy would not help, because
the next `revert` first finishes the exchange. So that message asks the person to rename the key.
When an app made the target again meanwhile, its name is taken, so the message says only to revert
again, and the next `revert` finishes the exchange.

The target needs no key beside it, but what such a key has can be the last of its kind: an app
can write to it, and the copy can be edited or go away after a stop. So one function deletes
these keys. It reads the key first, and saves what it has, unless that is the earlier key that
is back or the replaced key that was just saved. A key that it cannot read, save or delete
stays, the result names it, and the undo goes on. When the copy is lost, the whole earlier key
that a stopped `revert` made stays too, and the result names it. While a replaced key that
cannot be read, saved or deleted is in the way of an exchange that is still needed, `revert`
fails and names it. When the target is away and the stage cannot be read, the replaced key gets
its name back before `revert` fails, so the target is never missing for good.

A registry value is copied with its stored type and bytes. The journal can only put back
the types that `registry-set` writes, but a copy must hold every type.

## Config Sets

Recovery still undoes an interrupted set. A target that holds neither its earlier
state nor a state of the restore stops it today, and with it every later restore and
revert. Such a target can be the person's edit, a file that an app added, or the
half-done undo of a recovery that was itself stopped. Endstate cannot tell them
apart, so it treats them like the entries above:

1. Recovery leaves the target as it is and undoes the rest of the set.
2. It writes a record for each target that it left, in a folder of `open` with the ID
   of the config set. The identity is that of the stopped run, the place is that of the
   set, and the copy is the one that the set made. For a registry value, that one file has
   the fields that a config set reads and the ones that a journal reads.
3. It closes the set as rolled back.
4. The next step turns the folder into a journal of its own, as in the table, because the
   run can have a registered one already. Its file is `logs/restore-journal-<run>.json`,
   or that name with `_collision_` and a number when the first one is taken.

So the command names the target as unfinished, a new restore writes it again, and
`revert` puts the earlier state back and keeps a copy of what was there. As for an
inline entry, folders that the restore created above the target stay. A stop after 2
repeats it with the same records.

This holds for files, folders and registry values, and for a target from the section
before. The journal cannot hold an earlier registry value of a type that
`registry-set` does not know, such as binary, nor a copy that an older engine made. A
journal with such a copy would make `revert` delete the value. That value stays as it is
and gets no record, and the command names it and its copy.

**Which rule wins in a set that also holds a desktop setting:** this one. An edited
file no longer sets the whole set aside. Only a target that cannot be undone for
another reason does, as today.

Two refusals stay. A target that cannot be read or written stops the command, because
the person can correct that. An explicit `revert` of a finished set refuses an
edited file, and a link in the place of a file or folder.

**A stopped `revert` of a finished set** leaves a folder that looks edited. So `revert`
first writes a synced mark, `state/config-restore/reverting/<ID of the set>`. When the
next `revert` finds the mark, it copies a target that it does not recognise and replaces
it. It removes the mark after the set is closed, or when only desktop settings are left.
An older engine does not know the mark and refuses such a set, as it does today. A set
whose `revert` an older engine left half-done has no mark, so it is refused here too.

**Desktop settings keep their rule.** Endstate sets one in a single step, so a third
value is always somebody's choice. It is reported as `kept` and gets no record. When
`revert` goes on to an older run with the same setting, that run reports it as `kept`
too, undoes its other targets and is closed. `pending` would be wrong, because no
newer change is left to wait for.

## Temporary Files

A temporary file beside a target gets the ID of its run or transaction in its name:
`.endstate-write-<ID>-*` and `.endstate-transaction-<ID>-*`. The next command removes
regular files with that ID, for a stopped run in the folders of its targets without a
mark, and for a config set before it compares the targets. A preview ignores them.
Files with the random names of older versions stay: nothing proves whose they are.

## Why Two Undo Implementations Remain

- Journals on people's computers must still be undone, so that code stays anyway.
- Config sets cannot import a whole registry key, and shipped modules do that.
- `revert` refuses an edited file of a config set. For a journal it replaces the
  file and keeps a copy. A move to config sets would change that for every module
  without them.

## Risks

- **Time and space.** Each entry adds synced writes, and entries without
  `backup: true` add a copy.
- **The order of the syncs cannot be seen by killing the process.** Tests record the
  calls and compare their order.
- **Known limits without the copy.** A `revert` that was stopped just before Windows imports leaves
  the file for the import in its work folder. When the copy is lost too, that file can be the last
  one with the earlier content, but the next `revert` does not use it. And when Windows
  refuses to export the target, the `revert` cannot see that the earlier key is back, and reports
  the entry as `kept`.
- **Known limit of a refused query.** When Windows does not even say whether the replaced key is
  there, each `revert` fails until it does, and a move of the copy does not help.
- **An older engine** does not see the records of a stopped run. It can undo the run
  once a newer engine has registered the journal. It cannot restore or revert while a
  `revert` of this version is half-done.
