# Design

## Which settings come

| Setting | Saved Windows value | Plasma place | Values | Proof | Slice |
|---|---|---|---|---|---|
| Light or dark | `windows-settings.personalization`: `AppsUseLightTheme`, `REG_DWORD` ([meaning](https://learn.microsoft.com/windows/apps/develop/settings/settings-common)) | the colour scheme, `kdeglobals` / `General` / `ColorScheme`, changed by `plasma-apply-colorscheme` | 1 is `BreezeLight`, 0 is `BreezeDark` | command [6.6.0](https://github.com/KDE/plasma-workspace/blob/v6.6.0/kcms/colors/plasma-apply-colorscheme.cpp#L110), [6.8.4](https://github.com/KDE/plasma-workspace/blob/v6.8.4/kcms/colors/plasma-apply-colorscheme.cpp#L109) | 1 |
| Wait before a key repeats | `windows-settings.keyboard`: `KeyboardDelay`, `REG_SZ`, 0 to 3 | `kcminputrc` / `Keyboard` / `RepeatDelay`, integer, milliseconds | 250, 500, 750, 1000; Plasma starts with 600 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L201), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L203) | 1 |
| Speed of the repeat | `windows-settings.keyboard`: `KeyboardSpeed`, `REG_SZ`, 0 to 31 | `kcminputrc` / `Keyboard` / `RepeatRate`, whole number per second | 2.5 + 27.5 × n ÷ 31, rounded half up; Plasma starts with 25 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L202), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L204) | 1 |
| Tap the touchpad to click | a new module, after the trial below | `kcminputrc` / `Libinput` / `Defaults` / `Touchpad` / `TapToClick`, boolean | the same | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L252), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L252) | 2 |
| Direction of scrolling on the touchpad | the same | the same group, `NaturalScroll`, boolean | content follows the fingers is true | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L257), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L257) | 2 |

The modules start at Plasma 6.6, the oldest release with an acceptance run, and stop before 7. [Microsoft](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-systemparametersinfow) gives only the two ends of the wait and of the speed, and says that hardware varies. The even steps between them are our rule. The registry values are the ones that our keyboard module already saves. That they hold these numbers is checked in the trial. Windows has a second value for its own bars, `SystemUsesLightTheme`. Plasma's colour scheme has one answer, so the value for apps decides, and the other one stays in `staying[]` as today.

## From the saved value to Plasma

A Plasma module of version 3 gets one new field in its config set. The save does not change, so a save that exists today brings these settings too.

```jsonc
"fromWindows": {
  "module": "windows-settings.keyboard",
  "key": "HKCU\\Control Panel\\Keyboard", "valueName": "KeyboardDelay", "valueType": "REG_SZ",
  "default": 600,
  "map": [{ "from": 0, "to": 250 }, { "from": 1, "to": 500 }, { "from": 2, "to": 750 }, { "from": 3, "to": 1000 }]
}
```

- The engine reads `configs/<module>/registry-values.json` in the save. It takes the Plasma file, group and key from its own catalogue, never from the save. Plan, proof, check and undo are those of a desktop value today.
- **Absent value.** The person never changed it, or the save did not hold that module. Nothing comes, and there is no line. The engine does not assume what Windows started with.
- **Wrong type, no whole number, out of range, or twice in the file.** Nothing is written for it. It stays in `staying[]`, where it is today, and the other settings go on.
- A value that was placed, or that Plasma already has, leaves `staying[]`.
- The check of the catalogue refuses a registry value that the named module does not save, a doubled `from`, and a `to` that the target does not allow.

No existing field does this: `across` moves files, `settings[]` needs an app that owns the value, and `mappings` need the fingerprints of two captured config sets.

The keyboard needs `kcminputrc` in the backend, with KWin as its reader, and `Int` and `Double` as stored types of an integer. The schema `keyboardmiscsettings.kcfg` is not installed by every release in range, so it is checked when it is there. A speed with a fraction that is already on the computer is not changed. Both keys take effect at the next sign-in.

## Light or dark

