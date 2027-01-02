Each slice ships alone, with its engine part and its app part. The app part of a task is in the repository of the desktop app. Each has a test for every scenario that it covers on Windows, Linux and macOS. The commit that adds a command or field also updates `readme.md`, `docs/contracts/` and the advertised features, and the app repository mirrors the contracts.

## 1. Two tests (no product code)

- [ ] 1.1 OneDrive in a Windows 11 virtual machine with a test account. List a cloud-only, a downloaded and an always kept file without opening them. Record the attributes, the reparse tag, whether the list downloads anything, and what `safepath.AtomicCopyFile` does.
- [ ] 1.2 Pulled disk. A small program copies invented files in the order of decision 4 to FAT32 and exFAT. Remove a virtual disk during the file, during the entry and before the name. Then pull out one real stick by hand. Record each cut-off file, its name, and whether an earlier list changed. The virtual disks are done with 2.7f; the real stick is open.
- [ ] 1.3 Record both results in `design.md`, decision 11, with the change that they cause.

## 2. Slice 1: the old computer (large)

- [ ] 2.1 Engine: `files places` with the name, connection, free space and file system of each disk. Test an external hard disk that Windows calls "fixed", an NTFS disk on a Mac, a full disk, two disks and none. Test a disk with an earlier copy beside an emptier one.
- [ ] 2.2 Engine: `files scan` with the usual folders and each place in decision 7. Test 500,000 files with a fixed memory limit, and that no cloud-only file is opened.
- [x] 2.3 Engine: add the file date, progress, stop, SHA-256 and the name-surrogate check to the copy function. Test that its present callers still refuse each link.
- [ ] 2.4 Engine: `files copy` with the space check, safe names, the marks and the check past the memory of the system. Test a disk that returns other bytes, and a stop at each step. Test a stick of 128 GB that was pulled after 60 of 78 GB, and a replaced file for which the room is missing.
- [x] 2.5 Engine: one list for each run (decision 4), and one reader for all lists that both computers use. Test everything and then only Pictures, a wrong clock, and `Notes.txt` in one run and `notes.txt` in the next. Test a list cut at each byte of its last entry, a damaged entry in the middle, and a file without an entry. Test that no earlier list changes by one byte.
- [x] 2.6 Engine: the ID of each run and the choice of the folder (decision 3). Test a second run, and two computers with the same name. Test a copied state folder when the other computer wrote in between, and when it did not. Test a state folder from a backup, and a disk that is pulled out in the first run.
- [x] 2.7 Engine: remove the temporary files of earlier runs of this computer. Test that a temporary file with an unknown ID and each finished file stay. The lock of the state folder (`lockStateDir`) stops a second run in parallel, so no run takes the temporary files of a live one for leftovers.
- [x] 2.7a Engine: a pulled disk keeps what was said. Test with a disk that keeps contents and names in a folder apart and drops what was not flushed, cut at every step of copy, check, restore and undo, and again after `complete`.
- [x] 2.7b Engine: `complete` speaks for every run. Test a damaged and a missing list, a stopped run, and a place that a later run leaves out, on both computers.
- [x] 2.7c Engine: the check is `not_run` when nobody can say that the bytes came from the disk. All lists together have one limit, and `files places` reads the first and the last line only.
- [x] 2.7d Engine: `complete` means that everything that was ever chosen, and that the engine cannot name as missing, was read back in this run and is equal. Test with one table: each way in which a place or a file can be away, on the computer and on the disk, times copy, restore and undo, times a run over all places, `--only` and `--add`.
- [x] 2.7e Engine: read and compare every file also where nobody can say that the bytes came from the disk. On Linux, believe a check after the disk was connected again.
- [x] 2.7f Run the job `pulled-disks` of `cross-os-transfer.yml` once by hand (`docs/testing/pulled-disks.md`). Write in `design.md` whether Windows takes a flush of a folder on exFAT and FAT32, and which flush brings a new name to the disk.
- [x] 2.7h Engine: a restore and an undo flush each name, folder and content that they bring or move before they say `complete`. Cut the disk of the new computer in the job `pulled-disks` too, on each file system that has hard links or runs under Windows.
- [x] 2.7i Engine: an error of a flush is never hidden. Let each flush of a copy, a restore and an undo fail once, also after a run that stopped, and look at the result.
- [x] 2.7j Engine: a usual place whose path leads out of the home folder, and that is not there, is `place_missing` in the first run too.
- [x] 2.7k Engine: an undo on FAT32 and exFAT under Windows takes the files back, although a move gives them a new identity there.
- [x] 2.7l Engine: an undo that did not end names its restore and the command that goes on, and says `disk_not_flushed` also when the person stopped it. Test with two restores, and with the home folder on a volume of its own.
- [x] 2.7m Engine: after `disk_not_flushed`, the answer of a copy, a restore and an undo says what to do before the next run. Test it with each flush that fails.
- [x] 2.7n Engine: mark a missing place outside the home folder with `away` in `files scan`, give each disk an `id` and the answer of a copy the `diskId`, and tell the start of the computer in `computerStart`.
- [x] 2.7p Engine: `--disk-id` for `files copy` and `files restore`, compared at the start and right before the first write. Test the right ID, another one, a disk without one, no option, and a disk that is swapped while the run looks at the disks and the files.
- [x] 2.7q Engine: on Linux, an empty usual folder whose drive is known and not mounted, or that lies out of the home folder and on no drive, counts as away. `files places --quick` leaves out the count of the leftovers.
- [x] 2.7r Engine: `files copy` takes a named internal disk and a second volume on the disk of the system. `files places` says `system`, `withSystem`, `problem` and `notOpen`. Test the rules of each system with invented answers.
- [x] 2.7s App: offer internal disks after the external ones, with the sentences for them and for a disk that Windows left in use.
- [ ] 2.7t On real computers: `withSystem` for two volumes of one disk and for a second disk on Windows, Linux and a Mac, and an NTFS volume after "Shut down" with fast startup on Linux.
- [ ] 2.7o On a real Windows and a Mac: a change of the clock, a sleep and, on Windows, "Shut down" with fast startup leave `computerStart`, and a restart changes it. A disk keeps its `id` when it gets another letter. With `--disk-id`, a real disk that is swapped during the list of the files gets nothing.
- [ ] 2.7g On a Mac: find a number that changes only when a disk is connected again, and show that a check after it reads from the disk. Until then `copy` never says `complete` there.
- [ ] 2.8 Engine: save the setup beside the files with the field in `metadata.json`. Test that a shared setup never has it and that a release without the field opens the file.
- [ ] 2.8a Engine: a setup with a password. `files copy --setup` writes the record into an ordinary setup and puts a copy of it on the disk, so it would leave a readable one beside the locked one. Add an option that only writes the record, for the time before the setup is locked: `--setup-record`. Refuse a locked file for both options before the first file is copied. Refuse a setup for `--setup-record` that lies on the disk or in a copied folder. Test that no readable setup is on the disk, and that the record is there after `unlock`.
- [ ] 2.9 App: the block of the proposal on the Save screen. The proposed disk appears without a click. Then progress, stop, continue and the last sentence. Test that "are on the disk" never appears before the check has finished.
- [ ] 2.10 Acceptance on the finished commands, on each system: a file in use, a file that changes during the copy, a path above 260 characters, a name of 200 Cyrillic letters, a colon in a name, two names that differ only in case, two that differ only in accent form, a link out of the folder, a downloaded program with its mark, a 5 GB file on FAT32, a full disk, a pulled disk, a cloud-only file, a second disk, and a folder outside the home folder.

