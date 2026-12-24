# Disks that are pulled out

The ordinary tests of `endstate files` play a disk that forgets. The tests in `go-engine/internal/personalfiles/pulled_disk_test.go` use real file systems on disks that are files: virtual disks on Windows, loop devices on Linux. They format those files and need the rights of an administrator. So they need the build tag `pulleddisk`, and they refuse every computer that is not a runner of GitHub.

## Start them

The job starts only by hand, and no pull request waits for it:

```bash
gh workflow run cross-os-transfer.yml --ref <branch> -f run=pulled-disks
```

It is a job of `cross-os-transfer.yml` because GitHub [starts a workflow by hand](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow) only when the default branch has its file. The page of the run has one line that begins with `PROOF` for each result.

## What they try

Windows has exFAT, FAT32 and NTFS. Linux has exFAT, FAT32, NTFS with the driver of the system, NTFS with ntfs-3g through FUSE, and ext4.

| Test | What it shows |
|---|---|
| `TestWhatBringsANameToTheDisk` | Which flush brings a new name to the disk on this file system, and what the system answers. The way of the engine and a flush of the volume must bring it. The line `nothing more` is the control: where it also keeps every file, the other lines of that file system prove little. |
| `TestADiskThatIsPulledAfterComplete` | A disk that goes away right after `complete` holds every file, and the new computer gets all of them. |
| `TestADiskThatIsPulledAfterASecondRun` | The same after a second run that replaced files and made new folders. |
| `TestAPersonWithoutRights` | Windows only: a copy without the rights of an administrator gets to `complete`, and the pulled disk holds every file. |
| `TestADiskThatIsPulledWhileACopyRuns` | After a cut in the middle of a copy, the next run finishes the work and repairs each file that a list names but the disk does not hold. |

A test takes the disk away with a copy of the file behind it, made at that moment. That copy has only what the system wrote to the disk until then. When Windows does not let the test read the file, the disk is only detached. The line says which of the two happened, because Windows can write more to a disk while it detaches it.

`TestADiskThatIsPulledAfterComplete` fails when no run ever gets to `complete` on a file system. That is on purpose: then the engine says `disk_not_flushed` instead of `complete`, and the lines of `TestWhatBringsANameToTheDisk` show which other flush would do. The results are in `openspec/changes/carry-files/design.md`.

On Linux the job names the drivers that the system of the runner has. It fails when one of the file systems above cannot be tested.

## What they cannot prove

- A real disk has a memory of its own, and can lose it when it is pulled. Only a real disk shows that.
- No runner has macOS disks here. On a Mac, no check past the memory of the system is proven.
- The runner is an administrator. `TestAPersonWithoutRights` takes the rights away inside of the process, which is not the same as the account of a person.
