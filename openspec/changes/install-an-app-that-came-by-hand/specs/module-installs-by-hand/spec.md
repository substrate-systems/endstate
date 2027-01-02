## ADDED Requirements

### Requirement: The uninstall entry of the app itself brings the app

On Windows, a saved app without a package SHALL get the package that its module names for Windows with class `exact`, when its uninstall entry is the app itself and shows the maker of the app. It SHALL then install as any other app of the save, whatever settings the save holds. It SHALL stay without a package unless exactly one module fits the entry by its ID, its display name or a pattern. A module with a definition for each system (`moduleSchemaVersion` 3) is outside this requirement.

#### Scenario: A new computer

- **WHEN** the save holds the uninstall entry of Example Notes with its maker, and its module names a Chocolatey package
- **THEN** `plan` shows the app with that package, and `apply` installs it from Chocolatey

#### Scenario: A save without any settings

- **WHEN** the same save holds no settings of any app
- **THEN** the app gets the same package

#### Scenario: Chocolatey is allowed only after the settings are there

- **WHEN** a first `apply` with restore puts the settings there and does not install the app, and the person then allows Chocolatey
- **THEN** the next `apply` installs the app

### Requirement: A name alone never installs

An uninstall entry SHALL install an app without a question only when its name is the one of the app, its key is not the one of a store or of a web page, and its publisher is one that the catalogue names for the module. An entry without a publisher SHALL NOT install it. This SHALL hold on Windows and on another system, and for each module and each program of the facts. No other evidence in a save SHALL count as much.

#### Scenario: The entry has no publisher

- **WHEN** a setup that a person wrote has the entry "Example Notes 3" without a publisher
- **THEN** the row asks whether this is the app, and nothing installs without the answer

### Requirement: Two writings of a publisher are one publisher

Publishers SHALL be compared without letter case, signs, spaces, the start of a web address (`http://`, `https://`, `www.`), a mail address in angle brackets and the legal form at the end, such as "Inc.", "GmbH" or "Ltd".

#### Scenario: A legal form

- **WHEN** the catalogue names "Example Org", and the entry has the publisher "EXAMPLE ORG, Inc."
- **THEN** the entry installs the app

#### Scenario: A web address

- **WHEN** the catalogue names "Example community, https://www.example.org", and the entry has "Example community, www.example.org"
- **THEN** the entry installs the app

### Requirement: One judgement says whether an entry is a program

When the name of an uninstall entry fits a program, one judgement SHALL say whether the entry is that program. The install, the check whether the app is here, the double, the left-out app, the explanation, the offer and the link of settings SHALL all use it. In a new save and in `scan`, only the key of a store or of a web page SHALL speak against an entry, so that a publisher costs no settings there.

#### Scenario: Another program with the name is here

- **WHEN** a save holds Example Notes, and this computer has only a web page, a Steam game or a program of "Other Ltd" with that name
- **THEN** `plan`, `apply` and `verify` do not take the app for present, and give the answer that a computer without that program gets

### Requirement: The judgement has four degrees

An entry SHALL be *another program* with the key of a store or of a web page, and with a different publisher and more in its name than the program. It SHALL be *doubtful* when only its publisher is different. It SHALL be *named* when it shows no publisher or none is known, and *proven* with a known publisher. Known are the publishers in the catalogue and the one that the save holds for the app.

#### Scenario: Another program of another maker

- **WHEN** the entry is "Example Notes Printer Driver" of "Other Ltd"
- **THEN** its row is the one of an unknown program, and it holds no settings of Example Notes

#### Scenario: A copy without a publisher is here

- **WHEN** a save holds Example Notes, and the uninstall list of this computer has "Example Notes 3" without a publisher
- **THEN** the app counts as present, and nothing installs a second time

### Requirement: The key of a store or of a web page comes first

An entry with a key of Steam (`Steam App` and a number), of GOG (a number and `_is1`) or of a page that a browser shows as an app (32 hexadecimal digits) SHALL never install an app. A damaged or missing facts file SHALL NOT change that.

#### Scenario: A game with the name of an app

- **WHEN** the entry is "Example Notes" with the key "Steam App 1234567" and the publisher of the app
- **THEN** on Linux the row says that Steam installed it, and on Windows the row offers the app; neither installs it

### Requirement: The name without the maker is a question

An entry with the right name and another publisher, with none, or for a module without a known publisher SHALL give an offer. Its row SHALL ask whether this is the app that the person had, and SHALL say that another app can have the same name. Nothing SHALL install before the person chooses. When the install needs a consent, that consent SHALL be the choice, with the same note.

#### Scenario: Another maker

