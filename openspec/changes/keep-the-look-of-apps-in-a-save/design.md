## Context

This change needs `show-changes-since-a-save`: its readers find an icon and a maker on this computer. There they reach only the answer of `scan`. That change leaves icons in a save out of its scope, and this one adds them.

## Decisions

### 1. The answer of a capture uses the readers of `scan`

`appsIncluded[]` gets `version`, `maker` and `icon`, with the values and limits of `scan`. The icons are only in the JSON answer.

- `version` is the installed version, not the one that the save asks for. An app that only the earlier save of `--update` has gets none.
- A file for others holds no version of this computer. Its answer has none either, so that a screen never shows what the file does not hold.
- An app that only the uninstall list of Windows knows can be private to a company or a person. With `--share` and `--sanitize`, it has no maker and no icon.
- `--portable` holds packages and preferences only, so its answer has none of the three.
- There is no capture without a file. `scan` gives the same look before a save.

### 2. The look is in the bundle, not in the manifest

The manifest says what a computer must have, and its hash says whether that changed. A new icon is no such change. So the bundle holds the look in a folder of its own:

```
app-looks/
├── index.json      {"apps": {"<app ID>": {"maker": "Example Studio", "icon": "1.png"}}}
├── 1.png
└── 2.png
```

- The engine numbers the icon files. An app ID can hold characters that a file name cannot, and the text of a stranger must not become a path.
- An engine that does not know the folder unpacks it with the rest and does not use it. So the version of the bundle stays.
- An icon has the limits of `scan`: at most 128 pixels on a side and 64 KiB, and 8 MiB for all icons of a save. The answer and the save use the same limit for all, so they show the same icons.
- The version is not in the folder. The manifest already has the one that was seen.
- `--sanitize` writes a manifest without a bundle, so its file has no place for a look.
- A save without a look has no such folder.

Rejected: the icons as text in `metadata.json`. Every command that opens a save reads that file whole and refuses the save when it has a fault.

### 3. `--update` keeps what only the earlier save has

For an app that stays in the save, a part that this computer does not give comes from the earlier save. The icon of an app that was removed here stays that way.

### 4. A look in a save is the data of a stranger

A person can open the save of another person. So an icon from a save goes through the same decoder as an icon file on this computer, and the answer holds a new PNG that the engine wrote.

- The engine takes only the names that it writes itself, and only regular files. It follows no link.
- It takes only PNG files within the limits of decision 2, because it writes no others.
- It reads only the looks of apps that the manifest has.
- A maker must be printable text of at most 256 bytes.
- A look with a fault costs only itself, without a warning. A person can do nothing about it, and the app still installs.
- `apply` does not unpack the folder, so a damaged icon cannot stop it.

### 5. `plan` and `profile inspect` show it

`plan` reads a bundle, and `profile inspect` reads a manifest that the desktop app has unpacked. Both read the folder beside the manifest. Only a JSON answer has icons, because no other output shows them.

## Risks

- A save grows by its icons, and with it each daily copy and each Cloud backup. The limit for all icons bounds that.
- The released desktop app writes the whole answer of a command to its log. It must leave the icons out there.
