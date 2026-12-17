## MODIFIED Requirements

### Requirement: Drift checks are scheduler-invoked, not resident

The engine SHALL provide opt-in scheduled drift checks through a short-lived
`schedule run` process. Windows SHALL retain Task Scheduler and the task name
`Endstate\DriftCheck`. Supported Linux sessions SHALL use the systemd user
backend defined by `linux-scheduled-drift-check`. No backend SHALL require a
resident Endstate process.

#### Scenario: The shared registrar receives structured intent

- **WHEN** a command handler uses the shared registrar
- **THEN** the registrar SHALL accept structured executable, argument, root, manifest, interval, and time values
- **AND** it SHALL expose availability, enable, disable, and inspection operations
- **AND** each backend SHALL render its native argument syntax
- **AND** the command handler SHALL NOT supply a pre-quoted command

#### Scenario: Enable uses canonical coordinates

- **WHEN** a user enables a schedule
- **THEN** enable SHALL canonicalise explicit manifest and root coordinates before persistence or registration
- **AND** repeated enable SHALL reassert one registration with the current executable and desired configuration

#### Scenario: Registration changes preserve state

- **WHEN** a user changes registration
- **THEN** the change SHALL NOT create a backup or change ambiguous-create replay semantics
- **AND** disable SHALL retain configuration, run history, pending uploads, and replay evidence

#### Scenario: Scheduled Cloud delivery selects a backup

- **WHEN** scheduled Cloud delivery selects a backup
- **THEN** an optional backup ID SHALL retain its existing meaning
- **AND** without an ID, delivery SHALL select an existing backup only when exactly one exists
- **AND** without an ID, zero or multiple backups SHALL return `BACKUP_SETUP_REQUIRED`

#### Scenario: Enable registers an idempotent task

- **WHEN** Windows invokes enable twice with the same daily schedule
- **THEN** exactly one task `Endstate\DriftCheck` SHALL reflect the current executable and configuration
- **AND** `config.json` SHALL record the enabled manifest, interval, and time

#### Scenario: Disable removes the task but keeps config

- **WHEN** Windows disables a successfully enabled schedule
- **THEN** the native task SHALL no longer exist
- **AND** `config.json` SHALL remain with enabled false

#### Scenario: Registration failure does not half-enable

- **WHEN** initial native task registration fails
- **THEN** the command SHALL fail with `TASK_REGISTRATION_FAILED`
- **AND** the persisted configuration SHALL NOT report the failed registration as enabled

#### Scenario: Windows uses structured registration

- **WHEN** Windows enables an existing schedule through the shared registrar
- **THEN** the backend SHALL preserve the task name, current-user scope, cadence, and short-lived command
- **AND** it SHALL encode each structured argument with Windows command-line rules

#### Scenario: Registration fails without claiming success

- **WHEN** a unit write, native registration operation, or configuration commit fails
- **THEN** the command SHALL return `TASK_REGISTRATION_FAILED` with a stable phase and reason
- **AND** it SHALL retain enough evidence for retry or disable without claiming that registration succeeded

#### Scenario: Initial configuration persistence fails

- **WHEN** the initial atomic configuration write fails during reconfiguration
- **THEN** the engine SHALL leave the existing native registration unchanged
- **AND** it SHALL preserve the prior configuration and pending upload evidence

### Requirement: Scheduled runs resolve the same state root as interactive runs

The registrar SHALL receive an absolute resolved engine root and executable.
Its native command SHALL invoke `schedule run --root <root> --json` through
structured arguments. The run SHALL resolve its saved manifest from that root
unless the existing manual manifest override applies. Timer, task, GUI, and
manual invocations SHALL use the same state and durable upload queue.

#### Scenario: Baked root matches the enabling process

- **WHEN** enable resolves the engine root to `R`
- **THEN** the registered argument vector SHALL contain `schedule run --root R --json`
- **AND** the invoked run SHALL read and write state beneath `R`

#### Scenario: Native arguments preserve the root

- **WHEN** a root contains spaces or characters with native expansion meaning
- **THEN** the invoked process SHALL receive the original root as one literal argument
- **AND** the backend SHALL NOT evaluate it through a shell

### Requirement: schedule status is the sole client-facing drift source

