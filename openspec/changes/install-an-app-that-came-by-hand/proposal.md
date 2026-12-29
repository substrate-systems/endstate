## Why

A person moves to a new Windows computer. Some of their apps did not come from a package manager: they installed them by hand. The save finds such an app by its uninstall entry or by its settings folder. The new computer gets the settings and not the app, also when a package manager carries it. The person then has to know that the package exists.

Settings also stay behind when somebody removes an app. So a settings folder must not bring back an app that is long gone, and it must not count as the app itself.

## What Changes

- **An uninstall entry that is the app itself installs the app.** On Windows, the app gets the package that its module names, and installs as any other app of the save. The entry has the name that the module, the package or the installer gives the app. A version, an architecture and a language code in the name do not count.
- **Every other entry gets what it gets today.** Another edition, an add-on, a driver or a tray program has a row without a package. Nothing is offered and nothing installs.
- **What a save leaves out stays out.** A person can leave out the package of an app and keep its uninstall entry or its settings in the save. That row then installs nothing and offers nothing, and it says why. An earlier choice does not change this.
- **An app comes once.** When the save has the app as another package too, its uninstall entry installs nothing and says why.
- **The save has only the settings.** Nothing installs. The row offers the package, and the person chooses it in the same way as a counterpart on another system.
- **Is the app here?** For these apps, `plan`, `apply` and `verify` ask the uninstall list and the package manager. They no longer look for a settings folder, because a restore of the same save writes there. The name in the uninstall list follows the same rule.
- The note of the module stands on the row and in the offer. For most Chocolatey packages it says that volunteers maintain the package, not the maker.
- Four modules name a Chocolatey package from now on: Keypirinha, Equalizer APO, AntiDupl and Ghidra.
- An app that a person wrote into the setup as a manual one stays manual.
- **On Linux, a save from Windows finds the app too.** An uninstall entry that is the app itself leads to the version for Linux, to a question or to the replacements, as for an app that the save has as a package. Before, such a row said only that the setup names no package. There a module needs no `platforms.windows.install`: the one Windows package that it recognises its app by names the app as well, and nothing of it installs on Linux. On a Mac the row says that Endstate knows no package of the app for macOS, and nothing installs.
- **On Linux, a program that no Windows package names gets an answer too.** A module can recognise its app only by the uninstall list, such as FreeFileSync. Its entry now leads to the Linux version, to replacements or to one sentence. For a program without a module, `catalog/app-facts.json` can say how the uninstall list shows it (`listed`: names, key, publisher), and its entry gets the same: the sentence of `leftBehind`, the outcome and the replacements. This covers drivers, parts of programs and the games of a store.
- **Another maker is another program.** Where the catalogue says who publishes a program, an entry with another publisher is not that program.
- **On Linux, settings without an app bring an offer.** When the catalogue has the app for Linux and no row of the save uses the settings, the app gets a row that the person can choose. Its settings then come in the same run. Nothing installs by itself, because the save does not say that the app was there.
- Not in this change: a save from Linux or macOS that has only the settings of an app gives no offer on another system.

## Which modules this reaches

The rule reaches each module that names one Windows package itself (`platforms.windows.install`) as the same app (class `exact`). A test holds this list with example entries, so a new module in it shows in review.

- **Names that install it**: each also with a version, an architecture or a language code. Every other entry gets what it gets today.
- **Settings alone**: a save made by a capture, with the settings and without the app. "Nothing" means that a save of this app has no settings, or that it keeps them by version or without a known folder.

| Module | Package | Names that install it | Settings alone |
|---|---|---|---|
| `antidupl` | Chocolatey `antidupl` | AntiDupl.NET, AntiDupl | offer |
| `code-blocks` | Winget `CodeBlocks.CodeBlocks` | Code::Blocks, CodeBlocks | nothing |
| `equalizer-apo` | Chocolatey `equalizerapo` | Equalizer APO | offer |
| `fences` | Winget `Stardock.Fences.5` | Fences and Stardock Fences, only version 5 | offer |
| `ffmpeg` | Winget `Gyan.FFmpeg` | FFmpeg | nothing |
| `filezilla` | Chocolatey `filezilla` | FileZilla, FileZilla Client | offer |
| `ghidra` | Chocolatey `ghidra` | Ghidra | offer |
| `gradle` | Chocolatey `gradle` | Gradle | nothing |
| `intellij-idea` | Winget `JetBrains.IntelliJIDEA` | IntelliJ IDEA | nothing |
| `keypirinha` | Chocolatey `keypirinha` | Keypirinha | offer |
| `kopia` | Winget `Kopia.KopiaUI` | KopiaUI, Kopia | nothing |
| `maven` | Chocolatey `maven` | Apache Maven, Maven | nothing |
| `mpv` | Winget `mpv-player.mpv-CI.MSVC` | mpv | offer |
| `powertoys` | Winget `Microsoft.PowerToys` | PowerToys, PowerToys (Preview), Microsoft PowerToys | nothing |
| `pycharm-professional` | Winget `JetBrains.PyCharm` | PyCharm Professional, and PyCharm with a version | nothing |
| `rustdesk` | Chocolatey `rustdesk` | RustDesk | nothing |
| `sigma-file-manager` | Winget `AlekseyHoffman.SigmaFileManager` | Sigma File Manager | offer |
| `snipaste` | Winget `liule.Snipaste` | Snipaste | offer |
| `staxrip` | Chocolatey `staxrip` | StaxRip | offer |
| `syncthing` | Winget `Syncthing.Syncthing` | Syncthing | nothing |
| `zotero` | Winget `DigitalScholar.Zotero` | Zotero | offer |

On Linux these 21 give:

