# Put settings that do not come into an ordinary folder

## Why

A save holds the settings of every program that Endstate knows. On another computer some of them do not come: the program exists only on Windows or is not installed, its file names a place that the new system does not have, or the values are in the registry. Today `plan` and the result of a setup give the reasons, but offer no way to the settings.

A person or an assistant can often use them by hand: copy key bindings into the program that replaces the old one, or read a value and set it again. A person can already rename a save to `.zip` and open it, or use `export-config` on the old computer. Neither says which settings do not come, where they were or why.

## What changes

- **`endstate extract-settings --from <save> --out <folder>`** writes one folder for each program whose settings do not come to this computer, as `plan` decides it. It has the original files, a list `settings.txt` of single settings, and one guide for all, `READ ME.txt`.
- The guide says for each file where it was on the old computer, what kind of file it is and why it did not come. It starts with the request to read the files before giving them to another person or to an online assistant.
- A file or value that a capture of today leaves out because it can hold a password is not written. The guide and the answer name it with its place in the save.
- A file that a double click would run or import gets `.txt` behind its name.
- `--also <modules>` adds settings that do come, for example those that somebody left out of a setup. `--all` adds all of them. `--dry-run` gives the same answer and writes nothing.
- The folder has to be one that only the own account can read, by the rule of `unlock`. A folder that looks like one of a cloud service gets a warning.
- The text of `plan`, `apply` and `rebuild` gives the whole command when something stays.
- Each settings file and each single setting of the save is restored here, in the folder, or named with the reason. Nothing is left out without a word.

## Not in this change

- A button in the app. It follows in its own change and reads the JSON answer of this command.
- Programs that Endstate has no module for. Their settings are not in the save.
- A copy of whole folders that Endstate does not know. They can hold logins.
- Translating a setting from one program or system to another.

## Impact

- **Engine:** one command with its JSON answer, and one line in the text of `plan`, `apply` and `rebuild`. Their JSON answers, `capture` and `restore` stay as they are.
- **Contract:** `docs/contracts/cli-json-contract.md`, the list of commands in `capabilities`, `readme.md`, the help text and `docs/what-a-save-holds.md`.
- **Undo:** the command writes only into the new folder. Delete the folder.
