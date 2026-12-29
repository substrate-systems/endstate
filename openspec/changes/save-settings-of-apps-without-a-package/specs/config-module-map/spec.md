## ADDED Requirements

### Requirement: A capture saves the settings of an app without a package

On Windows, a capture without a selection SHALL attach a config module to an installed app without a package that a module names, when the app's name fits one of the module's `matches.uninstallDisplayName` patterns. It SHALL then collect what the module names, with the module's `secrets` rules, as for a package. This holds for modules without a `package` detector.

#### Scenario: An app from its maker's site

- **WHEN** the list of installed software has "Example Tuner 4.6", no package manager knows it, and a module names the package `Vendor.Tuner` and the listed name `^Example Tuner`
- **THEN** the capture saves the files and the preferences that the module names
- **AND** it does not warn that the app is not known

#### Scenario: Another package with the same name

- **WHEN** an app has the package `Other.Tuner` and the name "Example Tuner 4.6"
- **THEN** the module of `Vendor.Tuner` attaches by the name when no module names `Other.Tuner`, as for the same app from the Microsoft Store
- **AND** it does not attach when another module names `Other.Tuner`, or when the name is "Example Tuner Pro 4.6"

#### Scenario: The app was removed and left its files

- **WHEN** a save has the settings of an app without a package, the app is no longer installed, and `capture --update` runs
- **THEN** the save keeps the preferences that it had, and does not take those that the app left on the computer
- **AND** files that the capture still finds are read, because their module also knows a path, and the others stay as they were

#### Scenario: An entry without a maker

- **WHEN** the entry "Example Tuner 4.6" names no maker, so the save has no row for it, and the module has preferences
- **THEN** the capture reads no preference of the app and warns `app_identity_unavailable` with the module
- **AND** in an update the row that the save has for the app stands for it, and its settings are read

### Requirement: One program has the settings of a module

On Windows, when several installed programs fit a module, its files and preferences SHALL belong to one of them: the app itself, which is a package that the module names, else a program with all of a name that the module expects; else another channel of that package; else the one with the fewest more words, then the first by name. Copies of one program SHALL count as one. Capture, plan, apply and verify SHALL use this rule. The order and the keys of the entries SHALL NOT change the result.

#### Scenario: Two programs with similar names

- **WHEN** the list of installed software has "Example Tuner 4.6" and "Example Tuner Beta 4.6", in any order, and the module expects `^Example Tuner`
- **THEN** a capture saves both apps, and the settings of the module with "Example Tuner 4.6"
- **AND** on a new computer with "Example Tuner 4.6" alone, apply writes them; on one with "Example Tuner Beta 4.6" alone, each preference is `skipped` with reason `setting_owner_unavailable`

#### Scenario: Only a longer name fits

- **WHEN** the list of installed software has "Example Tuner Beta 4.6" and no other program that fits the module
- **THEN** a capture without an earlier save saves the settings of the module with it

#### Scenario: The game store has a program with the same name

- **WHEN** the entry "Example Tuner" has the key `Steam App 12`
- **THEN** it never has settings of the module, in a capture, an update or a setup

#### Scenario: Another publisher

- **WHEN** the catalogue has a publisher for the app, and the entry "Example Tuner 4.6" shows another one
- **THEN** a capture saves the settings with this entry only when no other entry fits
- **AND** on a new computer an entry with the saved key is the app, and one with another key and another publisher is not

### Requirement: An update reads the settings of the app itself

On Windows, `capture --update` SHALL ask which program has the settings of a module on this computer now: the app itself or the uninstall entry that it has in the save, else one that can be another program, else one with a similar name. When it is less surely the app than the one in the save, the settings SHALL stay as they were, with one warning. Otherwise they SHALL be read, and it SHALL have them in the save. When no program fits, the preferences SHALL stay.

#### Scenario: The app came from elsewhere

- **WHEN** a save has the settings with the package `Vendor.Tuner`, and the app is here now by hand, from the Microsoft Store or as a package of another language, whatever its key or its source is
- **THEN** the update reads its files and its preferences, and they stay with `Vendor.Tuner`, which a setup can install

#### Scenario: The app arrived beside a similar program

- **WHEN** a save has the settings with "Example Tuner Beta 5.0", and "Example Tuner 4.6" or the package `Vendor.Tuner` is now here too
- **THEN** the update reads the settings, and the app itself has them in the save
- **AND** a setup of that save writes the preferences on a new computer that has the app

#### Scenario: The app arrived, and the save gets no row for it

- **WHEN** a save has the settings with "Example Tuner Beta 5.0", "Example Tuner 4.6" is now here too, and a package does not say which entries it has, so that `inventory_union_skipped` counts the new entry
- **THEN** the preferences stay as they were, and the warning `app_identity_unavailable` names the module

