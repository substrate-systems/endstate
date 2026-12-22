## 1. Engine
- [x] 1.1 Apply outcome ignores `restore_disabled` settings and `excluded_by_profile` apps.
- [x] 1.2 Placement drops the settings of excluded apps and reports an excluded source package as a skipped row.
- [x] 1.3 `verify --no-restore` mirrors apply and skips captured configuration; `verify --restore-filter` scopes the check; `rebuild` passes both.
- [x] 1.4 Tests: restore-off apply, verify with and without the flag, an excluded app with settings.
- [x] 1.5 Apply outcome stays `complete` when `user_bin_not_on_path` is the only warning; the warning stays in `warnings`.
- [x] 1.6 Apply outcome counts each config set that was not restored, except an up-to-date module restore and, in a dry run, a set whose app the run would install (`TestApplyTwiceOfAFlatModuleBundleWithAnOptionalFileIsComplete`, `TestDryRunOnANewMachineDoesNotCountTheAppsItWouldInstall`).

## 2. Contract and docs
- [x] 2.1 Contract names the partial-making warnings, the exempt skips and the verify flags.
- [x] 2.2 `readme.md` lists the verify flags.
- [ ] 2.3 endstate-gui contract copy and pin follow in its own pull request.
