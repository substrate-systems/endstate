# Carry desktop settings from Windows to Plasma

## Why

A person who moves from Windows to Linux with KDE Plasma finds their apps and files, but a desktop that looks and behaves in another way. Keys repeat later and at another speed. A save from Windows already holds these values, and a setup on Linux only says that they stay.

## What Changes

- A module of a Plasma setting can name a registry value that a Windows settings module saved, with a closed table from one to the other. A setup on Plasma 6.6 or later takes the value from the save. The save does not change, so a save that exists today brings these settings too.
- First slice: the wait before a key repeats, and the speed of the repeat.
- Second slice: tap to click and the direction of scrolling on a touchpad, only when a trial on Windows proves where Windows keeps them.
- The same modules carry these settings from Plasma to Plasma.
- The person sees one line for each setting that would change, and can leave any of them out.

A value that Windows starts with does not replace one that the person chose in Plasma. A value that is absent from the save brings nothing. The design says which other settings stay out, and why. Light or dark is one of them: it comes with a change of its own.

## Impact

- Spec: the new capability `desktop-settings-crossing`
- Engine: `fromWindows` in a desktop module, and `kcminputrc` in the KConfig backend with a signal to the running session
- Modules: two in `modules/desktop/` for the first slice, and for the second two more and `windows-settings.touchpad`
- Contracts: the CLI contract and the GUI contract, here and in the desktop app
- No change to what a Windows computer gets from a save
