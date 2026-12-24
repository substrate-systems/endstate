## ADDED Requirements

### Requirement: Six commands that write refuse an option that they cannot follow

`apply`, `capture`, `rebuild`, `restore`, `revert` and `export-config` SHALL refuse an option that the engine does not know, before they change anything. They SHALL also refuse `--only`, `--exclude` and `--restore-filter` where the command does not limit itself by that option, except `capture --restore-filter`, which has no effect. The error SHALL name the option and SHALL NOT repeat its value.

#### Scenario: Misspelt preview

- **WHEN** `endstate apply --manifest setup.jsonc --dryrun` is run
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and the message names `--dryrun`
- **AND** nothing is installed or written

#### Scenario: Selection that the command does not have

- **WHEN** `endstate restore --manifest setup.jsonc --enable-restore --only apps.example` is run
- **THEN** the command fails, and the message names `--only`
- **AND** no setting is restored

#### Scenario: Misspelt preview of an export

- **WHEN** `endstate export-config --manifest setup.jsonc --dryrun` is run
- **THEN** the command fails, and the message names `--dryrun`
- **AND** no file is exported

#### Scenario: Command that only reads

- **WHEN** `endstate capabilities --json` is run with an option that the engine does not know
- **THEN** the command answers as it does without the option

### Requirement: A command without a dry run refuses `--dry-run`

A command that writes and has no dry run (`capture`, `import`, `bootstrap`, `backup`, `account` and `schedule`) SHALL refuse `--dry-run` with the error for an unknown option, before it changes anything.

#### Scenario: Dry run that the command does not have

- **WHEN** `endstate capture --dry-run` is run
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and the message names `--dry-run`
- **AND** no save is written
