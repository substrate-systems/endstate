## ADDED Requirements

### Requirement: A Mac names the apps that no package manager brings

On macOS, `capture` and `scan` without `--driver` SHALL list each app in `/Applications` and `~/Applications`, and in the folders directly inside them, that neither Nix nor an installed cask of Homebrew brings. The row SHALL have the source `other`, the name, the version and the icon of the app, and its bundle identifier in small letters as its ID.

#### Scenario: An app from a web page

- **WHEN** `/Applications` has "Example Notes.app" with the identifier `org.example.Notes` and no cask brings it
- **THEN** the save has an app `org.example.notes` with its version, without a package
- **AND** its `manual.verifyPath` is `/Applications/Example Notes.app`

#### Scenario: An app of a cask

- **WHEN** Homebrew installed the cask `example-player`, which brings "Example Player.app"
- **THEN** the save has the cask, and no second app for the file

#### Scenario: A cask that Homebrew cannot read

- **WHEN** Homebrew lists the installed cask `example-old`, and its answer about the apps of its casks does not have it
- **THEN** `capture` and `scan` warn `capture_cask_unreadable` and name the cask
- **AND** the list has the other apps, and the source `other` has succeeded

#### Scenario: A second copy beside the one of a cask

- **WHEN** the cask `example-player` brought "Example Player.app", and "Old/Example Player.app" is another copy
- **THEN** the save has the cask, and the other copy as an app without a package

#### Scenario: An app that Homebrew takes over

- **WHEN** the save has "Example Player.app" as an app without a package, and an installed cask brings this file now
- **THEN** an update has the app once, with the cask as its package and without a path
- **AND** `scan` and the update show the name of the cask, and not the name of the file
- **AND** when the person had left the app out, it stays out

#### Scenario: A text of a person on an app that Homebrew takes over

- **WHEN** the save has "Example Player.app" with a text of the person in `manual.instructions`, and an installed cask brings this file now
- **THEN** the row is the one of the cask, and the warning `manual_text_dropped` names the field and does not repeat the text

#### Scenario: A package with the name of a left-out app

- **WHEN** the person left "Loomer.app" from a website out, and later installs the package `loomer`, which does not bring this file
- **THEN** an update leaves the package out and names it in the warning `uncertain_match_left_out`

#### Scenario: Homebrew does not answer

- **WHEN** Homebrew is installed and does not say which apps its casks bring
- **THEN** a new save has none of the apps without a package, and an update adds, changes and removes none of them
- **AND** the source `other` has failed, and the capture warns `capture_source_unavailable`

#### Scenario: Homebrew is not on the PATH

- **WHEN** Homebrew is at the place where its installer puts it, and the PATH of the run does not have it
- **THEN** the engine uses this Homebrew, and no app of a cask becomes an app without a package

#### Scenario: A Mac without Homebrew

- **WHEN** a Mac has neither Homebrew nor Nix, and has an app from a web page
- **THEN** the capture succeeds with this app

### Requirement: A cask has an app only by proof

An app SHALL belong to an installed cask when the cask names its file, when it lies in the folder of a suite of the cask, or, for a cask that names neither, when one of these is true:

1. a receipt of an installer package of the cask has the path of the app
2. the cask deletes this path when Homebrew removes the cask
3. the cask has neither of the two for any app, and ends an app with this exact identifier before its removal

What a cask removes with `zap` SHALL prove nothing.

#### Scenario: A folder of a suite

- **WHEN** the cask `kicad` is installed, whose suite is the folder `/Applications/KiCad`
- **THEN** the save has the cask, and no app of this folder beside it

#### Scenario: A cask with an installer

- **WHEN** the cask `virtualbox` names only the receipts `org.virtualbox.pkg.*`, and one of them has "VirtualBox.app" in `/Applications`
- **THEN** the save has the cask, and no second app for the file

#### Scenario: An app beside a cask of the same maker

- **WHEN** the cask `unity` is installed, whose `zap` removes the settings of Unity Hub, and the person installed "Unity Hub.app" from its website
- **THEN** the save has the cask, and Unity Hub as an app without a package

