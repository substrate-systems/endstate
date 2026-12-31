## Why

On a Mac, most people get their apps from a web page or from the App Store. A save has only the packages of Nix and Homebrew, so it does not name these apps. The person learns on the new computer what is missing.

## What Changes

- `capture` and `scan` also list the apps in `/Applications` and `~/Applications` that no package manager brings, with name, version, bundle identifier and icon.
- In a save such an app has no package. It has the path that proves it, as an app that a person wrote into the setup as a manual one. So `plan`, `apply` and `verify` treat it as an app that the person installs, on every Mac. On another system it is an app of another system without a package.
- An app that a cask of Homebrew brings stays one app, also when Homebrew takes it over later. For a cask with an installer, the receipts of macOS say which apps it brought. When Homebrew does not say which apps its casks bring, the save has none of the others and warns, because each app of a cask would stand there twice. The engine finds Homebrew also when it is not on the PATH, for every command.
- A cask that Homebrew lists and cannot read has a warning with a code of its own, because its app can stand there twice.
- `plan`, `apply` and `verify` find an app that moved by its bundle identifier, as the comparison does. So a person is not told to install an app that is here in another folder.
- An app from the App Store says so in the text for the person who installs it.
- Several copies of one app stay apart: the place of a copy decides which one it is, and an app that is alone with its identifier can have moved.
- What belongs to macOS itself stays out, and so do uninstallers, the web apps of a browser and the copies that Nix puts into the folders. What cannot be read has a warning.
- A comparison can call such an app new, moved or gone. On Linux the source `other` depends on the PATH of a run. A folder of apps does not.

## Alternatives

- `system_profiler SPApplicationsDataType` lists the apps of a Mac and says for each where it is from, such as the App Store. But it lists all of them, also those of macOS and the helpers of other programs, and gives no bundle identifier. So the engine would still read each app, and would have to know which rows are not of the person.
- `brew bundle dump` writes a file with the packages of Homebrew, and with the apps of the App Store when the separate tool `mas` is installed. It does not name an app from a website. `mas` finds the apps through Spotlight, so it misses one that Spotlight has not indexed.

## Limits

- An app of a cask with an installer stands there twice when no receipt names it, or macOS does not give the receipts in time, and the cask does not say what it deletes or ends. This also holds for an app that the installer moved to where an older copy was, because the receipt has the path that the package names.
- An app that somebody put into the folder of a suite counts as part of the suite.
- An app that moved out of the folders of apps is missing, as an app without an identifier is after a move.
- The app of a cask never counts as a copy that moved. So `plan`, `apply` and `verify` do not find an app of a website that a cask has brought since, in a newer version and another place, and a person is told to install it.
- An app of a cask that Homebrew cannot read can still count as a copy that moved, because nobody can say that it is from the cask.
- Nothing says that an app for the iPhone or iPad is from the App Store.

## Out of scope

- A cask as the way to install an app that came without Homebrew. The list of all casks is on a server, and a capture asks none for the apps of a person.
- The App Store as the way to install an app.
- Settings of these apps.
- Apps in other folders, also when a link in one of the two leads to such a folder.
- The icon of an app for the iPhone or iPad.

## Capabilities

### New Capabilities

- `mac-apps-without-a-package`: which apps of a Mac a save has beside the packages, and what a setup does with them.

## Impact

- `capture` and `scan` on macOS: more rows, and the source `other`. No new field, option or command. An entry of `leftOut` has the path of such an app in the field `key`.
- `docs/contracts/cli-json-contract.md` and `docs/contracts/profile-contract.md`.
- An earlier engine reads such a save, because it knows manual apps. A client that shows sources needs its text for `other` on macOS as well.
