# Design

## Which settings come

| Setting | Saved Windows value | Plasma place | Values | Proof | Slice |
|---|---|---|---|---|---|
| Wait before a key repeats | `windows-settings.keyboard`: `KeyboardDelay`, `REG_SZ`, 0 to 3 | `kcminputrc` / `Keyboard` / `RepeatDelay`, integer, milliseconds | 250, 500, 750, 1000; Plasma starts with 600 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L201), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L203) | 1 |
| Speed of the repeat | `windows-settings.keyboard`: `KeyboardSpeed`, `REG_SZ`, 0 to 31 | `kcminputrc` / `Keyboard` / `RepeatRate`, whole number per second | 2.5 + 27.5 × n ÷ 31, rounded half up; Plasma starts with 25 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L202), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L204) | 1 |
| Tap the touchpad to click | a new module, after the trial below | `kcminputrc` / `Libinput` / `Defaults` / `Touchpad` / `TapToClick`, boolean | the same | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L252), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L252) | 2 |
| Direction of scrolling on the touchpad | the same | the same group, `NaturalScroll`, boolean | content follows the fingers is true | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L257), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L257) | 2 |

The modules start at Plasma 6.6, the oldest release with an acceptance run, and stop before 7. [Microsoft](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-systemparametersinfow) gives only the two ends of the wait and of the speed, and says that hardware varies. The even steps between them are our rule. The registry values are the ones that our keyboard module already saves. That they hold these numbers is checked in the trial.

## From the saved value to Plasma

A Plasma module of version 3 gets one new field in its config set. The save does not change, so a save that exists today brings these settings too. No existing field does this: `across` moves files, `settings[]` needs an app that owns the value, and `mappings` need the fingerprints of two captured config sets.

```jsonc
"fromWindows": {
  "module": "windows-settings.keyboard", "key": "HKCU\\Control Panel\\Keyboard", "valueName": "KeyboardDelay", "valueType": "REG_SZ",
  "start": 1, "default": 600, "map": [{ "from": 0, "to": 250 }, { "from": 1, "to": 500 }, { "from": 2, "to": 750 }, { "from": 3, "to": 1000 }]
}
```

- The engine reads `configs/<module>/registry-values.json` in the save. It takes the Plasma file, group and key from its own catalogue, never from the save. Plan, proof, check and undo are those of a desktop value today.
- **The value that Windows starts with.** Both keyboard values are there on a standard install, also when nobody touched them. So `start` names them: 1 for the wait, 31 for the speed. It only protects a value of the person's own in Plasma: when the saved value equals `start` and the person has another value of their own there, there is no line and nothing is written. On an untouched Plasma the value comes as any other, because the keyboard then behaves as it did on Windows.
- **Absent, wrong type, no whole number, out of range, or twice in the file.** Nothing is written for it, and there is no line. The other settings go on.
- **`staying[]`.** A saved value leaves it only when it was placed, or would be in a preview, or when Plasma already has it. In every other case it stays there, where it is today: also when its row is `skipped`, when a filter leaves it out, and when `start` protects the own value.
- **`verify`.** A value that `start` protects is no difference, so `verify` does not count it and `rebuild` reports none.
- The check of the catalogue refuses a registry value that the named module does not save, a doubled `from`, and a `to` that the target does not allow.

The keyboard needs `kcminputrc` in the backend, with KWin as its reader, and `Int` and `Double` as stored types of an integer. The schema `keyboardmiscsettings.kcfg` is not installed by every release in range, so it is checked when it is there. A speed with a fraction that is already on the computer is not changed, and its row is `skipped` with `desktop_change_refused` and says so. The same modules save the keys themselves on Plasma. The wait goes from 100 to 5000 and the speed from 1 to 200. A capture does not save a speed with a fraction, or a value outside these bounds. It gives the warning `settings_not_saved` for the module and goes on. KWin [reloads the keyboard](https://github.com/KDE/kwin/blob/v6.6.0/src/input.cpp#L3262) when it gets the signal of `kwriteconfig6 --notify`. It [listens on the bare name](https://github.com/KDE/kconfig/blob/v6.23.0/src/core/kconfigwatcher.cpp#L80) of the file, `/kcminputrc`. Today the engine gives the tool an absolute path, and then no signal reaches KWin. So for this file it gives the bare name, with the proven configuration folder as `XDG_CONFIG_HOME` and the session bus of the person. An undo does the same. Without a session, an undo takes effect at the next sign-in. On Wayland the new repeat then works without a sign-in, which the trial must show. Under X11 KWin does not repeat the keys, so the row says that the change comes at the next sign-in. A system file that sets the key matters only when the person has no value of their own. An undo would then have to return to no value, which the engine cannot prove, so it refuses the write and the row names the file. A change from one own value to another is allowed, as for `kdeglobals` today.

## The touchpad: a trial first

No Microsoft source that we found names the registry place of these two choices. The candidates are `TapsEnabled` and `ScrollDirection` in `HKCU\Software\Microsoft\Windows\CurrentVersion\PrecisionTouchPad`. The gate is a trial on Windows 11 24H2 or later with a precision touchpad: change each choice in Settings, and compare the value with the documented answer of [TOUCHPAD_PARAMETERS](https://learn.microsoft.com/windows/win32/api/winuser/ns-winuser-touchpad_parameters). The trial also notes what a fresh Windows starts with, for `start`. When both agree in both positions, a module `windows-settings.touchpad` saves them. Otherwise the slice is dropped. KWin reads the group `Defaults` only for a touchpad without a choice of its own, and no page of Plasma shows it. The engine refuses the write when a touchpad has its own choice for that key, and when the new group would hide keys in `Defaults` or its group `Pointer`.

## What a person sees

One line for each setting that would change, with a plain name in the existing `label` and the new value in `message`. When the person has a value of their own in Plasma, the message also names the value that is replaced. Every line is ticked, because the person is used to this and can undo it. There is no line when `start` protects the person's own value, when the person's Plasma value equals the new one, or when nobody set it and `default` equals it. The engine trusts `default` only when no system file sets the key. `--enable-restore` stays the consent and `--restore-filter` the choice.

## Where it does not apply

| Case | What happens |
|---|---|
| GNOME, another desktop, macOS | Nothing is written. `staying[]` names each saved value, as today. |
| Plasma 5, or Plasma 6 before 6.6 | Nothing is written. The row is `skipped` with `unknown_generation`. |
| No running session | The row is `skipped` with `target_detection_failed`. An undo works without one. |
| Locked by an administrator | The row is `skipped` with `desktop_change_refused`. The other settings go on. |

## Which settings stay out

| Setting | Reason |
|---|---|
| Light or dark | Comes with a change of its own, after a trial of its undo. |
| Snap at the screen edges | Both systems have it on from the start, so almost nobody gains. |
| One click or two to open | Windows keeps it as a bit in one binary value with other settings, and no source describes its layout. |
| Accent colour | The key alone recolours nothing. |
| Pointer speed, acceleration | No source says which values are equal. Plasma's general group also rules some touchpads. |
| Scroll direction of a mouse, Num Lock | No documented Windows place was found. |
| Keyboard layouts | A wrong layout can keep a person from typing their password. |
| Night light | Windows gives it only through a separate Microsoft tool. |
| File name endings, hidden files | Dolphin has no fixed key for them. |
| Clock, first day of the week, taskbar hidden by itself | Plasma keeps them under the number of one panel or clock. |
| Screen off and sleep | They belong to a power plan, and Plasma computes its default from the device. |
| Clipboard history | The two switches do not mean the same. |
