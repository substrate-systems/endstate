## ADDED Requirements

### Requirement: Capture Reports Files Kept for Reference

Personal capture SHALL save files declared as kept only. Each matching declaration in `configModules[].keptOnly` SHALL say whether its files were saved. Its message SHALL be the save message of the declaration when they were saved, and SHALL say that the save does not have them when they were left out.

#### Scenario: The person leaves the files out

- **WHEN** a module with matching files is named in `capture --without-kept`
- **THEN** capture leaves those files out, keeps the module's other settings, and reports `saved: false`
- **AND** the message says that the person left the files out and that the save does not have them
- **AND** without the option, capture saves the matching files and reports `saved: true`

#### Scenario: There are no matching files

- **WHEN** no matching file is present
- **THEN** capture omits the notice for that declaration

#### Scenario: Save for another person

- **WHEN** capture runs with `--share`
- **THEN** the share leaves all kept-only files out

#### Scenario: A link leads to a kept file

- **WHEN** the captured directory has a link with another name that leads to a kept-only file
- **THEN** the save does not have the file under the name of the link

### Requirement: Update Keeps the Kept Files of a Module That It Did Not Read

An update that did not read the module anew SHALL keep its kept-only files byte for byte. Only the choice of the person SHALL leave them out of it. The entry that restores their directory SHALL then exclude the pattern of the module. When the update read the module anew, the ordinary rules SHALL decide.

#### Scenario: The update does not read the module anew

- **WHEN** `capture --update` names only another app, or this computer has no settings of the module, or the module is for another system
- **THEN** the new save has the kept-only files with the bytes of the earlier save, also when it replaces that save
- **AND** no `kept_only_replaced` and no `earlier_settings_left_out` warning names them

#### Scenario: The earlier save has no exclusion

- **WHEN** the entry in the earlier save has no `exclude` with the pattern of the module
- **THEN** the entry in the new save has it

#### Scenario: Update replaces an earlier file

- **WHEN** `capture --update` reads the module anew and replaces a kept file with different bytes
- **THEN** capture warns once for its module and says that an earlier save that the person kept still has the earlier values
- **AND** an identical file or an intentional omission does not give a replacement warning

#### Scenario: A file is no longer present

- **WHEN** `capture --update` reads the module anew and does not find a kept file of the earlier save
- **THEN** capture leaves it out and names it in `earlier_settings_left_out`
- **AND** capture stays silent about the omission if the person used `--without-kept`
