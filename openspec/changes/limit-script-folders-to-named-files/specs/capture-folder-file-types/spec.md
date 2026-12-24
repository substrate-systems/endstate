## ADDED Requirements

### Requirement: A folder capture can name the files that travel

An entry of `capture.files` that captures a folder SHALL accept the optional field `includeGlobs`, a list of patterns. When the list is not empty, only a file that matches one of the patterns is saved. `capture.excludeGlobs` and `secrets.files` still apply to these files. An entry without the field, or an entry for a single file, works as before.

#### Scenario: Only the named files of a folder travel

- **WHEN** an entry captures a folder with `includeGlobs` `["*.lua", "colors\\*.toml"]`
- **AND** the folder holds `init.lua`, `lib\tools.lua`, `colors\night.toml`, `night.toml` and `token`
- **THEN** the saved setup holds `init.lua`, `lib\tools.lua` and `colors\night.toml`
- **AND** it holds neither `night.toml` nor `token`

#### Scenario: A withheld file stays behind although a pattern names it

- **WHEN** a file matches `includeGlobs` and also a place in `secrets.files`
- **THEN** the file is not in the saved setup

### Requirement: A pattern matches a file name or a path

A pattern in `includeGlobs` without a folder, such as `*.lua`, SHALL match the name of a file at any depth. A pattern with a folder, such as `colors\*.toml`, SHALL match the whole path below the captured folder, and its part `**` stands for any number of folders. Upper and lower case count as the same.

#### Scenario: A malformed pattern lets nothing travel

- **WHEN** a pattern is malformed
- **THEN** it matches no file, so the files that only this pattern names stay behind

### Requirement: A script folder names the files that travel

A shipped module that captures a folder in which people keep scripts, macros, plug-ins or add-ons SHALL give that folder `includeGlobs`. The list names the file types of the program code and of the themes, presets, snippets and layouts that the app documents for the folder. A type that programs use for any data, such as `.json`, `.xml`, `.ini`, `.txt` or `.db`, SHALL appear only with a fixed file name or in a fixed subfolder that the app documents.

#### Scenario: A file that a script writes stays behind

- **WHEN** a script writes a login into a file beside itself, under any name that the list does not name
- **THEN** the file is not in the saved setup

#### Scenario: The things of the person travel

- **WHEN** the folder holds a script, theme, preset, snippet or layout of a type that the app documents for it
- **THEN** the file is in the saved setup

### Requirement: The folder of a repository never travels

A folder named `.git`, `.hg` or `.svn` inside a captured folder SHALL NOT be saved, because the address of a remote in it can hold a token. No module needs to name it.

#### Scenario: A script folder is a clone

- **WHEN** a captured folder, or a folder below it, holds a folder named `.git`
- **THEN** no file of that `.git` folder is in the saved setup

### Requirement: A place that no source describes is not captured whole

A shipped module SHALL capture a whole settings folder or registry key only when a public source says what the app keeps there. When a source names only some files or values, the module SHALL capture these alone. When no source describes the content, the module SHALL capture nothing from the place, and its notes SHALL say so and name another way to move the settings.

#### Scenario: A source names two files of a folder

- **WHEN** a source names two files of a settings folder and says nothing about the others
- **THEN** the saved setup holds these two files
- **AND** no other file of the folder is in it

#### Scenario: No source describes the content

- **WHEN** no source says what a settings database holds
- **THEN** the module captures nothing and its notes give the reason
