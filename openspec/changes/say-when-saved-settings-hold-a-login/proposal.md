# Say when saved settings hold a login

## Why

A save holds many settings files as they are, because they are the settings themselves. A person can have typed an address with a login into one of them, for example the address of a proxy. The page about what a save holds says so, but the save itself does not. A person who gives the save to somebody else learns it from nobody.

## What Changes

When Endstate writes a save, it looks in the text files of the settings for an address with a login: a name and a password before the host, or a password, a token, a key or a signature in the query or the fragment. The app then has one more sentence. It names the app, the number of files and the place that the module gives for the first one, and says what to do: keep the save private, or take the login out and save again. Files that belong to no app get the sentence too. The look finds most of such addresses, not all, and the page and the contract say what it misses.

- Nothing is left out because of it, and no file is changed.
- The sentence never repeats the login, the user name or the host. It has no name of a file or a folder that comes from the computer.
- With `--share` the sentence says that everyone who gets the save gets the login too. It is about the files as they are after the redaction, so an address that the share cut gives none.
- A value that is a placeholder as a whole, an address at a host for examples, and a name without a clear meaning, such as `?key=`, give no sentence. A comment counts like any other text.
- A file over 1 MiB, what comes after the first 64 MiB of a save, and a binary file are not looked at. The page says this.

## Impact

- Engine: `internal/addresses`, `internal/bundle`, `internal/commands`
- `configModules[].warnings` and `captureWarnings` have the sentence. Files that have no row there, because they belong to no app or to an app that an update only keeps, get the sentence in `data.warnings[]` with the code `earlier_settings_unchecked`. No new code, field, flag or event, and `reason` stays as it is: nothing is missing from the save.
- A client that shows the messages of `configModules[].warnings` and of `data.warnings[]` shows this one without a change.
