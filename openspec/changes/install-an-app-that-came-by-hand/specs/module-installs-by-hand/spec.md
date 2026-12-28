## ADDED Requirements

### Requirement: The uninstall entry of the app itself brings the app

On Windows, a saved app without a package SHALL get the package that its module names for Windows with class `exact`, when its uninstall entry is the app itself. It SHALL then install as any other app of the save, whatever settings the save holds. It SHALL stay without a package unless exactly one module fits the entry by its ID, its display name or a pattern. A module with a definition for each system (`moduleSchemaVersion` 3) is outside this requirement.

#### Scenario: A new computer

- **WHEN** the save holds the uninstall entry of Example Notes, and its module names a Chocolatey package
- **THEN** `plan` shows the app with that package, and `apply` installs it from Chocolatey

#### Scenario: A save without any settings

- **WHEN** the same save holds no settings of any app
- **THEN** the app gets the same package

#### Scenario: Chocolatey is allowed only after the settings are there

- **WHEN** a first `apply` with restore puts the settings there and does not install the app, and the person then allows Chocolatey
- **THEN** the next `apply` installs the app

### Requirement: The name says whether an entry is the app itself

An uninstall entry SHALL be the app itself when its name is the ID or the display name of the module, or the last part of the ID of its package. So SHALL a name that a whole pattern of the module describes: one in `uninstallDisplayName` that goes from `^` to `$`. A version, an architecture and a language code in the name SHALL NOT count.

#### Scenario: The installer writes another name

- **WHEN** the installer of Example Notes writes "Example Notes Client 3.60", and a whole pattern of the module describes "Example Notes Client"
- **THEN** the entry brings the package

### Requirement: The version of an entry does not decide

An old version, a whole number and a pre-release or nightly suffix that is joined to the version SHALL all bring the newest released version, except that a package with a major version as the last part of its ID SHALL need an entry of that version. A word of its own, such as Beta, SHALL count as a part of the name.

#### Scenario: An older version

- **WHEN** the save holds the uninstall entry "Example Notes 6", "Example Notes 6.0.36" or "Example Notes 7.0.0-beta.80"
- **THEN** the entry brings the package, in its newest released version

#### Scenario: A package for one major version

- **WHEN** the last part of the ID of the package is 5, and the save holds the uninstall entry "Example Notes 3"
- **THEN** the entry brings nothing

### Requirement: What a save leaves out stays out

A row for an uninstall entry or for settings alone SHALL NOT install an app that `leftOut` of the save names, whoever gave the name and in any letter case. The row SHALL have no package and no offer, and SHALL say that the save leaves the app out. An earlier choice of the offer SHALL NOT change this. The settings SHALL arrive as before. A second uninstall entry that was left out alone, and another edition, SHALL NOT hold back the app that the save has.

#### Scenario: The package is left out and the entry stays

- **WHEN** `capture --update --exclude chocolatey:example-notes` takes the package out, and the save keeps the uninstall entry of Example Notes
- **THEN** `apply` on a new computer does not install Example Notes, and its row says that the save leaves it out

#### Scenario: The variant is left out

- **WHEN** the save leaves out `chocolatey:example-notes.install` and keeps the uninstall entry of Example Notes, whose module names `chocolatey:example-notes`
- **THEN** `apply` does not install Example Notes

#### Scenario: An earlier choice

- **WHEN** the save has only the settings of Example Notes and leaves out its package, and the choices of the person accept the offer from before
- **THEN** `apply` installs nothing for it

#### Scenario: Another edition is left out

- **WHEN** the save leaves out Example Notes Community Edition and has the uninstall entry of Example Notes
- **THEN** Example Notes installs

### Requirement: An app comes once

When the save has the app of an uninstall entry as another package of the same module, or that package waits in the save, the entry SHALL install nothing. Its row SHALL name that package. A package without a name SHALL NOT count, unless it is the package that the module names itself or its Chocolatey variant.

#### Scenario: Two rows of one app

