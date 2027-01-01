# Design

## Which settings come

| Setting | Saved Windows value | Plasma place | Values | Proof | Slice |
|---|---|---|---|---|---|
| Wait before a key repeats | `windows-settings.keyboard`: `KeyboardDelay`, `REG_SZ`, 0 to 3 | `kcminputrc` / `Keyboard` / `RepeatDelay`, integer, milliseconds | 250, 500, 750, 1000; Plasma starts with 600 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L201), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L203) | 1 |
| Speed of the repeat | `windows-settings.keyboard`: `KeyboardSpeed`, `REG_SZ`, 0 to 31 | `kcminputrc` / `Keyboard` / `RepeatRate`, whole number per second | 2.5 + 27.5 × n ÷ 31, rounded half up; Plasma starts with 25 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L202), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L204) | 1 |
| Light or dark | `windows-settings.personalization`: `AppsUseLightTheme`, `REG_DWORD` ([meaning](https://learn.microsoft.com/windows/apps/develop/settings/settings-common)) | the colour scheme, `kdeglobals` / `General` / `ColorScheme`, changed by `plasma-apply-colorscheme` | 1 is `BreezeLight`, 0 is `BreezeDark` | command [6.6.0](https://github.com/KDE/plasma-workspace/blob/v6.6.0/kcms/colors/plasma-apply-colorscheme.cpp#L110), [6.8.4](https://github.com/KDE/plasma-workspace/blob/v6.8.4/kcms/colors/plasma-apply-colorscheme.cpp#L109) | 2 |
| Tap the touchpad to click | a new module, after the trial below | `kcminputrc` / `Libinput` / `Defaults` / `Touchpad` / `TapToClick`, boolean | the same | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L252), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L252) | 3 |
| Direction of scrolling on the touchpad | the same | the same group, `NaturalScroll`, boolean | content follows the fingers is true | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L257), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L257) | 3 |

The modules start at Plasma 6.6, the oldest release with an acceptance run, and stop before 7. [Microsoft](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-systemparametersinfow) gives only the two ends of the wait and of the speed, and says that hardware varies. The even steps between them are our rule. The registry values are the ones that our keyboard module already saves. That they hold these numbers is checked in the trial. Windows has a second value for its own bars, `SystemUsesLightTheme`. Plasma's colour scheme has one answer, so the value for apps decides, and the other one stays in `staying[]` as today.

## From the saved value to Plasma

A Plasma module of version 3 gets one new field in its config set. The save does not change, so a save that exists today brings these settings too.

```jsonc
"fromWindows": {
  "module": "windows-settings.keyboard",
  "key": "HKCU\\Control Panel\\Keyboard", "valueName": "KeyboardDelay", "valueType": "REG_SZ",
  "start": 1, "default": 600,
  "map": [{ "from": 0, "to": 250 }, { "from": 1, "to": 500 }, { "from": 2, "to": 750 }, { "from": 3, "to": 1000 }]
}
```

- The engine reads `configs/<module>/registry-values.json` in the save. It takes the Plasma file, group and key from its own catalogue, never from the save. Plan, proof, check and undo are those of a desktop value today.
- **Absent value.** Nothing comes, and there is no line. The engine does not guess.
- **The value that Windows starts with.** Both keyboard values are there on a standard install, also when nobody touched them. So `start` names them: 1 for the wait, 31 for the speed. When the saved value equals `start`, the person chose nothing. There is no line, and `staying[]` does not name it. Light or dark has no `start`.
- **Wrong type, no whole number, out of range, or twice in the file.** Nothing is written for it. It stays in `staying[]`, where it is today, and the other settings go on. A value that was placed, or that Plasma already has, leaves `staying[]`.
- The check of the catalogue refuses a registry value that the named module does not save, a doubled `from`, and a `to` that the target does not allow.

No existing field does this: `across` moves files, `settings[]` needs an app that owns the value, and `mappings` need the fingerprints of two captured config sets.

