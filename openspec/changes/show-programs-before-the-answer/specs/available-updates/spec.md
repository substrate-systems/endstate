## ADDED Requirements

### Requirement: No package manager keeps the updates of another one back

With `--events jsonl`, `updates` SHALL send an `updates` event as soon as a package manager has answered or failed. The event SHALL have the sources, rows and unchecked apps of that package manager as the answer has them, and in `remaining` the package managers that still work. No event SHALL repeat a package manager. The answer SHALL stay complete.

#### Scenario: One package manager is slow

- **WHEN** Winget has answered and Chocolatey still asks its servers
- **THEN** an event has the updates of Winget and names `chocolatey` in `remaining`

#### Scenario: A person installs an update meanwhile

- **WHEN** a person starts `install-updates` with a row of the event while Chocolatey still asks its servers
- **THEN** `updates` ends Chocolatey and its answer names it with the status `failed` and the reason `stopped`
- **AND** the update starts within two seconds, and not after Chocolatey would have answered
