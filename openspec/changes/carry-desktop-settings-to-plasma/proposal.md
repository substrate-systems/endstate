# Carry desktop settings from Windows to Plasma

## Why

A person who moves from Windows to Linux with KDE Plasma finds their apps and files, but a desktop that behaves in another way. Windows dragged to an edge snap although they had turned that off, keys repeat at another speed, and the touchpad scrolls the wrong way. The engine can already change one Plasma setting and undo it. Nothing fills that setting from a save made on Windows.

## What Changes

- A capture on Windows asks Windows six questions about the desktop and writes the answers to the save, in the new list `windowsValues`.
- A setup on Plasma 6.6 or later turns each answer into the Plasma setting with the same meaning, by a table in the module of that Plasma setting. The person sees one line for each setting that would change, and can leave any of them out.
- The same Plasma modules carry these settings from Plasma to Plasma.
- Each change is undone as the one Plasma setting of today is undone.
- A setting that has no proven place on the computer is named and left alone.

The answers set seven things in Plasma: maximise at the top edge, tile at the side edges, the wait before a key repeats, the speed of the repeat, one or two clicks to open, and for a touchpad tap to click and the direction of scrolling. They come in three slices. The first is the two edges, which need no new kind of Plasma setting.

Dark and light, the accent colour, night light, pointer speed, keyboard layouts, Num Lock, hidden files, file name endings, the clock, power times, the hidden taskbar and the clipboard history do not come. The design gives the reason for each.

An older engine opens the new save as before and ignores the new list. An older save has no such list, so nothing new crosses from it.

## Impact

- Spec: the new capability `desktop-settings-crossing`
- Engine: a Windows reader of settings, the list in the save, the source `fromWindows` in a desktop module, and for the later slices more files and types in the KConfig backend
- Modules: one for each new Plasma setting in `modules/desktop/`
- Contracts: the CLI contract, the capture contract and the GUI contract, here and in the desktop app
- No change to what a Windows computer gets from a save
