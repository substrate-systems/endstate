## 1. Engine and catalogue

- [x] 1.1 Declare kept files and the directory restore exclusion for Afterburner.
- [x] 1.2 Report kept files, support opting out, omit them from shares, and warn on replacement.
- [x] 1.3 Report kept files during setup on Windows and Linux.
- [x] 1.4 Offer LACT from Flathub when a person chooses a Linux alternative.
- [x] 1.5 Keep the files in an update that does not read the module anew, and add the pattern to an entry of an older save. Test `--only` with another app, an app that is not here, and a module for another system, each with `--out` equal to `--manifest`.
- [x] 1.6 Hold the rule in plan, apply, rebuild, and restore. Test a save without `exclude` and a setup made by hand.
- [x] 1.7 Give the omission a text of its own, and leave out a link that leads to a kept file. Test both.

## 2. Contract and verification

- [x] 2.1 Update the CLI contract and README.
- [x] 2.2 Verify capture, restore, revert, update, and setup with fixtures.
- [x] 2.3 Open a saved fixture with the 2.40.0 loader on Linux.
- [x] 2.4 Open a setup that excludes files with Endstate 2.40.0 on Windows, for example in CI. Check that a restore leaves these files alone.

## 3. App

- [ ] 3.1 Mirror the contract in endstate-gui. When saving, show `configModules[].keptOnly` and a switch for `--without-kept` that is on at each save. At setup, show the `kept_only` text also with settings off, and count it as nothing left to do. Show `kept_only_replaced`. Say at the undo that it can take back profiles that the person saved in MSI Afterburner after the setup. The app takes this engine only together with this task: without it, people get card files in their saves without being told, and setup says that something is left to do.
