## ADDED Requirements

### Requirement: Apply resolves apps for the host OS through the catalogue

The engine SHALL resolve package identities through the catalogue for plan, apply, verify and rebuild.
A foreign capture SHALL supply only its source identity. An authored manifest MAY declare a direct host reference.
An exact mapping SHALL be the default. A lossy mapping or alternative SHALL require a destination choice.
On Windows a single unambiguous Winget identity MAY supply the target. An unresolved item SHALL report a skip reason.

#### Scenario: A mapped app installs through the host's channel
- **WHEN** a Windows capture is applied on Linux and an app's winget ref matches a module whose `platforms.linux` is `exact` with `install.driver: "flatpak"`
- **THEN** apply SHALL install the module's `install.ref` through the Flatpak lane
- **AND** the app's action SHALL carry a `mapping` with class `exact` and the module id

#### Scenario: An unmapped app is skipped, never guessed
- **WHEN** an app matches no module, or its module has no `platforms.linux` or declares it `unsupported`
- **THEN** apply SHALL report the app `skipped` with reason `unsupported_on_linux` and SHALL NOT install anything for it

#### Scenario: Identities that match
- **WHEN** an app has a winget, Chocolatey or `platforms.<os>.install` ref, or a `sourceInventory` name that a module lists in `platforms.<os>.equivalents`
- **THEN** resolution SHALL match the module through that identity only

#### Scenario: An app without package identity
- **WHEN** an app has no package ref (found only in the Windows uninstall list)
- **THEN** apply SHALL report it `skipped` with reason `no_package_identity`

#### Scenario: A lossy app carries the module's note
- **WHEN** an app resolves to a module whose `platforms.linux.class` is `lossy`
- **THEN** apply SHALL show the note and skip the package until the user approves that mapping

#### Scenario: A substitute is a separate choice
- **WHEN** a destination selects a listed alternative for a source identity
- **THEN** apply SHALL install the catalogue target once and SHALL NOT copy the source application's preferences

#### Scenario: An app with a ref for the host keeps it
- **WHEN** an app already declares `refs.linux`
- **THEN** apply on Linux SHALL use that ref and driver unchanged, without a `mapping`

#### Scenario: A Linux capture applied on Windows
- **WHEN** an app with only `refs.linux: "ripgrep"` is applied on Windows and the ripgrep module has no `platforms.windows` but one `matches.winget` entry
- **THEN** apply SHALL install `BurntSushi.ripgrep.MSVC` through winget
- **AND** a module with several `matches.winget` entries and no `platforms.windows.install` SHALL give a skip with reason `ambiguous_install`

#### Scenario: An existing Windows manifest on Windows
- **WHEN** a manifest whose apps all name `refs.windows` is applied on Windows
- **THEN** apply SHALL act on every app unchanged, without a `mapping`

#### Scenario: Two captures resolve to one package
- **WHEN** a Windows app and a WSL app in one manifest resolve to the same host package
- **THEN** apply SHALL install it once and SHALL report the later app `skipped` with reason `duplicate_package`
- **AND** a `sourceInventory` package that resolves to an already placed package SHALL add nothing

#### Scenario: Unmapped source inventory is visible
- **WHEN** a `sourceInventory` package matches no module's `equivalents` and no package catalogue alias with an install for the host
- **THEN** apply SHALL warn `source_inventory_unmapped` and SHALL NOT install it

#### Scenario: A package catalogue alias places an inventory package
- **WHEN** a `sourceInventory` package matches no module but a package catalogue entry names it in `aliases` for its manager
- **THEN** the plan SHALL give an exact install of the entry's Nix attribute
- **AND** it SHALL warn nothing for that package

#### Scenario: A package that stays behind says why
- **WHEN** a source package has no install on the host and `leftBehind` in `catalog/alternatives.json` names it for that OS
- **THEN** the plan SHALL skip it with reason `unsupported_on_<os>` and the listed note
- **AND** a `sourceInventory` package SHALL NOT also appear in `source_inventory_unmapped`
- **AND** the note of a module that claims the package and is unsupported SHALL win over the listed note

