# Updates and the daily run on a real Windows

The ordinary tests play Windows, Winget and Chocolatey. The tests in `go-engine/internal/windowsproof` use the real ones. They install apps, add tasks to the Task Scheduler and add an account. So they need the build tag `windowsproof`, and they refuse every computer that is not a runner of GitHub.

## Start them

The job starts only by hand, and no pull request waits for it:

```bash
gh workflow run cross-os-transfer.yml --ref <branch> -f run=windows-updates
```

It is a job of `cross-os-transfer.yml` because GitHub [starts a workflow by hand](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow) only when the default branch has its file. The page of the run has one line for each result. A line that begins with "NOT proven" says what this runner could not show.

## What they prove

| Test | What it shows |
|---|---|
| `TestWhatWingetSaysAtTheFirstCallForTheStore` | Only reports: the text and the exit code of the first call for the Store, with the agreements when nobody has accepted them, and whether Winget finds an app of the Store that it did not install. The log has each text. |
| `TestHowOftenABusyWingetFindsNoApp` | Only reports: how often Winget says `0x8A150014` for an installed app and for the list of all apps, with eight lists at once, with one call after the other, and beside an update of the sources. The log has each exit code and text. |
| `TestATaskOfSomebodyElseStays` | On, off, enable, disable and status leave a task that Endstate did not make as it is, byte for byte. |
| `TestTheOwnTaskIsKnownAgain`, `TestTheTaskOfAnOlderVersionIsKnownAgain` | Endstate knows its task again, also one made with `/Create /TR`, and removes it when nobody wants it. The same check again makes no new task. |
| `TestWindowsGivesTheConditionsBackWordForWord` | `schtasks /Query /XML` has the three conditions for battery and a missed start word for word as Endstate wrote them. Otherwise each start of the app would make a new task, and the page of the run says what Windows shows. |
| `TestEachFormOfAnOlderTaskIsRemoved` | Each form of `/Create /TR` that a release wrote is recognised and removed, also with a drive, no root, a relative root or a folder that is gone. |
| `TestWindowsStartsTheDailyRun` | Windows starts the task, one second process does the work, and `last-run.json` has the result. |
| `TestTheDailyRunHidesItsWindow` | A run that got a window of its own goes on without it. |
| `TestLettersOfOtherLanguagesInThePath` | With names in Latin, Greek, Cyrillic and Japanese letters and the code pages 437, 850, 1252 and 65001, the paths in the task stay right, and on, off, enable, disable and status work. The page of the run has the letters that `schtasks /Query /XML` writes for each name. |
| `TestTheListOfSavesIsReplacedWhileSomebodyReadsIt` | `index.json` and `switches.json` are replaced while another program reads them. |
| `TestTwoLocalLooksAgree` | Two looks without Winget give the same answer and start no program. |
| `TestTwoReadingsWithWingetAgree` | A save and two more readings with Winget of an unchanged computer name the same apps, sources and versions. When they differ, an update run or an automatic save writes false versions into the save. The page of the run says how many apps were compared, and how many had no certain answer. |
| `TestTheExitCodesOfChocolatey` | 1602 and 1223 count as a closed installer, 3010 as updated with a restart. `installer-running.json` is replaced while another program reads it. |
| `TestTheListOfProcesses` | Start time, parent and path of a process are those of Windows. |
| `TestTheTaskOfAnotherAccountStays` | The daily run of another account stays as it is, with the reason `OTHER_ACCOUNT`, when Windows gives the account by its name and by its ID. |
| `TestOneRealUpdate` | A pin holds an app, and the log has what Winget answers to each call with the pin and without it. One app of Winget and one of Chocolatey go from an old version to the offered one. The offer, the result, the scan and the save name the versions that the two programs themselves say. |
| `TestWingetSetsChocolateyUp` | The test puts the Chocolatey of the runner aside. A look and a run without a yes then change nothing and say what waits, and a Chocolatey that does not answer stays as it is. After a yes, Winget sets Chocolatey up and the same run installs an app with it, although `PATH` does not have the new folder yet. An undo removes the app and leaves Chocolatey. |

## What they cannot prove

- The account of the runner is an administrator, and Windows does not ask it for permission. So nobody sees the permission window, and no test says no in it. That holds for the setup of Chocolatey too, and for how often one run asks.
- The runner has no battery, does not sleep, and nobody looks at its screen.
- Windows starts the daily run only while the person is signed in. When the runner has no such session, the test says so and starts the same task without one.
- The computer does not restart, so the restart that 3010 asks for stays open.
- The Winget of the runner does not know `--details`. So the job proves the list without it, also for two readings that agree. The newer list is tested only with invented answers.
- The runner does not restart between two readings, and nearly all of its apps come from its image.
- The second account does not use Endstate itself. The tests only show that its task stays.
- When no call of a busy Winget ends with `0x8A150014`, that proves only that these calls did not disturb it. Another program can do it in another way. How long the questions about many apps of the Store take, only a real computer shows.

## Check list for a person at a real computer

Use an everyday account, and have two apps with an update.

1. Update one app that needs permission. Windows asks once, and the window names the app or its package manager.
2. Update it again later and say no. For a Winget app, Endstate says that its installer was closed or permission was not given, and for a Chocolatey package that Windows did not get your yes. The app still opens.
3. Update several apps together. Windows usually asks once for each app that needs permission. An installer can ask again, so there is no upper limit. Write down when one asks more than once, and when the window names something that you do not know.
4. Leave one of these apps open while it is updated. You lose no work, and Endstate says what happened.
5. Turn on "Save what changed", then restart the computer and sign in. The switch is still on.
6. On a laptop without its cable, wait for the time of the daily run. Afterwards Endstate shows a new last look.
7. Watch the screen at that time. No black window stays open. Write down whether one flashes.
8. Shut the computer down over the time of the daily run. After you sign in, the look happens by itself.
9. When Endstate asks for a restart after an update, restart. The hint is gone afterwards.
10. Turn "Save what changed" off. The next day there is no new look.
11. On a computer without Chocolatey, set up three apps that come from it. Windows asks once for Chocolatey and once for the three apps. Do it again on another such computer and say no to the first question: Endstate names the apps that are left out, and Windows asks no second time.
