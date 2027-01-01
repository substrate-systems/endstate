# Tasks

The trials on Plasma use the disposable machine of the acceptance run in `add-linux-product-parity` (tasks 10.14 to 10.16), with Plasma 6.6 and with the newest Plasma.

## 1. First slice: the repeat of keys

- [ ] 1.1 State `fromWindows` and the new rows in the CLI contract and the GUI contract, here and in the desktop app
- [x] 1.2 Tests first: a value in the table, an absent one, the one that Windows starts with on an untouched Plasma and against an own value, a wrong type, one out of range, one twice, and a save made before this change
- [x] 1.3 `fromWindows` in a desktop module, with the checks of the catalogue and with `staying[]`
- [x] 1.4 In the KConfig backend: `kcminputrc`, the number types, `--notify` with the bare file name and the session bus, and the refusals for a speed with a fraction and for a system file that sets the key where the person has no own value
- [x] 1.5 The two modules, with a test of every entry of each table
- [x] 1.6 `scripts/smoke/kde-kconfig-native.sh` gets the new keys and number forms
- [ ] 1.7 The trial: a save from a fresh Windows 11 holds 1 for the wait and 31 for the speed. Then with a save that holds other values: set up, hold a key, undo, hold a key. On Wayland the new repeat works each time without a sign-in. Also look for a `kcminputrc` among the system files of Kubuntu
- [x] 1.8 The compatibility page says which settings come and which do not

## 2. Second slice: the touchpad

- [ ] 2.1 The trial on Windows 11 24H2 or later: each registry value agrees with the documented answer in both positions, and a fresh Windows shows what it starts with. If not, this slice is dropped
- [ ] 2.2 The module `windows-settings.touchpad`
- [ ] 2.3 The refusals: a touchpad with its own choice, and a group that would hide others
- [ ] 2.4 The two Plasma modules, and the direction compared by hand on both systems
