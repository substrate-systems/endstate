## ADDED Requirements

### Requirement: A save names what a person added to an app
`capture` SHALL name each editor extension and each tool that was installed through npm, pipx, uv, Cargo, Go or .NET, in one list with the kind, the name and the version, also when no app row exists for the tool. It SHALL read the lists that those tools keep and SHALL NOT start them.

#### Scenario: Two tools from npm
- **WHEN** a person installed two tools with `npm install -g` and saves the computer
- **THEN** the save names both with the kind npm, and no program of npm was started

### Requirement: A save says which additions are not in it
A warning SHALL name each list that cannot be read, and once each place where an earlier save found additions and that is gone. A warning SHALL also name what a save does not carry: global packages of pnpm, Yarn and Bun, packages injected with pipx, `--with` and extras of uv, features of Cargo, and extensions of other profiles in an editor.

#### Scenario: A list that cannot be read
- **WHEN** the list of an editor is damaged
- **THEN** the save is made, and a warning says that the extensions of this editor are not in it

#### Scenario: A tool of pnpm
- **WHEN** a person installed a tool with pnpm for the whole account
- **THEN** the save is made, and a warning names pnpm

### Requirement: The address of another source stays out of the save
When the list says that an addition came from somewhere other than the public shop, the save SHALL hold only its name, its version and that fact. `plan` and `apply` SHALL report it as `by_hand` and SHALL NOT install anything for it.

#### Scenario: A tool from a private address
- **WHEN** a tool was installed with pipx or uv from a Git address that holds a login
- **THEN** no part of the address is in the save or in the answer, and the setup names the tool as one to install by hand

#### Scenario: npm and a Git address
- **WHEN** a tool came to npm from a Git address, and the public shop has that name in that version
- **THEN** the setup offers it, and the row says that it comes from the public shop of npm

#### Scenario: A list that does not name its source
- **WHEN** the person takes a tool that came from a private registry, npm does not say so, and the public shop does not have that name in that version
- **THEN** the setup does not install the public one, and names the tool as `by_hand`

### Requirement: What was not read counts as another source
A tool of npm, pipx or uv SHALL count as possibly public only when the engine has read every settings file and variable of its installer that can name another index, for the computer and for the person, and none names one for that tool, whichever setting would win. A setting that the engine cannot read or does not understand SHALL make the tool one from somewhere else. Its name SHALL NOT go to a public shop.

#### Scenario: Settings behind a link
- **WHEN** the settings of npm are a link into a folder of the person, and name a private registry
- **THEN** the save says that the tool came from somewhere else, and no preview asks the public shop about it

#### Scenario: Settings that cannot be read
- **WHEN** a settings file of npm, pip or uv is there and cannot be read
- **THEN** the save says that the tools came from somewhere else

#### Scenario: An extension without a source
- **WHEN** the list of an editor does not say where an extension came from
- **THEN** the setup names it as `by_hand`, and does not install the one in the shop

### Requirement: The settings of every npm count
For a tool of npm the engine SHALL read the settings of each npm that is behind a command of the search path or of a package manager, or in a folder whose tools the engine reads. These settings are its built-in file and the files that this one names. Another npm than the first one SHALL NOT change where an installation goes.

#### Scenario: Two npm on one computer
- **WHEN** the npm of a version manager comes first in the search path, and the built-in file of the npm of the distribution names a global file with a private registry
- **THEN** the save says that the tools of npm came from somewhere else

### Requirement: A registry of another scope does not count
A registry that npm uses only for another scope SHALL NOT count, because npm never asks it for that tool.

#### Scenario: A public registry for a scope
- **WHEN** the settings of npm name a private registry for all names, and the public one for the scope of a package
- **THEN** the save says that the package came from somewhere else

#### Scenario: A private registry for another scope
- **WHEN** the settings of npm name a private registry only for the scope `@example`, and a tool has no scope
- **THEN** the save says that the source of the tool is unknown, and the setup can look for it in the public shop

