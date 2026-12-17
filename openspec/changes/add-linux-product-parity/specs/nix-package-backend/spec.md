## MODIFIED Requirements

### Requirement: Nix package references resolve to pinned installables
The Nix realiser SHALL resolve `App.Refs["linux"]` and `App.Refs["darwin"]` to immutable installables. Release defaults SHALL use a revision-locked input and SHALL NOT use a floating registry alias or branch. The engine SHALL skip apps without a Nix reference and SHALL NOT pass non-Nix references to Nix.

#### Scenario: Bare attribute is pinned
- **WHEN** a Nix ref is a bare attribute name under release defaults
- **THEN** it SHALL resolve against the revision-locked Nixpkgs input embedded for that release
- **AND** the effective input revision SHALL be available to the provisioning record

#### Scenario: Explicit flakeref passes through
- **WHEN** an explicit installable already names its canonical immutable input and requested target
- **THEN** the engine SHALL preserve that requested installable unchanged in provisioning provenance
- **AND** mutation SHALL consume a canonical immutable installable for the same evaluated derivation and selected outputs
- **AND** the engine SHALL retain the effective input separately

#### Scenario: Explicit flakeref is locked before mutation
- **WHEN** a Nix ref is an explicit flakeref installable
- **THEN** before mutation, the engine SHALL record the requested target separately and resolve a canonical locked installable for the requested attribute and output
- **AND** `nix profile add` SHALL receive that exact locked installable rather than the earlier floating ref

#### Scenario: Explicit flakeref cannot be locked
- **WHEN** an explicit flakeref cannot be converted to an immutable installable for the requested target before mutation
- **THEN** the engine SHALL fail with `INPUT_PROVENANCE_UNRESOLVED`
- **AND** it SHALL NOT inspect one revision and then mutate through the unresolved ref

#### Scenario: Advanced immutable override is recorded honestly
- **WHEN** an advanced user overrides the Nixpkgs input with a reference whose evaluated derivation and selected outputs are frozen before mutation
- **THEN** the engine SHALL use the resolved override
- **AND** it SHALL record the effective immutable resolution and actual source metadata rather than claiming the release default was used

#### Scenario: App with no Nix ref is skipped
- **WHEN** an app has no `linux`/`darwin` ref on the realizer path
- **THEN** the app SHALL be skipped
- **AND** no Winget, native-Linux-manager, Flatpak, Snap, or Brew reference SHALL be passed to Nix

## ADDED Requirements

### Requirement: Provisioning records portable intent and effective Nix resolution separately
For every Nix package operation, the engine SHALL record the portable package attribute or explicit requested installable separately from its immutable effective resolution. The Provisioning Generation and inspection output SHALL expose enough data to reproduce that resolution. They SHALL NOT treat an observed source-manager version as a Nix pin.

#### Scenario: The package source remains mutable
- **WHEN** a Nix package operation uses a mutable source
- **THEN** a frozen native derivation, selected outputs, and effective lock graph MAY establish immutable resolution
- **AND** the record SHALL distinguish mutable source metadata from the immutable mutation installable
- **AND** it SHALL NOT describe the source as a revision pin

#### Scenario: Mapped external package is applied
- **WHEN** a portable attribute captured from an external Linux manager is applied through the release Nixpkgs input
- **THEN** the provisioning record SHALL identify both the portable attribute and the effective immutable input
- **AND** it SHALL retain the source-manager version only as capture evidence

#### Scenario: Exact resolution cannot be established
- **WHEN** a requested release-default or advanced input cannot produce an immutable mutation installable before mutation
- **THEN** the engine SHALL fail before mutation with stable error `INPUT_PROVENANCE_UNRESOLVED`
- **AND** it SHALL NOT provide a product-flow override that silently performs a floating operation