The keyboard needs `kcminputrc` in the backend, with KWin as its reader, and `Int` and `Double` as stored types of an integer. The schema `keyboardmiscsettings.kcfg` is not installed by every release in range, so it is checked when it is there. The engine writes both with `kwriteconfig6 --notify` and the session bus of the person, and KWin [reloads the keyboard at once](https://github.com/KDE/kwin/blob/v6.6.0/src/input.cpp#L3262). An undo does the same. Without a session it takes effect at the next sign-in. A speed with a fraction that is already on the computer is not changed, and its row is `skipped` with `desktop_change_refused` and says so.

## Light or dark

**The rule.** The engine judges by the scheme that is in force and by what it wrote itself, never by a key that Plasma moves or rewrites on its own. Each state in which a run can stop has an undo. A trial on a disposable Plasma machine comes before any engine code: command, sign-in and exact undo, by script, at 6.6 and at the newest release. If it fails, this slice is dropped.

**The command.** `plasma-apply-colorscheme` changes colours only. In `kdeglobals` it writes `ColorScheme`, replaces the groups `Colors:*`, and writes `ColorEffects:*`, `WM`, two contrast keys in `KDE`, and at 6.8.4 `ColorSchemeHash`. Running programs follow at once. `plasma-apply-lookandfeel` is not used: it also [changes](https://github.com/KDE/plasma-workspace/blob/v6.8.4/libklookandfeel/klookandfeelmanager.cpp#L393) icons, pointer, window frames and widget style, drops the person's own choices of these, and [turns the automatic switch off](https://github.com/KDE/plasma-workspace/blob/v6.8.4/kcms/lookandfeel/tool/lnftool.cpp#L106). So the look and its name in System Settings stay. The engine runs the command in the environment of the session, with its display, its bus and its own `XDG_CONFIG_DIRS`. The target `ColorScheme` itself implies this way of writing. The new format `breeze-scheme` allows only the two Breeze schemes as a wanted value.

**The scheme in force.** It is the name that Plasma reads through all its files. `startplasma` puts the folder `kdedefaults` of the person in front of the system folders, and that file usually names a scheme. Today's check of the lower files would take it for a system file and refuse. For this target the engine exempts `kdedefaults/kdeglobals` by name, and reads it as Plasma's own. Another lower file that sets one of the keys still refuses. To find out whether the desktop is dark, the engine tests the window background of the scheme in force as [Plasma itself does](https://github.com/KDE/plasma-integration/blob/v6.8.4/qt6/src/platformtheme/khintssettings.cpp#L477). A dark scheme of the person's own already answers "dark" and is not replaced.

**Undo.** The command alone is not enough: it would write the earlier scheme anew and leave a name where none was. Before the change, the journal records every key that the command can touch, with its value or its absence, and also `AccentColor`, `accentColorFromWallpaper`, the look, the automatic switch, and `ColorScheme` in `kdedefaults/kdeglobals`. The undo:

1. checks that the scheme in force is the one from the setup or the earlier one, and that the accent colour, its option, the look and the automatic switch are unchanged. With the scheme from the setup, the colours must also be the written ones, unless the file of the scheme changed since. If a check fails, it changes nothing and gives the warning `setting_conflict`.
2. runs the command with the earlier scheme, so that running programs follow. It leaves this out when that scheme has no file any more or no session runs. They then follow at the next sign-in, and the result says so.
3. puts back the name of the scheme, first in `kdedefaults` and then in the person's file, and after it every other recorded key that the command can touch and the accent colour. It removes those that were absent. Because the names go first, the earlier scheme stays in force if this step stops. This makes it exact, also for the person's own scheme or colours edited by hand.

**Accent colour from the wallpaper.** With `accentColorFromWallpaper` on, Plasma [writes `AccentColor` and every colour by itself](https://github.com/KDE/plasma-workspace/blob/v6.8.4/kcms/colors/accentColorService/accentColorService.cpp#L29), also because of our own change. Differences in the accent and in the colours are then no conflict, and the check after the command looks at the scheme only. The undo brings the recorded state back, and Plasma may compute the accent once more.

**A run that stops.** Before the command, or in the middle of the undo, the earlier scheme is in force, and step 1 accepts it. After the command the scheme from the setup is in force. So the same undo finishes each of them from the same record, and may run twice. The record is a new journal version, and an older engine refuses it instead of undoing half.

**After a sign-in.** At 6.6.0 the command stores no hash, so Plasma [applies the scheme once more](https://github.com/KDE/plasma-workspace/blob/v6.6.0/startkde/startplasma.cpp#L444) and [moves its name](https://github.com/KDE/plasma-workspace/blob/v6.6.0/libklookandfeel/klookandfeelmanager.cpp#L443) from the person's file to `kdedefaults`. The colours stay. At 6.8.4 the hash matches and nothing moves.

**Nothing is written** when `AutomaticLookAndFeel` is on, because a fixed value would break the rule that the person chose; when the command or the file of the scheme is missing; or when a system file sets or locks one of the keys. The row is `skipped` with `desktop_change_refused` and names the cause. The command also ends with success when it did nothing, so the engine reads the scheme in force afterwards.

**Plasma to Plasma.** A capture saves the scheme in force, not the key, which is absent after a sign-in at 6.6.0. With another scheme than the two Breeze ones, or with the automatic switch on, it saves no scheme, and the rest of the save goes on. The warning `settings_not_saved` names the module and says that this colour scheme does not travel. Today such a value would be an error of the capture.

## The touchpad: a trial first

No Microsoft source that we found names the registry place of these two choices. The candidates are `TapsEnabled` and `ScrollDirection` in `HKCU\Software\Microsoft\Windows\CurrentVersion\PrecisionTouchPad`. The gate is a trial on Windows 11 24H2 or later with a precision touchpad: change each choice in Settings, and compare the value with the documented answer of [TOUCHPAD_PARAMETERS](https://learn.microsoft.com/windows/win32/api/winuser/ns-winuser-touchpad_parameters). When both agree in both positions, a module `windows-settings.touchpad` saves them. Otherwise the slice is dropped. KWin reads the group `Defaults` only for a touchpad without a choice of its own, and no page of Plasma shows it. The engine refuses the write when a touchpad has its own choice for that key, and when the new group would hide keys in `Defaults` or its group `Pointer`.

## What a person sees

One line for each setting that would change, with a plain name in the existing `label` and the new value in `message`. When the person has a value of their own in Plasma, the message also names the value that is replaced. Every line is ticked, because the person is used to this and can undo it. There is no line when the saved value is the one that Windows starts with, when the person's Plasma value equals the new one, or when nobody set it and `default` equals it. The engine trusts `default` only when no system file sets the key. `--enable-restore` stays the consent and `--restore-filter` the choice.

## Where it does not apply

| Case | What happens |
|---|---|
| GNOME, another desktop, macOS | Nothing is written. `staying[]` names each saved value, as today. |
| Plasma 5, or Plasma 6 before 6.6 | Nothing is written. The row is `skipped` with `unknown_generation`. |
| No running session | The row is `skipped` with `target_detection_failed`. An undo works without one. |
| Locked by an administrator | The row is `skipped` with `desktop_change_refused`. The other settings go on. |
| Plasma to Plasma | The same modules save the two keys of the keyboard and the colour scheme in force. |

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
