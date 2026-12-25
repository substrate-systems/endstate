## MODIFIED Requirements

### Requirement: Package-reference resolution is platform-keyed
Package-reference resolution SHALL prefer the `App.Refs` entry keyed by the host operating system. Without one, an app with `manual` SHALL have no reference on that host: it is a manual app there, and no package lane takes it. For any other app, resolution SHALL fall back to the first non-empty ref in the alphabetical order of the operating systems. `plan`, a preview, `apply` and `verify` SHALL use the same reference.

#### Scenario: Windows ref selected on Windows
- **WHEN** an app has a `refs.windows` entry and the host is Windows
- **THEN** `refs.windows` SHALL be used, unchanged from prior behavior

#### Scenario: Linux ref selected on Linux
- **WHEN** an app has a `refs.linux` entry and the host is Linux
- **THEN** `refs.linux` SHALL be used

#### Scenario: Fallback when no OS-keyed ref exists
- **WHEN** the host is Windows, and an app without `manual` has no `refs.windows` but has refs for two other systems
- **THEN** the ref of the system that comes first in alphabetical order SHALL be used, in every command and in every run
- **AND** on Linux and macOS such an app SHALL be skipped

#### Scenario: Manual app without a package on this host
- **WHEN** an app has `manual` and only a ref for another operating system
- **THEN** `plan`, a preview, `apply` and `verify` SHALL treat it as a manual app
- **AND** no package manager is asked about it, also when the app names a `driver`
- **AND** on macOS an app that names the `driver` of another system SHALL start no setup of Nix, and `--prune` SHALL remove nothing for it
