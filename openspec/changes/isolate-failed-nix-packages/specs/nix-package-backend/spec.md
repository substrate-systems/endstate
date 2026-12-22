## MODIFIED Requirements

### Requirement: Apply realizes the desired package set as one atomic generation switch
Apply SHALL compute a single plan over the desired Nix package set and SHALL realize the packages to add with one operation that advances the profile generation once, using `nix profile add` (not the deprecated `install` alias). When that operation fails because of individual packages, apply SHALL exclude exactly the packages that fail and SHALL realize the remaining packages with one operation. A run SHALL advance the profile generation at most once for its additions.

#### Scenario: Full success advances the generation
- **WHEN** every package to add builds and commits successfully
- **THEN** the profile generation SHALL advance
- **AND** each added package SHALL be reported with status `installed`

#### Scenario: One package fails to build
- **WHEN** a package in the operation cannot be built and the others can
- **THEN** that package SHALL be reported `failed` with reason `build_failed`
- **AND** the other packages SHALL be installed in one generation switch and reported `installed`

#### Scenario: A build fails while one cache is unreachable
- **WHEN** Nix warns about an unreachable cache, one package cannot be built and the others can
- **THEN** only that package SHALL be reported `failed` with reason `build_failed`
- **AND** its message SHALL name the connection as a possible cause

#### Scenario: Two packages provide the same file
- **WHEN** a package to add provides a file that another package in the profile or in the operation already provides at the same priority
- **THEN** the package to add SHALL be reported `failed` with reason `file_conflict`, and of two packages to add the later requested one
- **AND** a package already in the profile SHALL stay installed
- **AND** its message SHALL name the other package when the engine can identify it
- **AND** a package that only an excluded package blocked SHALL return to the operation
- **AND** the remaining packages SHALL be installed in one generation switch

#### Scenario: Any failure leaves the prior generation intact
- **WHEN** the operation fails and no individual package can be shown to be the cause
- **THEN** the profile generation SHALL NOT advance
- **AND** no package SHALL be installed by that run
- **AND** the prior generation SHALL remain the current generation

#### Scenario: A backend failure is not blamed on a package
- **WHEN** the operation fails because the daemon, permissions, network or store space fails, or Nix reports that the host has no connection
- **THEN** the engine SHALL NOT retry with fewer packages
- **AND** the prior generation SHALL remain the current generation

#### Scenario: Already-present packages are not re-added
- **WHEN** a desired package is already in the current generation
- **THEN** it SHALL be reported with status `present` and reason `already_installed`
- **AND** it SHALL NOT be passed to `nix profile add`

#### Scenario: Dry run makes no changes
- **WHEN** apply runs with `--dry-run`
- **THEN** the plan SHALL be emitted
- **AND** no generation switch SHALL be performed

## ADDED Requirements

### Requirement: Every advertised Nix package has a prebuilt copy at the pinned revision
Required CI SHALL verify that each Nix package the catalogue advertises for x86_64 Linux can be fetched from the public binary cache at the pinned revision, unless its licence prevents the cache from serving it. An exception SHALL be listed by package with its reason, and CI SHALL fail when a listed exception is no longer needed.

#### Scenario: A pinned package was never built
- **WHEN** the catalogue advertises a free package with no prebuilt copy at the pinned revision and no listed exception
- **THEN** required CI SHALL fail and name the package

#### Scenario: An exception becomes stale
- **WHEN** a listed exception has a prebuilt copy
- **THEN** required CI SHALL fail and name the exception
