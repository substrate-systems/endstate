## Why

People add things to their apps: extensions to a code editor, and command-line tools to npm, pipx, uv, Cargo, Go and .NET. The package manager of the system does not know them. After a move the editor opens without its extensions and the terminal says "command not found". When the old computer is wiped, the list is gone for good.

Today a save from Windows holds the file `extensions.json` of four editors. Nothing uses it after the move, no screen names it, and it has full paths of the old computer. For the other tools a save has nothing.

A copy of the folders is no answer. They hold builds for the old system, full paths, and sometimes a login.

**Closest existing tools.** `brew bundle dump` lists extensions of VS Code and tools of npm, uv, Cargo and Go, but only for somebody who has Homebrew, and not on Windows. UniGetUI lists npm and pip on Windows and has no setup on Linux. Neither carries a list from one system to the other, and neither says what could not come.

## What Changes

- A save names what was added, in one list by kind: the name, the version, and the app that has it when the save knows one.
- It reads the names and no longer copies `extensions.json`. From an older save, the names are read out of that file.
- Before a setup the person sees the names with a tick for each. Extensions from the shop start with a tick. Tools of npm, pipx and uv start without one, because their lists do not say where a tool came from, and no shop hears a name before the person takes that tool. So a setup without any choice brings no such tool. One choice takes all of them together. After the apps are there, Endstate installs the ticked ones from the public shop, and looks at the list of the tool again.
- An undo removes what that run added.
- What Endstate does not install is named as `by_hand`, with a line to paste when there is a safe one.

**First part, installed:** VS Code, VSCodium, Cursor, npm, pipx and uv. **Named only:** Cargo, Go and .NET (two of them compile, and need a linker), Windsurf on Linux, and everything from another source than the public shop.

**Not in this change, and said in a warning of the save when it is there:** global packages of pnpm, Yarn and Bun, packages injected with pipx, `--with` and extras of uv, features of Cargo, and extensions of other profiles in an editor. **Not in this change:** libraries of one project (the project names them), `pip install --user`, fonts, and Zed, which takes a list in its settings.

## Impact

- New capability `app-additions`.
- Module schema: one new optional field for editors. Manifest: one new optional list at the top, because pipx, uv and .NET can be there without a row among the apps. An older engine ignores the list and installs the apps. The app says so when it finds such an engine.
- Contracts: `cli-json-contract.md`, `event-contract.md`, `config-module-contract.md`. CLI: one option of `apply`, and rows in `plan`.
- Endstate App: rows with ticks, and the results.
