## Context

Each tool keeps its own list, in a form of its own. The names are portable and the files are not. A trial on fresh machines with Windows, Linux and macOS came before any schema (task 1), and this table holds what it found.

| Kind | Where the list is | What it says about the source |
|---|---|---|
| Editor extensions | `extensions.json` in the extensions folder of the editor and of its package: a Flatpak has the folder inside its own home | `metadata.source` is `gallery` for the shop of the editor |
| npm | `package.json` of each folder in `node_modules` of a prefix. There is no lock file | nothing, also after an installation from a Git address |
| pipx | `venvs/<name>/pipx_metadata.json` | `package_or_url` is the name or the address, and `pip_args` can name another index |
| uv | `tools/<name>/uv-receipt.toml`. It has no version: that is in the `.dist-info` folder of the tool | the requirement has a key such as `git` when it was an address, and the options can name another index |
| Cargo | `.crates2.json` in `CARGO_HOME` | in the key of each entry |
| Go | the build information in each program of `GOBIN`, or `bin` in `GOPATH` | the module path and its version |
| .NET | `.dotnet/tools/.store/<name>/<version>` | nothing: the metadata of the package can lack a source |

## Decisions

**1. Read files, never run a tool during a save.** A save starts nothing of the person's. The readers are Go code, one per form, with a limit on size and number. They look at every place where the tool can have put something. An environment variable of the tool goes first (`PIPX_HOME`, `UV_TOOL_DIR`, `CARGO_HOME`, `GOBIN`, `NPM_CONFIG_PREFIX`), then the usual places, and older ones that still exist. For npm these are the prefix in its settings, the usual prefix, `~/.local`, and each prefix that Endstate used itself. They also look beside each folder of the search path, because a prefix can be named nowhere else. A scheduled save starts without the variables of a terminal. So the engine keeps the places that it found in its own state on this computer, looks there again, and gives one warning when such a place is gone or cannot be read. A place that is gone is then forgotten.

**2. Where it came from.** The save holds `kind`, `name`, `version` and `source`: `shop`, `other` or `unknown`. For `other`, no address goes in, because one can hold a login. Only an editor and Cargo say `shop` themselves. An editor means the shop of that editor, and its list does not say which one that is: VSCodium and Cursor have another shop than VS Code. A plain name of npm, pipx or uv is `unknown` only when Endstate has read every place that could name another index, and found none. These are the list, and the files and variables of npm, pip and uv for the computer and for the person. A computer can have more than one npm, such as that of a version manager and that of the distribution, and both can put a package into the same folder. So the built-in file of each npm counts, with the files that it names. What it could not read, or does not understand, makes the tool `other`; only a file that is not there counts as no setting. Which setting wins today does not matter, because the tool can be older than it: a private registry for all names counts also when the scope of the package has the public one. The registry of another scope does not count. For pipx the settings of pip and of uv count, because pipx can use either. For these files the reader follows a link, because people keep them in a collection of settings. A program of Cargo is `other` when the settings of Cargo put another source in the place of crates.io, and one of Go when `GOPROXY` names another proxy or a private path covers it. Nobody asks a shop about these two, but without that they would get a line to paste. A tool of .NET is always `unknown`: Endstate does not read its settings, because it gets no line, and nobody is asked about it. The reader never writes any of these settings anywhere.

**3. What is ticked.** In a save of the person's own, `shop` is ticked. An extension that is not `shop` is `by_hand`, because nobody can confirm it. An `unknown` tool can be ticked and is not at first, because its name can be a private one, and no name leaves the computer before the person took that tool. Until then the row says that no shop was asked (`shop_not_asked`), and what the tick does. With `--install-added`, in a preview as in a run, the engine asks about the tools in it and no others. A tool can be installed when the public shop has that name in the saved version, and otherwise it is `by_hand`. So a person can learn only after the tick that a tool does not come. The engine asks `registry.npmjs.org` and `pypi.org` itself, because the preview can come before Node, and the settings of npm can name another registry. The command that installs names the same address, for a scope too, and passes over the settings of the tool. The shop learns the names of the `unknown` tools that the person took, and one of them can still be private, so the row says so before, and a preview that asked says so after. The line that `plan` prints for a terminal names these tools apart from the others, with the same words. No name of an `other` tool leaves the computer. Without an answer, or without that version, the row is `by_hand`, and `apply` holds to this also when `--install-added` names it. A private tool with the same name and the same version in the public shop stays a risk, and so does a tool that npm took from a Git address; the row names the shop. In a save from somebody else nothing is ticked. `other` is never installed.

