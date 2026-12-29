## ADDED Requirements

### Requirement: Each placed app has one outcome

An app that the catalogue places or skips SHALL have one `mapping.outcome`: `same_app`, `partial`, `stand_in`, `elsewhere`, `not_needed`, `no_match` or `unknown`. `no_match` SHALL need a statement in the catalogue. `unknown` SHALL appear only when no statement, suggestion or note explains the app.

#### Scenario: Seven apps, seven outcomes

- **WHEN** a plan holds an exact app, a lossy app, an app with a suggestion, one stated `elsewhere`, one stated `not_needed`, one stated `no_match`, and one that nothing explains
- **THEN** their outcomes are `same_app`, `partial`, `stand_in`, `elsewhere`, `not_needed`, `no_match` and `unknown`, in this order
- **AND** an app without any package name, which has no `mapping` today, gets one with `unknown`

#### Scenario: The suggestion is the same app

- **WHEN** an app has two suggestions, and the catalogue marks one of them `sameApp`
- **THEN** the outcome is `same_app`, and only that suggestion has `sameApp: true`
- **AND** choosing the other suggestion changes the outcome to `stand_in`

#### Scenario: Get it yourself, or take another app

- **WHEN** an app is stated `elsewhere` with `what` and `do`, and also has a suggestion that is another app
- **THEN** one row has the outcome `elsewhere`, both texts in `mapping.facts`, and the suggestion in `mapping.suggestions[]`
- **AND** choosing the suggestion changes the outcome to `stand_in`, and `mapping.facts` keeps only `what`

#### Scenario: An install wins over a statement

- **WHEN** an app is stated `not_needed` although a module installs it
- **THEN** it installs, with the outcome `same_app`

#### Scenario: Every target system

- **WHEN** a test catalogue states `elsewhere` for Windows, Linux and macOS, and a plan on each reads a file from another system
- **THEN** the outcome is `elsewhere` on all three
- **AND** without any statement for macOS, no app there has `no_match`

### Requirement: A row that something else explains has no outcome

`mapping.outcome` SHALL be absent when only a note explains an unsupported app, and for the reasons `excluded_by_profile`, `conflicting_choices`, `alternative_not_available`, `duplicate_package`, `ambiguous_install`, `conflicting_install_claim` and every `native_` reason except `native_preview_required`.

#### Scenario: Nothing to accept

- **WHEN** an exact native app is skipped, once with each `native_` reason except `native_preview_required`
- **THEN** it never has an outcome
- **AND** with `native_preview_required` it has `same_app`

#### Scenario: Only a note

- **WHEN** an unsupported app has a note, but no statement and no suggestion
- **THEN** it has the note and no outcome

### Requirement: Facts are separate texts

An app and each suggestion SHALL carry `facts` with the optional texts `what`, `lose`, `need`, `do` and `risk`. The engine SHALL NOT make up a missing text, and `note` SHALL stay complete. For the apps that it names in `from`, an entry of a suggestion SHALL replace the entry without `from`, `sameApp` included.

#### Scenario: One suggestion, two apps

- **WHEN** a suggestion serves two apps, has one entry with a `lose` text and one with another `lose` text and `from` for the second app
- **THEN** each app shows its own text at the suggestion
- **AND** the note of the suggestion is the same for both, and as without facts

### Requirement: A text about an install is true on each distribution

A text that says what a package does when it is installed, or what the person does after that, SHALL be true on every distribution that has the package. Where distributions differ, it SHALL name them. A text SHALL NOT name the package manager of the source system as the way to install on the target.

#### Scenario: A service that one distribution starts

- **WHEN** a package of Debian and Ubuntu starts its service at install, and the same package of Fedora does not
- **THEN** the text says that the person starts the service, except on Debian and Ubuntu

### Requirement: The catalogue check refuses faulty facts

The catalogue check SHALL refuse a `what` over 24 characters, a `name` over 60, another text over 80, formatted text, a claim without an `https` source, an unknown key, and two entries for the same app and suggestion. It SHALL refuse a statement where a module installs the app, `not_needed` or `no_match` beside a suggestion, and a statement for a distribution package that gets no row.

#### Scenario: One entry for each fault

- **WHEN** the file holds one entry with each of these faults, and one without a fault
- **THEN** the check fails and names every faulty entry, but not the good one

