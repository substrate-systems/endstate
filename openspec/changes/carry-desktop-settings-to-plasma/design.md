# Design

## Which settings come

Every setting here has a Windows source that Microsoft documents and a Plasma key that KDE's source reads at 6.6.0 and at 6.8.4. Each key was already there in 6.0.0. The modules still start at 6.6, the oldest release with an acceptance run, and stop before 7.

| Setting | Windows answer | Plasma place | Values | Proof | Slice |
|---|---|---|---|---|---|
| Maximise a window dragged to the top edge | `SPI_GETWINARRANGING` and `SPI_GETDOCKMOVING`, both on or not | `kwinrc` / `Windows` / `ElectricBorderMaximize`, boolean | on is true, off is false; Plasma starts with true | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/kwin.kcfg#L179), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/kwin.kcfg#L182) | 1 |
| Tile a window dragged to a side edge | the same answer | `kwinrc` / `Windows` / `ElectricBorderTiling`, boolean | the same | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/kwin.kcfg#L185), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/kwin.kcfg#L188) | 1 |
| Wait before a key repeats | `SPI_GETKEYBOARDDELAY`, 0 to 3 | `kcminputrc` / `Keyboard` / `RepeatDelay`, integer, milliseconds | 250, 500, 750, 1000; Plasma starts with 600 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L201), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L203) | 2 |
| Speed of the repeat | `SPI_GETKEYBOARDSPEED`, 0 to 31 | `kcminputrc` / `Keyboard` / `RepeatRate`, number per second | 2.5 + 27.5 × n ÷ 31, rounded to a whole number, half up; Plasma starts with 25 | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/keyboard_input.cpp#L202), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/keyboard_input.cpp#L204) | 2 |
| Open with one click or two | `SHGetSetSettings`, `fDoubleClickInWebView` | `kdeglobals` / `KDE` / `SingleClick`, boolean | two clicks is false, one is true; Plasma starts with false | [6.6.0](https://github.com/KDE/plasma-integration/blob/v6.6.0/qt6/src/platformtheme/khintssettings.cpp#L94), [6.8.4](https://github.com/KDE/plasma-integration/blob/v6.8.4/qt6/src/platformtheme/khintssettings.cpp#L90) | 2 |
| Tap the touchpad to click | `SPI_GETTOUCHPADPARAMETERS`, `tapEnabled` | `kcminputrc` / `Libinput` / `Defaults` / `Touchpad` / `TapToClick`, boolean | the same | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L252), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L252), [group](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/connection.cpp#L720) | 3 |
| Direction of scrolling on the touchpad | the same call, `scrollDirectionReversed` | the same group, `NaturalScroll`, boolean | not reversed is true, reversed is false | [6.6.0](https://github.com/KDE/kwin/blob/v6.6.0/src/backends/libinput/device.cpp#L257), [6.8.4](https://github.com/KDE/kwin/blob/v6.8.4/src/backends/libinput/device.cpp#L257) | 3 |

Windows side: [SystemParametersInfo](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-systemparametersinfow), [TOUCHPAD_PARAMETERS](https://learn.microsoft.com/windows/win32/api/winuser/ns-winuser-touchpad_parameters) (Windows 11 24H2 or later) and [SHELLSTATE](https://learn.microsoft.com/windows/win32/api/shlobj_core/ns-shlobj_core-shellstatew).

- Microsoft states only the two ends of the delay and of the speed, and says that hardware varies. The even steps between them are our rule, not a documented fact.
- Microsoft describes `fDoubleClickInWebView` in one thin sentence. Slice 2 ships it only after a trial on Windows 11 shows that it follows the choice in Folder Options.
- No settings page of Plasma writes the group `Defaults`. KWin reads it for a touchpad that has no choice of its own, and the choice that Plasma's page writes for one touchpad wins over it.
- All of these take effect at the next sign-in. The writer does not tell a running program about a change. Today's warning that names the program stays, and the text says "after you sign in again".

## Which settings stay out

| Setting | Reason |
|---|---|
| Dark or light | It could not be undone. At sign-in Plasma [applies a new `ColorScheme`](https://github.com/KDE/plasma-workspace/blob/v6.8.4/startkde/startplasma.cpp#L462), copies its colours, and [moves the key out of the person's file](https://github.com/KDE/plasma-workspace/blob/v6.8.4/libklookandfeel/klookandfeelmanager.cpp#L355) into a folder of its own. The undo then finds another value than it wrote. It needs a change through Plasma's own command, with its own undo. |
| Accent colour | The key alone recolours nothing: Plasma's own code mixes it into the colour groups. |
| Pointer speed | Windows has steps from 1 to 20 and Plasma a number from -1 to 1. No source says which are equal. |
| Pointer acceleration | The general `Pointer` group also rules a touchpad that has no group of its own. |
| Scroll direction of a mouse | No documented Windows place. |
| Keyboard layouts | A wrong layout can keep a person from typing their password. |
| Num Lock | No documented Windows place was found, and on some laptops it turns letters into numbers at the password. |
| Night light | Windows gives it only through a separate Microsoft tool, and the hours lie in another place on each side. |
| File name endings | No settings file of Dolphin has such a key. |
| Hidden files | Dolphin keeps this [with the folder view](https://github.com/KDE/dolphin/blob/v26.12.0/src/views/viewproperties.cpp#L40), not in a fixed key. |
| 24-hour clock, first day of the week | They belong to one clock in one panel, under a number that differs on each computer. The general key is a whole region. |
| Screen off and sleep | They belong to a power plan of the device, and Plasma [computes its default from the device](https://github.com/KDE/powerdevil/blob/v6.8.4/PowerDevilProfileSettings.kcfg#L59). |
| Taskbar hidden by itself | Plasma keeps it under the [number of the panel](https://github.com/KDE/plasma-workspace/blob/v6.8.4/shell/panelview.cpp#L149). |
| Clipboard history | Windows turns it on or off. The Plasma key only says whether the history outlives a sign-out. |

## What a Windows capture reads

The registry places of most of these are not documented, so the engine asks Windows through the calls above. They only read. They also answer when a person never changed a setting, which an absent registry value does not.

```jsonc
"windowsValues": [
  { "id": "snap-at-edges", "value": 0 },
  { "id": "key-repeat-delay", "value": 1 },
  { "id": "key-repeat-speed", "value": 31 }
]
```

- The list is at the top of the manifest, and the engine has a closed list of ids. The value is a whole number as Windows gave it, so a corrected table also helps an old save.
- A call that fails, a value outside its range, a computer without a precision touchpad or an older Windows leaves that one id out. The rest is saved. A failed call gets one warning that names the setting.
- The preview of a save has one line, "How your desktop behaves", with the module id `windows-settings.desktop-behaviour`. It can be left out like any module. `--share`, `--sanitize` and `--portable` leave the list out.
- An older engine reads a manifest without regard to fields that it does not know. It opens, lists and applies the save as before. A test with the released engine proves this.

Why no existing field does: `registryValues` needs a registry place, and its file is restored on Windows. `settings[]` needs an app that owns the value, and an older engine reports an unknown one as skipped. `across` moves files only.

## How a value reaches Plasma

Each Plasma setting is one module of version 3, in the form of `desktop.kde-electric-border-maximize`. Its config set gets one new field:

```jsonc
"fromWindows": {
  "id": "key-repeat-delay",
  "default": 600,
  "map": [{ "from": 0, "to": 250 }, { "from": 1, "to": 500 }, { "from": 2, "to": 750 }, { "from": 3, "to": 1000 }]
}
```

The engine builds the desired value from it and gives it to the existing plan, proof, write, check and undo. Nothing in the save names a file, a group or a key of Plasma. A value without an entry in `map` is not placed, and the setting is named as one that stays. `mappings` do not do: they join two captured config sets by fingerprint, and a save from Windows has none for these values. The check of the catalogue refuses an unknown id, a doubled `from`, and a `to` that the target does not allow.

The backend needs this, each for its slice only:

- Slice 1: the default is read from the schema beside the type. File, type and schema are proven today.
- Slice 2: `kcminputrc` with KWin as its reader. The limits are 100 to 5000 for the wait and 1 to 200 for the speed, inside those of the schema. The schema is found by file and group, because several files describe `kdeglobals`. The stored types `Int` and `Double` match an integer. `keyboardmiscsettings.kcfg` is not installed by every release in range, so it is checked when it is there. A repeat speed with a fraction that is already on the computer is reported as unsupported and not changed.
- Slice 3: no schema describes `Libinput`, so the module says so. The engine refuses the write when a touchpad has its own choice for that key, and when the group `Touchpad` is missing while `Defaults` or its group `Pointer` has keys, because the new group would hide them.

## What a person sees

- One line for each setting that would change, with its plain name, the value now and the value after. Example: "Wait before a key repeats: 600 ms, then 500 ms".
- Every line is ticked at first, because the person is used to this behaviour and each change can be undone. One exception: a line is not ticked when the person already chose another value in Plasma. The row says so in the new field `replacesOwnChoice`, because no field of today tells a chosen value from a default. In the command line, `--enable-restore` stays the consent, and `--restore-filter` the choice.
- A setting is not shown when the person's Plasma value already equals it. It is also not shown when nobody set it and the `default` equals it. The engine trusts `default` only when no system file sets the key and an installed schema does not say otherwise. In doubt the line is shown. A touchpad has no fixed default, so its lines are shown.
- A registry value that an existing module also saved, such as the speed of the repeat, is not listed in `staying[]` when its setting was placed or already equal.

## Where it does not apply

| Case | What happens |
|---|---|
| GNOME, another desktop, macOS | Nothing is written. `staying[]` names each setting once, with `no_place_on_this_system`. |
| Plasma 5, or Plasma 6 before 6.6 | Nothing is written. The row is `skipped` with `unknown_generation`, as today. |
| No running session | The row is `skipped` with `target_detection_failed`. An undo works without a session, as today. |
| Locked by an administrator | The row is `skipped` with `desktop_change_refused`. The other settings go on. |
| Windows | The list is ignored. The Windows modules carry their registry values as today. |

From Plasma to Plasma, the same modules capture the key itself and need no table. A key that nobody set travels as "not set", as it does today, so a setup gives it the default of Plasma again.

## First slice and trial

Slice 1 is the two edges. It brings the whole path with two values of a kind that is proven: the Windows reader, the list, `fromWindows`, the lines and the undo.

The trial uses the disposable machine of the Plasma acceptance run in `add-linux-product-parity` (tasks 10.14 to 10.16): Ubuntu 26.04 with the oldest Plasma in range, then the newest Plasma. On a Windows 11 test machine a tester turns snapping off and saves. On Plasma they set up, sign in again, and drag a window to each edge. They undo, sign in again, and drag once more. `scripts/smoke/kde-kconfig-native.sh` gets the new keys and number forms, and compares the engine with KDE's own reader. Slice 3 needs a touchpad, real or simulated, and a check of the direction by hand on both systems.