#### Scenario: Only a similar program stayed

- **WHEN** a save has "Example Tuner 4.6" with its settings, that app was removed, "Example Tuner Pro 4.6" is here, and `capture --update` runs
- **THEN** the files and the preferences stay as they were, and one warning says so and that a new save takes those of "Example Tuner Pro 4.6"
- **AND** "Example Tuner Pro 4.6" gets an entry of its own and no settings

#### Scenario: Only another channel stayed

- **WHEN** a save has the packages `Vendor.Tuner` and `Vendor.Tuner.Beta` with the settings of `Vendor.Tuner`, only "Example Tuner Beta" of the package `Vendor.Tuner.Beta` is still here, and `capture --update` runs
- **THEN** the files and the preferences stay as they were, and one warning says so

#### Scenario: Only the name of the app from another publisher

- **WHEN** a save has the package `Vendor.Tuner` with its settings, that app was removed, and the only "Example Tuner" here has another key and a publisher that the catalogue does not have for the app
- **THEN** the files and the preferences stay as they were, and one warning says so

#### Scenario: The entry of the app has a longer name

- **WHEN** a save has the package `Vendor.Tuner` with the entry "Example Tuner 4.0 (38c164933e)", and in an update only the uninstall list has that entry, with the same key
- **THEN** the update reads its files and its preferences
- **AND** it does so too when the entry has a new publisher or "Example Tuner Beta" is here as well

#### Scenario: The other program is chosen

- **WHEN** the save has the settings with "Example Tuner 4.6", and `capture --update --only` names "Example Tuner Pro 4.6" or the package `Vendor.Tuner.Beta`
- **THEN** the settings stay as they were, and one warning says so, also when "Example Tuner 4.6" is still here

### Requirement: A selection takes the settings of an app without a package only by all of its name

With `--only`, a config module SHALL attach to a chosen app without a package when the listed name is all of a name that the module expects, or when `--only` names the module too. The save SHALL then have the files and the preferences. Otherwise it SHALL have neither, and the warning `app_identity_unavailable` SHALL name the module and say how to add them.

#### Scenario: The chosen app is the app of the module

- **WHEN** `capture --only` names the app "Example Tuner 4.6" and a module expects `^Example Tuner`
- **THEN** the save has the files and the preferences of the module, and nothing of an app that was not chosen
- **AND** a version with a dot, words such as "Beta 5" after it, an architecture and the words of an installer in the name do not count

#### Scenario: Only the start of the name fits

- **WHEN** `capture --only` names the app "Example Tuner Pro 4.6" and the module expects `^Example Tuner`
- **THEN** the save has neither the files nor the preferences of the module, and a warning names it
- **AND** when `--only` names the module too and "Example Tuner" is not installed, the save has both
- **AND** when "Example Tuner" is installed, the save has the files, and a warning says to add that app for the preferences

#### Scenario: A file to share

- **WHEN** `capture --only --share` names the app "Example Tuner 4.6"
- **THEN** the file has no settings of the module, and a warning names it

### Requirement: A setup gives an app without a package its preferences back

On Windows, plan, apply and verify SHALL treat the preferences of a saved app without a package as those of a package when the app is on the computer. It SHALL be there when the list of installed software has it, or when Winget or Chocolatey has a package that the module names and the module expects all of the saved name. The row of the app SHALL then be `present`, and nothing SHALL install.

#### Scenario: The same computer

- **WHEN** a file and a preference of "Example Tuner 4.6" changed after the save, and `apply --enable-restore` runs
- **THEN** both have the saved values, and an undo brings back what was there before the run

#### Scenario: A new computer has the app

- **WHEN** a new Windows computer has the app from its maker's site or as a package that the module names
- **THEN** apply writes the files and the preferences, and the row says that the app is there already
- **AND** an entry with another key counts when it has the same name apart from a version with a dot, the architecture and the words of an installer, and no other publisher; the change `show-programs-before-the-answer` has the requirement for its row

#### Scenario: A new computer does not have the app

- **WHEN** the new Windows computer has neither
- **THEN** apply writes the files, and each preference is `skipped` with reason `setting_owner_unavailable`
- **AND** once the person installed the app, the same apply writes the preferences

#### Scenario: Another program with a similar name

- **WHEN** the new computer has "Example Tuner Pro 4.6" or "Example Tuner 2" and the save has "Example Tuner 4.6"
- **THEN** no preference is written

#### Scenario: The package of the module is another program

- **WHEN** the save has "Example Tuner Pro 4.6", the module expects `^Example Tuner`, and the new computer has the package of the module
- **THEN** the row does not say that the app is there, and no preference is written
