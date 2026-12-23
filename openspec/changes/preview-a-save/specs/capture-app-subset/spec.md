## ADDED Requirements

### Requirement: Capture can leave out named apps and settings

`capture --exclude <id[,id,...]>` SHALL save everything that the same capture would save without the option, except the named items. An app ID SHALL leave out the app, and the files and preferences of each module of which every owner is left out, also when a folder matches that module. A module ID SHALL leave out the files and the preferences of that module and SHALL keep its app. Distribution packages, Flatpaks and Store apps SHALL be apps like all others here.

#### Scenario: An app without its settings

- **WHEN** `capture --exclude apps.example-editor` runs and the app is installed
- **THEN** the save holds the app, and no file and no preference of `apps.example-editor`

#### Scenario: Everything else stays

- **WHEN** `capture --exclude example-notes` runs on Linux
- **THEN** the other apps and packages, the settings found by folder and the desktop settings are the same as in a capture without the option

#### Scenario: An excluded app takes its folder settings with it

- **WHEN** an excluded app has a module that a folder on the computer also matches
- **THEN** the save does not hold the settings of that module

#### Scenario: Two copies of one app

- **WHEN** one app is installed from two package managers and one of the two copies is excluded
- **THEN** the save holds the other copy and the settings of the app
- **AND** when both copies are excluded, the save holds neither of them nor the settings

#### Scenario: A narrowed list never removes apps elsewhere

- **WHEN** one capture excludes an app and another excludes only a module
- **THEN** only the manifest of the first has `additiveOnly: true`

### Requirement: The package, else the name, says who owns settings

An app SHALL own the settings of each module that names its package. A package that no module names SHALL count as an edition of the package before its last dot. When no module names the package either way, the app SHALL own the module that has its whole name or its ID, or that declares its name in the list of installed software. No other resemblance SHALL count. `capture --exclude`, `apply --only` and the owners in `plan --target` SHALL use this one rule.

#### Scenario: A copy from another store

- **WHEN** `capture --exclude` names an app whose name is that of a module that does not know its package, and no other app owns the module
- **THEN** the save holds neither the app nor the settings of that module

#### Scenario: A similar name

- **WHEN** the only owner of a module is excluded, and an app that stays has a similar name
- **THEN** the settings leave the save, and no warning names the other app

### Requirement: The result says when settings do not follow the left-out app

When a module of a left-out app stays because another app owns it too, the result SHALL have a warning that names the module and that app. A preference of a left-out app SHALL go to an owner that stays and whose package the module names. Without one it SHALL leave the save, and a warning SHALL name the module. Other exclusions SHALL have no warning.

#### Scenario: Another app uses the settings too

- **WHEN** the list of installed software holds "Example Folder 2024" and "Example Folder 2025", one module declares both names, and `capture --exclude` names the first
- **THEN** the save holds the 2025 app and the settings, and a warning names the module and the app that keeps them

#### Scenario: A preference that a restore cannot give back

- **WHEN** `capture --exclude` names the copy whose package the module names, and the copy that stays has only the name of the module
- **THEN** the files of the module stay, its preferences leave the save, and a warning names the module

### Requirement: An exclusion is checked and combines with the other options

`--exclude` SHALL follow the token rules of `--only` and SHALL apply after it. An unknown ID or an empty value SHALL fail with `MANIFEST_VALIDATION_ERROR` before anything is written. With `--update`, an ID that only the earlier capture holds, also only in a preference, SHALL be known, and the result SHALL NOT keep the item. When nothing is left to save, the run SHALL fail with `CAPTURE_FAILED` on every system and SHALL NOT change a file. `commands.capture.flags` SHALL list the option.

#### Scenario: An unknown ID

- **WHEN** `capture --exclude` names an ID that is no detected app, no catalogue module and not in an earlier capture
- **THEN** the run fails with `MANIFEST_VALIDATION_ERROR`, names the ID and writes nothing

#### Scenario: Only the earlier capture holds the app

- **WHEN** `capture --update --exclude example-notes` runs, the earlier capture holds that app, and it is no longer installed
- **THEN** the run succeeds, and the result holds neither the app nor its preferences

#### Scenario: The earlier capture holds the excluded settings

- **WHEN** `capture --update --exclude apps.example-editor` runs and the earlier capture holds the app and preferences of that module
- **THEN** the result holds the app and none of these preferences
