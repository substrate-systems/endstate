# Put settings that do not come into an ordinary folder

## Why

A save holds the settings of every program that Endstate knows. On a computer with another system, some of them do not come: the program exists only on Windows, its file names a place that the new system does not have, or the values are in the registry. Today `plan` and the result of a setup give the reasons, but offer no way to the files. They are inside a ZIP file, under names of Endstate. A program that the new system does not have can be missing from the result.

A person or an assistant can often use such a file by hand: copy key bindings into the program that replaces the old one, or read a value and set it again.

## What changes

- **`endstate extract-settings --from <save> --out <folder>`** writes one folder for each program whose settings do not come to this computer, with the original files, and one guide, `READ ME.md`.
- The guide says for each file where it was on the old computer, what kind of file it is and why it did not come.
- `--all` writes the settings of every program in the save. `--only <modules>` writes those of the named modules.
- Each settings file of the save is restored here, in the folder, or named with the reason why it could not be written. Nothing is left out without a word.

## Not in this change

- A button in the app. It comes with its own brief and reads the JSON answer of this command.
- Programs that Endstate has no module for. Their settings are not in the save.
- A copy of whole folders that Endstate does not know. They can hold logins.
- Translating a setting from one program or system to another.
- Preferences that are typed values in the setup file (`settings[]`), such as the theme of the system. They are no files. `plan` names them.

## Impact

- **Engine:** one command, one field group in its JSON answer, and no change to `capture`, `plan`, `restore` or `apply`.
- **Contract:** `docs/contracts/cli-json-contract.md`, the list of commands in `capabilities`, `readme.md`, the help text and `docs/what-a-save-holds.md`.
- **Undo:** the command writes only into the new folder. Delete the folder.
