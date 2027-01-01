# Tasks

The trials on Plasma use the disposable machine of the acceptance run in `add-linux-product-parity` (tasks 10.14 to 10.16), with Plasma 6.6 and with the newest Plasma.

## 1. First slice: the repeat of keys

- [ ] 1.1 State `fromWindows` and the new rows in the CLI contract and the GUI contract, here and in the desktop app
- [ ] 1.2 Tests first: a value in the table, an absent one, the one that Windows starts with, a wrong type, one out of range, one twice, and a save made before this change
- [ ] 1.3 `fromWindows` in a desktop module, with the checks of the catalogue and with `staying[]`
- [ ] 1.4 `kcminputrc`, the number types and `--notify` with the session bus in the KConfig backend, and the row for a speed with a fraction
- [ ] 1.5 The two modules, with a test of every entry of each table
- [ ] 1.6 `scripts/smoke/kde-kconfig-native.sh` gets the new keys and number forms
- [ ] 1.7 The trial with a save from Windows 11: set up, hold a key, undo, hold a key, without a sign-in
- [ ] 1.8 The compatibility page says which settings come and which do not

## 2. Second slice: light or dark

- [ ] 2.1 Before any engine code, a trial by script: record the keys, run the command, sign in, undo, compare the files with those from before, sign in again. Once each with Breeze Light, an own scheme with an accent colour, the accent colour from the wallpaper, and a stop at each step. If it fails, this slice is dropped
- [ ] 2.2 State the format `breeze-scheme`, the scheme in force and the warning in the contracts, here and in the desktop app
- [ ] 2.3 The scheme in force, with `kdedefaults` exempt by name
- [ ] 2.4 The record before the change, the command in the environment of the session, the check after it, and the refusals
- [ ] 2.5 The undo: after a sign-in, without a session, without the earlier scheme file, after a choice by the person, and after a stop at each step
- [ ] 2.6 The capture on Plasma, with a scheme that does not travel
- [ ] 2.7 The module, and the trial of 2.1 again with the engine, also with the automatic switch on

## 3. Third slice: the touchpad

- [ ] 3.1 The trial on Windows 11 24H2 or later: each registry value agrees with the documented answer in both positions. If not, this slice is dropped
- [ ] 3.2 The module `windows-settings.touchpad`
- [ ] 3.3 The refusals: a touchpad with its own choice, and a group that would hide others
- [ ] 3.4 The two Plasma modules, and the direction compared by hand on both systems