### Requirement: The catalogue check refuses a sentence without a page

The catalogue check SHALL refuse a publisher for an unknown module. It SHALL refuse a sentence of `leftBehind` for a name of the catalogue (`catalog:`) when neither its `source` nor the source of a stated outcome names a page.

#### Scenario: A sentence that nothing shows

- **WHEN** `leftBehind` has a note for `catalog:example` without a `source`, and the facts state no outcome for it
- **THEN** the check fails and names the entry

### Requirement: Damaged facts never stop a plan

The engine SHALL drop an entry that it cannot read, and keep the others. A missing or unreadable facts file SHALL NOT fail a plan. The file also says who publishes an app. So without it, or without an entry of it, an app that the save knows only by its uninstall entry SHALL wait for a choice instead of installing. It SHALL NOT make anything install that a complete file does not install. The warning SHALL say both.

#### Scenario: One damaged entry, then no file

- **WHEN** the facts file holds a good entry, and one with a misspelt outcome for an unsupported app that has a note
- **THEN** the good entry shows its facts, and the unsupported app has its note, but no outcome and no facts
- **AND** without the file, or with one that is not JSON, the plan succeeds and installs the same apps of a package manager

#### Scenario: The publisher of an app is damaged

- **WHEN** a save holds an app only by its uninstall entry with its maker, and the facts file has a misspelt entry for the publishers of its module
- **THEN** the row offers the app and installs nothing, and one warning says that such an app can wait for a choice
- **AND** an uninstall entry with the key of a store still installs nothing

### Requirement: A suggestion can be already here

`plan` SHALL set `installed: true` on a suggestion that it finds on this computer, also as a distribution package in its `equivalents`. Otherwise the field SHALL be absent. The mark SHALL NOT choose the suggestion.

#### Scenario: One of two Flatpak suggestions is here

- **WHEN** an app has two Flatpak suggestions, and one is installed as a distribution package from its `equivalents`
- **THEN** only that one has `installed: true`, and the app is still skipped
- **AND** neither has the field when the package manager gives no answer
- **AND** choosing the one that is here installs no second copy

### Requirement: Two apps are one only as the same package

Two apps of a file SHALL count as one only when they would become the same package on the target, also while that package waits for consent. The engine SHALL keep the first that installs, else the first that waits. The other SHALL have the reason `duplicate_package`, which means that it shares the fate of the kept app, and a note that names that app. Apps with different packages there, or with none, SHALL keep a row each.

#### Scenario: Two versions of one app

- **WHEN** a file lists two versions of an app, and the catalogue has a package for each on one target, one package for both on a second, and none on a third
- **THEN** both install on the first target, in two rows
- **AND** on the second, the later one has the reason `duplicate_package`
- **AND** on the third, both have the reason `unsupported_on_<os>`

#### Scenario: The same package waits for consent

- **WHEN** two apps would become one package that needs consent, and neither has it
- **THEN** the first has the reason `consent_required` and the second `duplicate_package`
- **AND** consent for the second alone installs it, and the first becomes `duplicate_package`

### Requirement: The package of another system decides nothing

The packages that a file has for one system SHALL decide how the app installs there. A package for another system SHALL NOT choose the installer, and SHALL NOT turn an install into a skip. A `driver` that the file names still applies, also where the system does not support it.

#### Scenario: A Homebrew cask beside a Linux package

- **WHEN** an app has a package for Linux and a `cask:` package for macOS, and `apply` runs on Linux
- **THEN** the Linux package installs, as it does without the cask
- **AND** on macOS the cask installs

#### Scenario: The catalogue gives the Linux package

- **WHEN** an app has a Windows package and a `cask:` package, and the catalogue has the same app for Linux
- **THEN** `plan` on Linux says `same_app`, and plans the install

### Requirement: The catalogue covers apps without a module, on every system

A skipped app without a saved name and without a module SHALL take the `name` of its facts entry before any name made from its package. The `leftBehind` list SHALL accept entries for `windows`.

#### Scenario: A nameless Linux package on Windows

- **WHEN** a distribution package without a saved name is planned on Windows, `leftBehind` explains it for `windows`, and its facts entry has a name
- **THEN** it is skipped with reason `unsupported_on_windows`, that note and that name
- **AND** `mapping.sourceId` keeps the package name, and no warning lists the package as unmapped