`schedule status --json` SHALL remain read-only and retain its configuration,
pending-upload, and last-run fields. It SHALL add backend-neutral registration
observations that distinguish saved intent from native availability and
observed state. Status SHALL distinguish no saved run, an unreadable saved run,
an interrupted running check, drift, and a terminal failure.

#### Scenario: Status reports native registration observations

- **WHEN** a client requests status
- **THEN** the additive `registration` object SHALL expose `supported`, `backend`, optional availability `reason` and `detail`, and independent `stateReason` and `stateDetail`
- **AND** unavailable or failed inspection SHALL remain visible
- **AND** status SHALL omit unknown native `enabled`, `active`, and `nextTriggerUtc` values without inventing timestamps or reporting false
- **AND** the object SHALL expose each unit's path, presence, ownership, integrity, SHA256, fragment path, and drop-in paths when observed
- **AND** status SHALL keep the native service result, active state, and exit status separate from the saved last-run result
- **AND** Linux inspection SHALL also satisfy the unit ownership and integrity requirements in `linux-scheduled-drift-check`

#### Scenario: Status surfaces drift for clients

- **WHEN** the last run records three drifted items
- **THEN** status SHALL return those items and the run timestamp under `lastRun`

#### Scenario: Status distinguishes a failing check from no drift

- **WHEN** the last run records a hard failure
- **THEN** status SHALL expose its code under `lastRun`
- **AND** it SHALL NOT describe the failed check as clean

#### Scenario: Native registration differs from saved intent

- **WHEN** saved intent is enabled but native inspection finds no enabled registration
- **THEN** status SHALL expose the mismatch with a stable reason
- **AND** it SHALL retain the last run and pending-upload observations independently

#### Scenario: Saved result is unreadable

- **WHEN** status cannot read or decode an existing last-run document
- **THEN** it SHALL report `LAST_RUN_READ_FAILED` in `lastRunError.code`
- **AND** it SHALL NOT describe that state as never run or healthy

### Requirement: Scheduling support is advertised as a capability

`features.schedule.supported` SHALL describe the shared manual operation and
result contract on Windows and Linux. `features.schedule.autoPush` and
`bundleManifestSupported` SHALL retain their existing meanings.
`features.schedule.registration` SHALL separately expose native registration
support, its backend when selected, and a stable unavailable reason.

#### Scenario: A host checks which operations require registration

- **WHEN** the engine checks support for schedule commands
- **THEN** `enable` and `disable` SHALL require usable native registration
- **AND** `status`, manual `run`, and durable replay/discard SHALL NOT require a running scheduler
- **AND** `status` SHALL remain available even without a backend
- **AND** `run` SHALL still require enabled saved configuration
- **AND** unsupported host platforms SHALL retain `NOT_SUPPORTED` for operations that they cannot execute

#### Scenario: Windows advertises scheduling

- **WHEN** a client invokes capabilities on Windows
- **THEN** shared scheduling support SHALL remain true
- **AND** the command SHALL retain its manifest, interval, time, auto-push, root, and JSON flags

#### Scenario: Unsupported platform stays dark and fails stably

- **WHEN** a host supports neither the shared manual operations nor a native registrar
- **THEN** enable, disable, and run SHALL return `NOT_SUPPORTED`
- **AND** capabilities SHALL report shared scheduling support as false

#### Scenario: schedule run on disabled schedule returns SCHEDULE_DISABLED

- **WHEN** a supported host invokes run without enabled saved configuration
- **THEN** the command SHALL fail with `SCHEDULE_DISABLED`
- **AND** run SHALL retain the existing durable result semantics and record that error code in the last-run document

#### Scenario: Linux manager is unavailable

- **WHEN** Linux supports manual scheduling operations but cannot use a systemd user manager
- **THEN** capabilities SHALL report shared support and unavailable registration separately
- **AND** enable SHALL return `NOT_SUPPORTED` without installing a fallback scheduler

#### Scenario: Manual run is independent from native registration

- **WHEN** enabled saved configuration exists but the native timer is absent or unavailable
- **THEN** manual run SHALL verify and persist the shared result without registering a timer
- **AND** replay and confirmed discard SHALL retain the existing upload-preservation contract
