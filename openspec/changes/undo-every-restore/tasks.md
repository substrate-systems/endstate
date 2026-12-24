## 1. Tests first

- [x] 1.1 For every entry type that writes files, record the calls and assert the order: copy synced, folders synced, record and its new folders synced, target written, journal synced, journal registered, folder closed; for the two registry types, the record and its copy before the write
- [x] 1.2 For every entry type that writes files, stop after each step and after each file of a folder, then run a restore, a `revert` and their dry runs; compare targets, messages, history and leftover files; a `rollback` gives the same message
- [x] 1.3 Stop the next command after each step of the finish, twice in a row; run two commands at once; let an older engine register and undo the journal in between
- [x] 1.4 A damaged record, a record of a newer version, an empty folder and a foreign file in `open`; later restores and reverts still run
- [x] 1.5 A write that fails halfway through a folder, a merge and a `delete-glob`, then `revert`
- [x] 1.6 A target and a parent folder that became a link, and a folder with a socket, with two entries for one target and with a stopped `revert`; a folder that holds links
- [x] 1.7 An interrupted config set whose undo was stopped after the first removal, after all removals and after the first file came back; the same with an edited file, a file that an app added, an edited registry value, a link, and its own temporary file; then a new restore, a `revert`, a preview, and a stop after each step; a `revert` of a finished set that was stopped after each step
- [x] 1.8 The store after a stop holds only names that the previous release knows; a journal that was registered after a stop, read by that release

## 2. Records

- [x] 2.1 Always copy and sync the target; copy links as links; refuse what cannot be copied, with its path
- [x] 2.2 Write the record before the write and the mark after it, for files, folders, deletions and the registry
- [x] 2.3 Build, sync and register the journal from the records, on every way out of the command
- [x] 2.4 Do the same for a stopped run under its own identity, and say it, also in dry runs
- [x] 2.5 Set damaged records aside and leave records of a newer version

## 3. Revert and recovery

- [x] 3.1 Keep a target that `revert` cannot copy or compare, and close the run
- [x] 3.2 Give each target that the recovery of a config set does not recognise a record, close the set, and change the tests that expect a refusal or a set-aside
- [x] 3.3 Keep a kept desktop setting through the whole `revert`
- [x] 3.4 Temporary file names with the run or transaction ID, their removal, and a preview that ignores them
- [x] 3.5 Correct the messages that say that an edited file, or a target that became a link, blocks the recovery
- [x] 3.6 Mark the start of a `revert` of a finished set, and let the next one finish it
- [x] 3.7 Exact folder modes in copies and in what `revert` puts back
- [x] 3.8 One registry copy that a config set and a journal can read; name a value that a journal cannot hold
- [x] 3.9 Copy a registry value of any type before a `revert` replaces it, one name for each run and entry beside a target, and a stopped `registry-import` revert that goes on after a change; run its tests on Windows, Linux and macOS
- [x] 3.10 Name a target whose copy is missing or, in the registry, cannot be parsed, also in the preview and for a config set, name a copy that cannot be read, and leave what a stopped `revert` moved aside when it cannot be copied; run its tests on Windows, Linux and macOS
- [x] 3.11 Read each copy again when a stopped `revert` goes on, and leave a target that a failed or skipped write did not change; run its tests on Windows, Linux and macOS
- [x] 3.12 Put back a key directly below the hive, finish an exchange by the names in its record, leave a key that no restore may replace and the keys beside it alone, remove the file of a stopped import, save a key beside the target before it goes, name one that stays, and compare each byte of a value; run its tests on Windows, Linux and macOS
- [x] 3.13 Compare each copy of a registry key with the names and the bytes that Windows holds before anything is written or deleted, leave a single value alone when its text does not give back each byte, and name a text that an older copy has only in part; run its tests on Windows

## 4. Contract and proof

- [x] 4.1 Update `cli-json-contract.md`, `event-contract.md`, `restore-safety-contract.md`, `config-portability-contract.md` and `gui-integration-contract.md`
- [x] 4.2 On clean Linux systems, kill a release build of this engine between two files of an inline list and of an older bundle, then run `revert`, and again with a new restore first
