## ADDED Requirements

### Requirement: A command that writes does not ignore an option

`apply`, `capture`, `rebuild`, `restore` and `revert` SHALL refuse an option that the engine does not know, before they change anything. They SHALL also refuse `--only`, `--exclude` and `--restore-filter` where the command does not limit itself by that option, except `capture --restore-filter`, which has no effect. The error SHALL name the option and SHALL NOT repeat its value.

#### Scenario: Misspelt preview

- **WHEN** `endstate apply --manifest setup.jsonc --dryrun` is run
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and the message names `--dryrun`
- **AND** nothing is installed or written

#### Scenario: Selection that the command does not have

- **WHEN** `endstate restore --manifest setup.jsonc --enable-restore --only apps.example` is run
- **THEN** the command fails, and the message names `--only`
- **AND** no setting is restored

#### Scenario: Command that only reads

- **WHEN** `endstate capabilities --json` is run with an option that the engine does not know
- **THEN** the command answers as it does without the option
