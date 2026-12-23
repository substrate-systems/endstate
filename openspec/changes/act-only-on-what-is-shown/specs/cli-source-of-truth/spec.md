## ADDED Requirements

### Requirement: Text of a setup does not control the terminal

Output for people SHALL replace each control character in the text of a setup, except line breaks and tabs, and each character that changes the direction of text. This SHALL hold for results, errors, remediations and warnings. JSON output and events SHALL keep the text as it is.

#### Scenario: Name with a control character

- **WHEN** a command without `--json` prints a name that has an escape character
- **THEN** the output has a replacement character in its place

#### Scenario: The same name in JSON

- **WHEN** the same command runs with `--json`
- **THEN** the envelope has the name unchanged, as an escaped JSON string
