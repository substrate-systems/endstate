## Why

Homebrew runs the installer package of an app such as Zoom with `sudo`, and `sudo` asks for the password in a terminal. The desktop app has none. So the app is not installed, updated or removed, and the row says only that Homebrew failed. A person who sets up a Mac has several such apps. The update or the removal of some others needs the password too, because Homebrew stops a service of theirs or deletes files outside the app.

## What Changes

- When Homebrew needs the password of the person and has no terminal, a window asks for it. It names Endstate, the app and what happens with it.
- The password goes from that window to `sudo`. Endstate never has it.
- A no holds for everything that Homebrew still asks for this app. The other apps go on.
- **Some apps are not updated through the window.** For them Homebrew would take something away before it asks, and a no would lose it. Nothing starts, and the row says to update the app in the app itself or with Homebrew.
- **A second window can come in one update, and a no there can lose the app.** macOS forgets a password after some minutes. When a large app takes longer, Homebrew asks again, and the old version can be gone by then. The window says so and waits twelve hours. The row and the desktop app then tell the person to check the app.
- **A no during an undo can leave an app partly gone.** The window says so before, and the row says so afterwards.
- A Mac without Homebrew gets it from the desktop app too, once the person agrees. The installer of Homebrew takes the password from the same kind of window.
- An account that may not administer the Mac gets no window, and the row says that the password of an administrator is missing.

## Out of scope

- One password for a whole setup. `sudo` remembers it for one run of Homebrew, and Endstate runs Homebrew once for each app, so that each app has its own row and can be skipped. So the person types the password for each app that needs it, mostly once. One run for several apps would save that, and would lose the two.
- Touch ID. `sudo` offers it only when the person has set it up for `sudo`.

## Impact

- **Contracts:** `cli-json-contract.md` and `event-contract.md` get the two reasons for `brew`.
- **Desktop app:** it says before a setup, an update and an undo that Homebrew can ask for the password, and that an app can be skipped. Only for updates does the engine say which apps need it.
