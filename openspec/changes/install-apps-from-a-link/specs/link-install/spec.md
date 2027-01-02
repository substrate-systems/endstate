## ADDED Requirements

### Requirement: The download goes only to public addresses

The engine SHALL use `https` on every hop, SHALL follow at most 5 redirects, and SHALL connect only to a public address that it checked for this connection. It SHALL send no cookie, no login and nothing that names the computer or the person. It SHALL stop at 2 GiB and before less than 1 GiB of the disk is free, and SHALL leave no part of a file behind.

#### Scenario: A redirect into the home network

- **WHEN** a server sends the download to an address of the home network
- **THEN** the app fails with a reason, nothing is asked there, and the other apps go on

### Requirement: No address in the certificate of a server is asked

On Windows the engine SHALL check the certificate of the server only with the certificates that the server sent and the authorities of Windows, and nobody SHALL ask an address that a certificate of the server names. A certificate that is for another name, has expired, or leads to no authority that Windows trusts SHALL end the download with a sentence of its own.

#### Scenario: A certificate that names an address

- **WHEN** a server sends its certificate without the one of its authority, and names an address where that one can be read
- **THEN** the download ends, the address is not asked, and the message says that the server does not send all the certificates

### Requirement: The file is the one that the person approved

The engine SHALL compare the checksum before it opens the archive. A difference SHALL end this app with a reason of its own and the page that the setup names. The other apps SHALL go on.

#### Scenario: The maker replaced the file

- **WHEN** the file at the address has another checksum
- **THEN** nothing is unpacked, the download is gone, and the row says that it is another file than the setup names

### Requirement: A text of a stranger is told apart from the words of Endstate

Each message SHALL have the ID, the name, the address, the page, the program, the version and the publisher of an app from a link in quotation marks, and each path that holds one of them. No message SHALL call the page of a setup the page of the maker.

#### Scenario: A name that says something

- **WHEN** the program of an app has a name that reads like a sentence of Endstate
- **THEN** each message has the whole name in quotation marks

### Requirement: The signature of the program is the one of the setup

Windows SHALL check the signature of `program`. A valid signature SHALL be the one of the `signer` of the setup. An invalid signature SHALL refuse the app. A program without a signature SHALL be refused when the setup names a `signer`. A program that Windows could not check SHALL be refused always, and SHALL never be called one without a signature. The result SHALL say that it speaks of this one file.

#### Scenario: Another publisher

- **WHEN** the setup names Example Works, and the program is signed by somebody else
- **THEN** nothing is installed, and the row names both

#### Scenario: A signature that does not fit the file

- **WHEN** the program has a signature and Windows refuses it
- **THEN** nothing is installed, also when the setup names no publisher

### Requirement: A new Windows refuses no good program

When the first check says that Windows does not know the authority of the certificate or of its time stamp, the engine SHALL let Windows load that authority once, and SHALL repeat the check. The loading SHALL ask no address that the program names. When Windows does not know the authority after that, the program SHALL count as one that Windows could not check.

#### Scenario: An authority that is not loaded yet

- **WHEN** a good program comes from a public authority that this Windows has not loaded yet
- **THEN** Windows loads it, and the app installs

#### Scenario: An authority that Windows does not know

- **WHEN** Windows still does not know the authority of a program after that
- **THEN** nothing is installed, and the row says "Not checked" and that this Windows could not find an authority that vouches for the program

### Requirement: An expired certificate refuses the app

When Windows says that the certificate of a program has expired, the engine SHALL refuse the app, except when Windows could not check the time stamp of the program. Then the program SHALL count as one that Windows could not check.

#### Scenario: Windows could check the time stamp

- **WHEN** Windows says that the certificate has expired, and it could check the time stamp
- **THEN** the app is refused as one with a signature that Windows refuses

#### Scenario: Windows could not check the time stamp

- **WHEN** Windows says that the certificate has expired, and it does not know the authority of the time stamp
- **THEN** nothing is installed, and the row says "Not checked"

### Requirement: A revoked certificate refuses the app

Windows SHALL first check the signature with only what it knows already, and SHALL ask no address for that. Only when it trusts the program and the publisher is the `signer` of the setup SHALL it ask the lists of revoked certificates. A list that has the certificate SHALL refuse the app, except when Windows accepts the signature because its time stamp is older than the revocation, and gives no certificate the status of a revoked one.

#### Scenario: A program of a stranger that names addresses

- **WHEN** the certificate of a program names addresses, and Windows does not trust it or its publisher is not the one of the setup
- **THEN** the app is refused, and Windows asked none of these addresses

#### Scenario: The certificate was revoked

- **WHEN** a list has the certificate that signed the program
- **THEN** the app is refused as one with a signature that Windows refuses

#### Scenario: The certificate was revoked after the program was signed

- **WHEN** a list has the certificate, Windows accepts the signature because its time stamp is older than the revocation, and no certificate has the status of a revoked one
- **THEN** the app installs, and the result says only that the lists gave Windows no reason to refuse the program

