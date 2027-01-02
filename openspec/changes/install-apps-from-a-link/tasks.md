## 1. The setup
- [x] 1.1 `apps[].download` with its checks, a link row without any package, and the part to install by hand
- [x] 1.1a `features.links`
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
- [x] 3.5 What section 14 of the design lists, on a hosted Windows. `docs/testing/links-on-windows.md` starts it again and names what it cannot show

## 4. The save
- [x] 4.0 An update of a save keeps the link of each app, also one that this engine cannot read
- [x] 4.1 The link in the next save after "Yes", and the check of the installation before it
- [x] 4.2 `links look`, `links add`, `links answer`. The list `links` came with 5.1

## 5. Removal
- [x] 5.1 The one way to take a folder away, and forgetting: `links`, `links remove`, `links forget`
- [x] 5.2 `rollback`

## 6. The desktop app
- [ ] 6.1 The screen with one tick for each app, the result, and the question after the first start
- [ ] 6.2 Adding a link in five steps, with its three outcomes
- [ ] 6.3 The list of these apps with their folders when a person removes Endstate, and the notes that Endstate neither updates them nor saves their settings

## 7. Proof
- [ ] 7.1 Two security reviews: the download, and unpacking with the record
- [x] 7.2 Real Windows, on a fresh machine: the same `zip` through Explorer and through Endstate, with the mark of every file before the first start. Shown in `docs/testing/links-real.md`
- [ ] 7.2a The same by hand on a Windows of a person, in both orders: a download by a real browser, the outcome of the first start with SmartScreen, and once with Smart App Control on. A hosted Windows shows none of these
- [x] 7.3 Real Windows: removal with a running program and an open file; a trial of six apps that no package manager has, with the result of each start. Shown in `docs/testing/links-real.md`
- [x] 7.4 Contract and readme
- [ ] 7.4a The desktop app: the types that it makes from the engine, with the engine version that has the links
- [ ] 7.5 Real Windows: the same trial for each app that a help text recommends
