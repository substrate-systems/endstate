## Decisions

**1. Endstate finds things itself.**

- **The old computer** proposes the disk that holds its earlier copy, otherwise the external disk with the most free space. This computer must be able to write it, and all three systems to read it (exFAT, FAT32, NTFS). It never formats. Windows calls an external hard disk "fixed", so the engine asks how it is connected.
- **The new computer** looks only into the folder `Endstate` at the top of each disk and proposes the newest copy. Otherwise it says: "We found no copy on the disk `Backup`. If you renamed or moved the folder `Endstate`, choose it here."
- **On the old computer, a renamed `Endstate` is no copy.** The button shows the full size.
- **A found copy starts nothing.** Its setup is checked like a received one, because a stranger's stick can hold one too.

**2. Ordinary files on the disk.** `Endstate/Old laptop/` holds the folder `Files`, and for each run one setup file and one list (`files-0001.jsonl`). An entry holds the name, size, date, SHA-256 and result of one file. Photos open without Endstate. **Best alternative: inside the setup file.** One huge file cannot continue after an interruption and does not fit on FAT32.

**3. One folder for each computer and account.** Each run makes a random ID. The computer saves it in its state folder before the first write to the disk. The first line of the list holds the ID, the computer, the account and how many files were chosen.

A run continues in a folder only if this computer knows the ID of the newest list there. An unknown ID means that somebody else wrote there, or that the state folder comes from an old backup. Then the run leaves the folder alone and makes a new one, for example `Old laptop (2)`.

Two runs at the same time are stopped by the lock that the engine already takes for its state folder.

Accepted: the first run after cloning can still continue the shared folder when the other computer has not written there since. For two accounts of one computer, the screens show "Old laptop, Anna" and "Old laptop, Ben".

**Best alternative: a hardware ID.** It also separates that first run. But each system needs its own code, and Linux shows it only to an administrator.

**4. Nothing that an earlier run saved drops out.** No run changes an earlier list, and both computers read all of them. The newest entry of a path wins, by the number of the run and not by the clock. After "everything" and then "only Pictures", the documents are still offered. A changed file takes the place of its earlier version.

The list of a run gets its real name only when its first line is on the disk, so no list without a readable first line comes from a pulled disk. Each file first gets a temporary name with the ID of the run. Its content and the names of all its folders are flushed. Then its entry is written and flushed, and only then it gets its real name. After a pulled disk, the new computer says "1 file is not finished", and the next run copies it again. That run first removes the temporary files with an ID that this computer knows, and no others.

- **An unreadable entry counts for its one file only,** never for the whole list.
- **Files without a readable entry** do not arrive, but are named: "12 files in `Pictures/2019` are in no list. They are still on the disk." No run replaces them.
- **Files that were deleted on the old computer since then** come along too, and the result says how many.

**Best alternative: one list to which each run adds.** A disk that is pulled while it grows can damage the entries of earlier runs.

**5. The setup is saved with the files.** A field in `metadata.json` names the disk, the folder, the run, and the number and size of the *chosen* files, never a file name. The setup is older than the copy, so it never claims that the files arrived. Without the disk, the app says: "4,812 files were chosen for the disk `Backup`. Connect it to see what is on it." The upload to the online backup runs after the save that writes this record, so the uploaded setup has it too. **Best alternative: write the result into the setup afterwards.** It needs more code.

**6. The engine copies with its own functions.**

- `safepath.AtomicCopyFile` refuses links, flushes and renames. It lacks the date, progress, stop, SHA-256 and the entry before the name. On Windows it must refuse only reparse marks that point elsewhere, because OneDrive files can carry others.
- `safepath.HashRegularFile` must read past the memory of the system.
- `configrestore.publishFileNoReplace` gives a name and fails if it exists. On Linux and macOS it needs hard links, so a destination without them is refused.

**Best alternative: rclone 1.75.1.** It flushes no file, so a pulled disk can leave a cut-off file under its real name.

