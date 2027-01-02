## MODIFIED Requirements

### Requirement: Mixed-backend rollback dispatches by recorded backend
Each per-package driver SHALL write its own Provisioning Generation. Rollback SHALL group added refs by recorded backend: with a target, those after it; without one, those of every generation with the newest non-rollback `runId`, as one unit. Winget and Chocolatey apps SHALL stay unless `--remove-apps` names them. Each group SHALL invoke only its backend's uninstaller. An unknown or unavailable backend MUST NOT be replaced by the platform default.

#### Scenario: Mixed rollback keeps refs with their manager
- **WHEN** `--remove-apps` names Winget and Chocolatey additions
- **THEN** rollback sends Winget refs only to Winget and Chocolatey refs only to Chocolatey

#### Scenario: Unavailable recorded backend is partial
- **WHEN** one recorded backend is unavailable but another removes its refs successfully
- **THEN** rollback reports the unavailable backend's refs as failed and preserves the successful removals as a partial result

#### Scenario: Bare rollback reverts one mixed-driver run
- **WHEN** the newest apply wrote Winget and Chocolatey generations with the same `runId`
- **THEN** rollback names the additions of both generations as apps that stay, and closes the run as one operation

#### Scenario: Undo removes the Flatpak copy that setup installed
- **WHEN** the current user's Flatpak installation has one branch of a selected app and the creation time of that branch's folder, `app/<ref>/<arch>/<branch>`, is in the window of the newest open generation that added the ref
- **THEN** undo SHALL remove the app, including if it was updated in place
- **AND** the window SHALL start at the time in the generation's run ID and end at the end of the second named by its timestamp

#### Scenario: Undo leaves a Flatpak copy it cannot attribute to the setup
- **WHEN** the folder time falls outside the window, the time or window is unavailable, or more than one user branch is installed
- **THEN** undo and its preview SHALL identify the app with `package_left`
- **AND** the ref SHALL be absent from `removedRefs`, `removedPackages` and `failedRefs`, including the recorded rollback generation's removed-package lists

#### Scenario: Undo leaves another branch of the same app
- **WHEN** the setup installed one branch of an app, and the user's installation now has only another branch, which was installed after the setup
- **THEN** undo and its preview SHALL leave the app and name it with `package_left`

#### Scenario: Undo leaves a runtime
- **WHEN** a selected ref is a runtime or an extension in the current user's installation
- **THEN** undo SHALL leave it with `package_left` and SHALL NOT count it as removed

#### Scenario: An absent user copy counts as removed
- **WHEN** a selected Flatpak app is absent from the current user's installation
- **THEN** undo SHALL count the ref as removed, including if the system installation has a copy

#### Scenario: Run undo closes when all Flatpak apps stay
- **WHEN** a run undo completes without a failure and leaves every selected Flatpak app
- **THEN** it SHALL record the completed undo with `revertsRunId` so that an older run can be undone
- **AND** an uninstall failure SHALL instead preserve the open run and report the unsuccessful ref in `failedRefs`

#### Scenario: Undo that also restores preferences checks Flatpak ownership
- **WHEN** undo selects the preferences and packages of a run
- **THEN** its package step and preview SHALL apply the same Flatpak ownership rule
