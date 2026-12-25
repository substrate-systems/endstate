## ADDED Requirements

### Requirement: Text of a setup does not control the terminal

Output for people SHALL replace each control character in the text of a setup, except line breaks and tabs, and each character that changes the direction of text. This SHALL hold for results, errors, remediations and warnings. JSON output and events SHALL keep the text as it is.

#### Scenario: Name with a control character

- **WHEN** a command without `--json` prints a name that has an escape character
- **THEN** the output has a replacement character in its place

#### Scenario: The same name in JSON

- **WHEN** the same command runs with `--json`
- **THEN** the envelope has the name unchanged, as an escaped JSON string

### Requirement: Only a plan answers for another system

The engine SHALL refuse `--target` for every command but `plan` with `MANIFEST_VALIDATION_ERROR`, before it reads or changes anything. The message SHALL name the option as for any other option that a command cannot follow.

#### Scenario: A verify for another system

- **WHEN** `verify --target linux` runs
- **THEN** it fails with `MANIFEST_VALIDATION_ERROR` and the message names `--target`

### Requirement: An option takes its value in two forms

Each option with a value SHALL take it as the next argument or after an equals sign, with the same meaning. `rollback` and `native` SHALL refuse the second form.

#### Scenario: Manifest after an equals sign

- **WHEN** `apply --manifest=setup.jsonc --dry-run` runs
- **THEN** it acts as `apply --manifest setup.jsonc --dry-run`
