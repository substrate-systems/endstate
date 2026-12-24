## 1. Reader and writer

- [x] 1.1 Failing tests for the accepted shape, the shapes that are passed over and those that are refused
- [x] 1.2 `internal/configdoc/xcu.go`: read, replace, add, remove, and an empty file
- [x] 1.3 Fuzz test, with a file that the real app wrote as a seed

## 2. Engine

- [x] 2.1 Failing tests for validation, with macro security, trusted places and passwords
- [x] 2.2 `internal/modules/portable.go`: the format `libreoffice-xcu`
- [x] 2.3 Failing tests for capture, plan, apply and undo in every state of the file
- [x] 2.4 `internal/portable`: the format in read, update and undo
- [x] 2.5 `docs/contracts/cli-json-contract.md`: the format

## 3. Module

- [x] 3.1 `modules/apps/libreoffice/module.jsonc`: preferences, packages and process names
- [x] 3.2 Revision pins with `endstate-validation sync-revisions`

## 4. Proof

- [x] 4.1 Ubuntu package in a container: write, start, close, read back, from a used and from a clean profile, and undo
- [ ] 4.2 Windows: the same steps

## 5. After the first review

- [x] 5.1 No created file on Windows and for the Flatpak; the preferences wait for the first start
- [x] 5.2 The text of `verify` for a value that LibreOffice dropped
- [x] 5.3 `catalog/packages/libreoffice.jsonc` and the package names of the module

## 6. After the second review

- [x] 6.1 Another copy beside a Flatpak that never ran: both warnings, the name of the copy, and no request to start an app that is not installed
- [x] 6.2 Reading in linear work, and doubled properties in nested nodes
- [x] 6.3 The way out of a refused file in capture, plan, apply, verify and undo
- [x] 6.4 The Flatpak in `catalog/packages/libreoffice.jsonc`; no created file for the Nix package
- [x] 6.5 Without `choice` for this format
- [x] 6.6 Tests for the breaks that the review found unseen