- **WHEN** the save has the Winget package of Example Notes and an uninstall entry of it, and its module names a Chocolatey package
- **THEN** `apply` installs the Winget package alone

#### Scenario: A package without a name

- **WHEN** the save has the package of Example Notes Community Edition without a name, and the uninstall entry of Example Notes
- **THEN** Example Notes installs too

### Requirement: The entry finds the app on another system

On another system, an uninstall entry of a save from Windows that is the app itself SHALL be placed as the Windows package of its module: the one that the module names to install, or else the only one that it recognises its app by. The row SHALL follow the rules of an app that the save has as that package, and the package itself SHALL NOT install there.

#### Scenario: The app has a version for the system

- **WHEN** a save from Windows holds the uninstall entry "Example Notes", and the catalogue has the same app for Linux
- **THEN** `plan` and `apply` on Linux install it

#### Scenario: The module names its package only to recognise the app

- **WHEN** the module of Example Notes names no package to install on Windows and recognises the app by one Winget package
- **THEN** the entry finds the version for Linux, and on Windows it still brings nothing

#### Scenario: The app has only a replacement

- **WHEN** the catalogue has no Linux version of Example Notes and lists a replacement for its package
- **THEN** the row offers the replacement, and nothing installs before the person picks it

#### Scenario: The save leaves the package out

- **WHEN** the save leaves out the package of Example Notes and still holds its uninstall entry
- **THEN** the row on Linux installs nothing and says that the setup leaves the app out

### Requirement: Every other entry stays as it was

An uninstall entry that is not the app itself, such as another edition, an add-on or a driver, SHALL have the row of an unknown program: no package, no offer and no install. It SHALL change neither the row of an entry that is the app itself nor what an answer of the person does to that row. A package that is another edition of the app SHALL have class `lossy` in its module, and no uninstall entry SHALL bring it.

#### Scenario: An add-on

- **WHEN** the save holds the uninstall entry "Example Notes Printer Driver"
- **THEN** its row has no package and no offer, and `apply` installs nothing for it

#### Scenario: Another edition beside the app

- **WHEN** the save holds the uninstall entries "Example Notes" and "Example Notes Community Edition"
- **THEN** Example Notes installs, and leaving out its package does not change the row of the other edition

#### Scenario: The package is another edition

- **WHEN** the module of Example Notes gives its package the class `lossy`, because it is an old free edition
- **THEN** the uninstall entry "Example Notes" brings nothing

### Requirement: Settings alone bring an offer

On Windows, when a save holds the settings of an app and no app fits their module, the app SHALL have a skipped row that offers its package in `mapping.suggestions`. This SHALL hold for each module that knows its app by a path and names its own package with class `exact`. The engine SHALL NOT install the app before the person chooses it. The person SHALL choose the offer in the way of every other suggestion, and SHALL be able to take the choice back.

#### Scenario: Settings that somebody left behind

- **WHEN** a save holds only the settings of Example Notes
- **THEN** `apply` installs nothing for it, and its row offers the package of the module

#### Scenario: An entry that fits the module

- **WHEN** the save holds settings of Example Notes and the entry "Example Notes Printer Driver", and a pattern of the module fits every name that begins with Example Notes
- **THEN** the settings belong to that entry as before, and the save gives no offer

#### Scenario: The person wants the app

- **WHEN** the person chooses that offer
- **THEN** `apply` installs the package, and the row still lists the offer

### Requirement: A settings folder does not show that an app is here

For an app that this change places or offers, `plan`, `apply` and `verify` SHALL take only the uninstall list or a package manager as proof that this computer has it. They SHALL NOT take a path that a restore of the save can write. In the uninstall list, only the saved entry or an entry that is the app itself SHALL count. An app of the uninstall list SHALL NOT need Chocolatey to be seen. A plan for another computer SHALL read nothing of this one.

#### Scenario: Settings without the app

- **WHEN** a restore has put the settings of Example Notes on a computer without the app
- **THEN** `plan`, `apply` and `verify` do not say that the app is there

