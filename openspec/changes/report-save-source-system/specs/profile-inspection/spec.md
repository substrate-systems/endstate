## ADDED Requirements

### Requirement: Inspection reports the source system when known

`profile inspect` SHALL emit `profile.sourceSystem` (`windows`, `linux`, or `darwin`) if the root `captureOs` or metadata `os` names a supported system and both agree when non-empty. Without a recorded system, inspection SHALL emit it only when every app in the resolved manifest, including excluded apps, has non-blank refs for exactly the same one supported system. All other accepted inputs, including empty manifests without a recorded system, SHALL omit the field.

#### Scenario: Inspect a capture

- **WHEN** a capture records its system in the manifest or metadata
- **THEN** inspection reports that system regardless of the app refs or the operating system running inspection

#### Scenario: Inspect an older save

- **WHEN** a save lacks a recorded system and every app has non-blank refs for the same single supported system
- **THEN** inspection reports that system

#### Scenario: Inspect a manifest for two systems

- **WHEN** a hand-written manifest declares apps for two systems and has no recorded system
- **THEN** inspection succeeds and omits `profile.sourceSystem`
