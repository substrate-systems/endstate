## MODIFIED Requirements

### Requirement: The history names what a run installed, whatever ends the run
The engine SHALL write the Provisioning Generation of a backend directly after each app that this backend installed, before the event that reports the app, and again after a prune and after an activated home-manager configuration. All of these writes SHALL go into one record per backend and run, which SHALL be marked partial until the run ends.

#### Scenario: The engine is killed after the first of two apps
- **WHEN** an apply installed one app and the process is killed while the installer of the second app runs
- **THEN** one partial Provisioning Generation SHALL name the first app in its added references
- **AND** `rollback` SHALL act on the first app and no other one: it removes the app, or names it when it came through Winget or Chocolatey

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
