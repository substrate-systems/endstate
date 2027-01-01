## Why

People add things to their apps: extensions to a code editor, and command-line tools to npm, pipx, uv, Cargo, Go and .NET. No package manager of the system knows them, so a save does not name them. After a move the editor opens without its extensions and the terminal says "command not found". When the old computer is wiped, the list is gone for good.

A copy of the folders is no answer. They hold builds for the old system, full paths of the old computer, and sometimes a login.

## What Changes

- A save names what was added, per app: the name, and the version for information.
- Before a setup, the person sees those names under their app. After the app is there, Endstate installs the ones that they keep ticked, with the app's own program and from its public shop.
- Endstate asks the app afterwards what is there. Each name ends as `installed`, `already there`, `not in the shop`, `failed`, or `by hand` with the reason.
- An undo removes only what that run added.
- An addition from another source (a private shop, a Git address, a folder) is named as `by hand`. Its address stays out of the save, because an address can hold a login.

First part: VS Code, VSCodium, Cursor, Windsurf, npm, pipx, uv, Cargo, Go and .NET. Zed follows, because it takes a list in its settings.

Not in this change: libraries of one project (the project names them), packages from `pip install --user`, fonts, and browser extensions, which come with the sign-in of the browser.

## Impact

- New capability `app-additions`.
- Module schema: one new optional field. Manifest: one new optional field on an app. An older engine reads the save and does not know the field, so it installs the apps and is silent about the additions. The app says so when it finds such an engine.
- Contracts: `cli-json-contract.md`, `event-contract.md`, `config-module-contract.md`. CLI: one option of `apply`, and its rows in `plan`.
- Endstate App: rows with ticks under an app, and the results.
