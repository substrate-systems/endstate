## Context

A setup can come from another person. An app from a link is a program that no package manager has looked at. So the design rests on three rules:

1. **Nothing is installed that the person did not see and tick.** The approval names each value of the setup that the row shows, and the engine checks it on every way.
2. **What Endstate installs meets the same protection of Windows as the same `zip` that a person downloads in a browser and unpacks in Explorer.** Weaker than by hand does not ship. Endstate never tells anybody to turn a protection off.
3. **Endstate deletes no installed app.** To remove one, it moves the whole folder aside on the same drive and says where it lies. It moves only a folder that is proven to be its own: by the identity (volume and file number) that was written down while the folder was empty. A name proves nothing. Without the proof everything stays, and the answer names the place.

## Decisions

### 1. The field

`apps[].download` stands beside `apps[].manual`. `manual.launch` has the page where a person gets the app and `manual.verifyPath` the program in the folder that Endstate would choose. So an older engine reads the setup, shows the app as one to install by hand, and finds it when the person puts it there. The path begins with `%LOCALAPPDATA%`. The row has no package: with `refs`, `driver` or another way to install, neither is used, and the row says so. The engine looks at the rows with `download` before the checks for apps to install by hand, so a bad one never makes the whole setup unreadable. A row without a page is one of these, and shows the host of the address. The page follows the rule of `url`, but may have a query. A client opens it only when the person asks for it.

| Field | Meaning |
|---|---|
| `url` | `https`, without user, query or fragment; the name of the server in plain ASCII letters |
| `sha256` | of the file, 64 hexadecimal digits |
| `kind` | `zip` |
| `version` | text for the person; `unknown` when nobody could say it, because a `zip` need not |
| `program` | the path of one `.exe` in the archive |
| `signer` | the publisher in the signature of `program`; empty means not signed |

**The name of the server** is what the person decides by. So the one that the row shows, the one in the approval and the one that the engine asks have the same letters. A name with any other character is refused, also when the address has it encoded, and the same rule holds for the page and for each redirect. A name in the letters of another alphabet has the form `xn--`, and Endstate shows it like that and never decodes it. The engine takes the name in small letters, because a capital I looks like a small l.

It has no argument, no command, and nothing about folders or removal. A field that Endstate does not know makes this app one to install by hand, with the reason. An unknown `kind` does the same, so that a later kind does not break this engine.

### 2. The plan row

The row keeps `driver: "manual"`, `status` and `reason`, so an older client shows what it shows today. It gets `link` with `state`, `url`, `host`, `program`, `signer`, `sha256` and, when there is one, `folder` and `sameAs`. The states:

| State | Meaning | Can be approved |
|---|---|---|
| `can_install` | new here | yes |
| `present` | Endstate installed the same one, and it is as it was | no |
| `changed` | Endstate installed the same one, and it has changed since or is gone | no |
| `unclear` | shares an ID, an address or a checksum with an installed one, and is another one | no |
| `folder_exists` | the folder that Endstate would choose exists | no |
| `same_as` | the same app as an earlier row of this setup | no |
| `conflict` | rows of this setup contradict each other | no |
| `other_system` | for Windows only | no |
| `not_supported` | the engine does not know the kind or a field, or the row names a package too | no |

First all rows of the setup are compared among themselves, also the ones that `--only` leaves out. A row that comes out as `same_as` or `conflict` keeps that state. Then each other row is compared with the active records. The first rule that fits decides. `plan`, `apply` and `verify` use the same state. `verify` passes only `present`.

- The order of the rules: `conflict` and `same_as`, `not_supported`, `other_system`, a record that cannot be read (`unclear`), `present` or `changed`, `unclear`, `folder_exists`, `can_install`. An installation or a removal that was not finished is `changed`.
- A row with a package and the ID of a row with a link makes only the row with the link a `conflict`. The package installs as before.
- Rows are one app when they differ only in the ID, the name or `manual.verifyPath`. Another page is a contradiction. IDs compare without case, and addresses in one spelling.
- `link` also has `page` and `version`. A row that is `not_supported` shows only the host and the page.
- `verify` gives `skip` to a `not_supported` row with a program at `manual.verifyPath`, because nobody can say which one it is. A path on a network share is not looked up, by any command: the look would contact a server that a stranger chose, and Windows can offer it the login of the person.
- Each text of the setup or of the archive stands in quotation marks in every message: ID, name, address, page, program, version, publisher, and a path that has one of them. A stranger wrote it, and nobody shall read it as words of Endstate. No message says that a page is the one of the maker. It says "The setup names this page".
- `features.links` is `true` on each system. The state of the row says whether this computer can install the app. The message of `plan` and `verify` for `can_install` says that nobody checked the app.