#### Scenario: A library is a dependency by its section
- **WHEN** a `sourceInventory` package has no mapping, claim, suggestion or `leftBehind` note, and `sourceInventorySections` files it under `libs`, `oldlibs`, `libdevel`, `fonts` or `debug`, with any archive-area prefix ignored
- **THEN** the plan SHALL list it in one `source_inventory_dependencies` warning and SHALL NOT install it
- **AND** it SHALL NOT list it in `source_inventory_unmapped`
- **AND** the warning SHALL NOT make the outcome `partial`
- **AND** the package name SHALL NOT decide the class

#### Scenario: A capture without sections keeps its old reading
- **WHEN** a manifest has no `sourceInventorySections`, or none for a package
- **THEN** the plan SHALL treat each unexplained package as `source_inventory_unmapped`

#### Scenario: A capture records the section of each package
- **WHEN** a Debian-family capture reads the package list through its package discovery and writes `sourceInventory`
- **THEN** it SHALL also write `sourceInventorySections` for the packages whose section it read
- **AND** it SHALL leave the field out when it read no section
- **AND** `capture --update` SHALL keep the sections of a manager that it did not read

#### Scenario: An inventory package needing consent is skipped with the reason
- **WHEN** a lossy or unfree module claims a `sourceInventory` package and the choices give no consent for it
- **THEN** the plan SHALL skip it with reason `consent_required` or `unfree_consent_required` and name the module once
- **AND** it SHALL install the module's package once the choices give `allowLossy` or `allowUnfree` for any package that the module claims

#### Scenario: An unfree app that is already installed needs no consent
- **WHEN** a module's install needs unfree consent and the host's package manager lists a distribution package of the app as installed
- **THEN** plan and apply SHALL report the app `present` without `allowUnfree` in the choices
- **AND** they SHALL ask for the consent when the package manager gives no answer

#### Scenario: A package with only a counterpart offers it
- **WHEN** a `sourceInventory` package or app has no install on the host and `catalog/alternatives.json` lists counterparts for it
- **THEN** the plan SHALL skip it with reason `unsupported_on_<os>`, list the counterparts as `mapping.suggestions` and give a note
- **AND** it SHALL install a counterpart only when the choices name it in `alternative`
- **AND** the installed counterpart SHALL be an app row of its own, and its mapping (class, `sourceId`, `alternative`, note) SHALL join to that row by the row's ID on plan, apply and verify
- **AND** the note SHALL say that a counterpart installing through PackageKit needs an administrator step

#### Scenario: A missing module catalogue is an error for a foreign manifest
- **WHEN** the module catalogue cannot be reached and the manifest holds an app with a reference for another system only, or a `sourceInventory` and no app with a reference for this system
- **THEN** plan, apply and verify SHALL fail with `MODULE_CATALOG_UNAVAILABLE`
- **AND** when the catalogue folder is missing, the remediation SHALL point to the release archive
- **AND** when the folder exists but loads no modules, the message SHALL say it could not be loaded and the remediation SHALL name the folder as damaged or unreadable
- **AND** a manifest whose apps all have a reference for this system SHALL keep working without a catalogue, with its `sourceInventory` reported unmapped

#### Scenario: The Endstate desktop app is never claimed present
- **WHEN** a manifest names the Endstate desktop app and the engine runs on Linux or Darwin
- **THEN** plan and verify SHALL skip it with reason `unsupported_on_<os>` and the note of `apps.endstate`
- **AND** they SHALL NOT report it `present`

#### Scenario: The dry run previews the resolution
- **WHEN** `apply --dry-run` runs on the target host
- **THEN** it SHALL resolve the apps exactly as a real apply would and show each action's `mapping` and every skip
- **AND** it SHALL install nothing and write no separate report

### Requirement: Catalogue modules declare their cross-OS mapping as data

