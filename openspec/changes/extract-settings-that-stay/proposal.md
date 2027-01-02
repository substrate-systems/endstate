# Put settings that do not come into an ordinary folder

## Why

A save holds the settings of every program that Endstate knows. On another computer some of them do not come: the program exists only on Windows or is not installed, its file names a place that the new system does not have, or the values are in the registry. Today `plan` and the result of a setup give the reasons, but offer no way to the settings.

A person or an assistant can often use them by hand: copy key bindings into the program that replaces the old one, or read a value and set it again. A person can already rename a save to `.zip` and open it, or use `export-config` on the old computer. Neither says which settings do not come, where they were or why.

## What changes

- **`endstate extract-settings --from <save> --out <folder>`** writes one folder for each program whose settings do not come to this computer, as `plan` decides it. It has the original files, a list `settings.txt` of single settings, and one guide for all, `READ ME.txt`.
- The guide says for each file where it was on the old computer, what kind of file it is and why it did not come. It starts with the request to read the files before giving them to another person or to an online assistant.
- A file or value that the module of today lists in its `secrets` is not written. The guide and the answer name it with its place in the save, and the guide says how to get it. Neither is one that Endstate cannot tell from such a file, as when nothing says which module or place it had and a login is possible. This is no search for passwords: a file that the module does not list, such as `.gitconfig` or the settings of Poetry, is written, and the guide and the answer say that it can hold a login.
- A registry export, and a file with an ending that Endstate knows as one that a double click runs or imports, gets `.txt` behind its name.
- `--also <modules>` adds settings that are not in the folder by themselves: those that come, and those that only a choice of the person keeps back. `--all` adds all of them. `--choices` takes the file that `plan` takes. `--dry-run` gives the same answer and writes nothing.
- The folder has to be one that only the own account can read, by the rule of `unlock`. A folder that looks like one of a cloud service gets a warning.
- The text of `plan`, `apply` and `rebuild` gives the whole command when something stays.
- A program whose install failed, or did not run yet, is named as one that waits for its program. Its settings come when the save is set up again, and `--also` writes them now.
- Settings that would come if the person had not left out their program are named as left out, never as restored, and are written only with `--also` or `--all`. Settings of such a program that do not come anyway are in the folder.
- Each item of `staying[]` in the JSON answers of `plan`, `apply` and `rebuild` gets `displayName`, the name of its program.
- Each settings file and each single setting of the save is restored here, in the folder, left out by the choices, or named with the reason. Nothing of the save is left out without a word.
- The guide and the answer name the programs whose settings the save says it lacks or could not read. Most saves of Windows have no list of them, and then the guide and the answer say that.

## Not in this change

- A button in the app. It follows in its own change and reads the JSON answer of this command.
- Programs that Endstate has no module for. Their settings are not in the save.
- A copy of whole folders that Endstate does not know. They can hold logins.
- Translating a setting from one program or system to another.

## Impact

- **Engine:** one command with its JSON answer, one line in the text of `plan`, `apply` and `rebuild`, and `displayName` in their `staying[]`. `capture` and `restore` stay as they are.
- **Contract:** `docs/contracts/cli-json-contract.md`, the list of commands in `capabilities`, `readme.md`, the help text and `docs/what-a-save-holds.md`.
- **Undo:** the command writes only into the new folder. Delete the folder.
