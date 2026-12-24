## 1. Specification

- [x] 1.1 Proposal, design and requirements

## 2. Engine

- [x] 2.1 Failing tests for the address without a section, the KConfig reader and undo, with a fuzz test for each reader
- [x] 2.2 `configdoc`: address without a section, insertion before all lines, `ReadKConfigEntry`
- [x] 2.3 `modules`: validation of an `ini` target without `section` and of `kconfig` targets
- [x] 2.4 `portable`: read by format, refuse marked keys
- [x] 2.5 `docs/contracts/cli-json-contract.md`

## 3. Module

- [x] 3.1 `modules/apps/krita`: preferences, process names, revision
- [x] 3.2 Transfer test from Windows to Linux

## 4. Proof

- [x] 4.1 Tests, `gofmt` and the strict specification gate
- [x] 4.2 In a container with Krita: write, start and close the app, read back, from a clean and a used profile, undo
- [ ] 4.3 On Windows: the same with the winget package

## 5. After the review of LibreOffice

- [x] 5.1 Create no file on Windows and for the Flatpak, with the wait of LibreOffice
- [x] 5.2 Name the distribution's package, the snap and the Nix program of Krita
- [x] 5.3 Linear work, doubled groups, bounds of each number, Krita open
- [x] 5.4 Notes of the module, contract and readme
- [x] 5.5 Start and close Krita on a refused file, and name that way out in the messages
