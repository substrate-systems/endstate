## ADDED Requirements

### Requirement: A direct restore checks the files that the save holds

When a config set is restored without a migration and without a platform mapping, the engine SHALL apply the validations of the generation to the files that the save holds, before and after the write. A validation for a file that the save does not hold SHALL NOT fail the set. The validations of a migration edge, and those after a migration or a mapping, SHALL apply to every file that they name.

#### Scenario: Optional file that the source computer did not have

- **WHEN** a generation has a `file-exists` validation for an optional file, and a save holds only other files of the set
- **THEN** the set is restored with the files that the save holds

#### Scenario: Older save

- **WHEN** a save of an earlier release holds a file of the set, and the validation of today names another file
- **THEN** the set is restored

#### Scenario: Damaged file

- **WHEN** a save holds a file that its `json-parse` validation refuses
- **THEN** the set fails with `staging_validation_failed` and the target stays as it is