A module MAY declare `platforms.<os>` for `windows`, `linux` or `darwin`, with `class`, `install`, `equivalents`, `note`, `restore` and `verify`. Validation SHALL require `class`, and `note` for `lossy` or `unsupported`. `install` SHALL be optional. `platforms.windows` SHALL NOT declare `restore` or `verify`. An `install` driver SHALL be one its OS runs. `equivalents` SHALL be accepted only under `linux`.

#### Scenario: A lossy mapping without a note is rejected
- **WHEN** a module declares `platforms.linux.class: "lossy"` without `note`
- **THEN** catalogue validation SHALL fail and name the module

#### Scenario: A driver or entry the OS cannot run is rejected
- **WHEN** a module declares `winget` or `chocolatey` outside `windows`, `brew` outside `darwin`, `flatpak` outside `linux`, or a registry entry under another OS
- **THEN** catalogue validation SHALL fail and name the module

#### Scenario: A module names the copies that Endstate does not manage
- **WHEN** a module declares `otherCopies` outside `linux`, without any of `snap`, `nix` and `folder`, with a slash in `snap` or `nix`, or with a `folder` that is not a path below the home directory
- **THEN** catalogue validation SHALL fail and name the module

### Requirement: Install claims are unique and decide the class

An app's class SHALL come only from matched modules that declare `install`. Catalogue loading SHALL report an error diagnostic for two modules that declare `install` and claim the same source identity with different install refs for one OS. Apply SHALL skip such an app with reason `conflicting_install_claim` and SHALL NOT pick a winner. Validation SHALL require a Flatpak module's restore targets to sit under `~/.var/app/<ref>/`.

#### Scenario: A config-only module shares an identity
- **WHEN** `git` declares `install` and `git-bash` declares only `restore`, and both match `Git.Git`
- **THEN** validation SHALL pass and the app's class SHALL come from `git` alone

#### Scenario: Conflicting claims are reported and never decided at run time
- **WHEN** two modules match the same winget ref and declare different `platforms.linux.install.ref`
- **THEN** catalogue loading SHALL report a `conflicting_install_claim` error naming both modules
- **AND** apply on Linux SHALL skip the app with reason `conflicting_install_claim`

### Requirement: Native writes require a matching administrative transaction

The engine SHALL limit native writes to approved catalogue additions or the recorded additions of a single run.
It SHALL keep the administrator transaction separate from ordinary user setup.

#### Scenario: An administrator approves an APT installation
- **WHEN** a preview lists new packages from trusted repositories
- **THEN** approval SHALL cover each package, version, architecture, origin, reason and archive hash
- **AND** the engine SHALL compare the plan under the system lock before committing it

#### Scenario: The package set has changed since setup
- **WHEN** a different installation replaced a recorded package or another package would need removal
- **THEN** undo SHALL leave the packages installed and report the conflict

### Requirement: Each native step gives the whole line for the next one

The engine SHALL print a line that a person can type as it is for each step: the preview, the approval and the preview of the undo.
The line SHALL name the engine by its whole path, its catalogue and every package of the request.
It SHALL name only an engine and a catalogue that belong to the administrator and that no other user can change.
It SHALL NOT change what native checks before it changes packages.

#### Scenario: A plan leaves several packages to the administrator
- **WHEN** a plan skips two apps with reason `native_preview_required`
- **THEN** the message of each row SHALL end with the same preview line, which names both packages
- **AND** a package that native does not accept SHALL NOT be in the line, and its row SHALL say how to install it

#### Scenario: The engine is only in a home folder
- **WHEN** no engine and catalogue on the computer belong to the administrator
- **THEN** the engine SHALL give no line and SHALL link to the steps in the readme that install a copy for the administrator
- **AND** those steps SHALL check the published checksum before anything runs as the administrator
- **AND** the engine SHALL NOT print a download for the administrator

#### Scenario: The administrator follows the lines
- **WHEN** the administrator makes a preview
- **THEN** the answer SHALL give the line that approves this preview
- **AND** after the installation, the answer SHALL give the line that previews its undo

