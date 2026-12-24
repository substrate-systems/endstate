# The first start of a JetBrains IDE with a folder that is already there

A JetBrains IDE makes its settings folder at its first start. `scripts/smoke/jetbrains-first-start.ps1` shows what a real IDE does when the folder is there before that start. It removes the JetBrains folders of the account, so it refuses every computer that is not a runner of GitHub.

## Start it

The job starts only by hand, and no pull request waits for it:

```bash
gh workflow run cross-os-transfer.yml --ref <branch> -f run=jetbrains-first-start
```

It downloads the open-source PyCharm that JetBrains publishes on GitHub and compares the checksum. That build has the Apache licence and needs no account. Nothing is installed: the job unpacks the file and starts it from there. The page of the run has the results in a table. The artifact has a picture and the log of each start, and the list of files that each start left.

## What it compares

| Case | Before the first start |
|---|---|
| `folder-with-marker` | The folder has an invented keymap, a code style, a size of the editor font, and the marker `migrate.config` with the text `merge-configs`. |
| `folder-alone` | The same folder without the marker. |
| `no-folder` | Nothing. |
| `marker-and-another` | The first case, and also a settings folder of WebStorm. |
| `older-in-use` | Only a folder of 2025.2, with the invented settings. It was used 7 days ago. |
| `older-unused` | The same folder, used 200 days ago. |

Each case has two starts. After the first one, the script closes the windows as a click on the cross does. The second one opens a text file, and the script presses a key that only the invented keymap has. The key ends the IDE, so an end shows that the IDE uses the keymap. The picture shows the size of the font. `no-folder` is the control: there the same key must do nothing.

The job fails when the marker stays, a value of the files is lost, the first steps do not happen, the IDE offers an import in `folder-with-marker`, the key does nothing, or a control does not hold. The artifact also has the setting files as each start left them.

The last three cases only report. In `marker-and-another`, the line "Offered an import from another program" says whether the IDE asks when a restore brought the settings of two IDEs. In the two older cases, the lines with the lost files say whether the IDE took the settings over.

## The agreement at the first start

An IDE of JetBrains shows its agreement before it does anything else, and an automatic start would wait there. The script sets the two options that JetBrains [names for tests on GitHub](https://github.com/JetBrains/intellij-ui-test-robot/blob/master/ui-test-example/README.md). They skip the agreement and the question about statistics, and they are the same in each case.

## What it cannot show

- The commercial builds have more pages in their first window, with a theme and a keymap to choose. The open-source build has no such pages, so this test does not show whether they change the settings of a save.
- Only one IDE and one version are tried.
- The test puts the files there itself. It does not run a restore of Endstate.
