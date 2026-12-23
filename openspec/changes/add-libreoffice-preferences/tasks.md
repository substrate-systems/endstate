## 1. Reader and writer

- [ ] 1.1 Failing tests for the accepted shape, the shapes that are passed over and those that are refused
- [ ] 1.2 `internal/configdoc/xcu.go`: read, replace, add, remove, and an empty file
- [ ] 1.3 Fuzz test, with a file that the real app wrote as a seed

## 2. Engine

- [ ] 2.1 Failing tests for validation, with macro security, trusted places and passwords
- [ ] 2.2 `internal/modules/portable.go`: the format `libreoffice-xcu`
- [ ] 2.3 Failing tests for capture, plan, apply and undo in every state of the file
- [ ] 2.4 `internal/portable`: the format in read, update and undo
- [ ] 2.5 `docs/contracts/cli-json-contract.md`: the format

## 3. Module

- [ ] 3.1 `modules/apps/libreoffice/module.jsonc`: preferences, packages and process names
- [ ] 3.2 Revision pins with `endstate-validation sync-revisions`

## 4. Proof

- [ ] 4.1 Ubuntu package in a container: write, start, close, read back, from a used and from a clean profile, and undo
- [ ] 4.2 Windows: the same steps
