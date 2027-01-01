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

The daily run SHALL also start at login. With the option `--if-due`, `schedule run` SHALL end at once and write nothing when another run ended since the last planned time. Without any run yet, the time SHALL count from the registration. A run that lies more than a day in the future SHALL NOT count, because the clock was wrong then. Each start by `launchd` SHALL have the option.

#### Scenario: The Mac was off at the planned time

- **WHEN** the run is planned for 09:00, and the person starts the Mac at 11:00
- **THEN** the run starts after the login, and once

#### Scenario: A second login on the same day

- **WHEN** the daily run has run, and the person logs in again before its next time
- **THEN** it ends at once and writes nothing

#### Scenario: The switch goes on after the planned time

- **WHEN** the person switches it on at 11:00 for the first time, and the run is planned for 09:00
- **THEN** the first run is on the next day

#### Scenario: A run was cut off

- **WHEN** the Mac was switched off during the daily run
- **THEN** the run starts again after the next login

### Requirement: A daily run that the person switched off stays off

While the person does not allow the background item in the system settings, `schedule status` SHALL say `NOT_STARTED`, with the place in the system settings as its `remedy`. Endstate SHALL NOT start the job then, also not when the person switches it on in Endstate.

#### Scenario: Switched off in the system settings

- **WHEN** the person switches the background item off, and opens Endstate
- **THEN** the job stays off, and the answer names the place

#### Scenario: Off and on in Endstate

- **WHEN** the item is not allowed, and the person switches the daily run off and on in Endstate
- **THEN** the job stays off, and the answer names the place

#### Scenario: Allowed again

- **WHEN** the person allows the item in the system settings
- **THEN** macOS starts the job, and `registered` is true

## MODIFIED Requirements

### Requirement: Scheduling support is advertised as a capability

`features.schedule.supported` SHALL be `true` on Windows, Linux and macOS, and `false` elsewhere. `features.schedule.autoPush` SHALL say whether auto-push is supported, and `commands.schedule` SHALL list the flags. Where scheduling is unsupported, `schedule enable`, `disable` and `run` SHALL fail with `NOT_SUPPORTED`. `schedule run` without an enabled schedule SHALL fail with `SCHEDULE_DISABLED`, so that a client can tell the two apart.

#### Scenario: Windows advertises scheduling

- **WHEN** a client invokes `capabilities --json` on Windows, Linux or macOS
- **THEN** `features.schedule.supported` is `true` and `commands.schedule.flags` includes `--manifest`, `--interval`, `--time`, `--auto-push`, `--root`, `--state-root`, `--json`

#### Scenario: Unsupported platform stays dark and fails stably

- **WHEN** `schedule enable`, `schedule disable` or `schedule run` is invoked there
- **THEN** it fails with `NOT_SUPPORTED`
- **AND** `features.schedule.supported` is `false`

#### Scenario: schedule run on disabled schedule returns SCHEDULE_DISABLED

- **WHEN** `schedule run` is invoked and no schedule is enabled
- **THEN** it fails with `SCHEDULE_DISABLED`, and `last-run.json` has that code
