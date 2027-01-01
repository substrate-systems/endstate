## ADDED Requirements

### Requirement: A person reads the name of a cask

The rows of `capture`, `scan`, `plan`, `apply`, `verify`, `updates` and `profile inspect` for a Homebrew cask, and the item events, SHALL show the first of these:

1. the `displayName` of the save, unless it is the token, the reference or the ID of the app
2. the name in Endstate's package catalogue for the token
3. the name in the shipped list for the token
4. a `displayName` that is the ID of the app, else the token

A package of another tap has a name by the rule for these packages.

#### Scenario: A cask in the list

- **WHEN** Homebrew lists `example-viewer`, and the shipped list has "Example Viewer" for it
- **THEN** the rows and events show "Example Viewer", and `scan` sorts the row by that name

#### Scenario: A save with a name of its own

- **WHEN** a save has the `displayName` "My Viewer" for the cask
- **THEN** `profile inspect`, `scan`, `plan`, `apply`, `verify` and `capture --update` show "My Viewer", whether the cask is installed or not

#### Scenario: Endstate's catalogue has another name than Homebrew

- **WHEN** the package catalogue has "Example Browser" for the token `example-browser`, and the shipped list has "Example Company Browser"
- **THEN** every command shows "Example Browser"

#### Scenario: A cask that the list does not have

- **WHEN** a cask is newer than the release, and neither the list nor the package catalogue has its token
- **THEN** the rows show the token, and `updates` gives no name

#### Scenario: A reference with a tap

- **WHEN** a save has the references `cask:homebrew/cask/example-viewer` and `cask:example/tools/example-viewer`, both without a `displayName`
- **THEN** the first has the name of `example-viewer`, and the second shows `example-viewer`

#### Scenario: A formula

- **WHEN** a formula has the same name as a cask in the list
- **THEN** its row keeps the name of the formula

### Requirement: A package of another tap has a short name

A cask or a formula of another tap SHALL show the `displayName` of the save, unless it is the token, the reference or the ID of the app. Without one, `capture` and `scan` SHALL show the first name that Homebrew itself gives an installed cask, when they read the installed casks anyway. In every other case the name SHALL be the last part of the reference. The reference SHALL NOT change.

#### Scenario: A cask with a name

- **WHEN** Homebrew has "Example Viewer" for the installed cask `example/tools/viewer`
- **THEN** a new save has this name as `displayName`, and `plan` and `apply` show it on a new Mac

#### Scenario: A formula, or a cask without a name

- **WHEN** the save has `example/tools/format`
- **THEN** every command shows `format`

#### Scenario: An older save

- **WHEN** a save has the whole reference as the `displayName` of the package
- **THEN** every command shows the short name
- **AND** an update writes it into a row that a capture made, and leaves the text of any other row

### Requirement: A package of another tap does not look like another app

When a package of another tap has the name of another app of the same save, or of the same list of a capture or of `updates`, it SHALL have its whole name in brackets behind it. Of two packages of a tap, the one with the shorter reference SHALL have the name alone. A `displayName` that says more than the package SHALL stay as it is, also when a capture wrote it. So two casks of one name can look alike after an update, and only their references tell them apart. This is a known limit.

#### Scenario: Homebrew's own package beside it

- **WHEN** the save has the formula `format` and `example/tools/format`
- **THEN** the rows show `format` and `format (example/tools/format)`

### Requirement: One cask that Homebrew cannot read hides no other

For a reference without a tap, Endstate SHALL call a cask not installed only when Homebrew's list of the installed casks does not have its token. A cask whose version Homebrew does not say SHALL count as installed, with a version that is not known. The other casks SHALL keep their versions. Beside a cask of a tap that is not trusted, Homebrew gives no version of any cask. This is a known limit.

#### Scenario: A damaged cask beside a healthy one

- **WHEN** Homebrew cannot read the installed cask `example-worn`, and `example-notes` is installed too
- **THEN** `plan`, `apply` and `verify` find both installed for references without a tap, and `rollback` can remove `example-notes`
- **AND** a new save has the version of `example-notes` and none for `example-worn`
- **AND** `updates` checks `example-notes`, and names `example-worn` as not checked, with the reason `no_version`

#### Scenario: A cask of a tap that is not trusted

- **WHEN** an installed cask is of a tap that Homebrew does not trust
- **THEN** every installed cask counts as installed, with its tap and without a version

### Requirement: A former name means the renamed cask

When Homebrew gives an installed cask a new name, it leaves a link under the former one in its folder of casks. Endstate SHALL take such a link for a former name of the cask that it leads to, and for no cask of its own. A reference with the former name SHALL mean this cask, when it has the same tap or none. A link that leads to nothing is no cask. A link to anything else, or a folder that Endstate cannot read, SHALL count as a cask whose tap is not known.

