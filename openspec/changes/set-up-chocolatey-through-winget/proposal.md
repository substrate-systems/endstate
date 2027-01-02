## Why

Some apps of a save come from Chocolatey, and a new Windows computer does not have it. Endstate could set it up with `--bootstrap-backends`, but only by downloading a script and running it without a check, as an administrator. The desktop app must not do that for a person, so it offered no setup, and the apps stayed away.

Installing through Chocolatey also needs administrator rights. Endstate asked for them only for an update. On an ordinary account, an installation or a removal failed after the setup.

## What Changes

- **Winget sets Chocolatey up.** `--bootstrap-backends` installs the package `Chocolatey.Chocolatey` from the Winget community source. Winget checks the installer against the hash in its catalogue. Endstate downloads and runs no script any more, also on the command line.
- **A Chocolatey that is there stays as it is.** Endstate sets up only a missing one. It neither updates nor repairs nor removes one that it finds.
- **Say it before the run.** `plan`, `apply --dry-run`, `verify` and an `apply` without a bootstrap flag give the warning `backend_setup_required` with `driver: "chocolatey"`, as they do for Nix on Linux. The apps have the reason `backend_unavailable`. This replaces `optional_driver_unavailable` for a missing Chocolatey in these commands. `capture` keeps that code.
- **Say how it ended.** After a yes, one warning names a closed window, a rule of the organisation, a missing Winget or a failure, and the number of apps that are left out.
- **Ask Windows as rarely as possible.** Without administrator rights, one question covers the installation of all Chocolatey apps without a fixed version, and one covers a removal. A no counts for the rest of the run.
- **An undo leaves the Chocolatey that `--bootstrap-backends` set up.** It leaves the apps of Chocolatey too, and `rollback --remove-apps` removes the ones that the person picks. The `warning` of the undo says that Chocolatey itself stays, in the preview and in the answer, because other programs can use it by then.

## Impact

- `apply`, `rebuild`, `plan`, `verify`, `rollback`, and the contracts for the CLI, the events and the desktop app. The changes are additive in schema `1.0`, except that apps of a failed setup are now `skipped` with `backend_unavailable` and no longer `failed` with `install_failed`. The outcome was and is `partial`.
- A reference with several names, a path or an option is refused before Chocolatey starts, because it would run with administrator rights.

## Limits

- **No record of the setup itself.** An undo says that Chocolatey stays when the run added an app through it. When the setup of Chocolatey worked and none of its apps arrived, the history has nothing about it, and the undo says nothing.
- **Chocolatey needs .NET Framework 4.8.** Current versions of Windows have it. The package does not install it, so the setup fails on an old Windows without it.
- **A person without an administrator's account** needs somebody who has one, in the setup and for each later question.
- **A save can have Chocolatey as an app**, because Winget lists the package. On the next computer a setup installs it like any other app of the save, also without a yes to `--bootstrap-backends`, and the person can pick it for a removal. The person can leave the app out. This was so before for a person who installed Chocolatey with Winget, and now holds for each computer that Endstate set up this way.
- **Order of the changes**: `set-up-nix-from-the-desktop` changes two of the same requirements. This change holds their text and goes into the main specification after it.
