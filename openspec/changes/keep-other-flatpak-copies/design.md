## Decisions

- Read the creation time of the folder of the one installed branch, `app/<ref>/<arch>/<branch>`. It persists through an update, while the deployment below it changes, and an uninstall deletes it. The app ID folder above it is no evidence: it stays when the user moves to another branch. Linux reads birth time with `statx`. An unavailable birth time does not establish ownership.
- Keep the generation that first contributed each ref during newest-first selection. Both preview and live undo use this generation in the side lane. Preferences undo already uses this package step.
- Write a rollback generation for a completed run whose Flatpak refs all stayed. The generation records the completed run ID and an empty removal list.

## Limits

- `flatpak install --reinstall` keeps the branch folder, also from another remote. So does a local bundle that is installed over the copy. Undo removes such a copy.
- An uninstall that is interrupted can leave the branch folder. A copy that is then installed again lies in the old folder, so undo removes it.
- A copy that was installed again while the setup ran, or after the clock went back into the window, looks like the one from the setup.
- An app that is absent for the user counts as removed, also when a system copy stays.