**7. The list names what stays behind.** Files only in the cloud are counted from their attributes and never opened. Other disks, cloud and network drives, other folders and stored mail are named. For a photo library on a Mac, the app says: "We cannot tell whether every original is here." It never says that the old computer can be erased.

**8. Names, links and marks.** A name that Windows forbids, or that differs only in case, becomes a safe name on the disk. The list keeps the original. Links are named, not followed. exFAT and FAT32 cannot hold the mark "came from the internet", which makes a system warn. So the list keeps it, and the new computer sets it before the file gets its name. Owner, access rights and the tags of a Mac are lost, and the documentation says so.

**9. Copy, check, bring in, take back.** The space is checked first, on both computers. Only what is still missing counts, plus room for the largest file that is replaced. So a stick of 128 GB that was pulled after 60 of 78 GB continues.

The check covers every chosen file, also from an earlier run. On the new computer, each file goes into `.endstate-incoming` on the same volume, is compared with the list, and only then gets its name. If the name exists with other content, it becomes `Letter (old computer).docx`.

"Take the files back" *moves* the unchanged files, with their folders, into one folder. Deleting that folder is a second step with a warning. **Best alternative: delete at once.** Then a lost disk could cost the only copy.

**10. A destination that a cloud service manages.** On many Windows computers, Documents belongs to OneDrive, which would upload the files at once. So the app first chooses a folder outside of the cloud, and the person can change it.

**11. Two open tests.** Both need a real device, so the code takes the safe answer until they ran: it never opens a file with an attribute for "only in the cloud", and each run reads every file on the disk again. (a) Can Windows tell OneDrive files that are only in the cloud from downloaded ones, without opening them? If not, that folder is copied only after a click. (b) Does a pulled disk hold a cut-off file under a real name, or a damaged earlier list? If so, a second run reads each file before it skips it.

## Risks

- **The check doubles the time.** At 100 MB/s, 100 GB need about 17 minutes to copy and as long to check.
- **The copy on the disk only grows.**
- **Not verified:** `SF_DATALESS` for every cloud service on macOS. There the app says "we cannot tell".

Sources: Microsoft `GetDriveTypeW`, `IsReparseTagNameSurrogate`; macOS `sys/stat.h`; rclone 1.75.1 `backend/local`.

## What the engine part decided