**4. A name is data.** Each kind has a strict form for a name, checked at writing and at reading. Programs start with a list of arguments. On Windows `npm` and the editors are batch files, which read their arguments a second time. So the engine starts the program behind them: `node` with npm's own script, and the program of the editor with `resources/app/out/cli.js` and `ELECTRON_RUN_AS_NODE=1`. VS Code can keep that script in a folder that has a new name with each version. The batch file `code.cmd` names it, so the engine reads the folder there. On macOS the engine starts the command that the Homebrew cask links. For Cursor from Nix it is `cursor` in the Nix profile. For a Flatpak it is `flatpak run` with the package, which needs the session bus of a desktop. Without that bus, or without a known pair, the row is `by_hand`.

**5. One option.** `apply --install-added <names|all>` installs these and no others. Each name has its kind before it, as in `npm:typescript`. Without the option nothing is installed, and the result names the additions as not asked for. An unknown name is an error before anything starts.

**6. Order.** Apps, then settings, then additions. An undo goes the other way: additions first, because without Node there is no npm. An addition whose app is not there yet is `waiting_for_app`, and the next run takes it. When nothing in the save brings the tool, it is `by_hand`. pipx and uv get a module each, with `install` for each system, so that a save from Windows brings them to Linux and macOS. Node and the three editors get `install` for macOS too.

**7. npm without rights.** The prefix of npm is often a folder that only an administrator can change, and with Nix nobody can. Then the engine gives npm the prefix `~/.local` for that call, notes it, and changes no settings of npm. The result says where the tools are, and when `~/.local/bin` is not in the search path.

**8. Check and undo.** Only what the reader finds afterwards is `installed`. The journal holds what was not there before and is there now. The undo removes that through the same tool, in the folder that the journal holds and not in the one that a variable names today. A tool of npm, pipx or uv that has another version since stays, and the result names it. An editor updates its extensions itself, so there the version does not count. An extension can be a pack that takes its members with it. So the undo reads the list before and after, puts back each extension that was there before the run and went away during the undo, and names the one that it cannot put back.

**9. The newest version.** The old one can lack a build for the new system. The save keeps the number for the check in decision 3 and for the person.

**10. Time and failures.** One name after another for each kind, each with a limit on time. A failed name stops no other and does not make its app fail: the run ends as `partial` with the names.

## Alternatives

- **Only a line to paste.** A person without technical knowledge does not use it. It stays for `by_hand`.
- **Ask the tool for its list (`npm ls -g`, `code --list-extensions`).** Starts programs during a save, and some write files at their first start.
- **`brew bundle`.** Needs Homebrew on both sides.

## Risks

- A variable that is set only in a terminal is invisible to a daily save and to one that the app started. A tool that came from the index in such a variable counts as `unknown`, so its name goes to the public shop when the person takes it, and with `all` without a look at the name. The same is true for settings of a project or of a folder in which the person once stood, and for settings that are gone since.
- `npm install -g --registry …` leaves no trace: neither the list nor a setting names that registry. Such a tool counts as `unknown`, and its name goes to the public shop when the person takes it.
- An npm that is in no folder of the search path, of a package manager or of a known prefix is not found, and neither is one behind a program of a version manager that hides it. When only its settings name a private registry, a tool that it put into another prefix counts as `unknown`.
- An editor can have a private extension shop. Its list reports such an extension as `gallery`, as it does for the public shop. So it is `shop` and ticked, and the setup asks the shop of the editor on the new computer for that name.
- The journal does not hold `PIPX_BIN_DIR`. When that variable had another value during the run, the undo removes the tool, and links to its commands can stay behind in that folder.
- An installation from npm can run a script of the package, as it did on the old computer. Without these scripts, tools with native parts do not work, so the engine does not turn them off. The preview says that an addition is a program.

## Proof

Hosted: a Windows machine with an editor and one tool of each kind makes a save, a Linux machine sets it up, each tool answers, and the undo removes them. The same setup on macOS.
