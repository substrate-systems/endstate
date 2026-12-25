## ADDED Requirements

### Requirement: Consumers May Fold Resolutions That Need No Decision
As the one exception to the verbatim-rendering rule of "Restore Envelope Includes Config Generation Resolutions", a consumer MAY fold config resolutions that need no decision into one summary line that the consumer writes. The line SHALL state only counts computed from the folded rows and what their `resolution` values establish. Every row that the consumer neither folds nor shows as its label alone SHALL stay outside that line, with the engine-authored `label`, `message` and `remediation`.

#### Scenario: Legacy and absent-target rows fold into one line
- **WHEN** a restore result contains `legacy_unverified` rows with status `skipped` and reason `restore_not_enabled`, and an `unknown` row with reason `target_not_detected`
- **THEN** a consumer may show one summary line for those rows

#### Scenario: A row that needs a decision is never folded
- **WHEN** a restore result contains an `unknown` row with reason `ambiguous_target_instance`, or an `incompatible` or `migrate` row
- **THEN** the consumer keeps that row out of the summary line, with the engine label, message and remediation

### Requirement: Only Qualifying Rows Fold Into The Summary Line
A row SHALL qualify only when all of these hold:
- its `status`, when present, is not `failed`, `rolled_back` or `rollback_failed`;
- its `reason` is absent or one of `target_not_detected`, `already_up_to_date`, `restore_filtered` and `restore_not_enabled`;
- its `resolution` is `legacy_unverified`, or `unknown` with one of those reasons.

A `config-resolution` stream event has no `status`, so a failure reason on the event SHALL keep the row out of the summary line.

#### Scenario: A failed row is never folded
- **WHEN** a `legacy_unverified` row has status `failed`, `rolled_back` or `rollback_failed`
- **THEN** the consumer keeps that row out of the summary line

#### Scenario: A failure reason on a stream event is never folded
- **WHEN** a `config-resolution` event has resolution `legacy_unverified` and reason `target_collision`, or resolution `direct` and reason `backup_failed`
- **THEN** the consumer keeps that event out of the summary line and shows the engine message

#### Scenario: An unlisted reason never folds
- **WHEN** an `unknown` row has a reason that this requirement does not list, or no reason
- **THEN** the consumer keeps that row out of the summary line

### Requirement: Rows Outside The Summary Line May Share A Card
A consumer MAY show rows outside the summary line that have the same `resolution`, `label` and `message` on one card, with that copy once, each distinct `remediation` and a line for each row. A row with reason `ambiguous_target_instance` SHALL keep a card of its own, because the person chooses its target.

#### Scenario: Rows with the same copy share a card
- **WHEN** two `incompatible` rows have the same `label` and `message`
- **THEN** the consumer may show one card with that copy and a line for each row

#### Scenario: An ambiguous target keeps its own card
- **WHEN** two rows with reason `ambiguous_target_instance` have the same `resolution`, `label` and `message`
- **THEN** the consumer shows each row on its own card

### Requirement: A Compatible Row May Show Its Label Alone
A consumer MAY show a `direct` row as its engine `label` alone, and rows with the same label on one such line. The row SHALL meet the `status` and `reason` conditions of "Only Qualifying Rows Fold Into The Summary Line" for this.

#### Scenario: A compatible row may show its label alone
- **WHEN** a `direct` row has status `planned` and no reason
- **THEN** the consumer may show only its engine label

#### Scenario: A compatible row with a failure reason is shown in full
- **WHEN** a `direct` row has reason `app_running`
- **THEN** the consumer shows that row with the engine label, message and remediation

### Requirement: Folded Rows Keep Their Engine Copy
In the preview and the results, the consumer SHALL keep each folded row's `label`, `message` and `remediation` available verbatim through progressive disclosure. A live progress list during a run MAY show the summary line alone, because the results that follow carry that copy.

#### Scenario: Folded rows keep their engine copy in the results
- **WHEN** a consumer shows one summary line for folded rows in the results
- **THEN** the engine label, message and remediation of each row remain available verbatim behind disclosure