#### Scenario: A second copy beside an app that the cask deletes

- **WHEN** a cask deletes "/Applications/Example Call.app", and "Old/Example Call.app" has the same identifier
- **THEN** the save has the cask, and the other copy as an app without a package

### Requirement: The receipts of macOS are only read

The engine SHALL ask macOS for receipts only for an installed cask that names no app and no suite, and SHALL change none. All these questions together SHALL have a limit of time and of packages. Without an answer the app SHALL stay in the list as an app without a package, beside the cask.

#### Scenario: A cask without a receipt

- **WHEN** a cask runs an installer, and neither the cask nor a receipt names its app
- **THEN** the save has the cask and the app

### Requirement: The save says that an app is from the App Store

An app with a receipt of the App Store SHALL have the text "From the App Store." in `manual.instructions`. An update SHALL keep a text that a person wrote there.

#### Scenario: A setup on another Mac

- **WHEN** the save has an app from the App Store, and `apply` finds it missing on another Mac
- **THEN** the row for the person has this text

### Requirement: Linked apps and apps for the iPhone count

An app that a link in one of these folders leads to SHALL count as every other app, with the place of the link, because macOS starts it from there. A link to an app that the list has already SHALL be no second app. An app for the iPhone or iPad SHALL count too. Its text SHALL NOT say that it is from the App Store, because Endstate reads no receipt of such an app, and the kind of the app is no proof.

#### Scenario: An app on another disk

- **WHEN** `/Applications` has a link "Example Notes.app" to an app on another disk
- **THEN** the save has the app with the path `/Applications/Example Notes.app`

#### Scenario: A link beside the app

- **WHEN** `/Applications` has "Weaver 9.app" and a link "Weaver.app" to it
- **THEN** the save has one app, with the path of "Weaver 9.app"
- **AND** when a cask brought the app that the link leads to, the save has the cask alone

#### Scenario: A link to the app of a package

- **WHEN** `~/Applications` has a link to an app in the store of Nix or in the Cellar of Homebrew
- **THEN** the save has the package, and no second app for the link

#### Scenario: An app for the iPhone

- **WHEN** `/Applications` has an app for the iPhone, whose own folder macOS keeps in the folder `Wrapper` inside it
- **THEN** the save has the app with its name, version and identifier
- **AND** `manual.instructions` is empty

### Requirement: Such an app keeps its preferences on the computer

On a Mac, `capture` SHALL read no preference of an app that no package manager brought, because only its name says which module it has. When the name fits a module with preferences, the warning `app_identity_unavailable` SHALL say why they were not read. It SHALL NOT speak of another system or of an option that the person did not give.

#### Scenario: An editor from a website

- **WHEN** `/Applications` has "Example Editor.app" from a website, and a module with preferences knows this name and a cask of Homebrew
- **THEN** the save has the app and none of its preferences
- **AND** the warning names the app, says that only a package is read, and names Homebrew as the way to carry them

### Requirement: A row stays with its own copy of an app

A row and a left-out app SHALL stay with their own copy when a copy with the same bundle identifier is added, updated or removed. The copy that lies where the save has it is that app. Of the others, one here and one in the save with the same identifier are one app that moved: an update SHALL take its new place, name and version. Every other copy is a new app. An entry of `leftOut` with the source `other` SHALL have the place of the app as its `key`.

#### Scenario: A second copy is added

- **WHEN** the save has "Cube.app" as `org.example.cube`, and "Cube 3.6.app" with the same identifier was added
- **THEN** after an update `org.example.cube` has the version and the place of "Cube.app" as before
- **AND** `org.example.cube@cube-3.6` is the new copy

#### Scenario: A left-out copy

- **WHEN** the person left "Cube.app" out, and "Cube 3.6.app" with the same identifier was added
- **THEN** an update adds "Cube 3.6", and "Cube.app" stays out

#### Scenario: Two that could be the saved one

- **WHEN** the app of the save is gone, and two new copies with its identifier are there
- **THEN** the app of the save is `gone`, and both copies are `new`