- **WHEN** the catalogue says that "Example Org" publishes Example Notes, and the entry "Example Notes 3" is published by "Other Ltd"
- **THEN** the row is skipped and offers Example Notes, with the question whether it is the app that the person had
- **AND** `apply` installs it only after the person chooses it

#### Scenario: No publisher

- **WHEN** the entry "Example Notes 3" has no publisher, or the catalogue names none for its module
- **THEN** the row gives the same offer

### Requirement: A different publisher is a question

A maker can change its name, and the catalogue can be wrong. So a doubtful entry SHALL be a question to the person and never a verdict, where the catalogue has an install for this system. Its row SHALL hold no description of the app before the answer.

#### Scenario: A maker with a new name

- **WHEN** the catalogue names "Example Org" for Example Notes, and the entry "Example Notes 3" has the publisher "Example Foundation"
- **THEN** its row asks whether this is the app that the person had

### Requirement: The answer to a question counts for everything

A doubtful entry SHALL have one row, with the question. When the person chooses the app, that row SHALL be the app for the install, the settings, the check and the undo, as with a known publisher. The choice is the one that `--choices` holds: the offer, or the consent that the app needs. `--only` alone SHALL NOT be the choice, because a client names every chosen row there.

#### Scenario: The person says yes

- **WHEN** a save has "Example Notes 3" of "Example Foundation" with its settings, and the choices name the offer
- **THEN** `apply` installs Example Notes and restores the settings, with or without `--only` and the row
- **AND** the outcome is `complete`

#### Scenario: A new maker for each module

- **WHEN** a save has an entry of each module of the catalogue, all with a new publisher
- **THEN** the plan has as many rows as with the known publishers, and with the answers it installs and restores the same

### Requirement: Doubtful settings wait for the answer

While nobody has chosen the app of a doubtful entry, neither the app nor the settings that only this entry can hold SHALL come, and the note of the row SHALL say so. With `--only` and that row, a warning SHALL say it too. An answer that leaves the app out, or that names an offer that does not exist, SHALL hold the settings back too, and the row SHALL say so. A module that `--only` names itself SHALL bring its settings without an answer, and so SHALL `restore`.

#### Scenario: No answer

- **WHEN** `apply --enable-restore` runs on that save without choices
- **THEN** nothing installs, no settings file is written, and the outcome is `partial`

#### Scenario: Only the row

- **WHEN** the same run has `--only` with the row
- **THEN** a warning `only_settings_left_out` names the module of the settings

### Requirement: The best row holds the settings

A package, and an entry that is named or proven, SHALL hold the settings of a module before a doubtful entry, and that one before an entry of a store that has a question. Settings that only the entry of a store can hold SHALL come without an answer, as settings without an app do.

#### Scenario: Two entries with the name

- **WHEN** a save has Example Notes of "Example Org" and Example Notes of "Other Ltd", with settings
- **THEN** the settings belong to the first one and come with it

### Requirement: The saved key shows the app again

An entry with the key of the saved entry and with its publisher or its name without the version SHALL be that app: on this computer, in `scan` and in `capture --update`. The update SHALL take the new publisher. Another key and another publisher SHALL NOT be it.

#### Scenario: The maker changed after the save

- **WHEN** a save has Example Notes of "Example Org", and the uninstall list has the same key and name and the publisher "Example Foundation"
- **THEN** `apply` installs nothing, `scan` gives one row with `same`, and `capture --update` writes "Example Foundation" without a warning

### Requirement: Another program has a row of its own

When something speaks against an entry with the name of an app, its row SHALL name no module and hold nothing that the catalogue says about the app. Where the module installs the app, the row SHALL hold the question, with a `mapping.sourceId` of its own. Elsewhere it SHALL be the row of an unknown program. It SHALL stay beside a package of the app, and when the save leaves that package out.

#### Scenario: The app itself is in the save

- **WHEN** a save has the package of Example Notes of "Example Org", and an entry "Example Notes" of "Other Ltd"
- **THEN** the package installs, and the entry has a row of its own with the question

### Requirement: The name says whether an entry is the app itself

An uninstall entry SHALL be the app itself when its name is the ID or the display name of the module, or the last part of the ID of its package. So SHALL a name that a whole pattern of the module describes: one in `uninstallDisplayName` that goes from `^` to `$`. A version, an architecture and a language code in the name SHALL NOT count.

#### Scenario: The installer writes another name

- **WHEN** the installer of Example Notes writes "Example Notes Client 3.60", and a whole pattern of the module describes "Example Notes Client"
- **THEN** the entry brings the package

### Requirement: An app comes in the language of its entry

When an app has a Windows package for each language, an uninstall entry on Windows SHALL bring the package of the language code in its name. When no package has that language, the row SHALL be a question that names the language and says that the English package comes. An entry without a language code SHALL bring the package that the module names. The package of each language SHALL be the app of the module in a save, in a choice and on every system.

