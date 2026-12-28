# provisioning-generation Specification

## Purpose
Defines the Provisioning Generation: a numbered, versioned record of the package set committed by each successful `apply`, stored durably as an individual file, with a read-only `generations` command to list them. It is the history that rollback and drift features build on.

## Requirements
### Requirement: Apply persists a Provisioning Generation
After a successful `apply` that advances the committed package set, the engine SHALL write a numbered Provisioning Generation for every backend that committed packages, including the Nix realizer and per-package Winget, Chocolatey, and Brew drivers. Mixed-driver runs SHALL write separate backend-scoped generations. A Provisioning Generation is an install-stage record only; it does not represent configuration or restore state.

#### Scenario: Successful apply commits a Provisioning Generation
- **WHEN** `apply` completes a non-dry-run that newly installs at least one package
- **THEN** the engine SHALL write a numbered Provisioning Generation under the resolved state directory
- **AND** the record SHALL include the committed package set, the run identifier, and the backend name

#### Scenario: Mixed per-package drivers write separate generations
- **WHEN** one apply installs Winget and Chocolatey packages
- **THEN** the engine SHALL write backend-scoped generations whose added refs contain only packages installed by the named backend

#### Scenario: Atomic backend writes a generation only on full success
- **WHEN** an `apply` through the Nix realizer does not advance the profile generation
- **THEN** no Provisioning Generation SHALL be written for Nix
- **AND** the failure SHALL be surfaced through the existing error path

#### Scenario: Non-atomic backend records the installed subset
- **WHEN** an apply through a per-package driver installs some packages and fails others
- **THEN** the engine SHALL write that backend's Provisioning Generation containing the successfully installed subset
- **AND** the generation SHALL be marked partial

#### Scenario: Idempotent re-run writes no new generation
- **WHEN** `apply` runs and installs no new packages because every declared package is already present
- **THEN** no new Provisioning Generation SHALL be written

#### Scenario: Added references record only packages installed this run
- **WHEN** a Provisioning Generation is written
- **THEN** its added references SHALL contain only packages whose status this run was `installed`
- **AND** packages that were already present SHALL NOT appear in the added references

### Requirement: The history names what a run installed, whatever ends the run
The engine SHALL write the Provisioning Generation of a backend directly after each app that this backend installed, before the event that reports the app, and again after a prune and after an activated home-manager configuration. All of these writes SHALL go into one record per backend and run, which SHALL be marked partial until the run ends.

#### Scenario: The engine is killed after the first of two apps
- **WHEN** an apply installed one app and the process is killed while the installer of the second app runs
- **THEN** one partial Provisioning Generation SHALL name the first app in its added references
- **AND** `rollback` SHALL remove the first app and no other one

#### Scenario: The engine is killed while it reads a new Nix profile
- **WHEN** Nix switched its profile and the process is killed before it read the new profile back
- **THEN** one partial Provisioning Generation SHALL name the packages of that switch in its added references

#### Scenario: The power fails after an app
- **WHEN** the power fails after the event of an installed app
- **THEN** the disk SHALL have the record with that app, because each write brings the file and its name in the folder to the disk

#### Scenario: The engine is killed while it writes the record
- **WHEN** the process is killed in the middle of a write
- **THEN** the record from before that write SHALL stay readable
- **AND** the next command that holds the lock of the machine state SHALL remove the unfinished file, and no other command SHALL

#### Scenario: An installer had not answered
- **WHEN** a run ends before the installer of an app answered
- **THEN** the record SHALL NOT name that app, because only the answer tells a new app from one that was there before the run

#### Scenario: The history cannot be written
- **WHEN** no write of the record succeeds
- **THEN** the run SHALL go on and report this once, at its end

#### Scenario: The run ends normally
- **WHEN** an apply installs two apps through one backend
- **THEN** the engine SHALL leave one Provisioning Generation for that backend, which names both and is marked partial only when the run was

### Requirement: A closed output does not end a run that changed something
A write to an output that nobody reads SHALL NOT end the process of a command in the middle of its work. `apply`, `rebuild` and `restore` SHALL look directly before their first change whether somebody still reads their events. A confirmed `rollback` SHALL look directly after a wait, and only then. When nobody reads them, the command SHALL fail and change nothing. After the first change it SHALL go on to the end of the run. A run without events cannot notice a closed output and goes on.

#### Scenario: The client is closed after the first app
- **WHEN** the output of an apply is closed after its first app was installed
- **THEN** the apply SHALL install the other apps
- **AND** its Provisioning Generation SHALL name all of them

#### Scenario: The client is closed while the run waits
- **WHEN** `apply`, `rebuild` or `restore` waits for another run and its output is closed
- **THEN** it SHALL install nothing, write no setting and record no Provisioning Generation

#### Scenario: The client is closed while a rollback waits
- **WHEN** a confirmed `rollback` waits for another run and its output is closed
- **THEN** it SHALL remove nothing and record no Provisioning Generation

#### Scenario: A rollback does not wait
- **WHEN** a `rollback` starts at once
- **THEN** it SHALL send no events

### Requirement: Provisioning Generation record format

A Provisioning Generation SHALL be a self-describing, versioned record stored as an individual file, written with the same durability guarantees as other engine state.

#### Scenario: Generation carries its own schema version

- **WHEN** a Provisioning Generation is written
- **THEN** the record SHALL include a schema version owned by the provisioning layer
- **AND** that schema version SHALL be independent of the manifest and envelope schema versions

#### Scenario: Generation is numbered monotonically by the engine

- **WHEN** a new Provisioning Generation is written
- **THEN** its number SHALL be one greater than the highest existing Provisioning Generation number on the host
- **AND** the number SHALL be owned by the engine, independent of any backend-native generation number recorded alongside it

#### Scenario: Generations are stored via the resolved state path

- **WHEN** the engine writes a Provisioning Generation
- **THEN** it SHALL resolve the storage location under the state directory via the configuration path resolver
- **AND** it SHALL NOT use a hardcoded absolute path

#### Scenario: Generation writes are atomic

- **WHEN** the engine writes a Provisioning Generation file
- **THEN** it SHALL write to a temporary file and rename it into place
- **AND** no partially written record SHALL ever be observable

#### Scenario: Generation records package facts only

- **WHEN** a Provisioning Generation is written
- **THEN** it SHALL record package facts: identifiers, references, status, and version when the backend exposes it
- **AND** it SHALL NOT record config-module identifiers, restore results, or backup state

### Requirement: The generations command lists Provisioning Generations

The engine SHALL provide a read-only `generations` command that lists the recorded Provisioning Generations.

#### Scenario: generations lists committed generations newest first

- **WHEN** `generations` is run on a host with one or more recorded Provisioning Generations
- **THEN** the engine SHALL list them ordered newest first
- **AND** each entry SHALL expose its number, run identifier, backend, partial flag, and added references

#### Scenario: generations returns an empty list when none exist

- **WHEN** `generations` is run and no Provisioning Generation has been recorded
- **THEN** the engine SHALL return an empty list
- **AND** it SHALL NOT report an error

#### Scenario: generations is read-only

- **WHEN** `generations` is run
- **THEN** it SHALL NOT create, modify, or delete any package, configuration, or generation state

