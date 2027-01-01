## Context

Each tool keeps its own list, in a form of its own. The names are portable and the files are not. A trial on fresh machines comes before any schema (task 1). A row that it does not confirm is corrected here or leaves the change.

| Kind | Where the list is | What it says about the source |
|---|---|---|
| Editor extensions | `extensions.json` in the extensions folder of the editor and of its package: a Flatpak has the folder inside its own home | `metadata.source` tells a file from the shop |
| npm | `package.json` of each folder in `node_modules` of a prefix | nothing |
| pipx | `venvs/<name>/pipx_metadata.json`; older homes stay in use when they exist | the address, when it was one |
| uv | `tools/<name>/uv-receipt.toml` in the data folder of uv | the address, when it was one |
| Cargo | `.crates2.json` in `CARGO_HOME` | in the key of each entry |
| Go | the build information in each program of `GOBIN`, or `bin` in `GOPATH` | the module path |
| .NET | `.dotnet/tools/.store/<name>/<version>` | the metadata of the package, to be confirmed |

## Decisions

**1. Read files, never run a tool during a save.** A save starts nothing of the person's. The readers are Go code, one per form, with a limit on size and number. They look at every place where the tool can have put something: the prefix in the settings of npm, the usual prefix, `~/.local`, and each prefix that Endstate used itself.

**2. Where it came from.** The save holds `kind`, `name`, `version` and `source`: `shop`, `other` or `unknown`. For `other`, no address goes in, because one can hold a login. npm is always `unknown`, unless its settings name another registry for the name or its scope; then it is `other`. Of those settings the reader takes the registry lines only, and never writes them anywhere.

**3. What is ticked.** In a save of the person's own, `shop` is ticked. `unknown` is ticked when the public shop has that name in the saved version, and otherwise it is `by_hand`. A private tool with the same name and the same version in the public shop stays a risk; the row names the shop. In a save from somebody else nothing is ticked. `other` is never installed.

**4. A name is data.** Each kind has a strict form for a name, checked at writing and at reading. Programs start with a list of arguments. On Windows `npm` and the editors are batch files, which read their arguments a second time. So the engine starts the program behind them: `node` with npm's own script, and the program of the editor with its command-line script. The module names that pair for each way in which the editor can be installed, and for a Flatpak `flatpak run` with the command of the package. Without a known pair the row is `by_hand`.

**5. One option.** `apply --install-added <names|all>` installs these and no others. Each name has its kind before it, as in `npm:typescript`. Without the option nothing is installed, and the result names the additions as not asked for. An unknown name is an error before anything starts.

**6. Order.** Apps, then settings, then additions. An undo goes the other way: additions first, because without Node there is no npm. An addition whose app is not there is `waiting_for_app`, and the next run takes it.

**7. npm without rights.** The prefix of npm is often a folder that only an administrator can change. Then the engine gives npm the prefix `~/.local` for that call, notes it, and changes no settings of npm. The result says where the tools are, and when `~/.local/bin` is not in the search path.

**8. Check and undo.** Only what the reader finds afterwards is `installed`. The journal holds what was not there before and is there now. The undo removes that through the same tool, and leaves what has another version since.

**9. The newest version.** The old one can lack a build for the new system. The save keeps the number for the check in decision 3 and for the person.

**10. Time and failures.** One name after another for each kind, each with a limit on time. A failed name stops no other and does not make its app fail: the run ends as `partial` with the names.

## Alternatives

- **Only a line to paste.** A person without technical knowledge does not use it. It stays for `by_hand`.
- **Ask the tool for its list (`npm ls -g`, `code --list-extensions`).** Starts programs during a save, and some write files at their first start.
- **`brew bundle`.** Needs Homebrew on both sides.

## Risks

- An installation from npm can run a script of the package, as it did on the old computer. Without these scripts, tools with native parts do not work, so the engine does not turn them off. The preview says that an addition is a program.

## Proof

Hosted: a Windows machine with an editor and one tool of each kind makes a save, a Linux machine sets it up, each tool answers, and the undo removes them. The same setup on macOS.