#### Scenario: The system does not have the key of the packages
- **WHEN** a package of an installation is signed with a key that the RPM database does not have, with or without other keys in it
- **THEN** the preview SHALL name the missing key, and an approval SHALL name it and change no package
- **AND** the approval line SHALL first add the key when a key file that a package of the distribution installed has it
- **AND** without such a file the engine SHALL give no approval line
- **AND** the engine SHALL NOT add a key itself

#### Scenario: The package manager fails
- **WHEN** DNF5 or APT ends with an error in a preview or an installation
- **THEN** the error SHALL have the last lines that the package manager printed
- **AND** an address in them SHALL keep only its scheme, host and port, and not even the host when it is not certain which part that is
- **AND** the outcome of an installation SHALL stay uncertain

#### Scenario: The system needs an update first
- **WHEN** an installation would also move an installed package to a newer version, and removes, replaces and downgrades nothing
- **THEN** the engine SHALL change no package and SHALL give one line that updates with the package manager and makes the preview again
- **AND** the APT line SHALL name the packages to update, so that an update given out in steps is not held back
- **AND** the line SHALL only read the lists of packages when APT does not know a package and has read no list of one of its repositories, and the error SHALL name the missing packages

#### Scenario: No repository has a package
- **WHEN** the package manager has read a list of every repository in its settings and a requested package is in none of them
- **THEN** the engine SHALL name the package and its ref, and SHALL NOT ask for the same preview again
- **AND** it SHALL give the preview line of the other refs, when there are any

#### Scenario: The plan is for another computer
- **WHEN** a person plans with `--target linux`
- **THEN** the message SHALL give no line and SHALL say that a plan on that computer gives it

#### Scenario: PackageKit has no data of the repositories
- **WHEN** PackageKit finds no package of the plan in any repository
- **THEN** the plan SHALL give the line of the preview and SHALL NOT say that a package is missing

### Requirement: Build tools come from the distribution

The counterpart of `apt:build-essential` SHALL be the distribution's own C and C++ compiler and make, as system packages.
The engine SHALL install a compiler through Nix instead only on a distribution whose build tools the catalogue does not name, or that has DNF without DNF5.

#### Scenario: The person chooses build tools and Docker on Fedora
- **WHEN** a plan has both choices and neither is installed
- **THEN** one line SHALL name both

#### Scenario: A part of the build tools is installed
- **WHEN** the compiler of the distribution is installed and make is not
- **THEN** the administrator step SHALL install only the missing packages

#### Scenario: The person has a compiler already
- **WHEN** the distribution's build tools are installed, or a compiler from Nix is in the profile of the person or of Endstate
- **THEN** the plan SHALL report the build tools as present and SHALL NOT put them in the line

#### Scenario: Another package of Endstate's profile has the compiler
- **WHEN** a package in the profile of Endstate has the compiler, whatever its name or version is, and the setup names no other package with it
- **THEN** no run SHALL install a second one, and a prune SHALL keep that package

#### Scenario: The setup names another package with the compiler
- **WHEN** the setup chooses the build tools and names a package with the compiler, and the profile of Endstate has another one that the setup does not name
- **THEN** the named package SHALL count as the build tools
- **AND** a confirmed prune SHALL remove the other one, and at most one more run SHALL install the named one

#### Scenario: A cross compiler in the profile
- **WHEN** the profile has a package that is called as the compiler and does not have its program
- **THEN** that package SHALL NOT count as the build tools

#### Scenario: Endstate installed a program that something else provides now
- **WHEN** the setup names a program that is in the profile of Endstate, and the distribution or the person's own profile has it too
- **THEN** a prune SHALL keep it in the profile

#### Scenario: A relative of Debian or Ubuntu
- **WHEN** the system says which release of Debian or Ubuntu it is built on
- **THEN** a package SHALL have its name in that release

#### Scenario: The engine installs no system packages on this distribution
- **WHEN** the catalogue names the build tools of openSUSE or Arch
- **THEN** the message SHALL name the packages to install by hand

