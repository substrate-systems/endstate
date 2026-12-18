## 1. Engine
- [x] 1.1 Apply outcome ignores `restore_disabled` settings and `excluded_by_profile` apps.
- [x] 1.2 `verify --no-restore` reports portable settings as skipped; `rebuild --no-restore` passes it.
- [x] 1.3 Test: restore-off apply is `complete`; verify reports no drift with the flag and drift without it.

## 2. Contract
- [x] 2.1 Document the outcome rule and the verify flag in `docs/contracts/cli-json-contract.md`.