#### Scenario: The commands

- **WHEN** Homebrew renamed the installed cask `example-notes` to `example-notes-desktop`
- **THEN** a new save, `scan` and `updates` have one row for it and no warning, and the reference has the new name
- **AND** `plan`, `apply` and `verify` find `cask:example-notes` installed, with the version of the cask
- **AND** `rollback` of a run that installed `cask:example-notes` removes the cask

### Requirement: Homebrew says what a name means today

A reference that the list of installed packages does not have can mean one that is there under another name. Before `apply` installs and before `rollback` removes, Endstate SHALL ask Homebrew for the name of today. What is installed under it is present, and `rollback` SHALL remove it by that name. A name that Homebrew does not know is missing. Without an answer, `apply` SHALL fail for it and `rollback` SHALL leave the run open. A tap that is not there or not trusted SHALL NOT stop an install.

#### Scenario: The person has the cask under its new name

- **WHEN** a save has `cask:example-notes`, which Homebrew now calls `example-notes-desktop`, and the person installed `example-notes-desktop`
- **THEN** `apply` calls it present and installs nothing
- **AND** `rollback` of this run leaves it

#### Scenario: A cask that got a new name in its tap

- **WHEN** a run installed `cask:example/tools/example-notes`, and the tap now calls it `example-notes-desktop`
- **THEN** `rollback` removes `example/tools/example-notes-desktop`

#### Scenario: Many names at once

- **WHEN** `plan` or `verify` has names that the list does not have
- **THEN** it asks Homebrew once for all of them, and one by one only when that has no answer and they are at most five
- **AND** more names then count as missing

### Requirement: Only a new package counts as installed by the run

An install that ends without an error can have installed nothing. `apply` SHALL record a cask, or a package of a tap, as installed by the run only when Homebrew did not have it before and has it after. When it was there, the row SHALL be `present`. When it is not there afterwards, the row SHALL be `failed`.

#### Scenario: Homebrew installs nothing

- **WHEN** `brew install --cask example-viewer` ends without an error, and Homebrew does not list the cask
- **THEN** the row is `failed`, and `rollback` does not know the cask

### Requirement: An update takes a former name for the cask

This holds while Homebrew has a link under the former name. `scan` SHALL show one app for a renamed cask that the save has under that name. `capture --update` SHALL give this row the reference of today, keep its ID and add no second row. A cask that is left out under a former name SHALL stay out. When the save has the cask under both names, the row with the former one SHALL leave as the second row of one cask does, else both SHALL stay.

#### Scenario: An older save with both names

- **WHEN** an earlier engine saved `cask:example-notes` and `cask:example-notes-desktop` for one cask, and Homebrew has the link
- **THEN** an update on this computer leaves only the row with the new name
- **AND** a row that a person wrote or named stays, and `scan` calls it `gone`

#### Scenario: The cask came under its new name, so there is no link

- **WHEN** the save has `cask:example-notes`, and `cask:example-notes-desktop` was installed under this name
- **THEN** `plan`, `apply` and `verify` find the reference of the save installed
- **AND** `scan` calls its row `gone` and shows the installed cask as another app
- **AND** an update adds a second row for it, also when the former name was left out, and later updates keep both

### Requirement: A failed question is no answer

When Homebrew does not answer a question that a reference needs, nobody knows whether its package is installed. `verify` and the check at the end of `apply` SHALL then fail for it and not call it missing, except when they ask for the names of today of more than five references: these count as missing. `rollback` SHALL leave the package in `failedRefs` and the run open for another try. `updates` SHALL give no list. `plan` and the preview of `apply` MAY still call the package missing.

#### Scenario: Homebrew does not answer

- **WHEN** Homebrew fails to list the installed casks
- **THEN** `verify` fails for the cask with the reason `install_failed` and says that the list was not finished

### Requirement: A cask of another tap keeps its tap

`capture`, `scan` and `updates` SHALL name an installed cask of another tap with its tap, in the reference and as the ID of a new save. A cask of Homebrew's own tap SHALL have its token alone. A cask with its tap SHALL NOT get a name from the package catalogue or the shipped list. When Homebrew does not say which tap a cask is from because the question failed, the answer SHALL NOT have the cask, and the source `brew` SHALL have failed.

#### Scenario: Another app under the same token

- **WHEN** the cask `example-viewer` of the tap `example/tools` is installed, and Homebrew's own tap has another app as `example-viewer`
- **THEN** a new save has the reference `cask:example/tools/example-viewer`
- **AND** no row shows the name of the other app