### 3. The approval

`apply --links <file>`, and `rebuild` with the same option, reads `[{"id", "name", "url", "sha256", "program", "version", "signer", "page"}]`. A row installs only when all of them are those of the setup. They are what the row shows, and the person decided by them. So a setup that changed after they looked needs a new approval. `name` is the display name, or the ID when there is none. `url` is the one that `plan` gives. A setup never holds an approval, a saved choice never does, and there is no "all". A run without the file leaves each row out with `link_not_approved`.

- The file is a strict list of at most 1 MB. All of them compare exactly, the checksum without case. An approval for an app that the setup does not have does nothing.
- `apply --dry-run` takes the file. Every other command refuses it.
- A validation run of the engine takes no approval, because its isolation does not cover the folder of these apps.

The settings of a setup are restored after its apps. A restore whose target lies in the folder of these apps or above it, and one that meets an entry in the start menu that Endstate made for one, or the record, is left out with a reason of its own, so no setting can change a program that was just checked.

- This holds on Windows before the first such app too, or a setup could prepare a folder for one.
- A set of settings is left out as a whole (`skipped`). An entry without a module is `failed`, with a warning.
- When the record cannot be read, the whole folder of the programs in the start menu is protected.

### 4. The download

- `https` on every hop, at most 5 redirects, the address of each hop checked after its name is resolved, and the connection goes to the address that was checked. Loopback, private, link-local and other addresses that are not public are refused.
- **The certificate of the server.** A certificate names the address where its authority can be read, and a server can write any address there. Windows asks that address by itself when a certificate is missing, and the check of the address above never sees it. So on Windows the engine builds the chain itself: with the certificates that the server sent, the authorities that Windows has, and the flag `CERT_CHAIN_DISABLE_AIA`. Then the SSL policy of Windows checks the name of the server, and Go checks the same chain once more. Anything but a good answer ends the download. No list of revoked certificates is asked. Windows can still get a public authority from Microsoft, as in section 5.
- The price: a server that does not send all the certificates that belong to it fails, also when a browser can load the missing one. The message says so.
- No cookies, no login, no proxy login, and nothing about the computer in the request.
- At most 2 GiB. 1 GiB of the disk stays free. A stop leaves no file behind.
- The checksum is compared before anything opens the archive.
- Of the addresses of a name only the public ones are tried.
- One minute without a byte ends the download.
- The whole download may take 5 minutes, and one second more for each 64 KiB that arrived. The setup has no size, so the limit grows with the file and trusts no number of the server. 64 KiB in a second are about 0.5 Mbit/s, the slowest line on which such a download is of use, and the 5 minutes forgive a slow start. So a server that sends a byte now and then holds the computer for 5 minutes, and the largest file has about 9 hours.
- Endstate uses no proxy. When a connection fails and a proxy is set on the computer, the message says so.

### 5. The signature

Windows checks the signature of `program` alone (`WinVerifyTrust`), and the result speaks of that one file:

| Result | Meaning | Effect |
|---|---|---|
| signed | the check passes, and the certificate names one publisher | has to be the `signer` of the setup |
| not signed | the file has no signature | `signer` has to be empty |
| invalid | there is a signature, and the check fails | the app is refused |
| not checked | Windows could not check it, or nobody can read one publisher in it | the app is one to install by hand; the row says "Not checked", never "Not signed" |

