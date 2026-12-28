## ADDED Requirements

### Requirement: A captured folder carries settings files

A folder named in `capture.files` SHALL count as captured only when at least
one file from it is saved. The capture SHALL keep its usual counts and
messages for files that stay behind.

#### Scenario: An existing folder has no fitting file

- **WHEN** a capture finds a folder and saves none of its files
- **THEN** the save has neither the folder nor an entry to restore it
- **AND** the folder is absent from the capture's collected paths
- **AND** if the module yields nothing else and there is no other reason, the capture reports `not_found`
- **AND** the lack of fitting files does not fail capture, even for a required folder

#### Scenario: An update finds no settings for a module

- **WHEN** an earlier save has eligible settings of a module and the update finds none on this computer
- **THEN** the update keeps the earlier settings that today's rules allow
- **AND** it reports `earlier_settings_not_found`
