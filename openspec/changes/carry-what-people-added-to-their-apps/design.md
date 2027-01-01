## Context

Each tool keeps its own list, in a form of its own. The names are portable and the files are not.

| Kind | Where the list is | Source of an entry |
|---|---|---|
| Editor extensions | `extensions.json` in the extensions folder of the editor | `identifier.id`; `metadata.source` tells a file from the shop |
| npm | `{prefix}/node_modules` on Windows, `{prefix}/lib/node_modules` elsewhere | `package.json` of each package |
| pipx | `venvs/<name>/pipx_metadata.json` in the home of pipx; older homes stay in use when they exist | `main_package` |
| uv | `tools/<name>/uv-receipt.toml` in the data folder of uv | `requirements` |
| Cargo | `.crates2.json` in `CARGO_HOME` | the key names the source |
| Go | the programs in `GOBIN`, or `bin` in `GOPATH` | the build information in each program |
| .NET | `.dotnet/tools/.store/<name>/<version>` | the folder names |

The first task is to check each row against a real installation on Windows and on Linux. A kind whose list cannot be read with certainty leaves this change.

## Decisions

**1. Read files, never run a tool during a save.** A save promises to change nothing and to start nothing of the person's. The readers are Go code, one per form, with a limit on size and on the number of entries. A module names the kind that its app has, so no app is named in the engine.

**2. Names only go in when the public shop has them.** The save holds `kind`, `name` and `version`. When the list says that an entry came from a private shop, a Git address, a folder or a file, the save holds its name and `source: "other"`, and nothing else of it. When the list does not say where it came from, the entry counts as public, and the shop's answer decides.

**3. A name is data.** Each kind has a strict form for a name, and the engine checks it when it writes and when it reads a save. A name outside the form is not installed and is reported. Programs start with an argument list and never through a shell. On Windows `npm` is a batch file, which reads its arguments again, so the engine starts `node` with npm's own script instead.

**4. Consent.** What somebody adds is a program with their rights, as an app is. `plan` lists each name. `apply` installs additions only with `--install-added`; without it, the result names them as `not asked for`. The app shows the rows with ticks, all on for a save of the person's own, and passes the option with the names that stay (`--without-added`). The shop is named, because VSCodium uses another one than VS Code.

**5. The newest version.** The old version can lack a build for the new system. The save keeps the number so that a person can ask for it themselves.

**6. Order.** Apps, then settings, then additions. So an editor starts with its settings when its program runs for the first time. An app that failed, or that is on "get it yourself", leaves its additions as `waits for the app`, and the next run takes them.

**7. npm without rights.** The prefix of npm is often a folder that only an administrator can change, or a read-only store. Then the engine gives npm the prefix `~/.local` for that call. It does not change the configuration of npm, and the result says where the tools are. When `~/.local/bin` is not in the search path, the result says so.

**8. Check and undo.** After the installation the engine reads the list again with the same reader. Only what is there counts as installed. The journal of the run holds what was not there before and is there now, and the undo removes just that, with the app's own program. A name that the person has changed since stays and is reported.

**9. Time and failures.** One name after another for each kind, with a limit on time for each. A failed name does not stop the others, and does not make an app fail: the run ends as `partial` with the names.

## Alternatives

- **A line to paste.** Smaller, but a person without technical knowledge does not use it. It stays as the answer for `by hand`.
- **Copy the folders.** Wrong builds, old paths, and possibly logins.
- **Ask the tool for its list (`npm ls -g`, `code --list-extensions`).** Starts programs during a save, needs them to work, and some write files at their first start.

## Risks

- A shop can hold another program under the same name than the private one of the person. That is why decision 2 keeps known private entries out of the installation. A list that does not name its source leaves this risk for a name that the public shop has too. The preview shows the shop with each name.
- An installation from npm can run a script of the package. The same happened on the old computer. `--ignore-scripts` breaks tools with native parts, so the engine does not set it.

## Proof

A hosted round trip: a Windows machine with two editors and one tool of each kind makes a save, a Linux machine sets it up, each tool answers to its name, and the undo removes them all.
