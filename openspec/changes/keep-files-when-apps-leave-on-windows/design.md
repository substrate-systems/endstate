## Decisions

### 1. Two commands, one way to remove an app

`rollback` with `--run-id`, `--to` or neither undoes a run, and never starts an uninstaller of Winget or Chocolatey. Only the other form does:

```
endstate rollback --remove-apps winget:Example.Notes,chocolatey:example-tool --dry-run
endstate rollback --remove-apps winget:Example.Notes,chocolatey:example-tool --confirm
endstate rollback --run-id <id> --remove-apps all --dry-run
```

- The names have the form of `install-updates --only`.
- This form removes apps and undoes nothing else. It refuses `--to` and `--enable-restore`.
- `--run-id` limits it to the apps of that run. `all` needs `--run-id`. It skips an app that a later run added again and that was not undone, and names it with `package_left`. A later setup that found the app in place left no record of that. So the preview says: "Endstate added these apps. A later setup can use them too."
- A name that Endstate did not install, or whose removal is already in the history, refuses the whole command before any change.
- It needs `--confirm`, or `--dry-run` for the preview.

A client undoes the run first and then removes the picked apps, because an editor has to be there to remove its extensions.

### 2. What the answers say

**The undo of a run**, in the preview and live, has for each Winget or Chocolatey app that is not recorded as removed:

- `warnings[]` with `code` `package_left`, `driver` and `ref`. `message`: "The undo does not remove Example.Notes. This setup added it, and a later setup can use it too." `terminalHint` gives the command of decision 1 for this app.
- No entry in `removedRefs` or `failedRefs`.

It does not ask Winget or Chocolatey, so it does not say whether the app is still there. `packages_kept` no longer covers these apps, and an open app no longer holds the undo back for their sake.

**The preview of a removal** has:

- `removedRefs`: the picked apps.
- `warning`: the full caveat (decision 6).
- `warnings[]` with `code` `app_running` for an open app: "Example Notes is open. Save your work and close it first. Its uninstaller can close it, or wait for you." When Endstate cannot tell, it says so under the same code.

To offer the choice, a client asks for the preview of `--run-id <id> --remove-apps all`. It picks nothing for the person.

An open app does not refuse the removal; the person decides. The check is the one of `install-updates`. A program in the session of the Windows services does not count, because nobody can close it.

### 3. The run afterwards

The undo writes its rollback record with `revertsRunId` also when every app stays. So the run is closed, and the run before it can be undone. This form of the record exists already for Homebrew and Flatpak. With `--to`, each run that lies completely after the target gets such a record. A run that has a record at or before the target stays open, because a part of it was not undone.

`--remove-apps` looks for its apps in all runs, closed ones too, from the newest to the oldest. It takes the additions of Winget and Chocolatey that no later rollback record lists as removed. A removal writes a rollback record with the removed apps and without `revertsRunId`. The history needs no new field, and an older engine can read it.

### 4. Waiting and looking

Each call of Winget or Chocolatey has 10 minutes from the start of its program. Endstate stops nothing after that, because an uninstaller that is stopped can leave half an app. It ends its own wait and starts no further uninstaller.

A removal names its program in `installer-running.json`, as `install-updates` does, with the same code. When Endstate ends its wait, the file stays and names the uninstaller, or the program that waits for it. Every command that uses the package managers looks there first, so an `apply`, an undo or a second removal of the same app fails with `INSTALLER_RUNNING` and starts nothing until that program has ended. The file gets two new fields. With `action`, the sentence says "removed" and not "updated". `earlier` keeps an update that was cut off before the removal, so that the next update still knows of it. An `apply` has no time limit, so it leaves no installer behind, except when somebody ends the run. That gap is older than this change and stays.

After a call ends, Endstate asks Winget or Chocolatey whether the app is there. Winget can return before the uninstaller has ended, so Endstate asks again for up to one minute. Only an app that is no longer listed is in `removedRefs` and in the history. When its uninstaller is still open at the end of the wait, `warnings[]` has `code` `uninstaller_open` for it too, and other commands start nothing until that uninstaller has ended.

An app that is still listed, or for which there is no answer, is in `failedRefs`. When the call reported no error, or the time was over, `warnings[]` has `code` `removal_unknown`: "Endstate does not know yet whether Example.Notes is gone. Its uninstaller may still be open and wait for you." Apps that were not started are in `failedRefs` too, and the message names them. The answer has `partial: true`. When no app was removed, it is also `ROLLBACK_FAILED`, as the contract has it today, with this sentence as its message.

A removal that failed for a known reason has `warnings[]` with `code` `removal_failed`. Winget removes nothing when several versions of an app are installed, and the sentence says so. When one of several copies is gone and another is there, it says that.

When the uninstaller has ended, the next `--remove-apps` with the same name looks first. If the app is gone, it records that and starts nothing. So the history becomes true without a state of its own.

### 5. Chocolatey without administrator rights

Chocolatey then removes all announced packages in one call with one question of Windows. The list for that call (`Together`) is the picked Chocolatey apps and nothing else. The time limit counts for the whole call; after it, Endstate looks at each app of the call.

### 6. The caveat

It stays as it is, with the registry added: "The uninstaller of an app can delete what the app kept on this computer, such as chats, sign-ins, files in its folder and its settings in the registry, also from before the setup." It moves from the undo to the removal.

Nobody has to ask for a preview. So each command that starts such an uninstaller says the caveat before the first one: on `stderr`, or with `--events jsonl` in an `item` event with status `removing` before each app. The undo of a Homebrew cask does it too. The event contract has the new status.

When Chocolatey itself is picked, the caveat adds that its removal can also delete apps that came through it. When it is not one of the apps and one of them came through it, the removal and the undo say that Chocolatey itself stays.

### 7. Not done: the app that was being installed at a cut

A run that was cut off still does not name the app whose installer had not answered. Nothing deletes this app now, so the name would only inform. It would need a record before each installer. After a failed first installer, that record would stay as a run with nothing to undo and block the run before it.

## Rejected: to know what an uninstaller deletes

An earlier version of this change listed the files of each app after its installation, removed an app only when its folders held nothing else, and stopped an uninstaller that did not end. This cannot hold. An uninstaller can delete anything, a data folder can have any name or be a junction, and a service cannot be closed by the person. An uninstaller cannot be stopped reliably either: those made with NSIS go on from a temporary copy, and the service of Windows Installer and uninstallers with administrator rights run outside a job object. To copy the files first fails for the same reason: nobody knows which ones.

## Limits

- A picked app can lose files. The caveat says so, and Endstate keeps no copy.
- "Removed" means that Winget or Chocolatey no longer lists the app. Its uninstaller can still delete files at that moment.
- Endstate sees an uninstaller that outlives its package manager only as `install-updates` does: when it works from a folder for temporary files, a store of installers, or is Windows Installer.
