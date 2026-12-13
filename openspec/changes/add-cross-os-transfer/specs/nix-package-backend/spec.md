## MODIFIED Requirements

### Requirement: Apply realizes the desired package set as one atomic generation switch
Apply SHALL compute a single plan over the desired Nix package set and SHALL realize the packages to add with one operation that advances the profile generation only on full success of that operation, using `nix profile add` (not the deprecated `install` alias). Attributes removed by the pre-switch availability filter are not part of the operation.

#### Scenario: Full success advances the generation
- **WHEN** every package to add builds and commits successfully
- **THEN** the profile generation SHALL advance
- **AND** each added package SHALL be reported with status `installed`

#### Scenario: Any failure leaves the prior generation intact
- **WHEN** at least one package in the realize operation fails
- **THEN** the profile generation SHALL NOT advance
- **AND** no package SHALL be installed by that run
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

### Requirement: Unrealizable attributes are filtered before the generation switch

Before the atomic switch, apply SHALL evaluate every Nix attribute to add, with the realizer's own installable resolution and settings, in one evaluation. An attribute that does not exist or is not available on the host (unfree, broken, unsupported platform) SHALL be reported `failed` with the evaluation's reason, and SHALL NOT be passed to `nix profile add`. The remaining attributes SHALL be realized as one generation switch.

#### Scenario: One unfree attribute does not sink the set
- **WHEN** the set to add contains one unfree attribute and the realizer does not allow unfree packages
- **THEN** that attribute SHALL be reported `failed` with its reason
- **AND** the other attributes SHALL be realized and the generation SHALL advance

#### Scenario: The check is one evaluation
- **WHEN** apply filters N attributes
- **THEN** the engine SHALL run one evaluation over the set, not one per attribute