- **Each line of a list carries a checksum.** A disk can damage a line so that it still reads as JSON, for example with another digit in a size.
- **A file on the disk is replaced only when it holds exactly a version that this computer wrote.** Otherwise a person may have edited it there, and the new version gets another name.
- **Folders that a person added go to `From <computer>/Other folders`.** Their old location says nothing about the new computer, and a list from a stranger must not choose a folder in the home folder, where a program can start by itself.
- **The new computer reads each file back** before it gets its name, so a bad drive there does not show as a good copy.
- **The check is `passed` only when the bytes came from the disk.** On Linux the engine reads past the memory of the system, or lets the system forget the file and looks whether it did. If the system still remembers it, the check is `not_run` and the result asks to connect the disk again. With macOS, FUSE and file systems that the engine does not know, nobody can say where the bytes came from. The engine still reads and compares every file there, because other bytes prove a loss in any case.
- **On Linux, a disk that was connected again answers for the files that were written before.** Linux gives each disk that appears a number, and never the same one twice before the next start (`diskseq`, since 5.15). The first line of a list holds a hash of this number and of the number of the start. When it differs now, all memory of the disk is gone, also that of a driver outside of the system. **Best alternative: the number of the mount.** Linux uses it again after an unmount, and a second mount of the same disk keeps the memory. The number is in the first line, and not in the last, because a disk that is pulled out takes the last line with it. Files that a run copied itself never count as written before.
- **Open: the same for macOS.** The time of a mount and the identity of a volume look usable, but nobody has shown on a Mac that they change only with a new connection. Until then `copy` never says `complete` there.
- **`complete` is one promise.** Everything that the person ever chose, and that the engine cannot name as missing, is on the disk now and was looked at now. So a run also reads the files that only earlier runs brought, and names a chosen place whose folder is not there. This costs the time of reading the whole copy, also for a run over one small place. **Best alternative: look only whether those files are there with their size.** Then a file with other bytes would stay unseen, and the disk can hold the only copy. A usual place that never existed is only named, or nobody without a Music folder would ever see `complete`.
- **A usual place outside the home folder is not one that never existed.** The system says that Documents lies on another drive or on a share, or a link leads there. When nothing is there, the person has such a folder and the engine did not see it. So already the first run names it as `place_missing` and says `incomplete`. An empty path below the home folder says only that the person has no such folder. **Best alternative: ask an earlier run.** The first run has none, and so it would say `complete` without the documents.
- **Some files do not keep the state from `complete`:** a link, a folder on another volume, a file that is only in the cloud, and an entry that is no file of the person. The engine names them in `leftOut`. A person with one such file could never get to `complete` otherwise. So an app says in the same place that they did not come along.
- **Two losses cannot be closed.** A file that is gone from the computer and from the disk, and a place that the person deleted on purpose, keep the copy at `incomplete`, each with its name. The engine cannot tell a deleted folder from a drive that is off. A person who does not want the old copy deletes its folder on the disk, and the next run makes a new one.
- **A system can say yes to the flush of a folder and bring no name to the disk.** The job `pulled-disks` cut virtual disks after each kind of flush. The answers of Windows are for exFAT and FAT32, those of Linux for the drivers `vfat` and `ntfs3`:

  | After the new name | Windows, exFAT and FAT32 | Linux, `vfat` and `ntfs3` |
  |---|---|---|
  | Nothing more | the name is lost | the name is lost |
  | A flush of its folder | no error, the name is lost | no error, the name is lost |
  | A flush of the top folder of the disk | the name is there | no error, the name is lost |
  | A flush of the file under its new name | the name is there | the name is there, but `vfat` can lose a new folder above it |
  | A flush of the volume | the name is there; Windows documents it for administrators only | the name is there |
  | A move that writes through (`MOVEFILE_WRITE_THROUGH`) | the name is there | does not exist |

  The answers of Windows come from build 26100, and those of Linux from kernel 7.0.0. Another version of a driver can answer in another way, and the job shows it. A name that a hard link gave, as in a restore, has the same answers on `ntfs3`.

  NTFS on Windows, and exFAT, `ntfs-3g`, ext4, btrfs, xfs and f2fs on Linux, kept the name after a flush of its folder, of the file and of the volume. Without any of them, a file in a new folder was lost on each file system. A flush of the top folder does not help such a file on btrfs and xfs. So on Windows each move on the disk writes through, also one that replaces an older version, and before the last line the engine flushes the top folder of a disk with exFAT or FAT32. On Linux it flushes each file once more under its new name, and flushes the volume after each new folder and before the last line. `ntfs3` otherwise left a new folder that nobody could open after the cut. **Best alternative: flush only at the end.** Then `complete` is as true, but a disk that is pulled in the middle loses finished files, and a folder can block the next run. When Windows refuses the flush of the top folder, the result says `disk_not_flushed` and not `complete`.
