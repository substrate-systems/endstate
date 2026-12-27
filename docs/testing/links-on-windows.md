# Apps from a link on a real Windows

Endstate installs an app from a link with the means of Windows: the mark of a file from the internet, the start menu, the rename of an open folder, and the check of a signature. On Linux and macOS the tests replace all of these. `scripts/smoke/links-on-windows.ps1` runs the tests on a real Windows. It also makes certificates, lets that Windows trust them and signs programs with them, so it refuses every computer that is not a runner of GitHub.

## Start it

The job starts only by hand, and no pull request waits for it:

```bash
gh workflow run cross-os-transfer.yml --ref <branch> -f run=links-on-windows
```

It is a job of `cross-os-transfer.yml` because GitHub [starts a workflow by hand](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow) only when the default branch has its file. No test asks a server for an app: a file of the test takes the place of the download.

## What it shows

The page of the run has a table with each point, its test and the result. The job fails when a test failed or did not run, and its last lines name each of them.

- Each step of an installation, a stop after it, and what the next command makes of it.
- The mark on each unpacked file, and none on the entry in the start menu.
- A file that another program holds, a place that is taken, and an entry with the same name: each stays as it is.
- The entry in the start menu, as Windows itself reads it.
- The download: nobody else can open it, and it is gone after the engine was killed.
- A second `apply` that waits for the first one, and a record with the apps of both.
- A removal, with a stop after each step, and the undo of a run. A program that runs or an open file in the folder keeps the whole app at its place.
- The signatures:

| Program | Result |
|---|---|
| No signature | not signed |
| One signature | signed, with the name of the publisher |
| The same with a changed byte | refused |
| A first signature from an authority that Windows does not know | not checked |
| Two signatures of one publisher | signed, with the name of the publisher |
| Two signatures of two publishers, or a second one that Windows does not trust | not checked |
| A certificate with only an organisation, or with two names | not checked |
| A Windows without one of the three functions that lead to the certificate | not checked |
| A list of revoked certificates that does not have the certificate | signed |
| A list that has it | refused |
| A list that does not answer | signed, and the answer says that nobody could ask the list |
| Another publisher than the setup says | refused, and no address of the certificate was asked |
| A certificate from an authority that Windows does not know | not checked, and no address of the certificate was asked |
| A public authority that Windows has not loaded yet | signed, with the name of the publisher |

The certificates that name an address come from authorities of the test, and a server of the test on the same computer gives the lists. Windows takes a list that it has for [every certificate of the same authority](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-R2-and-2008/ee619754(v=ws.10)), so each list has an authority of its own.

- **Who is asked, and when.** `TestTheListsOfRevokedCertificates` notes each address that Windows asks. The first look at a program asks none and still gives the publisher. Only a program that Windows trusts, with the publisher of the setup, asks its list. A program from an authority that Windows does not know also has to reach the step that loads one. At its end the log has the same programs, and Windows may ask then: these lines show which addresses the engine spares. The line about `authority-not-known` can be missing, when `signtool` does not sign a program without its authority.
- **An authority that Windows has not loaded yet.** A new Windows gets the certificate of a public authority only when a program needs it. So the script copies up to twelve signed programs of the runner, each from another pair of authorities: the one of its certificate, and the one of its time stamp. At its end it takes all of them away, with the certificates that Windows keeps from earlier. A runner has all public authorities, and its [policy `DisableRootAutoUpdate`](https://github.com/actions/runner-images/blob/main/images/windows/scripts/build/Install-RootCA.ps1) keeps Windows from loading one. A usual Windows has no such policy, so the script takes it away too. Windows has some authorities in itself, and taking those away changes nothing. So `TestAnAuthorityThatThisWindowsHasNotLoaded` first checks each program without the step of the engine. Only a program that Windows cannot check then shows something, and without one the test fails. The log has the first answer for each program, and with it whether the authority of the certificate was missing or only the one of the time stamp. When the test fails, the log also has the addresses that Windows asked, and what Windows says of the same programs when it may ask every address.

## What it cannot show

- SmartScreen and Smart App Control, and the first start of an app.
- A drive that cannot hold the mark, a start menu on another drive, and a stop of the power.
- A processor of the kind arm64. There the compiler checks the places of all fields that Windows reads or writes, and nothing runs.
- An app that its maker publishes with several signatures. The test signs its own programs, without a time stamp.
