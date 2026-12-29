## 1. Registry secrets in capture

- [x] 1.1 Resolve registry secret coordinates with the dual key and value reading, including `secrets.registryValues`.
- [x] 1.2 Filter secret keys and values out of registry exports, parse the result again, and count removed items in `sensitiveExcludedCount`.
- [x] 1.3 Skip only a conflicting registry entry and add one `config_secret_scope_conflict` warning with `moduleId` and the per-module warning.
- [x] 1.4 Keep the strict boundary in validation mode.
- [x] 1.5 Add release-blocking catalog tests for secret consistency and for module files that do not load.
- [x] 1.6 Withhold the lists of typed commands, addresses, servers, parameters and searches in the shipped modules, each with its source in the catalogue test.

## 2. Windows settings fidelity

- [x] 2.1 Load every catalog tier and synthesize no app entry for a module outside the `apps` tier.
- [x] 2.2 Bind `registry-set` restore and `registry-value-equals` verify entries to the captured type and data; drop entries for absent or unwritable values, with a module warning for the unwritable ones.
- [x] 2.3 Scope a `fromModule` verify entry to values the same run restored; skip it with reason `not_restored` otherwise.

## 3. Capture selection grammar

- [x] 3.1 Read a `--only` token as a module ID only when the text before its first dot names a catalog tier; remove the claim-back of captured app IDs.
- [x] 3.2 Update the `capture --help` text, the CLI JSON contract, and the tests for the tier-prefix rule.
- [x] 3.3 Collapse rows of one package manager whose install fingerprints share a non-empty key, publisher, and version into one entry; keep the default-source entry; count the program once.

- [x] 3.4 Leave out every package and Home Manager address that holds a password or a token, with one shared reading rule and the warning `input_provenance_unavailable`.
- [x] 3.5 Judge a captured file by the place where it really lies as well as by its name.
- [x] 3.6 Leave a link to a folder out, keep the other settings of the module, and name the link.
- [x] 3.7 Match `**` before a name with a wildcard, and an exclude pattern of several names, at every depth. Test that every shipped withholding pattern can match.
- [x] 3.8 Leave a socket, a pipe or a device out without opening it, keep the other settings of the module, and name it.
- [x] 3.9 Let an exclude pattern begin with the names of the captured folder. Test that every shipped pattern that does so reaches what it names there.
- [x] 3.10 Open a file first, judge the open file by its identity and its place, and copy from it. Withhold a listed file under each of its names.
- [x] 3.11 Withhold what lies below the match of a pattern with a wildcard.
- [x] 3.12 Use one exclude matcher for capture, restore, platform mapping and validation. Take the capture step of each catalog row with a restore `exclude` in a test.
- [x] 3.13 Keep the other files of a folder beside one that cannot be read, and name it. Name a link that leads to no file also in place of a captured file or folder.
- [x] 3.14 Name settings in capture messages by their place in the module.
- [ ] 3.15 Run the tests for the other names that Windows has for a folder on Windows.
- [x] 3.16 Withhold a file under each name that a pattern matches behind links to folders, with a limit for the search. Compare the search with a slow list of all names on random folders.
- [x] 3.17 Withhold the place that a lost withheld link names, and name a captured folder behind a withheld link.
- [x] 3.18 Expand the variables of a withholding pattern for modules and config sets, letter by letter.
- [x] 3.19 Give a place to a file on a Windows volume without a letter, and count a file number of all ones as no identity.
- [x] 3.20 Do not name an unreadable folder that a save never holds, nor a file that is gone.
- [x] 3.21 Look for withheld files on a network share when the captured settings lie on it, with the limit for links.
- [x] 3.22 Refuse settings whose withholding pattern has an unknown variable.
- [x] 3.23 Keep the patterns of a shipped module out of folders in which a person keeps large files of their own.
- [x] 3.24 Allow in the patterns of the catalogue only a known `%NAME%`.

Known limits, which this change leaves as they are:

- A withheld link that leads up to its own captured folder withholds nothing by itself, and capture does not follow it, so no other pattern counts for the names behind it. No shipped module has two such patterns.
- A folder on a network share has not been captured in a test on Windows. The tests replace the question whether a place lies on a share.

## 4. Restore results

- [x] 4.1 Report an absent optional `delete-glob` directory as `skipped_up_to_date`.
- [x] 4.2 Fail a required input that the saved setup does not include with a plain message; keep the path in `source`.
- [x] 4.3 Author restore-item messages from status and the dry-run flag; a preview never claims a restore. Share the messages with the validation harness.
- [x] 4.4 Check dry-run before any backup write in `registry-import`, in production and validation mode.
- [x] 4.5 Report no backup on a generation-aware preview item, whose prior snapshot lives in a deleted disposable root.

## 5. Contracts and verification

- [x] 5.1 Update `cli-json-contract.md`, `event-contract.md`, and `restore-safety-contract.md`.
- [x] 5.2 Run the scoped and full Go suites, `go vet`, the Linux build, gofmt on changed files, and strict OpenSpec validation.
- [x] 5.3 Run a scratch-profile dry run and live restore and record the restore-item events and envelope.
- [ ] 5.4 Mirror the contract changes in the GUI repository.
- [ ] 5.5 Complete an independent review of the batch and resolve every blocking finding.