### Requirement: A foreign capture transfers only supported preferences

The engine SHALL ignore foreign paths, payloads, manual operations and executable checks.
The destination catalogue SHALL constrain the owner, type, range or listed words, and local address of each portable preference.
A filtered or incomplete inventory SHALL NOT authorize removal of unmanaged packages.

#### Scenario: A person creates a portable transfer
- **WHEN** a person selects portable capture
- **THEN** the engine SHALL include package identities and declared preferences without whole configuration files or host identifiers
- **AND** the capture report SHALL identify the preference keys without exposing values

#### Scenario: The source contains local actions
- **WHEN** a capture contains restore entries or local checks from another system
- **THEN** apply SHALL report `config_not_carried` and omit these operations

#### Scenario: A destination preference differs
- **WHEN** apply changes a supported preference with restore enabled
- **THEN** the engine SHALL save the prior value or absence, change the selected preference and check the new value

#### Scenario: A preference takes a word from a closed list
- **WHEN** a module declares a preference of type `choice` with `values`
- **THEN** capture, apply, verify and undo SHALL accept only a JSON string that spells one of those words exactly
- **AND** catalogue validation SHALL reject an empty list, a repeated word, a word over 30 bytes, a word with a quote, a backslash, a slash, `<`, `>`, `&` or a byte outside printable ASCII, a `choice` on a target that is neither JSONC nor INI, and `values` on any other type
- **AND** for an INI target it SHALL also reject a word with any character other than ASCII letters, digits, `.`, `_` and `-`
- **AND** an INI file SHALL hold the word without quotes

#### Scenario: An INI file starts with a byte order mark
- **WHEN** an INI settings file starts with a UTF-8 byte order mark
- **THEN** the engine SHALL read the file
- **AND** apply and undo SHALL keep the mark

#### Scenario: A value outside the declared type
- **WHEN** a settings file holds a word that the module does not list, or a value of another JSON type such as the object form of a setting that also takes a word
- **THEN** capture and apply SHALL report `setting_unreadable` for that key alone and SHALL NOT change it
- **AND** a capture that carries a value outside the local module's definition SHALL report `invalid_setting` and SHALL NOT write it

#### Scenario: An integer written as a float
- **WHEN** a JSONC file holds an integer preference with a fraction of zeros, such as `16.0`
- **THEN** the engine SHALL read it as `16`
- **AND** a value with any other fraction SHALL report `setting_unreadable`

#### Scenario: Capture reads the installed copy of an app
- **WHEN** a Linux target lies under `.var/app/<app>/config/` and capture finds the app
- **THEN** capture SHALL read that file when the Flatpak is the only copy that the module names
- **AND** it SHALL read the same path below the person's configuration directory when only a distribution package that the module names is installed, or the module's Nix package
- **AND** when both are installed it SHALL read the copy that has a settings file, and the Flatpak when both or neither have one
- **AND** when both have a settings file it SHALL warn `two_copies_installed` and name the copy whose preferences stay behind
- **AND** it SHALL read neither file when only another package or source provides the app, or when the Flatpak apps could not be listed
- **AND** when the question about the distribution's packages fails and no Flatpak is found, it SHALL read neither file and the warning SHALL give the tool's message
- **AND** when that question fails and the Flatpak is installed, it SHALL read the Flatpak's file and warn `host_check_unavailable`

#### Scenario: Apply writes to the installed copy of an app
- **WHEN** a Linux target lies under `.var/app/<app>/config/`
- **THEN** plan, apply and verify SHALL use that file when the Flatpak is installed or the run installs it
- **AND** they SHALL use the same path below the person's configuration directory when the app is provided only by a distribution package that the module names, and apply SHALL NOT install the Flatpak beside it
- **AND** the names in the destination's module SHALL count, whatever system or distribution the capture comes from
- **AND** when the Flatpak and another copy are installed and the run writes a preference, plan and apply SHALL warn `two_copies_installed` once for the app and name the copy that keeps its own values
- **AND** undo SHALL use the file that apply wrote, whichever copy is installed by then
- **AND** a whole-file restore entry of a capture without a source OS SHALL follow the same rule

