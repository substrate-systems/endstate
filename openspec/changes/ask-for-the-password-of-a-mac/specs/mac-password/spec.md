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
- **THEN** no window opens, and the row says that the password of an administrator is missing

### Requirement: Endstate never has the password

The password SHALL go from the window to `sudo` alone. Endstate SHALL NOT read it, write it to a file, pass it as an argument or put it into an event, a log or an answer. The name of a package SHALL never become part of a program that runs.

#### Scenario: After a run

- **WHEN** a run with a password has ended
- **THEN** no file of Endstate and no event has it, and the script of the window is gone

### Requirement: A Mac without Homebrew gets it from the desktop app

When the person agreed to the setup of Homebrew, and the run has no terminal, the installer of Homebrew SHALL get its password from a window that says so. The first window SHALL say that the installer can ask again, and each later one that it is not finished yet. After a no, Endstate SHALL install no app of Homebrew in that run, and a later run SHALL be able to ask again.

#### Scenario: A new Mac

- **WHEN** the person sets up a Mac without Homebrew from the desktop app, agrees, and types the password
- **THEN** Homebrew is there, and the apps are installed

#### Scenario: Not now

- **WHEN** the person presses `Not now`
- **THEN** no app of Homebrew is installed, and the same setup can run again

### Requirement: A no leaves one app

When the person goes on without the password, or does not answer the first question within ten minutes, no further window SHALL come in that run of Homebrew. When Homebrew then fails, the row SHALL have the reason `cancelled_by_user`. The run SHALL go on with the next app. The list of installed packages SHALL decide whether an app is updated or removed.

#### Scenario: The second of three apps is skipped

- **WHEN** the person presses `Skip this app` for the second of three apps
- **THEN** the other two are installed, and the second can be tried again

#### Scenario: A cask that calls itself like another app

- **WHEN** a save names the cask `example/tools/helper`, and the cask calls itself `Example Browser`
- **THEN** the window names `example/tools/helper`

#### Scenario: Homebrew asks again after a no

- **WHEN** the removal of an app needs the password for several steps, and the person gives none at the first
- **THEN** one window came

#### Scenario: Homebrew goes on without the password

- **WHEN** only a service of the app needs the password, the person gives none in an undo, and Homebrew removes the app
- **THEN** the undo says that the app is gone and that parts of it can still be there

### Requirement: A no does not hide another cause

When Homebrew fails after a no and also says another known cause, such as a full disk, the row SHALL have `checkApp`. When only a service needs the password, the row SHALL have that cause as its reason instead of `cancelled_by_user`.

#### Scenario: A no that did not stop the update

- **WHEN** only a service of the app needs the password, the person gives none in an update, and Homebrew goes on and finds the disk full
- **THEN** the row has the reason `disk_full` and `checkApp`, and tells the person to check that the app opens

### Requirement: A no never takes an app away

An update that cannot finish without the password SHALL NOT start when Homebrew could take away or move a file of the installed app or of the person before the first window comes. Homebrew's notes about the installed version SHALL decide that. The row SHALL be `failed` with `update_by_hand`.

#### Scenario: The password is for the last step

- **WHEN** Homebrew moves the old app away and then deletes a certificate as an administrator
- **THEN** nothing starts, no window comes, and the app stays as it is

#### Scenario: The uninstaller of the app comes first

- **WHEN** Homebrew starts the app's own uninstaller without an administrator, and then deletes files as one
- **THEN** nothing starts, no window comes, and the app stays as it is

### Requirement: The window says that a password was wrong

After a wrong password the window SHALL say so and ask again, at most three times for one step of Homebrew. When Homebrew then fails, the row SHALL have the reason `needs_administrator` and say that the right password did not come.

#### Scenario: The third try is right

- **WHEN** two passwords are wrong and the third is right, and Homebrew asks once more for a later step
- **THEN** a window comes for that step too

### Requirement: A later window says what a no costs

When Homebrew asks again for a later step in the same run, the window SHALL say that it asks once more. It SHALL say what can be gone or not whole. It SHALL wait twelve hours for an answer. When an update fails after Homebrew began, or the person says no there, the row SHALL have `checkApp` and tell the person to check that the app opens. The desktop app SHALL show this.

#### Scenario: A large app on a slow computer

- **WHEN** an update takes so long that `sudo` has forgotten the password, and the old version is gone
- **THEN** the second window says that without the password the app can be missing

#### Scenario: The second try is right

- **WHEN** the first password is wrong and the second is right
- **THEN** the second window says that the first was not right, and the app is installed