#### Scenario: A new version in another folder

- **WHEN** the save has "Photo 2025/Photo 2025.app", and only "Photo 2026/Photo 2026.app" with the same identifier is there now
- **THEN** a comparison calls the app moved to a newer version
- **AND** an update gives the app the new place, name and version, and no second row

### Requirement: A person can tell two copies apart

When another copy with its identifier is on the Mac or in the save, the ID of a new app SHALL be the identifier, `@` and its place. No ID SHALL depend on the order in which the copies were read. When apps on the Mac share a name, each of them SHALL have its place in the folder of apps as its name instead. An installed cask SHALL keep its name, and an app without a package that shares it SHALL have its place.

#### Scenario: Three versions of one app

- **WHEN** "Tool 3.9/IDE.app", "Tool 3.10/IDE.app" and "Tool 3.11/IDE.app" in `/Applications` have the identifier `org.example.ide`
- **THEN** a new save names them "Tool 3.9/IDE", "Tool 3.10/IDE" and "Tool 3.11/IDE"
- **AND** the ID of the first one is `org.example.ide@tool-3.9-ide`

#### Scenario: A copy beside a cask with a name

- **WHEN** the cask `example-player` has the name "Example Player", and "Old/Example Player.app" is another copy
- **THEN** `capture`, `scan`, `verify` and `profile inspect` show "Example Player" and "Old/Example Player"

### Requirement: Only what nobody chose stays out of the list

The list SHALL leave out Safari, an app that a link leads to on the volume of macOS itself, an uninstaller, and a web app that Safari or a browser made from Chromium put there. It SHALL leave out no other app that it can read. An app that Apple offers beside macOS is an app of the person.

#### Scenario: An uninstaller by its name

- **WHEN** a file name starts with the word "Uninstall", or is "Uninstaller", or ends with one of the two words inside the folder of a maker
- **THEN** the app is an uninstaller
- **AND** "Example Cleaner and Uninstaller.app" directly in `/Applications` is an app of the person

#### Scenario: An app that Apple offers beside macOS

- **WHEN** a folder has an app with the identifier `com.apple.example` and without a receipt of the App Store
- **THEN** the save names it as every other app

#### Scenario: Files that are no work for the person

- **WHEN** a folder has Safari, "Example/Example Uninstaller.app" and a web app of a browser
- **THEN** the save names none of them

### Requirement: The list stays on the computer

`--sanitize` and `--portable` SHALL leave out every app that no package manager brings. No app SHALL be started for the list, and no server asked.

#### Scenario: A file for others

- **WHEN** a Mac has an app from a web page, and `capture --sanitize` runs
- **THEN** the file does not name the app

### Requirement: A file for others does not name the folder of an app

`capture --share` SHALL write `/Applications/` and the file name as the `manual.verifyPath` of an app that no package manager brought. Neither its `id` nor its `displayName` SHALL have the folder. Copies that only their folder told apart SHALL be one app.

#### Scenario: An app in a folder of the person

- **WHEN** `~/Applications/Own Folder/Example.app` is an app from a website, and `capture --share` names it
- **THEN** its `manual.verifyPath` is `/Applications/Example.app`, and no field has "Own Folder"
- **AND** `verify` of this file finds the app in "Own Folder" by its identifier

### Requirement: What cannot be read has a warning

An app that cannot be read, such as one whose link leads nowhere, and a folder inside `/Applications` or `~/Applications` that cannot be read SHALL each have a warning `capture_app_unreadable` with its path, in `capture` and in `scan`. The save SHALL name them in `unreadApps`. The source `other` SHALL still have succeeded, with all other apps. When `/Applications` or `~/Applications` itself cannot be read, `other` SHALL have failed.

#### Scenario: A folder that the person may not open

- **WHEN** the person cannot read "/Applications/Example", and has installed a new app beside it
- **THEN** the new app is `new`, and the capture warns about the folder
- **AND** an app of the save that lies in this folder is `not_checked`, and not `gone`

### Requirement: The person installs such an app

