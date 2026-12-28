## ADDED Requirements

### Requirement: The icon of a Windows program comes from the first place that has one

The engine SHALL use the icon that the uninstall entry names. When it cannot be read, the engine SHALL look, in this order, at the icon of Windows Installer for the product, the start menu entry of the program, and the only program in its own folder that has its name. An app of the Store SHALL have the logo that its package names.

#### Scenario: The uninstall entry names no icon

- **WHEN** an uninstall entry names no icon, and the start menu has an entry with the name of the program
- **THEN** the app has the icon of the start menu entry

#### Scenario: Several programs could be meant

- **WHEN** nothing but the folder of the program is left, and two programs in it fit the name
- **THEN** the app has no icon

#### Scenario: A folder that programs share

- **WHEN** the uninstall entry names the folder of all programs as its own
- **THEN** the engine takes no icon from it

### Requirement: The icon of a Linux app comes from the computer

An installed Linux app without a picture in its package SHALL have the one of its desktop entry. An app that is not installed, and a suggestion for another app, SHALL have the picture that the lists of apps on the computer hold. Only `plan` and `apply --dry-run` SHALL send `icon` in a suggestion.

#### Scenario: A person comes from Windows

- **WHEN** `plan --json` suggests an app of Flatpak that the list of its remote on this computer shows with a picture
- **THEN** the suggestion has `icon`

### Requirement: A file for others has no picture that the person chose

With `--share` and `--sanitize`, the engine SHALL take no icon from a desktop entry or a start menu entry, and none for an app that no package manager knows.

#### Scenario: A person wrote a desktop entry of their own

- **WHEN** a person shares an app whose desktop entry in their own folder names one of their pictures
- **THEN** the file for others does not hold that picture

### Requirement: No icon is fetched

The engine SHALL NOT ask a server for an icon. The rules for icon files SHALL hold for each place, also for a start menu entry, a desktop entry and the manifest of a Store package.

#### Scenario: A start menu entry leads to a share

- **WHEN** the start menu entry of a program names a target on another computer
- **THEN** the engine does not contact it, and takes no icon from there
