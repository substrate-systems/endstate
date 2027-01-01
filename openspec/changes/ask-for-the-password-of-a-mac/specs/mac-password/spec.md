## ADDED Requirements

### Requirement: A window asks for the password of the Mac

On macOS, when Homebrew installs, updates or removes a package without a terminal, and `sudo` needs a password, a window SHALL ask the person for it. It SHALL name Endstate, Homebrew, the package and what happens with it. It SHALL come only in a desktop session of an account that may administer the computer. A `SUDO_ASKPASS` that the person has set SHALL stay.

#### Scenario: An app with an installer package

- **WHEN** a setup from the desktop app installs a cask whose installer needs the password, and the person types it
- **THEN** the app is installed

#### Scenario: A terminal is there

- **WHEN** the same setup runs in a terminal that Homebrew can use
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

When the person skips the app in the window, or does not answer within ten minutes, no further window SHALL come in that run of Homebrew. The row SHALL have the reason `cancelled_by_user`, and the run SHALL go on with the next app.

#### Scenario: The second of three apps is skipped

- **WHEN** the person presses `Skip this app` for the second of three apps
- **THEN** the other two are installed, and the second can be tried again

#### Scenario: Homebrew asks again after a no

- **WHEN** the removal of an app needs the password for several steps, and the person skips at the first
- **THEN** one window came, and the app is still there

### Requirement: The window says that a password was wrong

After a wrong password the window SHALL say so and ask again, at most three times in all. After the third one no further window SHALL come in that run of Homebrew. The row SHALL have the reason `needs_administrator` and say that the password was not right.

#### Scenario: The second try is right

- **WHEN** the first password is wrong and the second is right
- **THEN** the second window says that the first was not right, and the app is installed
