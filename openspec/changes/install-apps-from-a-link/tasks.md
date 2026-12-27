## 1. The setup
- [x] 1.1 `apps[].download` with its checks, a link row without any package, and the part to install by hand
- [ ] 1.1a `features.links`, once 3.5 is done
- [x] 1.2 The comparison of all rows of the setup before `--only`, then with the records; the `link` of a row in `plan` and `apply`
- [x] 1.3 `apply --links`, and `link_not_approved` on every other way
- [x] 1.4 No restore into the folder of these apps, onto their entries or onto their record

## 2. The download
- [x] 2.1 Public addresses only, redirects, limits, no trace after a stop
- [x] 2.2 The checksum of the file, with a reason for a difference
- [x] 2.2a The four results of the signature, with a reason for each difference and the name of the publisher

## 3. The computer
- [x] 3.1 The record with its steps, under the lock of the machine state
- [x] 3.2 Unpacking with the limits and the refusals, the mark on each file, one rename at the end
- [x] 3.3 The entry in the start menu
- [x] 3.4 Recovery: stop the engine at each step of an installation, and compare the disk with the record; a command that only reads changes nothing
- [x] 3.4a The same for a removal, with 5.1
- [ ] 3.5 What section 14 of the design lists, on a hosted Windows. The job is ready: `docs/testing/links-on-windows.md`

## 4. The save
- [ ] 4.1 The link in the next save after "Yes", and the check of the installation before it
- [ ] 4.2 `links look`, `links add`, `links answer`. The list `links` came with 5.1

## 5. Removal
- [x] 5.1 The one way to take a folder away, and forgetting: `links`, `links remove`, `links forget`
- [x] 5.2 `rollback`

## 6. The desktop app
- [ ] 6.1 The screen with one tick for each app, the result, and the question after the first start
- [ ] 6.2 Adding a link in five steps, with its three outcomes
- [ ] 6.3 The list of these apps with their folders when a person removes Endstate, and the notes that Endstate neither updates them nor saves their settings

## 7. Proof
- [ ] 7.1 Two security reviews: the download, and unpacking with the record
- [ ] 7.2 Real Windows, on fresh machines and in both orders: the same `zip` through a browser with Explorer and through Endstate, with the mark of every file before the first start and the outcome of the start; once with Smart App Control on
- [ ] 7.3 Real Windows: removal with a running program and an open file; a trial of six common apps that no package manager has, and of each one that a help text recommends, with the result of each start
- [ ] 7.4 Contract, readme, and the copy of the contract in the desktop app