#### Scenario: The app is there as a copy that Endstate does not manage
- **WHEN** the Flatpak is not installed and the host has a snap, a program in a Nix profile or a vendor's folder that `otherCopies` names
- **THEN** apply SHALL install the Flatpak, write the preferences there and leave the other copy and its files alone
- **AND** apply SHALL warn `two_copies_installed` once for the app and name the other copy
- **AND** plan and a dry run SHALL give that warning as what will happen, with the `skip` choice that leaves the app out

#### Scenario: The host has a package that the module does not name
- **WHEN** the Flatpak is not installed and the host has a package that the transfer names for the app and the module does not
- **THEN** plan, apply and verify SHALL report the app `present` with reason `host_provided`
- **AND** plan and apply SHALL warn `other_copy_installed` with the name of the package
- **AND** apply SHALL install nothing and write no preference and no whole file of the app

#### Scenario: The app is still missing after the install step
- **WHEN** Flatpak is missing on the system or the install of the Flatpak failed, and the app is not there
- **THEN** apply SHALL write no preference of the app
- **AND** whole files of an app that its module installs as a Flatpak SHALL stay out with reason `target_not_detected`
- **AND** no warning SHALL say that preferences were written

#### Scenario: A bundle has whole files of an app that is not in the run
- **WHEN** a capture without a source OS has whole files of an app that its module installs as a Flatpak, and the bundle does not list the app or it is not placed
- **THEN** apply SHALL look for the Flatpak and for the distribution packages that the module names, and SHALL write the files to the copy that is there
- **AND** without such a copy the files SHALL stay out with reason `target_not_detected`
- **AND** when the choices skip the app or `--only` leaves it out, the files SHALL stay out with reason `restore_filtered`, whatever copy is there
- **AND** a dry run SHALL report the same

#### Scenario: Windows lists an app without a package
- **WHEN** a Windows capture finds an app's name in the list of installed software and no package identity that the module names
- **THEN** capture SHALL read no preference of the app and SHALL warn `app_identity_unavailable` once for the app
- **AND** a capture with `--only` SHALL NOT warn about apps that the person did not choose

#### Scenario: The installed app is older than its settings file
- **WHEN** a module names the first version that reads the settings file and the installed version is older
- **THEN** capture, plan and apply SHALL leave the preferences of the app alone with reason `app_version_unsupported`
- **AND** the warning SHALL name the installed version and the version that the preferences need, and for a distribution package also the Flatpak
- **AND** an installed version without a number SHALL count as new enough

#### Scenario: A preference that does not live in the Flatpak's directory
- **WHEN** a preference is a default URL handler, or its file is in the person's configuration directory
- **THEN** capture SHALL read it for any installed copy of the app that has a package identity

#### Scenario: Capture leaves a preference unread
- **WHEN** an app is installed and capture does not read its preferences, or `--update` keeps a value that this capture did not read
- **THEN** capture SHALL warn once per module and cause
- **AND** the warning SHALL name the app, the cause, whether the transfer keeps the earlier value and what to do

#### Scenario: An app that has yet to move its older settings file
- **WHEN** a module names an older file for a settings file, the older file is there, the settings file is not, and the app will still move it
- **THEN** the engine SHALL NOT create the settings file
- **AND** apply and capture SHALL report `app_migration_pending` with a warning to start the current version of the app once, close it and run again
- **AND** when the module names a number in the older file, the app counts as still to move it only while that number is above zero and below the module's bound
- **AND** an older file that has to be read for that number and cannot be read SHALL report `setting_unreadable`

#### Scenario: A distribution copy that has never started
- **WHEN** a module names an older file, a distribution package of a version that reads the settings file provides the app, and neither file is there
- **THEN** apply SHALL create the settings file