### Requirement: The status of a revoked certificate counts more than the answer of Windows

A certificate with the status of a revoked one SHALL refuse the app, whatever Windows answers about the signature.

#### Scenario: One list has the certificate, and another one is silent

- **WHEN** a certificate has the status of a revoked one, and Windows answers that a list could not be reached
- **THEN** the app is refused as one with a signature that Windows refuses

### Requirement: The result says whether the lists answered

When Windows has no answer about one of the certificates of the signer below the root, the check without the lists SHALL decide. The result SHALL say which of the two checks it was.

#### Scenario: No list answers

- **WHEN** the lists cannot be reached, and the signature is good without them
- **THEN** the app installs, and the result says that the list did not answer

### Requirement: The publisher is one name in the certificate that signed

The engine SHALL compare the whole common name in the subject of the certificate that signed, and no part of it. When a program has several signatures, each SHALL be valid and name the same publisher. When the engine cannot read one such name, the program SHALL count as one that Windows could not check. Each answer SHALL give the name in quotation marks.

#### Scenario: A signature without a name that can be read

- **WHEN** Windows accepts the signature, and the certificate names no publisher, or two
- **THEN** nothing is installed, and the row says "Not checked"

#### Scenario: Two signatures that differ

- **WHEN** the program has two valid signatures of two publishers, and the setup names the first one
- **THEN** nothing is installed, and the row says "Not checked"

### Requirement: Unpacking stays inside one new folder

The engine SHALL choose the folder below the local programs of the person. It SHALL unpack into a new folder beside it and rename that at the end, and SHALL replace nothing.

#### Scenario: The place is taken at the last moment

- **WHEN** a folder appears at the place while the engine unpacks
- **THEN** nothing in it changes, and the app fails with that reason

### Requirement: A bad archive is refused as a whole

The engine SHALL refuse the whole archive for a name that leaves the folder, a link, an encrypted entry, two names that Windows takes as one, a path above 259 characters, a missing `program`, more than 50,000 entries or 50,000 files and folders, or more than 8 GiB, counted while it writes. A refused archive SHALL leave nothing at the place.

#### Scenario: One bad name

- **WHEN** one entry of an archive has a name that leads out of the folder
- **THEN** nothing of the archive is on the disk afterwards, and the row says why

#### Scenario: An archive that says less than it holds

- **WHEN** the entries hold more bytes than their headers say, and pass the limit together
- **THEN** the engine stops at the limit, and nothing stays on the disk

### Requirement: A file that is not the engine's own stays

When the engine takes away what it has unpacked, a file that somebody changed in the meantime, or that Windows does not let go, SHALL stay, and the answer SHALL name it. This holds for each refusal in this specification.

#### Scenario: Another program holds a file

- **WHEN** another program holds a file of a refused archive
- **THEN** the answer names that file, and the rest is gone

### Requirement: Windows treats each file as a download

The engine SHALL give each unpacked file the mark that Windows gives a file from the internet. When the file system cannot hold the mark, the engine SHALL install nothing. The engine SHALL start no program out of the archive, SHALL ask for no administrator rights, and SHALL change neither PATH, nor file types, nor what starts with Windows.

#### Scenario: A drive without marks

- **WHEN** the folder of local programs is on a file system without marks
- **THEN** the app fails with that reason, and nothing stays on the disk

### Requirement: One entry in the start menu

The engine SHALL make one entry in the start menu of the person that starts `program`. It SHALL write the identity of the new entry into the record before the entry gets its name in the start menu, and the outcome after it. When another entry with that name exists for the person or for everybody, also inside a folder or with the same content, the engine SHALL leave it as it is, SHALL make none, and SHALL say so. After the outcome is written, the engine SHALL NOT make the entry again.

#### Scenario: The name is taken

- **WHEN** the start menu of the person, or the one for everybody, has an entry with the name of the app
- **THEN** the app is installed, the old entry is unchanged, and the result names the folder

#### Scenario: A stop before the entry is noted as made

- **WHEN** the computer stops directly after the entry was made
- **THEN** the next command that changes apps from links finds the entry as its own and makes no second one, also when the app wrote its settings in the meantime

#### Scenario: The person deleted the entry

- **WHEN** a person deletes the entry of an installed app
- **THEN** no later command makes it again

### Requirement: A folder belongs to Endstate only by its identity

The engine SHALL write the identity of the new folder into the record while the folder is empty, and only then unpack into it. A folder without that identity SHALL stay, whatever its name is, and the answer SHALL name it.

#### Scenario: A folder with a working name

- **WHEN** the computer stops before the identity is written
- **THEN** no later command moves or deletes that folder, and `links` names it

### Requirement: An installation that stopped is finished only when nothing changed