#### Scenario: The language has a package

- **WHEN** the save holds "Example Browser (x64 de)" with the known publisher, and the app has a package for "de"
- **THEN** that package installs without a question

#### Scenario: The language has no package

- **WHEN** the save holds "Example Browser (x64 bo)" with the known publisher, and the app has no package for "bo"
- **THEN** nothing installs, and the row asks whether the English package comes

#### Scenario: A save of the new computer

- **WHEN** a save has the app as its package for "en-GB", and Linux or macOS opens it
- **THEN** the app of the module comes there, as for the package that the module names

#### Scenario: The setup has the app in another language

- **WHEN** the save also has the app as the package of another language, or leaves that package out
- **THEN** the entry installs nothing, and the note names that package

### Requirement: The version of an entry does not decide

An old version, a whole number and a pre-release or nightly suffix that is joined to the version SHALL all bring the newest released version, except that a package with a major version as the last part of its ID SHALL need an entry of that version. A word of its own, such as Beta, SHALL count as a part of the name.

#### Scenario: An older version

- **WHEN** the save holds the uninstall entry "Example Notes 6", "Example Notes 6.0.36" or "Example Notes 7.0.0-beta.80"
- **THEN** the entry brings the package, in its newest released version

#### Scenario: A package for one major version

- **WHEN** the last part of the ID of the package is 5, and the save holds the uninstall entry "Example Notes 3"
- **THEN** the entry brings nothing

### Requirement: What a save leaves out stays out

A row for an uninstall entry or for settings alone SHALL NOT install an app that `leftOut` of the save names, whoever gave the name and in any letter case. The row SHALL have no package and no offer, and SHALL say that the save leaves the app out. An earlier choice of the offer SHALL NOT change this. The settings SHALL arrive as before. A second uninstall entry that was left out alone, another edition, and another program with the name of the app SHALL NOT be the left-out app.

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

#### Scenario: Another program has the name of the left-out app

- **WHEN** the save leaves out the package of Example Notes of "Example Org" and holds the entry "Example Notes" of "Other Ltd"
- **THEN** the row does not say that the setup leaves it out, and asks whether it is Example Notes

### Requirement: An app comes once

When the save has the app of an uninstall entry as another package of the same module, or that package waits in the save, the entry SHALL install nothing. Its row SHALL name that package. A package without a name SHALL NOT count, unless it is the package that the module names itself or its Chocolatey variant. An entry that something speaks against SHALL have a row of its own beside that package.

#### Scenario: Two rows of one app

- **WHEN** the save has the Winget package of Example Notes and an uninstall entry of it, and its module names a Chocolatey package
- **THEN** `apply` installs the Winget package alone

#### Scenario: A package without a name

- **WHEN** the save has the package of Example Notes Community Edition without a name, and the uninstall entry of Example Notes
- **THEN** Example Notes installs too

### Requirement: The entry finds the app on another system

On another system, an uninstall entry of a save from Windows that is the app itself SHALL be placed as the Windows package of its module: the one that the module names to install, or else the only one that it recognises its app by. The row SHALL follow the rules of an app that the save has as that package, and the package itself SHALL NOT install there.

#### Scenario: The app has a version for the system

- **WHEN** a save from Windows holds the uninstall entry "Example Notes" with its maker, and the catalogue has the same app for Linux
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

For an app that this change places or offers, `plan`, `apply` and `verify` SHALL take only the uninstall list or a package manager as proof that this computer has it. They SHALL NOT take a path that a restore of the save can write. In the uninstall list, only the saved entry or an entry with the name of the app itself that nothing speaks against SHALL count. An app of the uninstall list SHALL NOT need Chocolatey to be seen. A plan for another computer SHALL read nothing of this one.

#### Scenario: Settings without the app

- **WHEN** a restore has put the settings of Example Notes on a computer without the app
- **THEN** `plan`, `apply` and `verify` do not say that the app is there

#### Scenario: The computer has the app from its maker

- **WHEN** the uninstall list has Example Notes, and Chocolatey is not on this computer
- **THEN** the app counts as present, nothing installs, and no command asks for Chocolatey because of it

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

On another system, the name of an uninstall entry SHALL also count without whom the program is for, such as "(User)", and without "release" or "version" before a number. Text in square brackets at the end of a name, such as "[Supporter Edition]", SHALL NOT count either. The whole ID of the package of a module SHALL count as a name of its app. An app that the save leaves out SHALL stay out under each of these names. A name that a module lists without its end SHALL NOT be enough.

#### Scenario: The left-out app has such a name

- **WHEN** the save leaves out "Example Notes (User)" and holds its uninstall entry
- **THEN** the entry brings nothing and says why

#### Scenario: The edition stands in brackets