On a Mac, `plan`, `apply` and `verify` SHALL treat the app as a manual one: present when its path exists or when it moved, else for the person to install. On another system they SHALL show it as they show each app of another system that has no package: skipped, with the reason `no_package_identity`. They SHALL look for no path there, and the check SHALL not fail because of it. Endstate SHALL install nothing for it.

#### Scenario: The save is opened on another Mac

- **WHEN** the save has `org.example.notes`, and the other Mac does not have its path
- **THEN** `apply` gives the app the reason `manual_required` and installs no package for it

#### Scenario: Another version on the other Mac

- **WHEN** the save has "Photo 2025/Photo 2025.app", and the other Mac has only "Photo 2026/Photo 2026.app" with the same identifier
- **THEN** `plan`, `apply` and `verify` call the app present and name the place where it is
- **AND** nobody is told to install it

#### Scenario: The save is opened on Windows or Linux

- **WHEN** a save of a Mac has `org.example.notes`, and `verify` runs on Windows or Linux
- **THEN** the app is `skipped` with the reason `no_package_identity`, and no answer names a path in `/Applications`

### Requirement: Every command knows an app that moved

When nothing is at the path of such an app on a Mac, `plan`, `apply`, `verify` and `scan` SHALL look for its bundle identifier among the apps in the folders of apps. One copy that lies at no path of another entry of the save SHALL be the app, and the answer SHALL name its place. No app SHALL be found by its name.

#### Scenario: An app that the person put into another folder

- **WHEN** the save has "Example Notes.app", and it is in the folder "Office" now
- **THEN** `verify` calls the app present and names the place in "Office"

### Requirement: The app of a cask is never a copy that moved

In every command, an app that an installed cask brings SHALL NOT count as the moved copy of an app without a package. An app that the save has at the very place of the app of the cask is that app, and an update joins the two.

#### Scenario: Only the app of a cask is there

- **WHEN** the save has "Old/Example Player.app", and the other Mac has only the "Example Player.app" of the cask `example-player`, with the same identifier
- **THEN** `verify` calls the app missing, `apply` gives it the reason `manual_required`, and `scan` calls it `gone`

#### Scenario: The cask of an app beside a copy that is gone

- **WHEN** the save has the cask `example-player` and the copy "Old/Example Player.app", and only the app of the cask is there now
- **THEN** the cask is the same, and the copy is `gone`
- **AND** an update keeps both rows

### Requirement: A pass over a save reads the folders of apps once

A command SHALL read the folders of apps at most once for all apps that it looks for in one pass, and only when one is not at its path. It SHALL ask Homebrew for the apps of its casks at most once in a pass, and only when a copy with the identifier is there.

#### Scenario: Many apps are missing

- **WHEN** a new Mac misses nearly all apps of the save
- **THEN** `plan`, `verify` and `scan` read the folders of apps once
- **AND** `apply` reads them once for its plan, and again for its check after the installs

### Requirement: An app that moved is found only when it is certain

The app SHALL be missing when two such copies are there, when Homebrew is there and does not say which apps its casks bring, when the save has no identifier for it, when another entry of the save with its identifier is not at its path either, or when a folder of apps or what is at its path cannot be read.

#### Scenario: Two copies that could be it

- **WHEN** the app of the save is not at its path, and two copies with its identifier are at other places
- **THEN** `verify` calls the app missing, and `apply` gives it the reason `manual_required`

#### Scenario: The copy of another entry

- **WHEN** the save has two copies of one app, and only the second one is there, at its own path
- **THEN** the first one is missing, also in a run with `--only` that names the first one alone

### Requirement: A comparison follows such an app by its identifier

`scan --manifest` SHALL call the app the same or moved when it is in both, new when a save that read the source `other` does not have it, and gone when its path does not exist any more. Two such apps with different identifiers SHALL be two apps.

#### Scenario: One app goes and another comes

- **WHEN** the save has `org.example.drawing`, its app was removed, and `org.example.later` was installed
- **THEN** the first one is `gone` and the second one is `new`
