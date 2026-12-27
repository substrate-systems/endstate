## ADDED Requirements

### Requirement: A warning reflects the result of a single-file restore

A live apply SHALL count a single-file restore in `file_names_other_system` only when the file was restored or already matched.

#### Scenario: Linux refuses to write a file that names a Windows path

- **WHEN** a single-file restore from Windows fails
- **THEN** the restore item gives the reason
- **AND** the paths warning leaves out that file
