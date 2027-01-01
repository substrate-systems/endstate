# Carry desktop settings from Windows to Plasma

## Why

A person who moves from Windows to Linux with KDE Plasma finds their apps and files, but a desktop that looks and behaves in another way. Keys repeat later and at another speed. They had a dark desktop, and it is light again. A save from Windows already holds these values, and a setup on Linux only says that they stay.

## What Changes

- A module of a Plasma setting can name a registry value that a Windows settings module saved, with a closed table from one to the other. A setup on Plasma 6.6 or later takes the value from the save. The save does not change, so a save that exists today brings these settings too.
- First slice: the wait before a key repeats, and the speed of the repeat.
- Second slice: light or dark. It goes through Plasma's own command, and has an undo of its own that brings back the exact colours that were there, also of the person's own scheme. A trial of this on a real Plasma comes before any code. If it fails, the slice is dropped.
- Third slice: tap to click and the direction of scrolling on a touchpad, only when a trial on Windows proves where Windows keeps them.
- The same modules carry these settings from Plasma to Plasma.
- The person sees one line for each setting that would change, and can leave any of them out.

A keyboard value that is still the one that Windows starts with is no choice, and then nothing comes. The same holds for a value that is absent from the save. The design says which other settings stay out, and why.

## Impact

- Spec: the new capability `desktop-settings-crossing`
- Engine: `fromWindows` in a desktop module, `kcminputrc` in the KConfig backend, and for the second slice a way to write the colour scheme with its record for the undo
- Modules: two in `modules/desktop/` for the first slice, one for the second, and for the third two more and `windows-settings.touchpad`
- Contracts: the CLI contract and the GUI contract, here and in the desktop app
- No change to what a Windows computer gets from a save
