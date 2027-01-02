## Why

Some good Windows apps are in no package manager. Their makers offer a `zip` on a web page. A setup can only name such an app as one to install by hand, so on the new computer the person looks for the page, the file and the right version alone.

## What Changes

- An app of a setup can carry `download`: the address of a `zip`, its checksum, and the program in it that starts the app.
- `plan` says for each such app whether Endstate can install it, and why not. `apply` installs only the ones that the person approved, with each value that the row shows.
- Endstate downloads the file, compares it, unpacks it into a folder of the person, and gives each file the mark that Windows gives a download. It starts no program out of the archive.
- `endstate links` lists the apps that came this way, adds an app from a link to this computer, takes the answer "Did it start?", and moves an app aside again. `rollback` takes back what its run installed.
- The next save takes the link along when the person said that the app started.

## Out of scope

- Installers (`exe`, `msi`). They need a change of their own.
- `7z` and AppImage, more than one program out of one `zip`, and updates.
- Linux and macOS. The row says "For Windows only", with the page.
- Settings that lie beside the program.

## Capabilities

### New Capabilities

- `links-in-a-setup`: the field, the plan row, the approval, the screen, and which app is which.
- `link-install`: download, check, unpack, mark, start menu and record.
- `link-removal`: removal, undo, and a stop in the middle.

## Impact

- Manifest: a new optional field of an app. An engine that does not know it shows the app as one to install by hand, and drops the link when it brings the save up to date.
- New command `links`, a new option of `apply`, new fields in the rows of `plan` and `apply`, new reasons. `features.links` announces them.
- The desktop app gets one screen for these apps. Its contract copy changes with this one.