#### Scenario: A capture update after the source preference changed
- **WHEN** `capture --update` reads no value that the module can carry for a preference, because the key is absent, the file holds no settings or the value lies outside the type
- **THEN** the manifest SHALL drop the earlier value of that preference
- **AND** it SHALL drop a preference that the module no longer places on this system, with a `setting_unavailable` warning that names the app and the preference

#### Scenario: A capture update that cannot read a source
- **WHEN** `capture --update` finds no installed copy whose file it can place, finds no settings file, cannot open or parse the file, or cannot load the settings catalogue
- **THEN** the manifest SHALL keep the earlier value
- **AND** a warning SHALL say that the value is the earlier one

#### Scenario: Undo finds a settings file that does not parse
- **WHEN** undo cannot open or parse a settings file that apply changed
- **THEN** it SHALL leave the preferences of that app alone and name the app and the preference
- **AND** it SHALL undo the preferences of the other apps and remove the run's packages
- **AND** it SHALL keep the run open, so that the same undo finishes once the file can be read

#### Scenario: Undo runs under another configuration directory
- **WHEN** the undo record shows that `XDG_CONFIG_HOME` was another directory when apply wrote the file
- **THEN** undo SHALL leave the preferences of that app alone, report `settings_file_moved` and keep the run open
- **AND** it SHALL NOT report that the person changed the value

#### Scenario: The catalogue no longer names the place that apply wrote
- **WHEN** a later catalogue places a preference elsewhere or no longer has it
- **THEN** undo SHALL keep the value, report `setting_target_changed` and close the run
- **AND** it SHALL say that the value and the run's apps stay
- **AND** it SHALL close the run of a record from v2.36.0 or earlier in the same way when it does not find the file, because that record does not name the configuration directory

#### Scenario: An interrupted restore holds the file of a preference
- **WHEN** apply or undo reaches a preference whose file or registry value an interrupted restore of desktop settings and files still holds
- **THEN** it SHALL leave that preference alone, report `recovery_required` and name the app, the preference, the cause and the next step
- **AND** apply SHALL write the other preferences, and its outcome SHALL be `partial`
- **AND** undo SHALL undo the other preferences, keep the package of that app and keep the run open, so that the same undo finishes after the interrupted restore is undone
- **AND** a preview SHALL report the same

#### Scenario: Undo runs again after it left a run open
- **WHEN** an undo gave back a preference, left the run open and runs again
- **THEN** the later undo SHALL leave that preference alone, also when the person has set the carried value themselves
- **AND** it SHALL NOT list that preference

#### Scenario: A person transfers editor preferences
- **WHEN** a transfer moves VS Code, VSCodium, Cursor or Zed between Windows and Linux
- **THEN** it SHALL carry the preferences that the editor's module declares and no other key
- **AND** apply SHALL keep the destination file's comments, trailing commas and other keys

#### Scenario: A person transfers desktop app preferences
- **WHEN** a transfer moves Flameshot, KeePassXC or OBS Studio between Windows and Linux
- **THEN** it SHALL carry the preferences that the app's module declares and no other key
- **AND** it SHALL carry no path, recent file, window geometry, account, key or network setting

#### Scenario: An app that writes its file from memory is running
- **WHEN** a module requires its app to be closed and the app runs during apply or undo
- **THEN** no preference of that module SHALL be written, each preference left alone SHALL report `app_running`, and a warning SHALL say to close the app and run again
- **AND** a preview SHALL report the same
- **AND** undo SHALL keep the run open, so that the same undo finishes after the app is closed
- **AND** when the process list cannot be read, apply and undo SHALL do the same with reason `process_observation_failed`
- **AND** that warning SHALL give a next step other than closing the app

#### Scenario: Apply adds a key to a settings file
- **WHEN** apply adds a key to a JSONC file whose entries or closing brace sit on their own lines, or to no file or an empty object
- **THEN** the key SHALL go on its own line with the file's indentation and line ending
- **AND** a file written on one line SHALL stay on one line