- **WHEN** the entry is "Example Notes [Supporter Edition]" and the catalogue has Example Notes for Linux
- **THEN** the entry is Example Notes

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

### Requirement: A program that no package names has a name of the catalogue

On Linux, an uninstall entry of a save from Windows SHALL also find its program when no package installs it on Windows. When a module without such a package lists names of the uninstall list, the entry SHALL fit one of them and SHALL be the app itself.

The row SHALL follow the rules of an app with a package.

`mapping.sourceId` of such a row SHALL be `uninstall_list:` and the key of its entry, so that each row has its own.

#### Scenario: The module has the app for Linux

- **WHEN** the module of Example Sync names no Windows package and has an exact install for Linux, and the entry is "Example Sync 14.2" with its maker
- **THEN** `plan` and `apply` on Linux install it, and on Windows the row stays as it was

### Requirement: The facts of the catalogue describe a program without a module

A program without a module SHALL be found by an entry of `catalog/app-facts.json` that says how the uninstall list shows it: its names, its key, or both. Each of them SHALL describe the whole text. A module whose name and maker the entry has SHALL come first, and after it an entry of the facts. A module of which the entry has only the name SHALL come last, with its offer.

#### Scenario: The catalogue only explains the program

- **WHEN** the facts of the catalogue list "Example Disk Tool" with its maker and a note for Linux
- **THEN** the row is skipped with `unsupported_on_linux`, the outcome that the catalogue states and the note

#### Scenario: A part of a program

- **WHEN** the entry is "Example Studio Renderer", the module lists names that start with "Example Studio", and the facts list the renderer as a part
- **THEN** the row says that the part comes with Example Studio, and offers no install of Example Studio

#### Scenario: A game that a store installed

- **WHEN** the key of the entry is "Steam App 1234567"
- **THEN** the row says that the game comes back through Steam, whether or not the save has Steam

#### Scenario: A trademark sign in the name

- **WHEN** the facts list "Example Runtime", and the entry is "Example(R) Runtime 2.1" or "Example™ Runtime"
- **THEN** the row is the one of Example Runtime

#### Scenario: Two parts with one explanation

- **WHEN** a save has two driver packages that one entry of the facts explains
- **THEN** each of them has its own row and its own `mapping.sourceId`

### Requirement: An explanation needs the name, and no store or web page against it

What the catalogue says about a program, its replacement and its description SHALL go to an uninstall entry by name only when nothing speaks against that entry. Where Endstate installs no package of the program on this system, another publisher alone SHALL NOT speak against it, because a maker can change its name. A program in `listed` that names a publisher SHALL still need that publisher. The entry of a store or of a web page SHALL get nothing of a known program there.

#### Scenario: The same name from another maker

- **WHEN** the catalogue has only an explanation or a replacement for Example Studio of "Example Org", and an entry "Example Studio" is published by "Other Ltd"
- **THEN** its row has the explanation or the replacement, and nothing installs without a choice

#### Scenario: The entry of a web page

- **WHEN** the catalogue only explains Example Studio, and a browser wrote the entry "Example Studio" for a web page
- **THEN** its row says that Endstate does not know the program

#### Scenario: The entry has no publisher

- **WHEN** the entry "Example Studio" has no publisher
- **THEN** its row says what the catalogue says about Example Studio, and nothing installs

### Requirement: Settings alone bring an offer on Linux too

When a save from Windows holds settings of a module and no app of the save uses them, and the catalogue has an install of that module for Linux, the save SHALL have a row for the app. The engine SHALL NOT install it before the person chooses it, and the row SHALL say that the save does not show the app. When the person takes the app, its settings SHALL come in the same run.

#### Scenario: The settings of a command line tool

- **WHEN** a save from Windows holds the settings of Example Prompt and no row for it, and the catalogue has it for Linux
- **THEN** `plan --target linux` has a skipped row for Example Prompt with an offer, and the module of the settings names that row
- **AND** the text of the plan says that the setup does not show that the person had it, and that it comes only by choice

#### Scenario: The person takes the offer

- **WHEN** the choices name that offer
- **THEN** `plan --target linux` installs Example Prompt and restores its settings

#### Scenario: A module without an install

- **WHEN** the catalogue has no install of the module for this system
- **THEN** the save has no row for it, as before

### Requirement: An offer for settings asks at most one question

An install that needs a question of its own, about its licence or about a missing part, SHALL ask that question, and the answer SHALL also be the choice. No row SHALL appear for settings when another row installs the same package. When this computer has the app already, `plan` and `apply` SHALL show it as present and ask nothing.

#### Scenario: The app is not free software

- **WHEN** the install of the app needs consent to its licence
- **THEN** the row has the reason `unfree_consent_required`, and that consent installs the app
