## 1. A trial before any schema

- [x] 1.1 On fresh hosted machines with Windows, Linux and macOS: install the editors, Node, pipx and uv the way the engine does, add one extension and one tool of each kind without a shell, read the lists, and remove them. Record for each: the start command, the place of the list, what it says about the source, and what happens without rights.
- [x] 1.2 The same for the lists of Cargo, Go and .NET, without an installation by the engine.
- [x] 1.3 Correct the table and decisions 2, 4 and 7, then the blind recheck.

## 2. Engine

- [ ] 2.1 Readers, one per kind, with the form of a name and the source.
- [ ] 2.2 The list in the manifest, the field in the module schema, `capture`, and the names out of `extensions.json` in older saves.
- [ ] 2.3 `plan` and `apply --install-added`, the check, and the events.
- [ ] 2.4 The journal and the undo, additions first. Test a pack of extensions of which one member was there before, on a real editor.
- [ ] 2.5 The warning for what this change does not carry.
- [ ] 2.6 Contracts, readme, the editor modules, a module each for pipx and uv with `install` for all three systems, and `install` for macOS in the modules of Node and the three editors.

## 3. App

- [ ] 3.1 Rows with ticks, and the results.

## 4. Proof

- [ ] 4.1 The hosted round trip from Windows to Linux with the undo, and the setup on macOS.
- [ ] 4.2 Security review.