#### Scenario: Homebrew cannot read the cask any more

- **WHEN** Homebrew lists the cask and leaves it out of the list with taps
- **THEN** a new save has the token alone
- **AND** `capture` and `scan` warn `capture_cask_unreadable`, and say that another Mac can get another app of the same name

### Requirement: An update keeps a tap that Homebrew cannot name

When Homebrew does not name the tap of an installed cask, `scan` and `capture --update` SHALL take it for the one cask with this token in the save: an app, a left-out one or one that waits. The update SHALL keep its reference and add no second row. With more than one such cask in the save, or none, the installed one SHALL have its token alone.

#### Scenario: A cask that Homebrew cannot read for a while

- **WHEN** the save has `cask:example/tools/example-viewer`, and Homebrew lists `example-viewer` without its tap
- **THEN** `scan` shows one app for it, with the change `not_checked` and the reason `no_version` when Homebrew does not say its version either
- **AND** after an update the save has the same reference, once, with the same `displayName`

### Requirement: An update takes out the second row of one cask

When a save of this computer has a cask with its token alone and with its tap, and the installed cask is the one with the tap, `capture --update` SHALL take out the row with the token alone, and `scan` SHALL show one row. It SHALL do so only for a row that a capture made and that has no name of its own. Any other row SHALL stay.

#### Scenario: After the repair

- **WHEN** an earlier engine added `cask:example-viewer` to a save with `cask:example/tools/example-viewer`, and Homebrew can read the cask again
- **THEN** an update leaves only the row with the tap

### Requirement: A reference with a tap means only the package of that tap

Homebrew keeps one package of a token, from any tap. A reference with a tap, of a cask or of a formula, SHALL mean only the package of that tap, and `homebrew/cask` and `homebrew/core` are the taps of Homebrew itself. `plan`, `apply` and `verify` SHALL give the same answer, also after an install in the same run. `scan` compares the save with what is installed, and differs where this specification says so.

#### Scenario: Homebrew's own cask under the token

- **WHEN** the save has `cask:example/tools/example-viewer`, and the Mac has Homebrew's own `example-viewer`
- **THEN** `plan` and `verify` call the cask missing, and `scan` calls it `gone`
- **AND** `apply` tries to install it, and the row is `failed` when Homebrew keeps its own

### Requirement: Another package under the token is no success

When Homebrew keeps the package of another tap instead of the one to install, the install SHALL have failed. When Homebrew does not say from which tap an installed package is, `plan`, `apply` and `verify` SHALL NOT call a reference with a tap installed. `scan` differs: it takes such a cask for the one of the save.

#### Scenario: Homebrew keeps the other cask

- **WHEN** `apply` installs `cask:example/tools/example-viewer`, and Homebrew's own `example-viewer` is still the installed one after it
- **THEN** the row is `failed`

### Requirement: A rollback removes only the package that the run installed

`rollback` SHALL remove a cask or a formula only when it is from the tap that the run installed it from: the one of the reference, else the one in the record of the run, else Homebrew's own. Any other package of the name SHALL stay, also when Homebrew does not name its tap. The answer SHALL name it with `package_left` and the reason, and the run SHALL count as undone. `apply` SHALL record the tap when a reference has none and Homebrew took another one than its own.

#### Scenario: A package that the person replaced

- **WHEN** a run installed `cask:example-viewer`, and the person replaced it with `cask:example/tools/example-viewer`
- **THEN** `rollback` leaves the cask on the Mac, and `package_left` says that it is from another tap
- **AND** the same holds the other way round, and for a formula

#### Scenario: Homebrew does not answer for a while

- **WHEN** Homebrew fails to name the taps during a `rollback`
- **THEN** the package stays, `failedRefs` has it, and there is no `package_left`
- **AND** the next `rollback` takes the same run and removes the package

#### Scenario: The run got its package from another tap

- **WHEN** `apply` installs a reference without a tap, and Homebrew takes the package from `example/tools`
- **THEN** the record has this tap, and `rollback` removes the package

#### Scenario: The record of an earlier engine

- **WHEN** a record has no tap for such a package
- **THEN** `rollback` reads the record, leaves the package and names it

#### Scenario: A name that Homebrew's list does not have

- **WHEN** the reference has no tap, and is an alias or a former name of an installed package
- **THEN** `rollback` asks Homebrew which package it is, and removes that one only when it is from the right tap

#### Scenario: A preview

- **WHEN** `rollback --dry-run` runs
- **THEN** it does not ask Homebrew, and can name a package that the rollback then leaves

### Requirement: An older save still means the installed cask

