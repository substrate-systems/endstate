## ADDED Requirements

### Requirement: Setup shows what the capture could not read

Plan, apply and rebuild SHALL show the apps, settings and sources the capture could not read. The information SHALL leave setup actions and results as they were.

#### Scenario: Set up from a save with gaps

- **WHEN** a person previews or runs a setup from a save with capture gaps
- **THEN** the answer names the unread apps, settings and sources
- **AND** apps already saved and apps left out on purpose are omitted
- **AND** the answer counts Windows uninstall entries that cannot be named or matched in one line
- **AND** the terminal uses display names for named uninstall entries
- **AND** for a failed source with saved apps, the terminal says that apps can remain from an earlier reading

#### Scenario: Capture reads only part of a source

- **WHEN** a requested source fails or gives only part of its list
- **THEN** the private save names that source
- **AND** a later complete reading clears its mark, including in a kept save when no app changes
- **AND** an update that does not ask that source keeps its mark
- **AND** a refresh of a kept save never adds a mark for a source that the capture read
- **AND** a file made for sharing omits these details

#### Scenario: The save records no gaps

- **WHEN** a save records no capture gaps
- **THEN** the answer has no extra object
