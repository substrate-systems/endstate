## ADDED Requirements

### Requirement: Setup Leaves Kept Files in the Save

A legacy directory restore SHALL exclude the kept-only files of its module. The engine SHALL apply this exclusion to each restore entry of the module, whether the save has it or not. Apply, restore, rebuild, and the daily run SHALL leave the corresponding files on the target alone.

#### Scenario: The save holds kept files

- **WHEN** plan or setup reads a save with kept-only files
- **THEN** its `staying[]` includes one `kept_only` notice per matching declaration, with a saved file path and the directory in the message
- **AND** the notice applies on the same or a different system, with restore enabled, disabled, or filtered
- **AND** the notice alone does not make a run `partial` or the module's planned restore `partly`

#### Scenario: The save does not exclude the files

- **WHEN** an entry of the module in an old save or in a setup made by hand has no `exclude` for the files, or is such a file itself
- **THEN** plan, apply, rebuild, and restore leave the files out as for a new save

#### Scenario: Restore runs by itself

- **WHEN** `restore` runs with a save that has kept-only files
- **THEN** it leaves the files alone and its answer gives no notice

#### Scenario: The person reverts a setup

- **WHEN** revert undoes a restore of the directory
- **THEN** it puts back the directory from before setup and keeps the displaced files in its backup