A save that has only the token of an installed cask of another tap SHALL mean this cask. `scan` SHALL show one app, and `apply` and `verify` SHALL find it installed. `capture --update` SHALL add the tap to the reference and keep the ID. A left-out cask SHALL stay out. A save that names a tap SHALL NOT mean a cask of Homebrew's own tap.

#### Scenario: A save with both casks

- **WHEN** a person added `cask:example-viewer` to a save with `cask:example/tools/example-viewer`, and only the second one is installed
- **THEN** `scan` calls the second one installed and the first one not, and an update keeps two apps
- **AND** `verify` passes both, because the token alone means the installed cask. This is a known limit

#### Scenario: An update of an older save

- **WHEN** the save has `cask:example-viewer`, and Homebrew has it from the tap `example/tools`
- **THEN** `scan` calls it the same app, and none is `gone` or `new`
- **AND** after an update the save has it once, as `cask:example/tools/example-viewer`

### Requirement: A token alone installs the cask of Homebrew's own tap

On a Mac without the cask, a token alone SHALL mean the cask of Homebrew's own tap, and `apply` SHALL install that one, as before. It can be another app, and the save does not say so.

#### Scenario: An older save on a new Mac

- **WHEN** an older save has `cask:example-viewer` for the cask of the tap `example/tools`, and `apply` runs on a new Mac
- **THEN** it installs the `example-viewer` of Homebrew's own tap
- **AND** a save that was made or updated on the old Mac with this engine names the tap, and installs the right cask

### Requirement: An update without a name says so

`updates` reads no save. Without a name in the package catalogue and in the shipped list, its row for a cask SHALL have no `name`.

#### Scenario: The list does not have the cask

- **WHEN** Homebrew offers an update for a cask that neither of the two has
- **THEN** the row has the reference and no `name`

### Requirement: A warning has the name of the row

A warning of `capture --update` that two apps can be one, the warning about apps that wait in a save, and the list of apps that a save could not read SHALL show the name that the row of the cask has.

#### Scenario: A similar app stays in the save

- **WHEN** an app is left out, and the cask `example-viewer` with a similar name stays
- **THEN** the warning says "Example Viewer (example-viewer)"

### Requirement: Two casks do not look alike

Where casks share a name in the package catalogue or in the shipped list, without regard to capitals, one SHALL have it alone: the one of the package catalogue, else the one with the shortest token. Each other one SHALL have its token in brackets behind the name, in every answer. A name that the person wrote in the save SHALL stay as it is.

#### Scenario: An older version beside the newest one

- **WHEN** the shipped list has "Example Safe" for `example-safe` and for `example-safe@7`
- **THEN** every command shows "Example Safe" and "Example Safe (example-safe@7)"

### Requirement: The name of a cask decides nothing

A new save SHALL have the token as the `displayName` of a cask of Homebrew's own tap. IDs, refs, exclusions, the comparison with a save, updates and the settings of an app SHALL NOT depend on the shipped name, and neither SHALL `kind`: a cask is an app.

#### Scenario: A cask that the person left out

- **WHEN** the person left out the cask `example-viewer`, whatever `displayName` the save had for it, and Nix has a package `example-viewer` at the next `capture --update`
- **THEN** the app stays out of the save

#### Scenario: A name that ends like that of a tool

- **WHEN** the list has "Example SDK" for a cask
- **THEN** its row has no `kind`, also when the save names no `driver` for it

### Requirement: An update keeps a better name

`capture --update` SHALL keep the `displayName` of a saved app when Homebrew gives only the token of a cask and the saved name is not the ID of the app. An app that the save has without a package had the name of its file or its place. When Homebrew brings it now, it SHALL have the name of the cask, in `scan` too.

#### Scenario: The save has a name

- **WHEN** a save has the `displayName` "My Viewer" for the cask `example-viewer`, and the person updates the save
- **THEN** the save still has "My Viewer"

### Requirement: A release has the names of the casks

The release build SHALL put the first name of each cask in Homebrew's public list into the same file as the descriptions, by the token. The names SHALL NOT change how many descriptions the file has.

#### Scenario: Homebrew's list has names for only a few casks

- **WHEN** the release build finds far fewer names than casks usually have
- **THEN** the build gives a warning, and the release still has the descriptions

### Requirement: Names cost nothing when nobody needs them

The engine SHALL ask neither Homebrew nor a server for a name. It SHALL read the names at most once per run, and only for a cask without a name of its own in the save, or for the casks of a Mac that also has an app without a package, so that no two share a name. A file that is absent, damaged or without names SHALL change nothing but the names.

#### Scenario: A list without names

- **WHEN** the file has no names, as in the repository and in older releases
- **THEN** the command succeeds, and the rows show the tokens
