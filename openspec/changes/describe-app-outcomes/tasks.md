This change follows slices 1 and 2 of `preview-a-save`. Its slices ship in this order. Slices 1 and 2 have a test for every scenario and update `docs/contracts/cli-json-contract.md` in the same commit.

## 1. Slice: contract and reader

- [x] 1.1 Add `mapping.outcome` and `mapping.facts`, and `facts`, `sameApp` and `installed` on a suggestion. Give the output its own type, so that `alternatives.json` still refuses these fields.
- [x] 1.2 Read `catalog/app-facts.json` entry by entry. Drop a faulty entry with a warning.
- [x] 1.3 Compute `outcome` by decision 1. Keep the module of the source app: choosing a suggestion overwrites it now.
- [x] 1.4 Name an app without a module by its entry.
- [x] 1.5 Add the catalogue check, and ship the file without entries. Test that plans then differ from before only by `outcome`.
- [x] 1.6 Change `mullvad-browser` and `npm` to `exact`, by decision 6. Correct the note of `npm`: a Windows install of Node.js does match a module.

## 2. Slice: already here, same package, Windows

- [x] 2.1 Set `installed` in `plan`, with one query for each package manager. Test that `plan --target` starts none.
- [x] 2.2 Accept `equivalents` on a suggestion, also for a chosen one. Add the distribution package names of Kate, Konsole, Gwenview and Filelight.
- [x] 2.3 Give `duplicate_package` also to a second app that waits for consent to the same package. Change the message "Already planned under another app" to "Shares one package with another app".
- [x] 2.4 Accept `windows` in `leftBehind`.
- [x] 2.5 Rename `apps.powershell-profile` to "PowerShell", the package that it claims.
- [x] 2.6 Choose the installer by the packages of the system only. Test each pair of packages of two systems on all three.

## 3. Slice: apps that stay behind (36 entries)

- [x] 3.1 Write `what`, and a statement where a source confirms it, for the 30 `leftBehind` entries. The 27 without a module also need a name.
- [x] 3.2 Do the same for the 6 modules of class `unsupported`, Endstate also for macOS.

## 4. GUI repository

- [ ] 4.1 Mirror the contract. Take the case from `outcome`, never from the note. Without an outcome, show the note.
- [ ] 4.2 Test the screens without facts, with a code that the app does not know, and with an older engine that sends none.

## 5. Slice: suggestions (70 entries, two batches)

- [x] 5.1 Write the texts of the 36 suggestions, and `sameApp` where it is true. For the 10 that serve several packages, check each pair and use `from` where they differ.
- [x] 5.2 Write `what` for the 34 apps that they stand in for. The 22 without a module also need a name.
- [x] 5.3 Check each text about a service against Debian, Ubuntu and Fedora, also in the notes of modules. Test that a text that starts a service names Debian and Ubuntu.

## 6. Slice: apps that install with a note (16 entries)

- [ ] 6.1 Write the texts for the 3 modules that stay `lossy` and the 13 of class `exact` that have a note.
