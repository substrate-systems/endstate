## ADDED Requirements

### Requirement: Registry secret coordinates have one reading rule

The engine SHALL read a module's registry secret declarations as follows. A registry coordinate in `secrets.files` or `secrets.registryKeys` SHALL mark both the key at that path with its subkeys and the value named by its last component under the parent key. An entry in `secrets.registryValues` SHALL mark one named value, every value of a key when `valueName` is empty, and the same values in subkeys when `subkeys` is true. The engine SHALL compare keys case-insensitively after it normalizes the hive spelling. A registry-shaped declaration that the engine cannot resolve SHALL make the module's secret boundary unknown.

#### Scenario: A coordinate names a key and a value

- **WHEN** a module declares the secret `HKCU\Software\Vendor\Token`
- **THEN** capture treats the key `HKCU\Software\Vendor\Token` and its subkeys as secret
- **AND** capture treats the value `Token` under `HKCU\Software\Vendor` as secret

#### Scenario: An unresolvable declaration makes the boundary unknown

- **WHEN** a module declares a registry secret that the engine cannot resolve
- **THEN** every registry capture entry of that module conflicts with the secret boundary

### Requirement: Capture filters secrets out of registry data

Capture SHALL remove every declared secret key and value from exported registry data before the data enters the bundle. The engine SHALL parse the filtered data again. When the filtered data does not parse or still contains a secret item, capture SHALL skip that entry as a conflict. `counts.sensitiveExcludedCount` SHALL include each registry key and value that the filter removed; a value inside a removed key counts only as part of that key.

#### Scenario: A secret value inside a captured key is removed

- **WHEN** a module captures `HKCU\Software\Vendor` and declares the value `Token` under that key as secret
- **THEN** the bundle contains the other values of `HKCU\Software\Vendor`
- **AND** the bundle does not contain `Token`
- **AND** `counts.sensitiveExcludedCount` counts the removed value

### Requirement: A conflicting registry entry is skipped, not the module

When a registry capture entry is equal to or inside a declared secret key, names a declared secret value, or cannot be checked against the module's secrets, capture SHALL skip only that entry and SHALL capture the module's other entries. Capture SHALL add one `config_secret_scope_conflict` warning for the module to `warnings[]`, with `moduleId` set to the module ID, and SHALL add the same message to that module's `configModules[].warnings`. The skipped entry SHALL NOT be exported or read.

#### Scenario: One conflicting entry does not fail the module

- **WHEN** a module captures two registry keys and one of them is inside a declared secret key
- **THEN** capture captures the other key
- **AND** `warnings[]` contains one `config_secret_scope_conflict` warning with the module's `moduleId`
- **AND** the module's `configModules[].warnings` contains the same message

### Requirement: Validation mode keeps the strict registry boundary

In the internal validation mode, capture SHALL fail a module when a registry capture entry is equal to or inside a declared secret key, names a declared secret value, or cannot be checked against the module's secrets. It SHALL filter a secret below a captured key out of the export, as production does.

#### Scenario: Validation mode fails on an entry inside a secret

- **WHEN** a validation-mode capture selects a module whose registry capture entry is equal to or inside a declared secret key
- **THEN** capture fails before it reads the registry

#### Scenario: Validation mode filters a secret below a captured key

- **WHEN** a validation-mode capture exports a key that has a declared secret key below it
- **THEN** the bundle contains the other keys and values of the captured key
- **AND** the bundle does not contain the secret key

### Requirement: The shipped catalog is consistent with its secrets

The release test suite SHALL fail when a shipped module's registry capture contradicts its own secret declaration, or when a module file in the catalog does not load.

#### Scenario: A contradicting module blocks the release

- **WHEN** a shipped module captures a registry key that its own secret declaration covers
- **THEN** the catalog integrity test fails

### Requirement: A recorded list of what a person typed stays behind

A shipped module SHALL declare as secret every place in which its app records commands, addresses, servers, query parameters or searches while a person types them. In the registry, the module names the value or the subkey of the list, so the other settings of the key still travel. A thing that a person saved on purpose, such as a bookmark, a snippet, a playlist or a connection, is no such list.

#### Scenario: The list is a registry value

- **WHEN** an app keeps the typed commands in one value beside its options
- **THEN** the saved setup holds the options
- **AND** it does not hold the value

### Requirement: A file with a recorded list stays behind as a whole

A shipped module SHALL withhold a file as a whole when its app keeps a list of what a person typed in it, because capture does not leave out a part of a file. The module notes SHALL name the list and say what the person has to set again.

#### Scenario: The list is a part of the options file

- **WHEN** an app keeps the typed searches in its options file
- **THEN** the file is not in the saved setup
- **AND** the other files of the module are in it
