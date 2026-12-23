# Limit script folders to the files that a module names

## Why

People keep scripts and plug-ins in some of the folders that Endstate saves.
A script can write the login of a service into any file beside itself, under
any name. A list of names to leave out can never hold all of them. A folder
can also be the clone of a repository, and the address of its remote can hold
a token.

## What changes

- A folder in `capture.files` can name the files that travel, in the new
  optional field `includeGlobs`. Every other file stays behind.
- Each module that saves a script folder or a plug-in folder uses the field.
- A folder named `.git`, `.hg` or `.svn` never travels, from any folder. This
  is a rule of the engine, so no module needs to name it.

## Impact

- Affected specs: `capture-folder-file-types` (new), `capture-bundle-zip`.
- Affected code: `go-engine/internal/modules`, `go-engine/internal/bundle`,
  `go-engine/internal/validationharness` and the modules with script folders.
- The field is optional. A module without it saves its folders as before.
- A saved setup keeps its format. An older engine ignores the field.
- People lose the files of a script that the module does not name, for example
  a data file that a plug-in writes. They copy such files themselves.
