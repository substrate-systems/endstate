## MODIFIED Requirements

### Requirement: Drift checks are scheduler-invoked, not resident

`schedule enable` SHALL register one task of the operating system (on Windows `Endstate\DriftCheck`) that starts a short-lived `schedule run`. No Endstate process SHALL stay resident. Enabling again SHALL register the same task with the current executable and configuration. `schedule disable` SHALL remove the task and keep the configuration as disabled. `--manifest` and `--root` SHALL become absolute, clean paths first. `--backup-id` SHALL be stored as the backup of the person.

#### Scenario: Enable registers an idempotent task

- **WHEN** `schedule enable --manifest <path> --interval daily --time 09:00` is invoked twice
- **THEN** exactly one scheduled task `Endstate\DriftCheck` exists, reflecting the latest executable path and configuration
- **AND** `state/schedule/config.json` records `{enabled: true, manifest, interval, time}`

#### Scenario: Disable removes the task but keeps config

- **WHEN** `schedule disable` is invoked after a successful enable
- **THEN** the scheduled task no longer exists
- **AND** `config.json` remains with `enabled: false`

#### Scenario: Registration failure does not half-enable

- **WHEN** task registration fails
- **THEN** the command fails with error code `TASK_REGISTRATION_FAILED`
- **AND** the persisted config is not marked enabled

### Requirement: schedule run verifies, optionally pushes, and records its result

`schedule run` SHALL verify the computer against the copy of `automatic-saves`, else against the registered manifest. Under `run.lock` it SHALL first atomically replace the earlier result by `running`, which is not healthy, and end as `completed` or `failed`. Findings SHALL NOT change the exit code. Queued saves SHALL go up oldest first, without a prompt or event. A failed upload SHALL keep the queue. A damaged entry SHALL be set aside. Each failure SHALL have a stable code or outcome.

#### Scenario: Interrupted run does not retain an earlier healthy result

- **WHEN** a run has acquired `run.lock` and is interrupted before terminal persistence
- **THEN** `last-run.json` reports the new run with `status: "running"`
- **AND** it SHALL not expose the previous healthy verification result

#### Scenario: Drift is recorded, exit stays zero

- **WHEN** `schedule run` finds 3 items drifted from the configured manifest
- **THEN** the process exits 0
- **AND** `last-run.json` records the run id, timestamp, and the 3 drifted items with reasons

#### Scenario: Auto-push reuses if-changed semantics

- **WHEN** `schedule run` executes with `autoPush: true` and the capture content hash is unchanged
- **THEN** the push outcome recorded in `last-run.json` is `skipped`

#### Scenario: Auth loss is recorded, not prompted

- **WHEN** `schedule run` executes with `autoPush: true` and no valid keychain session exists
- **THEN** the run completes verify, records an auth-required auto-backup outcome, and exits without prompting

#### Scenario: A new app is a finding

- **WHEN** automatic backup is on and the person installs an app after the save by hand
- **THEN** `unanswered.differences` is 1, and `verify.summary.fail` stays 0

### Requirement: Scheduled Cloud delivery does not repeat ambiguous mutations

The scheduler SHALL NOT repeat a version creation whose answer was unclear. With `version-create-operation-replay-v1`, it SHALL store the backup ID, operation ID and exact encrypted request first and reuse them after a restart. It SHALL stop when they are damaged or the service dropped this. Without it, it SHALL record the start first, and a definite refusal SHALL clear that. When the service does not answer, the item SHALL wait. Only an automatic upload to its own backup MAY create a backup.

#### Scenario: Terminal replay drains before cleanup

- **WHEN** a replay returns `alreadyCommitted: true`
- **THEN** the queue removal SHALL be persisted before its ciphertext spool is deleted
- **AND** the engine SHALL send no object PUTs

#### Scenario: Offline run stays retryable

- **WHEN** a scheduled delivery cannot reach the service for discovery
- **THEN** the auto-backup outcome SHALL be `offline`
- **AND** the pending upload SHALL be unchanged, including a persisted operation ID and spool
- **AND** the next run SHALL try that upload again

#### Scenario: Explicit legacy-create resolution

- **WHEN** a pending upload has `legacyCreateStarted: true` after an uncertain create
- **THEN** `schedule discard-upload --artifact-sha256 <sha> --confirm` SHALL remove only that queue record under `run.lock`
- **AND** it SHALL preserve the local artifact and baseline while reporting that Cloud may already contain the version
