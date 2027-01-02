## ADDED Requirements

### Requirement: An app of a setup can carry a link

An app MAY have `download` with `url`, `sha256`, `kind`, `version`, `program` and `signer`. The engine SHALL accept only `https` addresses without user, query and fragment, only `kind` `zip`, and only a relative `program` that ends in `.exe` and stays inside the archive.

#### Scenario: A program outside of the archive

- **WHEN** `program` has a path that leads out of the archive
- **THEN** the row has state `not_supported`

### Requirement: The server that a person sees is the one that is asked

The name of the server that a row shows, the one in the approval and the one that the engine asks SHALL have the same letters. The engine SHALL refuse an address whose server has a character other than an ASCII letter, a digit, `-`, `.`, `_` or, in a number, `:`, before and after it decodes the address. This SHALL hold for `url`, for the page and for each redirect. A name that starts with `xn--` SHALL be shown as it is written.

#### Scenario: A letter that looks like another one

- **WHEN** the address of an app has an encoded letter of another alphabet in the name of its server
- **THEN** the row has state `not_supported`, and no server is asked

#### Scenario: A name of another alphabet

- **WHEN** the server of an app has a name that starts with `xn--`
- **THEN** the row shows this name, and the engine asks the server with this name

### Requirement: A link that the engine cannot use spoils nothing

An app SHALL be one to install by hand, with state `not_supported`, when its `download` breaks a rule, has a field or kind that the engine does not know, or when the app has no page on a public `https` address. The rest of the setup SHALL work. No command SHALL look for an app with `download` on a network share.

#### Scenario: A kind of a later version

- **WHEN** a setup has an app with `kind` `msi`
- **THEN** its row has state `not_supported` and the page that the setup names, and the other apps install

#### Scenario: An address with a query

- **WHEN** the address of an app has a query
- **THEN** its row has state `not_supported`, and the engine asks no server

#### Scenario: The path of the app is on a network share

- **WHEN** an app with `kind` `msi` has a `manual.verifyPath` on a network share, and the person runs `apply` or `verify`
- **THEN** the engine does not contact that server, and the row has the reason `network_path_not_checked`

### Requirement: A link stands alone

An app with `download` SHALL have no other way to install. When it also names a package or a package manager, the row SHALL have state `not_supported`, and neither the link nor the package SHALL install. No saved choice and no module SHALL give such a row a package.

#### Scenario: A package beside the link

- **WHEN** a setup has an app with a link and a Winget package, and the person applies the whole setup
- **THEN** neither installs, and the row says that it names both

### Requirement: The rows of a setup are compared with each other first

The engine SHALL compare all rows of the setup that share an ID, an address or a checksum, before `--only` leaves any out. When they are the same in everything but the ID and the name, the first one SHALL count and the others SHALL have state `same_as` with its ID. Otherwise each of them SHALL have state `conflict`, and the message SHALL name them all. No later rule SHALL make such a row one that can be approved.

#### Scenario: Two programs out of one archive

- **WHEN** two apps of a setup have the same address and checksum and another program
- **THEN** both rows have state `conflict`, also when Endstate installed one of them before, and also with `--only` for one of them

#### Scenario: One app under two names

- **WHEN** two apps differ only in the ID and the name
- **THEN** the first one can be approved, and the second one says that it is the same app

### Requirement: Each row says which app it is on this computer

The engine SHALL compare each other row with the active installations. The first rule that fits SHALL decide: the same checksum and program and a passing program check is `present`; the same checksum and program and a failing check is `changed`; a shared ID, address or checksum is `unclear`; an existing folder at the place is `folder_exists`; everything else is `can_install`. Only `can_install` SHALL be open to an approval.

#### Scenario: The person changed the app

- **WHEN** a library in the folder of an installed app is another one than Endstate wrote
- **THEN** the row has state `changed` with the folder, and `apply` writes nothing

