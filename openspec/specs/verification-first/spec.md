# verification-first Specification

## Purpose
Defines that success in Endstate is determined by observable post-execution state, not by whether a command appeared to run without errors.

## Requirements
### Requirement: Success Means Verified State

A command SHALL report success only when post-execution verification confirms the desired state is achieved, not merely that the command exited zero.

#### Scenario: Apply verifies package presence after install
- **WHEN** `apply` completes an install operation for a package
- **THEN** the verifier confirms the package is present on the system
- **AND** the apply result for that entry reflects the verification outcome, not just the install exit code

#### Scenario: Restore verifies file state after copy
- **WHEN** `apply --EnableRestore` completes a file restore operation
- **THEN** the verifier confirms the target file exists and matches expectations
- **AND** a failed verification is reported even if the copy command succeeded

#### Scenario: A command that the setup just installed on Windows
- **WHEN** an installer adds its folder to the PATH in the registry, and a check looks for its command in a process that began before
- **THEN** the check finds the command, with the variables of that PATH expanded as in a new process
- **AND** a command that is on neither PATH is still reported as not found

### Requirement: Verification Failures Are Surfaced

Failed verifications SHALL be clearly reported and SHALL NOT be silently swallowed.

#### Scenario: Failed verification appears in output
- **WHEN** a verifier detects that expected state was not achieved
- **THEN** the failure is included in the command output
- **AND** the overall command result reflects the failure

#### Scenario: JSON envelope includes verification results
- **WHEN** `apply --json` is run
- **THEN** the JSON envelope contains per-entry verification status
- **AND** entries with failed verification are distinguishable from those that passed

#### Scenario: An app that Winget does not have
- **WHEN** an installation ends because the source of Winget has no package with the ID
- **THEN** the app is `failed` with the reason `not_found`
- **AND** the message names the ID and the source in words, without the exit code

### Requirement: Backup Push Reaches Its Negotiated Durability Boundary

A backup push SHALL report success only after the durability boundary negotiated
by its create-version response: explicit commit when `requiresCommit` is true,
or the legacy create-is-durable boundary when the field is absent or false.

#### Scenario: Legacy create is a valid durability boundary

- **WHEN** a legacy backend returns a successful create-version response without
  `requiresCommit`
- **THEN** the engine MAY report a successful push after all returned blobs are
  uploaded
- **AND** SHALL NOT require a nonexistent commit endpoint