## 3. Slice 2: the new computer (medium)

- [ ] 3.1 Engine: `files places` also finds copies in the folder `Endstate` of each disk. Test copies of two computers, two accounts of one computer, a renamed folder, and a disk that is connected later.
- [ ] 3.2 Engine: `files restore` with `--dry-run`, the matching folders, `.endstate-incoming`, the check, the marks and the journal. Move `publishFileNoReplace` into a shared package and use it for the last step.
- [x] 3.3 Engine: stop the process at each step and run it again. No cut-off file has a real name, no file is doubled, and the space check counts only what is still missing. Test files without an entry, and an entry whose file is still the earlier version.
- [x] 3.4 Engine: refuse a path that leaves the target folder or passes through a link, and a destination without hard links on Linux and macOS. Name a destination that a cloud service manages.
- [ ] 3.5 Engine: `files undo` moves the unchanged files into one folder and keeps their folders. Test it without the disk, with an edited file, with two files of the same name from two folders, and that `revert` leaves documents alone. Repeat it after a program let go of a file.
- [ ] 3.5a Engine, on a real Windows: a file that another program holds while it gets its name, the identity of a file after its move, and a PowerShell folder under its short name.
- [ ] 3.6 App: the block of the proposal on the Set up screen, found without a click, and the choice for folders that belong to OneDrive. Name what is not finished, what is in no list, and what comes only from an earlier run. At the end, say that the whole disk must be erased before somebody else gets it.
- [ ] 3.6a App, later: when this computer has no room for all files, let the person choose which folders come (`files restore --only`). Until then the screen says how much room is missing, that Endstate sees when there is enough, and that single files can be copied from the disk by hand.
- [ ] 3.7 App: "Take the files back", then the separate step that deletes, with its warning.
- [ ] 3.8 App: a setup whose disk is missing names the disk and says that the files were chosen, not that they arrived.
- [x] 3.8a Engine and app: a copy names its runs, and belongs to a setup by one of them. A model test goes through every order of up to six events of the copies, the disks and the setup.
- [ ] 3.8b On real disks: "Copy again" after a file was open, then the setup of the first run on the new computer. A second disk that is the same as the first one.
- [ ] 3.9 Acceptance on the finished commands, for all nine pairs of systems: the names, links, marks and long paths of task 2.10, an existing file with other content, and a stop while bringing in.

## 4. Completion

- [ ] 4.1 Run the full Go suite, the app's tests and strict OpenSpec validation. One full move on real computers, from the first screen to "Take the files back".
