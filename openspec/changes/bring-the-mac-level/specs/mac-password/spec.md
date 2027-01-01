## ADDED Requirements

### Requirement: A window asks for the password of the Mac

On macOS, when a run without a terminal installs, updates or removes a package through Homebrew, and `sudo` needs a password, a window SHALL ask the person for it. It SHALL name Endstate and the package. It SHALL come only in a desktop session of an account that may administer the computer. A `SUDO_ASKPASS` that the person has set SHALL stay.

#### Scenario: An app with an installer package

- **WHEN** a setup from the desktop app installs a cask whose installer needs the password, and the person types it
- **THEN** the app is installed

#### Scenario: A terminal is there

- **WHEN** the same setup runs in a terminal
- **THEN** `sudo` asks in the terminal, and no window opens

#### Scenario: An app without an installer package

- **WHEN** a cask only puts an app into the folder of apps
- **THEN** no window opens

#### Scenario: Another account

- **WHEN** the account may not administer the computer
- **THEN** no window opens, and the row says that an administrator has to do it

### Requirement: Endstate never has the password

The password SHALL go from the window to `sudo` alone. Endstate SHALL NOT read it, write it to a file, pass it as an argument or put it into an event, a log or an answer. The name of a package SHALL never become part of a program that runs.

#### Scenario: After a run

- **WHEN** a run with a password has ended
- **THEN** no file of Endstate and no event has it, and the script of the window is gone

### Requirement: A no leaves one app

When the person skips the app in the window, or does not answer within ten minutes, the row SHALL be `cancelled_by_user`, and the run SHALL go on with the next app. After a wrong password the window SHALL say so and ask again.

#### Scenario: The second of three apps is skipped

- **WHEN** the person presses `Skip this app` for the second of three apps
- **THEN** the other two are installed, and the second can be tried again