#### Scenario: A new version under the same ID

- **WHEN** a setup names another checksum for the ID of an installed app
- **THEN** the row has state `unclear`, and the message names both, each with the host of its address

#### Scenario: On Linux

- **WHEN** a setup with such an app is opened on Linux
- **THEN** the row has state `other_system`, and it does not count as failed

#### Scenario: A save with a password, and one from another system

- **WHEN** a person opens a save with `unlock`, or has one that was made on another system
- **THEN** the row says the same as for the ordinary save of this system, and while the save is locked no command says anything of its apps or asks for an address

### Requirement: A check tells the same as the plan

`plan`, `apply` and `verify` SHALL use the same state of a row with a link. `verify` SHALL pass only `present`.

#### Scenario: The program was replaced

- **WHEN** the program file is another one than Endstate wrote
- **THEN** `verify` fails for this app, although a file with that name is there

### Requirement: Nothing installs without an approval of its own

`apply` SHALL install an app from a link only when `--links` names its ID, its name, its address, its checksum, its program, its version, its publisher and its page as the setup has them, which is each value of the setup that the row shows. Without a full match the row SHALL be left out with `link_not_approved`, and the engine SHALL ask no server for it. The engine SHALL take no approval out of a setup, a save or a saved choice.

#### Scenario: Another program of the same archive

- **WHEN** the approval names another program than the setup
- **THEN** the app is left out with `link_not_approved`

#### Scenario: The setup changed after the person looked

- **WHEN** the address, the name, the publisher, the page or the version of the app in the setup is another one than in the approval
- **THEN** the app is left out with `link_not_approved`, and no server is asked

#### Scenario: A whole setup

- **WHEN** a person applies a whole setup without `--links`
- **THEN** each app from a link is left out with the reason, and nothing is downloaded

### Requirement: The person sees what they approve

A client SHALL show all apps from links on one screen, each with its own tick, and SHALL install the ticked ones with the button of the setup. No tick SHALL be set beforehand, and the client SHALL offer no way to tick all of them at once. Each app SHALL show its name, the host, the whole address, the page, the program and what the setup says about the publisher.

#### Scenario: Three apps from links

- **WHEN** a person opens a setup with three such apps and ticks one
- **THEN** the button installs that one, and the client writes an approval for it alone

### Requirement: The screen hides no limit

The screen SHALL say that nobody checked these programs. It SHALL tell what the setup says about a publisher apart from what Windows found. It SHALL open a page only when the person asks for it. For an app that cannot be approved, or that failed, it SHALL show the reason and the page that the setup names.

#### Scenario: The maker replaced the file

- **WHEN** an app fails because the file at its address is another one
- **THEN** the screen says so, and offers the page

### Requirement: An update of a save keeps the links that it has

An update of a save SHALL keep each link that the save has already, also one that the engine cannot use, with every part as it is written. Only a "No", an app that changed, was removed or was forgotten, or an address that holds a login SHALL take it out. No package of this computer SHALL come into the row of such an app.

#### Scenario: A field of a later version

- **WHEN** a save has a link with a field that the engine does not know, and the person updates the save
- **THEN** the save still has this field, and the row still has state `not_supported`

### Requirement: The next save takes only a link that worked

A save SHALL take `download`, the page and the display name from the record of an active installation when the person answered "Yes" and the program check passes. Otherwise it SHALL have only the page and the part to install by hand, unless the updated save has the link. This SHALL hold for each such app, in a new save and in an updated one. The answer of `capture` SHALL name each app whose link stays out, with the reason: no answer, "No", changed, or gone.

#### Scenario: Never started

- **WHEN** a person installs an app from a link, does not answer and makes a save
- **THEN** the save has the app as one to install by hand, and the answer says that the link waits

#### Scenario: The app updated itself

- **WHEN** the person answered "Yes", and the program file is another one now
- **THEN** the save has the page and no link, and the answer says that the app changed
