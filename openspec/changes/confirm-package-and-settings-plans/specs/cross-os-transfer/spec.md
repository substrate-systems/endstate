## ADDED Requirements

### Requirement: Settings files follow an app after Nix setup

When a saved settings file needs a Nix app, a preview and `plan` SHALL count the app as expected if the run can perform the one-time setup. The file SHALL still pass the usual restore checks. The warning about a program of Windows in a settings file SHALL count apps by the same rule.

#### Scenario: The run can set up Nix

- **WHEN** a selected Nix app has a saved file and the run can set up Nix
- **THEN** the preview SHALL report the file as `planned` if it passes the restore checks
- **AND** `plan` SHALL omit the `target_not_detected` warning for that file

#### Scenario: A settings file starts a program that comes after the setup

- **WHEN** a saved file starts a program of Windows and the same run sets up Nix and installs the app that brings this program
- **THEN** the preview and `plan` SHALL NOT give the `file_names_other_system` warning for that program

#### Scenario: The run cannot set up Nix

- **WHEN** the app has no detected copy and the setup needs a separate terminal command or the preview uses `--no-bootstrap`
- **THEN** the preview SHALL keep the reason `target_not_detected`
- **AND** `plan` SHALL keep that warning when the setup needs a separate terminal command
