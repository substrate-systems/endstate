## ADDED Requirements

### Requirement: launchd starts the daily run on a Mac

On macOS, `schedule` SHALL register the daily run as a job of `launchd` for the person, without an administrator. It SHALL write and remove only its own file. When the file is a link or starts something else, it SHALL leave it and say so.

#### Scenario: The switch goes on and off

- **WHEN** the person switches "Save what changed" on, and off again
- **THEN** the job is there in between, and afterwards neither the job nor its file

#### Scenario: A file of somebody else

- **WHEN** the file has the name of Endstate and starts another program
- **THEN** it stays as it is, and the answer names it

### Requirement: A Mac that was off makes up for its run

The daily run SHALL also start at login, and SHALL end at once when it ran since its last planned time. So `schedule run` SHALL have the option `--if-due`.

#### Scenario: The Mac was off at the planned time

- **WHEN** the run is planned for 09:00, and the person starts the Mac at 11:00
- **THEN** the run starts after the login, and once

#### Scenario: A second login on the same day

- **WHEN** the daily run has run, and the person logs in again before its next time
- **THEN** it ends at once and writes nothing

### Requirement: A daily run that the person switched off stays off

When the person has switched the job off in macOS, `schedule status` SHALL say `NOT_STARTED`, and only a choice of the person in Endstate SHALL switch it on again.

#### Scenario: Switched off in the system settings

- **WHEN** the person switches the background item off, and opens Endstate
- **THEN** the job stays off, and the page says so
