# Tasks

## 1. First slice: light or dark, and the repeat of keys

- [ ] 1.1 State `fromWindows`, `writer`, the format `breeze-scheme` and the new rows in the CLI contract and the GUI contract, here and in the desktop app
- [ ] 1.2 Tests first: a value in the table, an absent one, a wrong type, one out of range, one twice, and a save made before this change
- [ ] 1.3 `fromWindows` in a desktop module, with the checks of the catalogue and with `staying[]`
- [ ] 1.4 `kcminputrc` and the number types in the KConfig backend, and the two modules for the keys with a test of every entry of each table
- [ ] 1.5 The writer for the colour scheme: the record before the change, the command, the check after it, and the refusals
- [ ] 1.6 Its undo: the exact state, without a session, without the earlier scheme file, after a change by the person, and after an interrupted setup
- [ ] 1.7 The module for light or dark
- [ ] 1.8 The trial with a save from Windows 11, on the disposable machine of the Plasma acceptance run in `add-linux-product-parity` (tasks 10.14 to 10.16), with Plasma 6.6 and the newest Plasma: set up, look, sign in again, look, undo, compare the files with those from before, sign in again. Once with Breeze Light, once with an own scheme and an accent colour, once with the automatic switch on
- [ ] 1.9 `scripts/smoke/kde-kconfig-native.sh` gets the new keys and number forms
- [ ] 1.10 The compatibility page says which settings come and which do not

## 2. Second slice: the touchpad

- [ ] 2.1 The trial on Windows 11 24H2 or later: each registry value agrees with the documented answer in both positions. If not, this slice is dropped
- [ ] 2.2 The module `windows-settings.touchpad`
- [ ] 2.3 The refusals: a touchpad with its own choice, and a group that would hide others
- [ ] 2.4 The two Plasma modules, and the direction compared by hand on both systems
