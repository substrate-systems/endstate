## ADDED Requirements

### Requirement: A Mapping Can Validate a Transferred Directory

`directory-exists` SHALL validate that the named local object is a directory. Staging, target verification and journal validation SHALL use the existing path containment and link rules. A platform mapping's target check SHALL resolve to a directory transferred by that mapping.

#### Scenario: Asset names are chosen by the person

- **WHEN** a mapped configuration set carries an allowed resource into a transferred directory
- **THEN** the directory may satisfy its named validation without requiring a particular resource filename

#### Scenario: The mapped payload holds a file where a directory is expected

- **WHEN** a `directory-exists` check names a regular file, a missing path or a link
- **THEN** validation fails and the mapped settings do not commit
