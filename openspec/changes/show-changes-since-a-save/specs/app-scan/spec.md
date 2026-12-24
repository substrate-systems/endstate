## ADDED Requirements

### Requirement: A person can see the apps without saving

`scan` SHALL list the apps that a `capture` of everything would save now, each with source, reference, name and version when known. It SHALL NOT write a save or change the baseline, an app or a setting. It SHALL NOT start a request to the internet of its own. Runtimes and Endstate itself SHALL have no row. `commands.scan` SHALL advertise it.

#### Scenario: Before the first save

- **WHEN** a person has no save and `scan` runs
- **THEN** the apps are listed
- **AND** no row has a `change`, and the answer has no `changes`

#### Scenario: The same apps as a save

- **WHEN** `scan` and `capture` run one after the other on an unchanged computer
- **THEN** both name the same apps with the same versions
- **AND** an app that is found only by its program has a row in `scan`, and only its settings in the save

### Requirement: A row says where the app came from

`source` and `ref` of a row SHALL name the package manager that the installed app came from and its name there. When a setup would install the app from another place, `saved` SHALL have the `source` and `ref` of the save. An app that no package manager installed SHALL have the source `uninstall_list` when that list of Windows has it, and `other` otherwise.

#### Scenario: A mapped package of the distribution

- **WHEN** an app came from dnf and the catalogue would install it as a Flatpak
- **THEN** its row has the source `dnf` and the name of the dnf package
- **AND** `saved` names the Flatpak when the app is in the save

#### Scenario: An app that a person installs by hand

- **WHEN** a manifest names no package for an app, but how a person installs it
- **THEN** its row has the source `by_hand` and the ID of the app as `ref`

#### Scenario: No Nix and no Flatpak on the computer

- **WHEN** a person without Nix and Flatpak installs a mapped app with apt after the save
- **THEN** the app has the source `apt` and is `new`

### Requirement: Apps that only a module knows are a group of their own

An app that no package manager knows, and whose settings a module saves, SHALL have one row with `group` `manual`. The engine SHALL find it by its uninstall entry, else by the path of its program, and SHALL NOT start it. A settings file SHALL NOT count as the app. Its version SHALL come only from the uninstall list. `updates` SHALL NOT name such an app anywhere.

#### Scenario: An app from its maker's website

- **WHEN** an app has an uninstall entry that a module names, and no package manager knows it
- **THEN** its row has `group` `manual` and the version of that entry
- **AND** `updates` has it neither in `updates` nor in `notChecked`

#### Scenario: Only the settings are left

- **WHEN** the app was removed and its settings file is still there
- **THEN** the app is `gone` when the save has it with its uninstall entry, and has no row otherwise

#### Scenario: Installed after the save

- **WHEN** the app has an uninstall entry, and a save of this computer that read the uninstall list names neither the app nor its module
- **THEN** the app is `new`

#### Scenario: Found only by its program

- **WHEN** the program of a module is there and the uninstall list has no entry for it
- **THEN** the row has the source `other` and no version
- **AND** in a comparison it is `not_checked`, and never `new` or `gone`

### Requirement: A row says whether the app is on this computer

A row SHALL have `installed` `true` when the engine found the app on this computer, and `false` when the app is gone. When the engine cannot say, the row SHALL NOT have the field.

#### Scenario: A save from another computer

- **WHEN** an app of the save is installed, and the save is from another computer
- **THEN** its row is `not_checked` and has `installed` `true`

#### Scenario: The source of a saved app does not answer

- **WHEN** the save has an app from Flatpak, and Flatpak fails
- **THEN** its row is `not_checked` and has no `installed`

### Requirement: A scan can say what changed since a save

`scan --manifest <file>` SHALL compare the apps with that save and SHALL also list the apps that are gone. A file that cannot be read SHALL fail the run with the error codes of `verify`. Changes SHALL NOT change the exit code. `savedAt` and `sameComputer` SHALL be absent when the save does not say when, or on which computer, it was made.

#### Scenario: A gone app

- **WHEN** an app of the save is not installed
- **THEN** it has a row with its saved name and version and the `change` `gone`

#### Scenario: A save from an older version

- **WHEN** the save does not name its computer
- **THEN** the answer has no `sameComputer`, and the installed apps are `not_checked` with the reason `older_save`

### Requirement: The answer says what was not read

`sources` SHALL have one entry for each source of the system, with the status `succeeded`, `not_available`, `not_checked` or `failed`. `not_available` SHALL mean that the computer lacks the source: it is not installed, it was removed or forbidden, or Winget answers and no app is from the Store. `not_checked` SHALL mean that the engine skipped the source by its own rule. A failed source SHALL have a reason, and SHALL NOT stop the others.

#### Scenario: One package manager fails

- **WHEN** Chocolatey fails and Winget answers
- **THEN** the Winget apps are listed and the status of `chocolatey` is `failed`

#### Scenario: A computer without the Store

- **WHEN** Winget has no source for the Store, or names no app of it while it names others
- **THEN** the status of `msstore` is `not_available`, and a capture gives no warning for it

### Requirement: The packages of the distribution are counted

`systemPackages` SHALL be the number of installed distribution packages that a person chose and that are no app of Endstate. It SHALL be absent when the engine cannot count them, and never 0 for that reason.

#### Scenario: Packages of the distribution

- **WHEN** a person installed twelve packages with dnf that the catalogue does not map
- **THEN** `systemPackages` is 12 and none of them has a row

### Requirement: An app shows its icon and maker when they are on the computer

`scan` SHALL give `icon` and `maker` from data that is already on the computer. The icon SHALL be a PNG of at most 128 pixels on each side and 64 KiB, as a data address. When an app has none, the field SHALL be absent, without a warning. All icons of one answer SHALL be at most 8 MiB.

#### Scenario: A Windows app with an uninstall entry

- **WHEN** the uninstall entry names an icon and a publisher
- **THEN** the row has `icon` and `maker`

#### Scenario: An app without an icon

- **WHEN** no icon of an app can be found
- **THEN** its row has no `icon`, and the run succeeds

### Requirement: A package manager that Endstate needs is marked

A row SHALL have `neededByEndstate` `true` when its app is App Installer, which has Winget, or Chocolatey. All other rows SHALL NOT have the field.

#### Scenario: Chocolatey among the apps

- **WHEN** Chocolatey is installed, or is gone since the save
- **THEN** its row has `neededByEndstate`, so that the app offers neither to remove it nor to install it again

### Requirement: Icon files are read as untrusted data

The engine SHALL NOT run an icon file or load it as a program. It SHALL read only a regular file on a local drive, and SHALL open it only when no part of its path leads to the network. A link of a package manager SHALL end inside the folders of that manager. It SHALL read at most 1 MiB for one icon, and SHALL check the size of the picture before it decodes it. It SHALL write a new PNG and SHALL NOT pass SVG on. A bad file SHALL only cost the icon.

#### Scenario: An icon on a network share

- **WHEN** an uninstall entry names an icon on another computer
- **THEN** the engine does not open it, and the row has no `icon`

#### Scenario: A local path that leads to a share

- **WHEN** a part of the path is a link or a junction to a share, or the drive is mapped to one
- **THEN** the engine does not contact the share, and the row has no `icon`

#### Scenario: A picture that claims a huge size

- **WHEN** a small icon file says that it has 60,000 by 60,000 pixels
- **THEN** the engine does not decode it, and the scan succeeds

#### Scenario: A link that leaves its folder

- **WHEN** an exported Flatpak icon is a link to a file in the home folder of the person
- **THEN** the engine does not read that file