| On Linux | Modules |
|---|---|
| Installs | Code::Blocks, FFmpeg, FileZilla, Gradle, IntelliJ IDEA, KopiaUI, Maven, PyCharm Professional, Syncthing, Zotero |
| Asks first | mpv, RustDesk, and Snipaste, because it is not free software |
| Offers a replacement | Equalizer APO, PowerToys |
| Nothing | AntiDupl, Fences, Ghidra, Keypirinha, Sigma File Manager, StaxRip |

On Linux the rule also reaches each module without `platforms.windows.install` that recognises its app by exactly one Winget package, or by exactly one Chocolatey package and none of Winget. Krita is one. On Windows such a module stays outside the rule, as before. For these modules:

- The entry also has to fit a name that the module lists for the uninstall list, when it lists one. So "Plex", the player, is not Plex Media Server.
- When several modules fit the entry, all of them have to name the same package. Git is such a case.
- A module of one major version comes first: "GIMP 3.0.4" is GIMP 3, and "GIMP 2.10.38" is GIMP.
- What an installer adds to the name does not count: whom the program is for, as in "Microsoft Visual Studio Code (User)", and the word before the version, as in "PuTTY release 0.81".
- The whole ID of the package is a name too, so "Microsoft Visual Studio Code" is `Microsoft.VisualStudioCode`. What the save leaves out stays out under each of these names.
- An app that no module is for, and that `catalog/app-facts.json` names with a Winget package, is found by that name, also with a version such as 8.0.5. A whole number counts, because "Focusrite Control 2" is not Focusrite Control. Epic Games Launcher is one, and its row then offers the replacement.

On Windows, modules with a definition for each system (`moduleSchemaVersion` 3) are outside the rule. GIMP 3 is one: installed by hand, it gets there what it gets today.

On Windows, modules that name a package only to recognise an app are also outside the rule. Macrium Reflect is outside it everywhere: its package is an old free edition, and its module says so with class `lossy`.

## Impact

- `plan`, `apply`, `verify` and `plan --target windows` give an app the same package. The setup of Chocolatey asks for approval as before.
- On Linux, an uninstall entry of the app itself installs the version for Linux when the catalogue calls it the same app and it needs no approval. Otherwise the person answers a question or picks a replacement. Where the catalogue has neither, nothing comes, and the row says so.
- An offer that nobody answers leaves `apply` partial, as every app that waits for a choice does. The person can choose the app or leave it out. A row without a package leaves `apply` partial as before.
- To find the module of an uninstall entry, the name counts without its version, architecture and language code. This holds for each module, not only for those of the table, and also when `capture --exclude` or `--only` looks for the settings of an app.
- A save keeps its form.

## Limits

- **Several packages**: a module that recognises its app by several Windows packages names none of them alone. An uninstall entry of that app then needs a name that the module lists.
- **Names that Endstate does not match**: a name with more in it than the app finds nothing on Linux, because it can be an add-on or another edition. So does an entry that a module only recognises by the start of its name, such as "KeePass Password Safe 2.57": an older edition can have the same name. The same holds for Python 3.14, Temurin 8 JRE, PyCharm Community, Gpg4win, the command line of YubiKey Manager, AWS CLI and Moonlight.
- **The same name from another maker**: the rule compares the publisher only where the catalogue names one, which it does for programs that no package names. Otherwise a program with exactly the name of another one finds the wrong app.
- **A program that nobody described**: a program without a package, a module and an entry in the facts still has the row of an unknown app.
- **Older saves**: a save from before Endstate kept apps of the uninstall list has only settings of such apps. It gives offers, not installations.
- **New modules**: AntiDupl and Ghidra have no trace in a save that an earlier release made, because no module knew them.
- **Apps without an installer**: AntiDupl and Ghidra usually have no uninstall entry. They mostly come as offers. A folder without a file that fits their settings gives no offer. Gradle usually has no uninstall entry either, and a new save has no settings of it, so nothing offers it. A save from an earlier version can still have Gradle settings and give an offer.
- **No record of program files**: a save does not say whether it found a program file or a settings folder. Without an uninstall entry, both give an offer.
- **Older versions**: the package brings the newest released version, also for an entry of an older version, as for every app of a save.
- **`capture --pin`**: it holds the version of a package. An app that the save has only by its uninstall entry has no package there, so its newest version comes.
- **A package that is gone**: a save can have the Winget package of RustDesk, which Winget no longer has, and an uninstall entry of it. The package fails, and the entry installs nothing, because Endstate cannot know this before the run. A save from before version 2.24.0 has no name in the row of the package. There the entry does install RustDesk, from Chocolatey.
- **A left-out Chocolatey variant**: when a save leaves out `mpv.install`, an uninstall entry of mpv still brings mpv from Winget.
- **A file that includes a save**: `leftOut` of the included save does not count in it. When such a file has `captureOS` `windows` itself, it installs a left-out app that still has its uninstall entry.
- **A package of another system**: a save can have the Linux package of an app and leave out its Windows package. On Windows that row still installs the app, as before this change.
- **Names of installers**: only FileZilla and PowerToys have a pattern for the name that their installer writes. An installer of another module that writes an unknown name brings nothing.
- **An add-on beside settings**: most modules take an entry that begins with the name of their app as their own, as before. When a save has the settings of the app and only such an entry, the settings belong to that entry and give no offer.
- **A copy without an uninstall entry**: a program that somebody only unpacked here, such as Ghidra, is not seen. The offer would install a second copy.
- **The desktop app**: a person can allow Chocolatey there, and an offer of the same app has the right title, from the app release that takes this engine. An earlier app release has an earlier engine, without this change.
- **Not run on Windows yet**: the tests use stand-ins for the package managers and the uninstall list. The run on a real new Windows computer is an open task.