- Windows also says "no signature" about a signature that it cannot read. So a program that has a table of certificates is `invalid` then, and only one without the table is not signed.
- An authority that this Windows does not know, for the certificate or for its time stamp, and each answer that this list does not name, is `not_checked`. Such a program can be a good one, so the row does not say that Windows refuses it. A certificate that expired is `not_checked` too when Windows could not check the time stamp of the program: its chain has no end, or no authority that Windows knows. With a time stamp that Windows could check, and without one, it stays `invalid`. When Windows does not know the authority of the certificate, the row also says that this Windows could not find an authority that vouches for the program. The authority can still be a known one, when a certificate between the two is missing.
- **The publisher** is the one common name (CN) in the subject of the certificate that signed, never of one above it, and no other field. It has to be the whole `signer`, letter for letter. No such name, two of them, one with a character that a screen does not show, or a certificate that Endstate cannot read is `not_checked`. So a program that Windows accepts is never called one that nobody signed.
- Three functions of `wintrust.dll` lead from the check to that certificate: `WTHelperProvDataFromStateData`, `WTHelperGetProvSignerFromChain` and `WTHelperGetProvCertFromChain`. What they give belongs to the check. So the engine copies the certificate, ends the check on every path, and reads the name in its copy. Without one of the functions the result is `not_checked`.
- **A program with several signatures:** the first one decides, which is the one in the table of certificates. The others lie inside it. When Windows accepts it, each other one has to be valid too and name the same publisher. Otherwise, and with more than eight others, the result is `not_checked`.
- The name is the text of a stranger. Each answer has it in quotation marks, and so it has the `signer` of the setup.
- **Windows asks an address only for a program that passed.** A certificate names addresses: the one of a list of revoked certificates, and the one of an authority that is missing. A stranger can write them, and the rules for the address of the download do not hold for them. So the first look uses only what this Windows knows already (`WTD_CACHE_ONLY_URL_RETRIEVAL`, without the lists). A program that Windows does not trust then, or whose publisher is not the `signer` of the setup, does not get that far.
- **A new Windows loads an authority once.** Windows has few public authorities at first, and gets another one from Microsoft only when a program needs it. The first look does not do that, so it would refuse good programs on a new computer. When it says that it does not know the authority (`CERT_E_UNTRUSTEDROOT`, `CERT_E_CHAINING`), that it cannot check the time stamp (`TRUST_E_TIME_STAMP`), or that the certificate expired (`CERT_E_EXPIRED`, because without a time stamp the time of today counts), the engine calls `CertGetCertificateChain` for the certificate that signed and for the one of the time stamp. It gives Windows the certificates that the first look found, and the flag `CERT_CHAIN_DISABLE_AIA`, so Windows asks none of the addresses in them. No flag asks for a list. Then the first look comes once more, and what it says counts.
- After that Windows asks the lists. A list that has the certificate makes the signature `invalid`. When no list answers, for example without a network, the look without the lists decides, because a silent list would refuse good programs. The result says which of the two it was. Windows itself calls a program good whose list did not answer, because its [usual policy](https://learn.microsoft.com/en-us/windows/win32/api/wintrust/nf-wintrust-wintrustsetregpolicyflags) trusts it. A look that asks no list gives no fault either. So the engine reads the status and the `RevocationInfo` of each certificate of the signer below the root (`pChainElement`). Only a result about each one counts as an answer, and a chain that does not reach a root has none. A certificate with the status of a revoked one refuses the program, whatever Windows answers.
- **A certificate that was revoked later than the time stamp** is usually no reason for Windows to refuse the program, because the signature is older. The engine follows Windows there, while no certificate has the status of a revoked one. So the result says only that the lists gave Windows no reason to refuse the program, and not that no list has the certificate.
- **What is left.** So two kinds of addresses are asked that nobody saw in the setup. One is the place where Windows gets its authorities from Microsoft, and no stranger can write it. The other is the address of a list. For the certificate that signed, it comes from a certificate of an authority that Windows trusts already. For the certificate of the time stamp, this is not proven: no test shows that Windows asks no list of a time stamp whose authority it does not trust. So it stays open whether a stranger can write such an address.
- The price: when the file does not bring the certificate of an authority between its own and the public one, Windows does not get it from the address that the file names. The app is then one to install by hand.

### 6. Unpacking

The checks of a save for names and sizes hold here too. The sizes are counted while the engine writes, not taken from the archive.

- At most 8 GiB, 50,000 entries, and 50,000 files and folders together, also the folders that only a path names. 1 GiB of the disk stays free.
- No links, no encrypted entries, no path above 259 characters, no two names that Windows takes as one. `program` is in it and is a Windows program.
- Each file gets the mark `Zone.Identifier` with `ZoneId=3`, as Explorer gives it to files out of a marked `zip`, with the address without a query. A file system without room for the mark (FAT, some network drives) refuses the install.

- The archive is read like a save, with three differences. The limits are the smaller ones above. A name that Windows would change refuses the archive (`..`, a dot or a space at the end, a device, a character that no name has, a name that is not UTF-8), while a save cleans some of them: the record needs the name that the disk has. Two spellings of one folder refuse it too, because the check after the unpacking compares the names exactly.
- The length of a path counts with the longest one of the place, the working folder and the folder below `Removed`.
- A file gets its mark while it is empty, so at no moment a whole program lies there without one.

The place is `%LOCALAPPDATA%\Programs\Endstate Apps\<name>-<first 8 digits of the checksum>`. The name comes from the display name, made safe. The setup never names a folder.

### 7. The record and its steps

`links.json` lies in the state folder. Every command that changes something holds the lock of the machine state from its first look at the record to its last write. A second `apply` waits until the first one has ended, because only one run uses the package managers at a time. Then it installs, and the record has the apps of both. A command that still finds the lock held changes nothing and says that another one is at work. The record is written with a temporary file and a rename.

One entry for each installation: its number, its step, the ID and the display name in the setup, the whole `download`, the page, the run that made it, the place, the working name, the identity of the folder, each file with its checksum, the identity and the state of the entry in the start menu (`pending`, `made`, `none`), and the answer to "Did it start?".

- A record with a field that this engine does not know is one that it cannot read, so no engine loses what a later one wrote.
- The number is the highest one plus one, and higher as long as `Removed` has a folder with that name and number.
- The working name starts with a dot. The folder of an app never does.

The order: make the folder, write its identity (`filling`), unpack with the marks, flush, write the list of files (`ready`), rename, check, write `installed`, make the entry in the start menu.

**The one way to take a folder away** serves removal, undo and an installation that was not finished. The engine opens the folder, compares its identity through this handle, and renames it through the same handle to `Endstate Apps\Removed\<name>-<number>`, without replacing anything. The drive is the same, so the move is one step, and Windows knows afterwards by the identity whether it happened. When it fails, the entry in the record stays, and the answer names the folder.

| Step | After a stop, the next command that changes apps from links |
|---|---|
| no entry yet | nothing. An empty folder with a working name can stay, and `links` without a subcommand names it |
| `filling`, or `ready` under the working name | takes the folder away. Then the entry is `not_finished` |
| `ready` at the place | makes the full check: exactly the files of the archive, each with its mark. When it passes: `installed`. Else the folder is taken away |
| `installed`, start menu `pending` | looks for the entry with the recorded identity first: is it in the start menu, then `made`. Else makes the full check again and then the entry. When the check fails: `none` |
| `removing` | the folder with that identity is at the place: `installed` again. It is below `Removed`: `removed`. Neither: `gone`, which the person can only let Endstate forget |

`plan`, `links` without a subcommand, `verify` and each dry run only read and say what is unfinished.

- The commands that change apps from links are an `apply` with at least one approval in `--links`, a live `rollback` of a run with such an app, `links add`, `links remove` and `links forget`. They do this work before anything else. `links answer` writes only the answer, under the same lock.
- **What is written can be read again.** Before each write the engine reads the new record with its own reader. When that refuses an entry, nothing is written and the app does not come. A name comes from the setup of a stranger, and one entry that cannot be read would take every app away from Endstate.
- An entry can name only the place that Endstate gives an app with this name and this checksum, directly below the folder of these apps. Windows can name the folder for the programs in another way later, and another program can change the record. Then the entry does not fit, and it blocks its own app alone: nothing looks at that folder or moves it, the row of the app is `changed`, and `links forget` takes the entry out.
- When the folder with the recorded identity is at none of the places of the table, the person moved it. Nothing is moved then, and the entry is `not_finished`.
- A stop between the move and the record: the folder is found below `Removed`, and the entry is `not_finished`.
- A removal that went as far as `removed` still has the identity of the entry in the start menu, until that entry was moved or is another one. So the next command knows that this is left to do.
- The person can have used the folder before it moved. So the message says that it can hold files of theirs, and never that they can delete it.
- After a refusal, or when the place is taken, the entry is `not_finished` as soon as nothing of it is left. When something stays, the entry stays too, and the next such command takes the folder away.
- `plan`, `verify` and `apply` give a warning for each unfinished installation when the setup has an app from a link.

The entry in the start menu is made below the folder of these apps first. Its identity is written, and then it is renamed into the start menu, without replacing anything. So an entry of the person with the same content is never taken for the one of Endstate. When the start menu is on another drive, Endstate makes none and names the folder. An entry that is `made` or `none` is never made again.

- The start menu shows the entries of the person and the ones for everybody in one list. So the name must be free in both folders and in the folders inside them. When it is not, the app gets no entry, and the answer names the other one.
- The engine looks at the drive and at the name first. When the entry still cannot get into the start menu, because the name is taken at the last moment or the computer stopped, the file stays below the folder of these apps with a working name. Endstate deletes no file there.
- The file of the entry comes from Windows itself (`IShellLinkW`), with the program and its folder and nothing else.

An archive that is refused while it is unpacked: the engine deletes the files that it has just written, each through a handle that lets nobody else write and that shows the identity and the content that the file had when it was written, and then the empty folders. What is another one now stays, and the answer names it. This is the only deletion of files. The download itself is opened so that Windows deletes it when the engine closes it or ends, so no later command has to find it.

### 8. The program check

It passes when the folder has the recorded identity, and each listed file is there and is the same. Listed files that end in `.ini`, `.cfg`, `.conf`, `.log`, `.txt` or `.md` may be changed or missing. A new file does not matter: the check says that the program files are the ones of the maker's archive, and nothing about files that came later.

### 9. The answer "Did it start?"

It decides only whether the next save has the link. The app asks after the person started the program for the first time from the result. `links answer <number> yes|no` does the same. Only "Yes" puts the link into a save, whoever wrote the setup, and only while the program check passes. Else the save has the page and the part to install by hand.

A part to install by hand that Endstate wrote for such an app has `manual.from` with the checksum of the `zip` and the `program`. When a save is brought up to date, the engine knows a row by its ID, checksum and program together, from `download` or `manual.from`. An active installation decides first. Without one, the latest installation with these three decides: the row of a removed app goes, and the row of a forgotten or a gone one keeps the page and loses the link and `manual.from`. A row that has neither, or another program, is not the one of this installation, and stays.

Two rows with one ID, one address or one checksum would make each other unusable. So an app gets no new row when the save has such a row already, and the answer says so. A row with the same checksum and program under another ID is the app itself, and needs no word.

An installation or a removal that a stop cut gives no row and changes none, because nobody knows yet how it ends.

A file for other people and a personal transfer keep the link, the page and the name. None of them has a login, and the place in `manual.verifyPath` is the same for everybody.

### 10. Removal

1. No program of the folder runs, as far as the engine can see. It asks Windows for the file of each running program, and compares the folders above that file by their identity, so another spelling of the path does not matter. When Windows does not name the file of a program with a name from the folder, the engine says so and goes on only with `--confirm`. The list has gaps, and a program can start a moment later. Then it runs on without its files at the old place, and nothing is lost.
2. The step becomes `removing`, and the folder is taken away as in section 7. A trial on Windows showed that the rename is refused while a file is open without sharing, and that it works while a program runs. Hence step 1.
3. The entry in the start menu goes into the folder below `Removed` when it has the recorded identity. This has a state of its own, so a failure is told and tried again. When the folder has a file with its name already, it gets a working name.

The person gets the place and the size, and the app offers "Open the folder". Everything is still there, also settings that the program wrote. Who wants the room back deletes the folder in Explorer. Endstate never empties `Removed`.

`links forget <number>` is for a folder that the person deleted or moved. It changes only the record, and then the app can be installed again. The row of such an app in `plan` and `verify` names this command with the number, and the one of an app with other program files names `links remove`. So `links` lists the apps with their numbers from here on, before the other parts of section 12.

The Recycle Bin was considered and measured. It has no call that promises to keep a folder: with the bin switched off, Windows deletes for good and asks nothing.

### 11. The undo

An installation writes itself into the history that `rollback` reads, with the run and the ID of the app, also when the run has no package. It does so when the files are complete and directly before the folder gets its place. So an app that was refused leaves no run to take back, and no app is at its place without a run. When the history cannot be written, the app is not installed. The choice of the run works as for packages, with `--run-id` and `--to` too. The record of the links says which installation the run made.

`rollback` takes an app away only when every file is as in the archive, also the settings files, and no new one is there. Otherwise the app stays, the answer names the folder and the command for a removal, and the run counts as taken back. When a program of the app runs, or Windows refuses the move, the app stays too, but the run stays open, because the same rollback works a moment later. The packages of the run that an undo removes go first. Those of Winget and Chocolatey stay, and the answer names them beside the app. `revert` is for settings and touches no app.

### 12. Adding a link

`links look <url>` downloads the file into a private temporary folder, computes the checksum, and gives it with the names of the programs in it. There is no earlier checksum to compare with here. With `--program` it also gives the signer of that one: this one file is unpacked there, with the mark of a file from the internet, and no list of revoked certificates is asked. Nothing stays on the disk. The folder has a name of its own with the number of the process, so the next command that unpacks deletes what a stopped look left.

`links add <url> --id --name --sha256 --program --signer --page` installs. Each value is required, `--signer ""` or `--signer=` stands for "Not signed", because a Windows terminal can lose an empty text. The version is `unknown`. The call downloads again and makes every check of `apply` against these values. An ID of an active installation is refused. After a removal, the ID is free, and the new installation gets a new number.

The record takes the address as the person gave it, so it has to be one that a setup can carry. The addresses after a redirect are neither saved nor shown, except the host.

### 13. The screen

It is one screen in the setup, with the setup's own button. For each app: the tick, the name, the host in bold with the whole address below it, the page, the program, the version, and what the setup says about the publisher: "The setup says: signed by X" or "The setup says: not signed". Only after the download the result says what Windows found. On a page of GitHub or GitLab the owner and the project stand out too, because the host says nothing about them. The screen says that nobody checked these programs, and that an app that a package manager has is better taken from there.

Adding has five steps: paste the address, give the page of the app, choose the program, see what was found and confirm, start it once. Three things can come out: the app can travel in a save; it runs here, and the save has only the page, because it did not start or nobody answered; or the address cannot be used (not a `zip`, a private address, a login), and the person can note the app with its page as one to install by hand.

When a person removes Endstate, the notice lists these apps with their folders.

### 14. What a run on Windows has to show

The tests with `//go:build windows` and the shared ones, which use the real disk there, show the first part on a hosted Windows:

1. Each step of an installation, with a stop after it, and the next command: the disk and the record agree (section 7).
2. The mark on each file, read back, and none on the entry in the start menu.
3. A file that another program holds stays and is named. The rest is gone.
4. A file or an empty folder at the place refuses the rename, and stays as it is.
5. The folder is renamed through the handle that showed its identity, and keeps this identity.
6. The entry leads to the program and to its folder, as `IShellLinkW` reads it.
7. The results of the signature: a program without one, a signed program with the name of its publisher, the same with one changed byte, and one with a table of certificates that nobody can read. A program with two signatures of one publisher, of two publishers, and with a second one that is not valid. A Windows without one of the three functions.
8. No other program can open the download, and it is gone after the engine was killed in the middle of it.
9. A second `apply` waits for the first one, and the record has the apps of both.
10. A revoked certificate refuses the app, and a list that does not answer refuses none (section 5).
11. The first look at a signature asks no address and still gives the publisher. A program of another publisher and one that Windows does not trust ask none at all, also not in the step that loads an authority, and the right publisher asks the list. A program is accepted when its authority comes with that step: the first look alone does not know it, and the program is signed after the step. An authority of the test shows it.
12. Each step of a removal, with a stop after it. A program that runs, and a file that a program holds, keep the whole app at its place.
13. An `apply` and its `rollback`: the folder and the entry are gone from their places, and all files are below `Removed`.

`docs/testing/links-on-windows.md` says how to start this run by hand.

Open:

- Whether a new Windows gets a real public authority from Microsoft in the step of section 5, also without the rights of an administrator.
- The signature of the publisher does not cover the time stamp, so another time stamp can stand in its place. The look with the lists may then ask an address that the certificate of this time stamp names. No run shows whether Windows does. It would be one request, and its answer does not change who the publisher is.

A hosted Windows cannot show: SmartScreen and Smart App Control (7.2a), a drive without marks when there is none, a start menu on another drive, and a stop of the power.

## Risks

- **Windows stays quiet about a program that it would stop by hand.** The comparison with one and the same file in both ways has to pass before a release of the desktop app that offers these apps, also with Smart App Control on. `features.links` alone offers nothing to a person.
- **A maker replaces the file at the same address.** The checksum does not fit, and the row says so with the page.
- **A correct checksum shows only that it is the file that the author of the setup had.** The screen says that nobody checked it.
- **A program out of a marked `zip` does not start,** because it loads a library in a way that Windows refuses. The person starts it once, and only "Yes" puts the link into the next save.
- **An update that only adds files is not seen.** The program check looks at the files of the maker's archive. The link in a save then still gives the version that the person approved.
- **`Removed` takes room on the drive.** The answer says how much, and `links` lists what lies there.