After a stop, the next command that changes apps from links SHALL finish an installation only when the folder at the place has that identity, holds exactly the files of the archive, and each has its mark. Otherwise it SHALL move the folder with that identity to the place for removed apps, make no entry in the start menu, and say so. When the move fails, the record SHALL keep the installation as unfinished.

#### Scenario: A stop while files are written

- **WHEN** the computer stops during the unpacking
- **THEN** there is no folder at the place, and the next such command moves the unfinished one aside, with a file that the person put there

#### Scenario: A file changed after the stop

- **WHEN** the computer stops directly after the folder got its name, and a library in it is replaced
- **THEN** the next such command finishes no installation and makes no entry in the start menu

#### Scenario: The person unpacked it again

- **WHEN** the computer stops directly after the folder got its name, and the person moves that folder away and unpacks the same archive at the place
- **THEN** the next command records no installation, and a removal never touches the folder of the person

#### Scenario: Only looking

- **WHEN** an installation is unfinished and the person opens a setup or lists the apps
- **THEN** nothing on the disk changes, and the answer names what is unfinished

### Requirement: What the record has can be read again

Before each write the engine SHALL read the new record with the reader of the record. An app whose entry that reader refuses SHALL NOT be installed, and the old record SHALL stay. An entry with another place than the one that the engine gives this app SHALL block this app alone. The engine SHALL NOT look at the folder that such an entry names, and SHALL NOT move it. `links forget` SHALL take the entry out.

#### Scenario: A name that needs a change to be the one of a folder

- **WHEN** a setup names an app with a long name that starts like a device of Windows, has only dots, or has characters that turn the text around
- **THEN** the app can be installed and removed, and so can every other one after it

#### Scenario: The place does not fit any more

- **WHEN** Windows names the folder for the programs in another way than at the installation
- **THEN** the row of that app says so and names `links forget`, nothing moves, and another app can be installed and removed

#### Scenario: Another version of an app whose place does not fit

- **WHEN** a setup has another file of an app whose entry has a place that does not fit
- **THEN** the row names `links forget` with the number, and not `links remove`

#### Scenario: A removed app whose place does not fit

- **WHEN** the person lists the apps, and a removed one has a place that does not fit
- **THEN** the answer names the folder to which its files went, and its entry in the start menu when that is still there

### Requirement: No setting of a setup changes a checked app

A restore SHALL leave out each target that overlaps with the folder of the apps from links, with an entry in the start menu made for one of them, or with their record. A target overlaps when it is the same, lies in it or holds it. The engine SHALL compare what the places are and not how they are written, also for a target that is not there yet. A target whose place the system does not tell SHALL count as one that overlaps. The answer SHALL name it with a reason of its own.

#### Scenario: Another spelling of the folder

- **WHEN** a setup names the folder of an app by a device path, by a share of the same computer, by a short name or in another letter case
- **THEN** that restore is left out as with the usual path

#### Scenario: A way back through WSL

- **WHEN** a setup names the folder of an app by the drive in a Linux of WSL, such as `\\wsl.localhost\Ubuntu\mnt\c`
- **THEN** that restore is left out, and a restore into `/home` of that Linux is not

#### Scenario: A target above the drives of WSL

- **WHEN** a setup deletes files by a pattern below `\\wsl.localhost\Ubuntu\mnt` or below the root of that Linux
- **THEN** that entry is left out with `linked_app_protected`, also in a dry run

#### Scenario: A target above the folder

- **WHEN** a setup restores a folder onto the one that holds the folder of these apps
- **THEN** that restore is left out, and the answer says why

#### Scenario: A setup that brings a library

- **WHEN** a setup has an approved app from a link and a settings folder whose target is the folder of that app
- **THEN** the app installs, the settings are left out, and the answer says why

### Requirement: One command at a time changes the record

Each command that changes the record SHALL hold the lock of the machine state from its first look at the record to its last write. A second installation SHALL wait until the first one has ended, and then install. A command that still finds the lock held SHALL change nothing and SHALL say so. An unreadable record SHALL stop every install and removal of an app from a link, and SHALL never lead to a deletion.

#### Scenario: Two apps at once

- **WHEN** a second command wants to install an app from a link while another one works
- **THEN** the second one waits until the other one has ended, and then installs, and the record has both apps

### Requirement: Adding a link asks for everything that a setup would say

`links look` SHALL give the checksum, the programs of the archive and, for a named program, its signer, and SHALL leave nothing on the disk. `links add` SHALL install only with an ID, a name, the checksum, the program, the signer and the page, and SHALL make every check of `apply` against them. The record SHALL take the address that the person gave, and never one after a redirect. An ID SHALL be refused only when an active installation has it.

#### Scenario: The file changed between the two calls

- **WHEN** the address gives another file at `links add` than at `links look`
- **THEN** nothing is installed, and the answer says that it is another file

#### Scenario: A redirect with a private query

- **WHEN** a server redirects to an address with a temporary key
- **THEN** neither the record, nor a save, nor the answer has that address
