# Save settings without their login

## Why

A module names each settings file that can hold a login in `secrets.files`, and a save leaves such a file out whole. For some apps this is far more than the login. FreeFileSync writes the folder pairs and the options into the same two files as the address of a server, and Scoop writes all options into the file that can hold a token. Most people have no login in these files, and they lose their settings all the same.

## What Changes

A module can state a rule for one file of `secrets.files`, in `secrets.withoutLogin`. The rule names the format of the file, the names in it that may come, what is taken out and what an address may look like. A capture then writes a new file into the save from what it read. The file on the computer stays as it is.

- FreeFileSync: the folder pairs and the options come. The password of a server is replaced by the option with which FreeFileSync asks for it. The notes, the command after a sync and the commands that a person typed stay out. The names of folders and the filters come as typed.
- Scoop: the options that a person sets come. A setup merges them into the options of the new computer. The proxy, the tokens and the folders stay out.

Folder pairs can do harm on another computer, where a drive letter can be another disk. So a rule can also have a sentence that a setup says before the run and after it. For FreeFileSync it asks the person to check both folders of each pair before the first sync, and names what goes when the saved files replace those of the computer. A file that differs from the saved one only in what the rule takes out stays as it is, with its login.

The save says in one sentence for each such file what it holds and what it does not. When the capture cannot show that the new file is free of a login, the file stays out whole, as before, and the save says so.

`secrets.files` keeps its meaning. The file itself never enters a save: not through another entry, a link or a second name.

## Impact

- Engine: `internal/modules`, `internal/bundle`, `internal/commands`, `internal/manifest`, `internal/restore`
- New optional field `secrets.withoutLogin` of a module. New warning code `settings_need_a_look` of `plan`, `apply`, `rebuild` and `restore`. No new flag or event.
- The desktop app shows `settings_need_a_look` directly before the setup and after it from 3.23.0 on. In an earlier version the sentence stands under the notes.
- Modules: `apps.freefilesync`, `apps.scoop`
- `configModules[].reason` of a saved entry can be `withheld` in one more case. `configModules[].warnings` has the sentence.
