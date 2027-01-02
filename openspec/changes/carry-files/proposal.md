## Why

Endstate brings a person's apps and settings to another computer. Documents and photos stay behind. Copying them by hand does not show what is missing: a photo that is only in the cloud, a second disk, a copy that broke off.

## What Changes

Endstate takes the files along on an external disk or a USB stick. It finds the folders, the disk and, on the new computer, the copy by itself. Nobody types a path.

**One screen on the old computer**

```
Take everything along
  Apps and settings   36 apps
  [x] Documents 12 GB   [x] Pictures 64 GB   [x] Desktop 2 GB   [ ] Downloads 9 GB
  Stays here: 300 photos that are only in OneDrive, disk D: 80 GB,
              C:\Photos 30 GB                                              Add
  To the disk "Backup", 412 GB free                                     Change
  Anybody who has this disk can open the files.
                                                                 [Copy 78 GB]
```

At the end, after the check: "Done. All 4,812 files are on the disk, and each one is the same as the original. On the new computer, install Endstate and connect this disk."

**One screen on the new computer**

```
We found your things on the disk "Backup": from "Old laptop", 22 December
  Apps and settings   36 apps                                    See what comes
  Files               4,812 files, 78 GB, into the same folders as before
  Nothing on this computer is replaced. If a name exists, you keep both files.
                                                       [Bring everything here]
```

If OneDrive manages the folders of the new computer, two lines more appear above the button:

```
  Your Documents, Pictures and Desktop belong to OneDrive. It would upload 78 GB,
  and we cannot see whether your OneDrive has room.
    (o) Keep the files only on this computer, in the folder "From Old laptop"
    ( ) Put them into the OneDrive folders
```

At the end: "All 4,812 files are here, and each one is the same as the original. For 3 of them the name existed, so you have both." One click, "Take the files back", undoes it.

**The check.** Endstate compares every file with the original by a fingerprint of its content (SHA-256), on the disk and again on the new computer.

**Two more ways come later,** each as a change of its own. Both use the list, the check and the way back that the disk brings.

1. `send-files-directly`: from one computer to the other in the same network, without a disk. It is the most comfortable way. It also opens a computer to its network, so it needs its own security review.
2. `read-old-drive`: from the drive of an earlier system in the same computer.

The disk comes first because it always works, also with only one computer.

## Out of scope

- Documents and photos in the online backup. Large files do not belong there.
- Downloading files that are only in the cloud. The list names them, and they return after a sign-in to the same service.

## Impact

- New capability `personal-files`: `files` commands, one optional field in the setup file, and one block on each of the two existing screens for saving and setting up. No new library.
