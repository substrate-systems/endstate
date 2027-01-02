## MODIFIED Requirements

### Requirement: Missing required drivers use the existing backend-bootstrap consent
Apply and rebuild SHALL use the existing `--bootstrap-backends` and `--no-bootstrap` flags for missing package managers. Without answered consent, a required missing Chocolatey lane SHALL emit the existing combined consent request and be visibly skipped; dry-run SHALL report the unavailable lane without installing it.

#### Scenario: Apply refuses implicit Chocolatey installation
- **WHEN** a manifest requires Chocolatey, `choco.exe` is absent, and bootstrap consent is unanswered
- **THEN** apply emits the combined consent request and skips the Chocolatey lane without installing Chocolatey

#### Scenario: Dry-run reports prerequisite
- **WHEN** dry-run plans a Chocolatey app on a host without Chocolatey
- **THEN** the plan reports the missing Chocolatey prerequisite without installing it

#### Scenario: Consented bootstrap continues only after verification
- **WHEN** `--bootstrap-backends` is set and the setup of Chocolatey through Winget succeeds
- **THEN** the engine verifies that `choco.exe` is callable before beginning Chocolatey app operations

#### Scenario: Bootstrap failure never reroutes apps
- **WHEN** Chocolatey bootstrap or post-install verification fails
- **THEN** the apps of the Chocolatey lane are skipped with the reason `backend_unavailable` and a warning that names the outcome, while independent lanes continue
- **AND** its apps are not sent to Winget

## ADDED Requirements

### Requirement: Chocolatey asks Windows once for a run
Without administrator rights, the engine SHALL let Windows ask the person before Chocolatey installs or removes a package. It SHALL put all packages of the run that have no fixed version into one question, as far as one command line of Windows holds them. It SHALL read the outcome of each package from the records of Chocolatey.

#### Scenario: Three apps
- **WHEN** an ordinary account installs three Chocolatey apps without a fixed version
- **THEN** Windows asks once, and each app has its own result

#### Scenario: A fixed version
- **WHEN** a Chocolatey app has a fixed version
- **THEN** it has a question of its own

#### Scenario: The process has the rights
- **WHEN** Endstate runs with administrator rights
- **THEN** Windows asks nothing

#### Scenario: One of them fails
- **WHEN** one package of such a question is not there afterwards
- **THEN** that app is `failed` with `install_failed`
- **AND** the others are `installed`

#### Scenario: The person says no
- **WHEN** the person does not give the permission
- **THEN** each Chocolatey app that waited for an installation is `failed` with `cancelled_by_user`
- **AND** the run does not ask again for another Chocolatey app
- **AND** the apps of other package managers go on

#### Scenario: A name that is not one package
- **WHEN** a reference is a list, a path, an option or the word for every package
- **THEN** the engine does not start Chocolatey with it

### Requirement: An undo leaves Chocolatey on the computer
An undo SHALL leave the packages of Chocolatey and name them. Only `rollback --remove-apps` SHALL remove the ones that it names. It SHALL NOT remove a Chocolatey that was there or that `--bootstrap-backends` set up, and its `warning` SHALL say that Chocolatey stays. When the run installed Chocolatey as an app of the save, the person SHALL be able to pick it too, and the `warning` SHALL NOT say then that it stays. When Windows did not get the permission for a removal, the text SHALL say so.

#### Scenario: Undo of a run that set Chocolatey up
- **WHEN** a person undoes a run that set Chocolatey up and installed two apps with it
- **THEN** both apps and Chocolatey stay, and a `package_left` warning names each app

#### Scenario: The person picks both apps
- **WHEN** the person then picks both apps with `--remove-apps`
- **THEN** both are removed with one question of Windows
- **AND** Chocolatey stays, and `warning` says so

#### Scenario: The person says no to a removal
- **WHEN** the person does not give the permission for the removal
- **THEN** the packages stay and are listed in `failedRefs`
- **AND** the text says that Windows did not get an administrator's permission
