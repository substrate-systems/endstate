## Why

Homebrew runs the installer package of an app such as Zoom with `sudo`, and `sudo` asks for the password in a terminal. The desktop app has none. So the app is not installed, updated or removed, and the row says only that Homebrew failed. A person who sets up a Mac has several such apps. The update or the removal of some others needs the password too, because Homebrew stops a service of theirs or deletes files outside the app.

## What Changes

- When Homebrew needs the password of the person and has no terminal, a window asks for it. It names Endstate, the app and what happens with it.
- The password goes from that window to `sudo`. Endstate never has it.
- A no holds for everything that Homebrew still asks for this app. The other apps go on.
- A Mac without Homebrew gets it from the desktop app too, once the person agrees. The installer of Homebrew takes the password from the same kind of window.
- An account that may not administer the Mac gets no window, and the row says that the password of an administrator is missing.

## Out of scope

- One password for a whole setup. `sudo` remembers it for one run of Homebrew, and Endstate runs Homebrew once for each app, so that each app has its own row and can be skipped. So the person types the password once for each app that needs it. One run for several apps would save that, and would lose the two.
- Touch ID. `sudo` offers it only when the person has set it up for `sudo`.

## Impact

- **Contracts:** `cli-json-contract.md` and `event-contract.md` get the two reasons for `brew`.
- **Desktop app:** it says before a setup how many windows can come.
