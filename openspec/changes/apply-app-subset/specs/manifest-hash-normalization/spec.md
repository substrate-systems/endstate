## MODIFIED Requirements

### Requirement: CRLF-to-LF Normalization Before Hashing

The engine SHALL normalize all CRLF (`\r\n`) sequences to LF (`\n`) in manifest file content before computing the SHA256 hash. The hash of a file with includes SHALL also cover the hash of each included file, in the order of `includes`. The same logical manifest content therefore has the same hash on every platform and with every editor, and a change in an included file changes the hash.

#### Scenario: Same content with different line endings produces the same hash

- **WHEN** a manifest file uses CRLF line endings (Windows default)
- **AND** the same content exists in a file with LF line endings (Unix/macOS)
- **THEN** both files produce the same manifest hash

#### Scenario: Hash is computed on raw file content after normalization

- **WHEN** a manifest without includes is hashed
- **THEN** the engine reads the raw file bytes, normalizes CRLF to LF, then computes SHA256
- **AND** the hash is NOT computed on the parsed or expanded manifest (it reflects the source file)

#### Scenario: An included file counts

- **WHEN** a manifest has includes
- **THEN** its hash is that of its own normalized bytes followed by the hash of each included file, in the order of `includes`
- **AND** a changed app in an included file changes the hash, and other line endings there do not

#### Scenario: A capture bundle has the hash of its manifest

- **WHEN** a command reads a capture bundle
- **THEN** the hash is that of the manifest inside it

#### Scenario: Hash is truncated to 16 hex characters

- **WHEN** a manifest hash is computed
- **THEN** the result is the first 16 characters of the lowercase hex-encoded SHA256 digest

#### Scenario: Missing manifest file returns empty or null hash

- **WHEN** a manifest file does not exist at the specified path
- **THEN** the hash result is empty (or null/nil) rather than an error

## ADDED Requirements

### Requirement: A run can be held to one manifest hash

`apply --expect-manifest-hash <hash>` SHALL fail with `MANIFEST_CHANGED` when the hash of the manifest that it reads is another one, before it looks anything up, installs or writes. The engine SHALL compute the hash from the bytes that it then reads the setup from. The error SHALL give the path and both hashes in `detail`, and a remediation. A missing or empty value SHALL fail with `MANIFEST_VALIDATION_ERROR`. Capabilities SHALL list the option in `commands.apply.flags`.

#### Scenario: The file changed after the plan
- **WHEN** a client passes the `manifest.hash` of a plan, and an app was added to the file after it
- **THEN** `apply` fails with `MANIFEST_CHANGED`, and nothing was looked up, installed or written
- **AND** the same holds for a change in an included file

#### Scenario: The file is the same
- **WHEN** a client passes the `manifest.hash` of a plan of the unchanged file, or of the file with other line endings
- **THEN** `apply` and `apply --dry-run` run as without the option

#### Scenario: Another command
- **WHEN** `plan`, or another command than `apply`, gets the option
- **THEN** it fails with `MANIFEST_VALIDATION_ERROR` that names the option

#### Scenario: What the hash does not cover
- **WHEN** only a saved settings file beside the manifest changed
- **THEN** the hash is the same and `apply` starts
