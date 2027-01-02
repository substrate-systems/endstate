# Real programs from links, on two fresh Windows

`scripts/smoke/links-real.ps1` goes the whole way of a person with programs that other people made: look at a link, add the app, start it, answer, save, and set the save up on a second computer. [`links-on-windows`](links-on-windows.md) shows the single steps with files of its own; this trial shows whether they hold for real archives, servers and signatures. It starts programs of strangers, so it refuses every computer that is not a runner of GitHub.

## Start it

The jobs start only by hand, and no pull request waits for them:

```bash
gh workflow run cross-os-transfer.yml --ref <branch> -f run=links-real
```

A server of a maker that does not answer fails the trial. Each address in the script has one version, and the script has the checksum of its file. So another file under the same address is never started.

## The programs

The trial needs apps that no package manager has, because this way is for them.

| Program | What it adds | Package |
|---|---|---|
| X360 Controller Emulator | Signed. One program, no folder at the top, a redirect to another server | none |
| Stability Matrix | Signed through the signing service of Microsoft. One very large program, a redirect | none |
| DDNet | Not signed. A folder at the top, nine programs, no redirect | none |
| Goxel | Not signed. One small program, a redirect | none |
| NetRadiant Custom | Not signed. Hundreds of files and six programs without a folder at the top, a redirect | none |
| Daggerfall Unity | Not signed, beside a signed program of another maker. A redirect | none |
| Porymap | Not signed. One program and a text file, no folder at the top, a redirect | none |
| Meshroom | Not signed. The large one: more than 10,000 files, many programs, long paths | Chocolatey |

How "none" was checked on 2 January 2027: the index of Winget (`source.msix`), for the name in an ID or a display name, and the search of the Chocolatey community repository. The trial asks both again with `winget search` and `choco search`, and its table shows what they say on that day. A package that comes later is no fault of the trial; then choose another program.

## What it does

On the first computer, for each program:

1. `links look`, and again with `--program`. The checksum and the publisher have to be the ones in the script.
2. `links add` with what the look said.
3. A start from the entry in the start menu. After some seconds a process out of the folder has to be there. The table has the title of its window, and the words of it when it is a plain message.
4. `links remove` while the program runs. It has to be refused with `app_running`.
5. `links remove` while another program holds a file of the folder. It has to be refused with `link_not_moved`.
6. `links answer`: yes for a program that was there, no for one that was not.

A program that ends at its start is no fault of Endstate. A runner has no graphics card, and some programs end without one. Such a program shows the answer no: its page goes into the save, and its link does not. At least six programs have to start, on both computers, so a fault that stops every start still fails the trial.

For a program that ended, the trial also looks for the cause. It starts the program directly and writes down the exit code, its last words and the entry in the event log of Windows. Then it starts it once more with Mesa beside it, a driver that draws without a graphics card. A program that runs then ended for lack of graphics.

Then `capture` makes the save that goes to the second computer. For one program that started, the answer becomes no, and a save of the whole computer has to have its page and not its link. At the end `links remove` takes each app away.

On the second computer: `plan` has to offer each link, and a `rebuild` without `--links` has to bring none. Then a `rebuild` with the approvals, a start of each program, and `rollback`. The undo takes an app away when its folder is as it came. An app that wrote into its own folder has to stay, with the command that removes it, and the trial runs this command.

**The mark of a download.** One signed and two unsigned programs also go the way through Explorer: the file gets the mark that a browser gives a download, and the shell of Windows unpacks it. Both folders must have the same files, and each file that Explorer marks must have the same zone in the folder of Endstate, before the first start.

The run publishes only the save, with names, pages and addresses. Nothing out of an archive leaves the runner, and no program gets a login.

## What it cannot show

- SmartScreen and Smart App Control. A hosted Windows does not ask as the Windows of a person does. The script says yes to a question of Windows about a file from the internet, when one comes.
- A download by a real browser. The script writes the mark itself.
- That a program is of use. The trial sees a process and a window; the window can be a message about the missing graphics card.
- A person without the rights of an administrator, and a computer that already has settings of these programs.

## What the trial of 2 January 2027 showed

Eight programs, on two fresh Windows of GitHub. Every point held. Both package managers said "none" for all but Meshroom.

| Program | First computer | Second computer | Undo of the run |
|---|---|---|---|
| X360 Controller Emulator | started | installed from the save, started | kept, because it wrote into its folder |
| Stability Matrix | started | installed from the save, started | removed |
| DDNet | started, after a question of Windows | installed from the save, started | removed |
| NetRadiant Custom | started | installed from the save, started | kept, because it wrote into its folder |
| Daggerfall Unity | started | installed from the save, started | removed |
| Porymap | started | installed from the save, started | removed |
| Goxel | ended at its start | its page only, no link | - |
| Meshroom | ended at its start, after a question of Windows | its page only, no link | - |

- "Started" means a process out of the folder with a window. The titles were the ones of the programs; NetRadiant Custom first shows its settings.
- `links remove` took away the two apps that the undo kept. Nothing was left at the places of the apps.
- Each of the eight was refused a removal while another program held a file of it (`link_not_moved`). Each of the six that started was refused one while it ran (`app_running`).
- X360 Controller Emulator, DDNet and Porymap had the same files as the folder of Explorer. Explorer marked every file, and so did Endstate.
- The question of Windows was "The publisher could not be verified". The script said yes to it.

**Goxel ended for lack of graphics.** It ended with exit code `0xC0000005`, and the event log of Windows names a fault in `goxel.exe` itself. With Mesa beside it, it ran and showed its window.

**Meshroom most likely ended for the same reason, and this is not proven.** Its last words were "Failed to initialize graphics backend for OpenGL", and the event log names a fault in `Qt6Core.dll`. The exit code was `0xFFFFFFFF`. With Mesa beside it, it ended with the same words. The trial did not check whether Meshroom loaded Mesa at all.
