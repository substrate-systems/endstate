## ADDED Requirements

### Requirement: LibreOffice preferences are read strictly

The engine SHALL read a `libreoffice-xcu` preference only from a regular UTF-8 file within the size limit of the other formats that it understands in full. It SHALL accept only an `item` with a path, one `prop` with a name and `oor:op="fuse"`, and one plain `value` of the declared type. Otherwise it SHALL read no preference of the app and SHALL warn `setting_unreadable`.

#### Scenario: A file that LibreOffice wrote
- **WHEN** the file holds declared preferences beside set members, localized values, lists and nil values
- **THEN** capture SHALL read the declared preferences and no other value

#### Scenario: A file that is not understood
- **WHEN** the file has a DOCTYPE, CDATA, an entity other than the five of XML, another meaning of a namespace prefix, an unknown element or attribute, too many items or too deep nesting
- **THEN** capture SHALL read no preference of the app and SHALL warn `setting_unreadable`
- **AND** apply SHALL fail each preference of the app with `setting_unreadable` and SHALL NOT write
- **AND** the messages of capture, plan, apply, verify and undo SHALL say that one start and close of LibreOffice can write the file anew, that a setting that LibreOffice cannot read is lost then, and then to try again

#### Scenario: A property stands twice
- **WHEN** two items or nested nodes name the same path and property
- **THEN** the file SHALL count as not understood

#### Scenario: One declared preference has another shape
- **WHEN** a declared preference is finalized, has a type attribute, is nil, is spelled another way, stands in a nested node or holds text that is not of its type
- **THEN** the file SHALL count as not understood for all preferences of the app

#### Scenario: A value outside the bounds
- **WHEN** a declared integer is outside its bounds
- **THEN** that preference alone SHALL stay behind with `setting_unreadable`
- **AND** no message SHALL say that a start of LibreOffice helps

#### Scenario: A large file
- **WHEN** a file within the size limit holds many comments, languages or properties
- **THEN** the work of reading SHALL grow with its size and not with the square of it

### Requirement: Writing keeps the rest of the file

Apply SHALL change only the text of the named value, or add one item before the end of the root element. Every other byte SHALL stay, with order, comments, line ends and encoding. It SHALL record the earlier value first and SHALL write through a temporary file and an atomic rename.

#### Scenario: A value is present
- **WHEN** apply changes a present value
- **THEN** only the bytes between `<value>` and `</value>` SHALL differ

#### Scenario: A value is absent
- **WHEN** apply sets a preference that the file does not hold
- **THEN** it SHALL add one item in the form that LibreOffice writes, with the line end of the file

#### Scenario: Undo
- **WHEN** undo runs and the file did not change after apply
- **THEN** the file SHALL have its earlier bytes

#### Scenario: Undo after LibreOffice wrote the file again
- **WHEN** LibreOffice started and closed between apply and undo
- **THEN** undo SHALL give back the earlier value or remove the item, and SHALL keep what LibreOffice wrote

#### Scenario: No profile yet for a distribution package
- **WHEN** a distribution package on Linux provides LibreOffice and the file does not exist
- **THEN** apply SHALL create it in the form that LibreOffice writes and accepts on its first start
- **AND** undo SHALL remove it when no item is left in it

#### Scenario: No profile yet on Windows, for the Flatpak or for the Nix package
- **WHEN** LibreOffice is installed on Windows, as a Flatpak or as the Nix package and the file does not exist
- **THEN** apply SHALL NOT create it
- **AND** each preference SHALL report `skipped` with `app_migration_pending`, and one warning SHALL say to start LibreOffice once, close it and apply again
- **AND** on Linux that warning SHALL name the copy to start

#### Scenario: Another copy beside a Flatpak that never ran
- **WHEN** a snap, a Nix program or a distribution package of LibreOffice is there beside the Flatpak, and the Flatpak has no settings file
- **THEN** plan and apply SHALL warn `two_copies_installed` with the name of the other copy, also when every preference waits
- **AND** a start of the copy that the waiting warning names SHALL let the next apply write the preferences

#### Scenario: LibreOffice is not installed yet
- **WHEN** a plan or a dry run would install LibreOffice and its file does not exist
- **THEN** the warning SHALL say that apply installs it first and SHALL NOT say to start it

#### Scenario: The file goes away before the write
- **WHEN** the file is there at the check and gone at the write
- **THEN** apply SHALL NOT create it

#### Scenario: LibreOffice runs
- **WHEN** LibreOffice runs during apply or undo
- **THEN** no preference SHALL be written and each one that differs SHALL report `app_running`

### Requirement: Security settings cannot be declared

Catalogue validation SHALL accept for `libreoffice-xcu` only listed preferences, each a group and a bare property name, the types `boolean` and `integer`, the file of the normal user profile on Windows or Linux, and a module with `portableSettingsRequireAppClosed`.

#### Scenario: A module names a security setting
- **WHEN** a module declares macro security, a trusted place, a trusted author, a password or the macro recorder
- **THEN** validation SHALL fail and name the setting

#### Scenario: A module names a property that is not listed
- **WHEN** a module declares a property that is not listed, in a group that holds a listed one
- **THEN** validation SHALL fail and name the setting

#### Scenario: A module names another file or another type
- **WHEN** a module declares a file outside the normal user profile, or a type other than the two
- **THEN** validation SHALL fail and name the setting

### Requirement: Values from outside the file are out of sight

The engine SHALL look only at the person's file. It SHALL NOT look for a moved profile, and it SHALL NOT claim that a value of the installation, a policy or dconf does not override the preference.

#### Scenario: The installation finalizes a value
- **WHEN** the installation finalizes a declared preference and LibreOffice drops the written item at its next write
- **THEN** a later `verify` SHALL report the preference as different
- **AND** its message SHALL say that the app or an administrator has its own value or that it was reset, and SHALL NOT say that the engine saw it

### Requirement: The LibreOffice module carries chosen preferences

The `libreoffice` module SHALL declare only preferences that a person sees and chooses and that mean the same on Windows and Linux. It SHALL NOT declare a path, an account, a name, a recent file, a macro or a security setting.

#### Scenario: A person moves from Windows to Linux
- **WHEN** a transfer holds LibreOffice preferences from Windows
- **THEN** apply SHALL write them to the profile of the Flatpak, or of the distribution package that the module names

#### Scenario: A capture from a distribution package
- **WHEN** the package catalogue names an installed package of LibreOffice
- **THEN** capture SHALL list LibreOffice and read its preferences
