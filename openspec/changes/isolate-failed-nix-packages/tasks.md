## 1. Isolate failing packages

- [x] 1.1 Classify a failed build from captured Nix output, and stop the structural fallback from calling it a collision
- [x] 1.2 After a package failure, find the packages that cannot be built or whose files collide, and add the rest in one generation switch
- [x] 1.3 Report `build_failed` and `file_conflict` per item, with contract text
- [ ] 1.4 Apply a set with one broken package on a clean Linux system: the rest install, verify reports one missing, undo returns to the start

## 2. Prebuilt copies

- [x] 2.1 Check every advertised package against the public cache in the catalogue CI job, with a listed exception for each package it cannot serve
- [ ] 2.2 Resolve each package that has no prebuilt copy