**The command.** `plasma-apply-colorscheme` changes colours only. In `kdeglobals` it writes `ColorScheme`, replaces the groups `Colors:*`, and writes `ColorEffects:*`, `WM`, two contrast keys in `KDE`, and from 6.8.4 `ColorSchemeHash`. Running programs follow at once. `plasma-apply-lookandfeel` is not used: it also [changes](https://github.com/KDE/plasma-workspace/blob/v6.8.4/libklookandfeel/klookandfeelmanager.cpp#L393) icons, pointer, window frames and widget style, drops the person's own choices of these, and [turns the automatic switch off](https://github.com/KDE/plasma-workspace/blob/v6.8.4/kcms/lookandfeel/tool/lnftool.cpp#L106). So the look, its icons and its name in System Settings stay as they were. The target has the new field `"writer": "plasma-colour-scheme"`, a closed list with this one name. It is needed because every other target is one key that `kwriteconfig6` sets. The new format `breeze-scheme` allows only the two Breeze schemes as a wanted value.

**When there is a line.** The engine takes the scheme in force and tests its window background as [Plasma itself does](https://github.com/KDE/plasma-integration/blob/v6.8.4/qt6/src/platformtheme/khintssettings.cpp#L477). A dark scheme of the person's own already answers "dark" and is not replaced.

**Undo.** A true undo is possible, but not with the command alone, which would write the earlier scheme anew and leave a name where none was. Before the change, the journal keeps every key that the command can touch, or that it was absent, and `ColorScheme` in Plasma's own file `kdedefaults/kdeglobals`. The undo:

1. checks that the scheme in force is still the one from the setup, that the accent colour, the look and the written colours are unchanged, and that the automatic switch is off. Other colours are no change by the person when the file of the scheme itself changed since. If the check fails, it changes nothing and gives the warning `setting_conflict`.
2. runs the command with the earlier scheme, so that running programs follow. This step is left out when that scheme has no file any more or no session runs.
3. puts back every kept key, and removes those that were absent. This is what makes it exact, also for the person's own scheme, an accent colour or colours edited by hand. When step 2 is left out, running programs keep the new colours until the next sign-in, and the result says so. An interrupted setup is undone from the same record. The record is a new journal version, and an older engine refuses it instead of undoing half.

**After a sign-in.** At 6.6.0 the command stores no hash, so Plasma [applies the scheme once more](https://github.com/KDE/plasma-workspace/blob/v6.6.0/startkde/startplasma.cpp#L444) and [moves its name](https://github.com/KDE/plasma-workspace/blob/v6.6.0/libklookandfeel/klookandfeelmanager.cpp#L443) from the person's file to `kdedefaults`. The colours stay. The undo and the check therefore compare the scheme in force, not the person's key. At 6.8.4 the hash matches and nothing moves.

**Automatic switch between day and night.** When `AutomaticLookAndFeel` is on, the next switch would replace the scheme, and the person has chosen a rule that a fixed value would break. The engine changes nothing. The row is `skipped` with `desktop_change_refused` and says that Plasma changes the colours by itself.

**Something is missing.** The engine looks for the command and for the file of the scheme before it writes. If one is missing, or a system file sets or locks one of the keys, nothing is written, and the row names it. The command also ends with success when it did nothing, so the engine reads the scheme afterwards.

## The touchpad: a trial first

No Microsoft source that we found names the registry place of these two choices. The candidates are `TapsEnabled` and `ScrollDirection` in `HKCU\Software\Microsoft\Windows\CurrentVersion\PrecisionTouchPad`. The gate is a trial on Windows 11 24H2 or later with a precision touchpad: change each choice in Settings, and compare the value with the documented answer of [TOUCHPAD_PARAMETERS](https://learn.microsoft.com/windows/win32/api/winuser/ns-winuser-touchpad_parameters). When both agree in both positions, a module `windows-settings.touchpad` saves them. Otherwise the slice is dropped. KWin reads the group `Defaults` only for a touchpad without a choice of its own, and no page of Plasma shows it. The engine refuses the write when a touchpad has its own choice for that key, and when the new group would hide keys in `Defaults` or its group `Pointer`.

## What a person sees

One line for each setting that would change, with a plain name in the existing `label` and the new value in `message`. Every line is ticked, because the person is used to this and can undo it. There is no line when the person's Plasma value equals the new one, or when nobody set it and `default` equals it. The engine trusts `default` only when no system file sets the key. `--enable-restore` stays the consent and `--restore-filter` the choice.

## Where it does not apply

| Case | What happens |
|---|---|
| GNOME, another desktop, macOS | Nothing is written. `staying[]` names each saved value, as today. |
| Plasma 5, or Plasma 6 before 6.6 | Nothing is written. The row is `skipped` with `unknown_generation`. |
| No running session | The row is `skipped` with `target_detection_failed`. An undo works without one. |
| Locked by an administrator | The row is `skipped` with `desktop_change_refused`. The other settings go on. |
| Plasma to Plasma | The same modules save the key itself. Of the colour schemes only the two Breeze ones travel, because another may not be on the new computer. |

## Which settings stay out

| Setting | Reason |
|---|---|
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
