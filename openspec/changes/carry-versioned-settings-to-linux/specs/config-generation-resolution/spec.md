## ADDED Requirements

### Requirement: A Versioned Linux Profile Must Belong to the Installed App

A Linux variant that declares a versioned profile SHALL match the supported installation's effective profile and version series before resolving a target. Apply, including an explicit target selection, SHALL qualify it with fresh evidence before restore.

#### Scenario: An installed app has started and made the compatible profile

- **WHEN** a Windows save carries an accepted generation and the selected Linux installation has created the declared compatible profile
- **THEN** preview names the config set and its viable target
- **AND** apply restores only the named payload that the target generation accepts
- **AND** revert restores that target's previous state

#### Scenario: A stale profile belongs to a different version

- **WHEN** a compatible-looking profile belongs to an older installation and the selected app version has yet to create its own profile
- **THEN** the old profile stays untouched
- **AND** the engine reports that the app must start once when the installed version is supported

#### Scenario: The backend cannot establish the installed version

- **WHEN** the current app version is missing, ambiguous or unsupported
- **THEN** the profile is ineligible for automatic restore
- **AND** the config result reports the cause using the existing resolution contract

#### Scenario: The running configuration uses a different profile

- **WHEN** package evidence matches the release series but the supported launcher redirects the app to a different profile
- **THEN** the default profile is ineligible even if it is the requested target

#### Scenario: The app is writing its profile

- **WHEN** the installed app is running and the variant requires it closed
- **THEN** apply leaves its profile untouched and names the reason

### Requirement: A Platform Mapping Only Restores Declared Payload

A cross-system generation restore SHALL match the source variant, generation identity and fingerprint through an explicit platform mapping. Before backing up or writing a mapped directory, the engine SHALL apply the trusted target file rules to each payload member.

#### Scenario: A directory payload includes an out-of-scope file

- **WHEN** a mapped directory's validated payload includes a member outside the target variant's allowed names or types
- **THEN** the engine does not create a backup or write action for that member

### Requirement: Conversion Preserves Compatible Windows Captures

A conversion to platform variants SHALL preserve accepted Windows generation semantics for previously released compatible captures.

#### Scenario: An earlier Windows save is opened on Windows

- **WHEN** a converted module has previously released Windows generation fingerprints and the app has a viable Windows profile
- **THEN** the compatible released captures remain restorable within the Windows variant