#### Scenario: Undo returns the settings file
- **WHEN** nothing else changed a JSONC file since apply and undo reverses every preference of the run
- **THEN** the file SHALL hold its earlier bytes, including comments, commas, key order, line endings and the spelling of a replaced number
- **AND** a file that apply created SHALL be removed

#### Scenario: Undo returns an INI settings file
- **WHEN** nothing else changed an INI file since apply and undo reverses every preference of the run
- **THEN** the file SHALL hold its earlier bytes, including its byte order mark, line endings and missing final line break
- **AND** a file that apply created SHALL be removed
- **AND** in a file that did change, undo SHALL remove a section header only when apply added it and the section is empty

#### Scenario: An INI file with a carriage return alone
- **WHEN** a line of the file, also the last one, has a carriage return without a line feed after it
- **THEN** the engine SHALL refuse the file before it writes anything

#### Scenario: A capture names a preference that the catalogue lacks
- **WHEN** the destination catalogue does not declare a captured module or setting ID
- **THEN** apply and verify SHALL report that preference as skipped with `setting_unavailable`
- **AND** they SHALL process the other preferences and apps

#### Scenario: A person transfers a default URL handler
- **WHEN** a supported app explicitly owns a URL scheme
- **THEN** capture SHALL carry only the ownership claim, without other handlers or a browser profile
- **AND** Linux SHALL verify the effective association and preserve the previous list for undo
- **AND** the engine SHALL report protected system choices, competing claims and missing handlers without overwriting them

#### Scenario: An app requests direct playback
- **WHEN** a capture declares a direct audio output
- **THEN** the transfer SHALL omit the source hardware identifier
- **AND** the destination SHALL offer local playback endpoints and require a matching choice before changing the route
- **AND** undo SHALL restore the previous route even if the selected device has disconnected

#### Scenario: Drift after restore
- **WHEN** the person edits a managed preference after apply
- **THEN** verify SHALL report drift and rollback SHALL preserve that edit and the installed package
- **AND** rollback SHALL revert the run's unchanged preferences, report the kept items and close the run so older generations stay reachable through `rollback --to`
- **AND** rollback SHALL refuse without changes when the catalogue does not load; a preference that cannot be read, or that an interrupted restore holds, SHALL wait without stopping the others, and the run stays open

#### Scenario: A generation is still active
- **WHEN** the user names an older run while a later apply remains outstanding
- **THEN** rollback SHALL refuse the older run until the user undoes the later one

#### Scenario: A schema-v2 config set from another OS is not projected
- **WHEN** a Windows capture with a schema-v2 `configCaptures` set is applied on Linux with `--enable-restore`
- **THEN** apply SHALL NOT rewrite the set's generation entries for Linux
- **AND** a generation target that does not resolve to an absolute host path SHALL NOT be written

### Requirement: VLC and Audacity carry named preferences between Windows and Linux
The `vlc` module SHALL carry the display preferences that it names from the file `vlc-qt-interface`, and no value of `vlcrc`. The `audacity` module SHALL carry the preferences of appearance, automatic saving, view and playback that it names from `Audacity4.ini`, and no value of `audacity.cfg`. No path, recent file, window geometry, device, account or key SHALL cross.

#### Scenario: A person transfers the preferences of VLC
- **WHEN** a transfer moves VLC between Windows and Linux and the status bar is shown on the source
- **THEN** apply SHALL set the status bar to shown in `vlc-qt-interface` of the destination and SHALL keep the other keys of that file
- **AND** when VLC runs, apply SHALL write none of its preferences and SHALL report `app_running`

#### Scenario: A person transfers the preferences of Audacity
- **WHEN** a transfer moves Audacity 4 between Windows and Linux and automatic saving is off on the source
- **THEN** apply SHALL turn automatic saving off in `Audacity4.ini` of the destination and SHALL keep the other keys of that file
- **AND** when the installed Audacity is older than 4, capture and apply SHALL leave its preferences alone and report `app_version_unsupported`
