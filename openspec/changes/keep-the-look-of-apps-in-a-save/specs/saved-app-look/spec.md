## ADDED Requirements

### Requirement: The answer of a capture shows what its apps look like

Each app in `appsIncluded` SHALL have `version`, `maker` and `icon` when `scan` would give them for the same app. `icon` SHALL be only in a JSON answer. The limits of `scan` for icons and makers SHALL apply. An app without a maker or an icon SHALL cause no warning and SHALL NOT change the result of the capture.

#### Scenario: The screen after a save

- **WHEN** a person saves an app whose uninstall entry names a version, a publisher and an icon
- **THEN** its entry in `appsIncluded` has `version`, `maker` and `icon`

#### Scenario: An update keeps an app that is not here

- **WHEN** `capture --update` keeps an app of the earlier save that this computer does not have
- **THEN** its entry has no `version`

### Requirement: An answer shows nothing that its file may not hold

With `--share` and `--sanitize`, no entry SHALL have a `version`. An app that only the uninstall list of Windows knows SHALL have no `maker` and no `icon` then. With `--portable`, no entry SHALL have any of the three.

#### Scenario: A file for others with an app of a company

- **WHEN** a person shares an app that no package manager knows
- **THEN** its entry has neither a maker nor an icon

### Requirement: A save holds what its apps look like

A bundle SHALL hold the maker and the icon of its apps in the folder `app-looks`, beside the manifest. It SHALL hold them also when the answer of the capture has no icons. Each icon SHALL be a PNG file that the engine wrote and named, with at most 128 pixels on a side and 64 KiB. All icons of a bundle SHALL have at most 8 MiB together.

#### Scenario: A daily copy

- **WHEN** a schedule saves an app that has an icon
- **THEN** the bundle holds the icon

#### Scenario: More icons than the limit for all

- **WHEN** the icons of the apps have more than 8 MiB together
- **THEN** the capture succeeds, and the bundle holds icons up to the limit

### Requirement: A look is no change of a save

The manifest of a bundle SHALL NOT hold a maker or an icon, so its hash stays the same when only a look changes. `scan` SHALL report no change because of a look. An engine that does not know the folder SHALL be able to open the bundle.

#### Scenario: The previous release opens a save

- **WHEN** the last engine without this change plans, previews and verifies a bundle with looks
- **THEN** each command gives the same result as for a bundle without them

### Requirement: An update keeps the looks of the earlier save

`capture --update` SHALL take a maker or an icon from the earlier save when the app stays in the save and this computer does not give that part. No limit of time SHALL make the new save lose a maker or an icon that the earlier save had.

#### Scenario: An app is only in the earlier save

- **WHEN** `capture --update` keeps an app that this computer does not have
- **THEN** the new save holds its maker and its icon from the earlier save

#### Scenario: A slow computer

- **WHEN** the time for the icons of this computer is over during an update
- **THEN** the new save still holds the icons of the earlier save

### Requirement: A kept save has the looks of its apps

When Endstate changes the apps of a kept save, an app that comes in SHALL bring its look, from this computer or from the save that it comes from. An app that goes SHALL take its look along. The looks of the other apps SHALL stay, however long their reading takes. A file of the person SHALL be kept also when an icon in it is damaged.

#### Scenario: A source does not answer during a save by hand

- **WHEN** a person saves by hand while a package manager does not answer
- **THEN** the kept save has the apps of that manager from the save before, with their makers and icons

### Requirement: A file for others holds only public looks

A bundle of `--share` SHALL hold no maker and no icon of an app that only the uninstall list of Windows knows. The files of `--portable` and `--sanitize` SHALL hold no looks.

#### Scenario: A shared save with an app of a company

- **WHEN** a person shares one app from a package manager and one that no package manager knows
- **THEN** the bundle holds the look of the first app only

### Requirement: The engine does not trust a look in a save

The engine SHALL read an icon only from a regular file in the folder `app-looks`, only within the limits for a save, and only when it is a PNG. It SHALL follow no link. It SHALL decode the icon and give a new PNG that it wrote itself. A maker SHALL be printable text of at most 256 bytes.

#### Scenario: An icon with other data in it

- **WHEN** the icon file of a save holds a text beside the picture
- **THEN** the answer has the picture, and the text is not in it

#### Scenario: An index that names another file

- **WHEN** the index of a save names a file outside the folder
- **THEN** the engine does not read that file, and the app has no icon

### Requirement: A bad look costs only itself

A look that is missing, damaged, too large, a link or there twice SHALL cause no error and no warning. The other looks of the save SHALL stay. `apply` SHALL NOT unpack the folder `app-looks`.

#### Scenario: One damaged icon

- **WHEN** a person opens a save in which the data of one icon is damaged
- **THEN** `plan` gives all other icons, and `apply` installs the apps

### Requirement: A plan and an inspection show the looks of a save

The rows of `plan` and the apps of `profile inspect` SHALL have `maker` and `icon` when the save holds them for the app. `icon` SHALL be only in a JSON answer. The icons in all rows of an answer SHALL have at most 8 MiB together, and the makers at most 1 MiB. The reading of icons SHALL end after ten seconds, or, while a save still collects settings beside it, once the save has nothing else left to do.

#### Scenario: Set up on a new computer

- **WHEN** a person plans a save on a computer that has none of its apps
- **THEN** each row has the maker and the icon from the save

#### Scenario: Many rows of one app

- **WHEN** a save has one app in thousands of rows, with an icon
- **THEN** only the first rows have the icon, up to the limit for icons
- **AND** only the first rows have the maker, up to the limit for makers