- **One flush of the volume for each new folder, and not one for many.** An entry of the list must not come to the disk before the folders above its file can be opened. One flush before each group of entries would be as safe, but only when the entries of the whole group wait for it, and the real names of their files after them. A disk that is pulled out would then lose the work of a group instead of one file. The volume has little to write at that moment, because each file before it is already there.
- **Restore and undo use the same ways as copy.** Each new folder brings its name and its volume to the disk. Each file is flushed once more under its new name, also one that got it by a hard link. Before `finished` and `undone` stand in the journal, each volume that got files is flushed.
- **Undo compares the content again when the file looks like another one after its move.** FAT32 and exFAT under Windows give a file that moves a new identity. Undo took that for a file that the person had saved in the meantime, moved each one back, and so took nothing away on such a drive. **Best alternative: leave out the comparison there.** Then a file that a program saves in the moment of the move would go away with the others.
- **An error of a flush counts for the whole run.** A system can tell of a failed write only once, and the next flush says yes. So no flush is tried again to get a better answer. After such an error a run stops, or ends with `incomplete` and `disk_not_flushed`. The journal then gets no `finished` and no `undone`, and the next run goes on with it. **Best alternative: flush again and believe the answer.** On Linux the lost bytes can be marked as written after the first error, so the second answer proves nothing. That a person has no right to flush a folder, or that a system has no such flush, is another case: there the system said nothing about the bytes.
- **Limit: after a failed flush, the next restore can believe the memory of the system.** The next restore reads the files that are there and finds the right bytes, although the disk may not have them. A copy reads past that memory, and a restore does not. This needs a disk of the new computer that fails, and the person can bring the files again as long as the copy exists.
- **An undo that goes on names its restore.** After an error the journal can already say that all is taken back, and an `undo` without an ID then takes the next older restore. So each answer that is not the end has the ID and the whole command. **Best alternative: let `undo` without an ID find out what the person meant.** It cannot tell "go on" from "now the one before".
- **A cut in the middle of a second run can cost both versions of one file.** A new version takes the place of the old one with a move. On Linux with `ntfs3`, the disk had neither of them when it was cut before the next flush. No other file system lost both in the job, but exFAT and FAT32 do not promise it. This is a limit that stays. It is only the file that the run was working on, the original is still on the computer, and the next run copies it again. **Best alternative: keep the old version until the new one is there.** Then the disk needs room for both, and a new name for one of them.
- **Restore has no list of known file systems.** A copy says `complete` only after a check from the disk. A restore reads each file before it gets its name, and then relies on the flushes of the system. On a file system that nobody tried here, that is a promise of the system and not a proof.
- **A file that no list names is only named by restore.** The entry comes to the disk before the name. So it is a file that somebody else put there, or one whose entry was damaged, and a copy does not look for it.
- **"On the disk" means that a pulled disk still has it.** The content and the name of a file are two things, and so are the name of each folder above it. A new folder brings its own name to the disk before anything goes into it. An entry comes to the disk only after the content of its file, its real name follows, and the volume is flushed before the line with `passed`, which is the last one of the list.
- **The tests play such a disk.** It keeps the contents and the names in a folder apart, and drops what was not flushed. The tests cut it at every step of copy, check, restore and undo, and once more after `complete`. It plays two systems. On one, a flush of a folder is honest and nobody can flush a volume. On the other, a flush of a folder says yes and does nothing.
- **`complete` speaks for everything that was ever chosen for a copy.** The first line of each list holds the places that were selected, and those that were not there. A damaged or missing earlier list, a run that stopped, a file that failed and a place that a later run left out are named in `stillOpen`. They keep the state at `incomplete` until a later run covers the place. **Best alternative: speak only for the newest run.** Then "only Pictures" would hide that half of the documents never arrived.
- **A copy without a readable list is left alone.** The next run makes a new folder and says so with `earlier_copy_not_readable`. When only the newest list is damaged, the run goes on in the same folder.
- **Everything that a list can hold counts towards one limit:** entries, names, versions and places. `files places` reads only the first and the last line of a list, because it runs without a click.
- **Windows tells the identity of a file by its path.** So undo asks for it before the move. An error while a file gets its name is judged by whether the temporary file is still there. A file that a virus scanner holds gets a few more attempts.
- **The folders of PowerShell are compared by identity.** A second name for the same folder, such as a short name of Windows, does not lead past the refusal.
- **An undo can be repeated.** It is finished only when nothing is left that a later attempt could take. A file in a folder that is away can come back with its drive. When such files are all that is left of a restore, the next undo first takes back an older one.
- **A folder on another volume counts for itself.** When it cannot take a file safely, the rest of its place still arrives.