#### Scenario: The computer has the app from its maker

- **WHEN** the uninstall list has Example Notes, and Chocolatey is not on this computer
- **THEN** the app counts as present, nothing installs, and no command asks for Chocolatey because of it

#### Scenario: This computer has another named package

- **WHEN** a module names an exact Windows install for Example Notes and matches a second package from the same package manager, and only the second package is installed
- **THEN** a row that gets its package from the module SHALL be present and install nothing, and verify SHALL pass
- **AND** on a computer without either package the module's install SHALL remain the choice for a new installation

#### Scenario: This computer has only an add-on

- **WHEN** the uninstall list has "Example Notes Printer Driver" and not Example Notes
- **THEN** the app counts as missing

#### Scenario: A plan for another computer

- **WHEN** `plan --target windows` runs on a computer that has the app, and on one that does not
- **THEN** both plans are the same

### Requirement: The row says what a person must know

The note of the module SHALL be on the row of an app that is placed this way, and in the offer of an app that is not. A Chocolatey package that volunteers maintain SHALL be named as such there.

#### Scenario: A package of volunteers

- **WHEN** volunteers maintain the Chocolatey package of Example Notes, not its maker
- **THEN** the placed row and the offer both say so

### Requirement: Nothing else arrives on another system

On another system, an app that the save leaves out, a manual app that a person wrote and an uninstall entry that is not the app itself SHALL install nothing and offer nothing.

#### Scenario: An add-on of the app

- **WHEN** a save from Windows holds the uninstall entry "Example Notes skin pack" and the catalogue has Example Notes for Linux
- **THEN** the row brings nothing and says why

### Requirement: One module decides which app an entry is on another system

A module of the major version in the entry SHALL come first. Otherwise every module that fits the entry SHALL have the same package, or the entry brings nothing. When a module only recognises its app by a package and lists names of the uninstall list, the entry SHALL fit one of these names.

#### Scenario: Several modules fit

- **WHEN** two modules fit the entry
- **THEN** the entry is placed when both have the same package, and brings nothing when they do not

#### Scenario: Another program of the same maker

- **WHEN** a module recognises "Example Server" by its package and its name in the uninstall list, and the entry is "Example", which is also the ID of the module
- **THEN** the entry brings nothing

#### Scenario: Two versions of an app

- **WHEN** the catalogue has a module for Example and one for Example 3, and the entry is "Example 3.0.4"
- **THEN** the entry is placed as the package of Example 3

#### Scenario: What an installer adds to the name

- **WHEN** the entry is "Example Notes release 4.2 (User)" and a module has the display name "Example Notes"
- **THEN** the entry is Example Notes

### Requirement: More names count on another system

On another system, the name of an uninstall entry SHALL also count without whom the program is for, such as "(User)", and without "release" or "version" before a number. The whole ID of the package of a module SHALL count as a name of its app. An app that the save leaves out SHALL stay out under each of these names. A name that a module lists without its end SHALL NOT be enough.

#### Scenario: The left-out app has such a name

- **WHEN** the save leaves out "Example Notes (User)" and holds its uninstall entry
- **THEN** the entry brings nothing and says why

#### Scenario: Only the start of the name fits

- **WHEN** a module of Example Tools lists names that start with "Example", and the entry is "Example"
- **THEN** the entry brings nothing

### Requirement: An app without a module is found by its name on another system

On another system, an uninstall entry of a save from Windows whose name, without a version that has a dot, is the name of an app in `catalog/app-facts.json` SHALL be placed as the first Winget package of that app, when no module has the package. The rules for what the save leaves out and for doubles SHALL be the same as for an app with a module.

#### Scenario: An app that has only a replacement

- **WHEN** no module is for Example Launcher, the catalogue names it with its package and has a replacement for Linux, and the entry is "Example Launcher"
- **THEN** the row offers the replacement, and nothing installs before the person chooses

#### Scenario: A helper of that app

- **WHEN** the entry is "Example Launcher Prerequisites"
- **THEN** the row brings nothing