### Requirement: Additions are installed only when asked for
`plan` SHALL list each addition with its kind, its source and its shop. `apply` SHALL install only the additions that `--install-added` names, or all that can be installed with `all`. Without the option it SHALL install none and name them as not asked for. A name that the save does not have SHALL be an error before anything starts.

#### Scenario: A setup without the option
- **WHEN** a save names three extensions and `apply` runs without `--install-added`
- **THEN** nothing is added to the editor, and the result names the three

#### Scenario: Only the named ones
- **WHEN** `--install-added` names one of three extensions
- **THEN** that one is installed and the other two are not

### Requirement: The shop that is asked is the shop that installs
For npm, pipx and uv the engine SHALL ask the public shop itself, and SHALL install from that same shop, whatever the settings of the tool name. An addition that the shop, once asked, does not confirm by name and version SHALL be `by_hand`, also when `--install-added` names it. An extension SHALL come from the shop of its editor, which the editor asks itself.

#### Scenario: A private registry in the settings
- **WHEN** the settings of npm on the new computer name a private registry, and the person ticks a tool that the public shop has in the saved version
- **THEN** the tool comes from the public shop

#### Scenario: The shop has another version only
- **WHEN** the public shop answers about a tool that the person took and does not have the saved version
- **THEN** the tool is `by_hand`

#### Scenario: No connection
- **WHEN** the public shop does not answer about the tools that the person took
- **THEN** none of them is installed, and each one is named as `by_hand`

### Requirement: No name of a tool goes out before the person took that tool
The engine SHALL ask a public shop only about a tool that `--install-added` names, or with `all` about those that can come, in a preview as in a run. Without the option, `plan` and a preview SHALL ask nobody, and SHALL show an `unknown` tool as one that can be installed and about which no shop was asked. A save, a scan and the daily look SHALL ask no shop about an addition.

#### Scenario: A preview before the choice
- **WHEN** a save holds an `unknown` tool and `plan`, or `apply --dry-run` without `--install-added`, runs
- **THEN** no shop hears the name, and the row has the reason `shop_not_asked`

#### Scenario: A preview of one of two tools
- **WHEN** a save holds two `unknown` tools and a preview has `--install-added` with one of them
- **THEN** the shop hears the name of that one only

### Requirement: A name from a save is never read as a command
The engine SHALL accept only names in the form of their kind, and SHALL start programs with a list of arguments and without a shell. Another name SHALL be reported and SHALL NOT be installed.

#### Scenario: A name with a command in it
- **WHEN** a save holds the name `tool & calc`
- **THEN** no program starts for it, and the result names it as refused

### Requirement: The app says what is there afterwards
After the installation the engine SHALL read the list of the app again. An addition SHALL be `installed` only when that list has it. A failed addition SHALL NOT stop the others or turn its app into a failed one.

#### Scenario: The shop does not have it
- **WHEN** the shop of the editor does not have one of three extensions
- **THEN** two are installed, the third is `not_in_shop`, and the run ends as `partial`

### Requirement: An undo removes only what the run added
`rollback` SHALL remove the additions that this run brought and no others, before it removes an app that the run brought. It SHALL put back an addition that was there before the run and went away with one of them, and SHALL name what it could not take away or put back.

#### Scenario: One was there before
- **WHEN** the editor had one of the extensions before the setup, and the person takes the setup back
- **THEN** that one stays, and the others are gone

#### Scenario: A pack of extensions
- **WHEN** the run added a pack, one of its members was there before, and the editor removes the members with the pack
- **THEN** that member is in the editor again after the undo, or the result names it

#### Scenario: A pack with an extension from a file
- **WHEN** the editor removes an extension that came from a file together with the pack
- **THEN** no shop is asked about that extension, and the result names it

#### Scenario: A run that ended in the middle
- **WHEN** the run ended while pipx or uv installed a tool, and the person takes the run back
- **THEN** the undo finds the tool in the folder where it is, and removes it

#### Scenario: The run also brought the tool
- **WHEN** a run installed Node and a tool of npm, and the person takes it back
- **THEN** the tool goes first, and then Node
