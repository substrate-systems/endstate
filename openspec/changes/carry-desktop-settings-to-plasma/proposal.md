# Carry desktop settings from Windows to Plasma

## Why

A person who moves from Windows to Linux with KDE Plasma finds their apps and files, but a desktop that looks and behaves in another way. They had a dark desktop, and it is light again. Keys repeat later and at another speed. A save from Windows already holds these values, and a setup on Linux only says that they stay.

## What Changes

- A module of a Plasma setting can name a registry value that a Windows settings module saved, with a closed table from one to the other. A setup on Plasma 6.6 or later takes the value from the save. The save does not change, so a save that exists today brings these settings too.
- First slice: light or dark, the wait before a key repeats, and the speed of the repeat.
- Light or dark goes through Plasma's own command, and has an undo of its own that brings back the exact colours that were there, also of the person's own scheme.
- Second slice: tap to click and the direction of scrolling on a touchpad, only when a trial on Windows proves where Windows keeps them.
- The same modules carry these settings from Plasma to Plasma.
- The person sees one line for each setting that would change, and can leave any of them out.

A value that the person never changed on Windows is absent from the save, and then nothing comes. The design says which other settings stay out, and why.

## Impact

- Spec: the new capability `desktop-settings-crossing`
- Engine: `fromWindows` in a desktop module, a second writer for the colour scheme with its record for the undo, and `kcminputrc` in the KConfig backend
- Modules: three new ones in `modules/desktop/`, and for the second slice two more and `windows-settings.touchpad`
- Contracts: the CLI contract and the GUI contract, here and in the desktop app
- No change to what a Windows computer gets from a save
