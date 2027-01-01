// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package driver

import "context"

// Status and reason of an UpdateResult, in the words of `install-updates`. StatusPresent,
// StatusSkipped, StatusFailed and ReasonCancelledByUser are the others.
const (
	StatusUpdated = "updated"

	ReasonAlreadyCurrent     = "already_current"
	ReasonHeldByManager      = "held_by_package_manager"
	ReasonAppOpen            = "app_open"
	ReasonNotInstalled       = "not_installed"
	ReasonNotSupported       = "not_supported"
	ReasonNotOffered         = "not_offered"
	ReasonNewVersionUnknown  = "new_version_unknown" // nobody can say what the update would install
	ReasonUnreachable        = "unreachable"
	ReasonNeedsAdministrator = "needs_administrator"
	ReasonNeedsAppPermission = "needs_app_permission" // macOS lets a program change other apps only when the person allows it
	ReasonBlockedByPolicy    = "blocked_by_policy"
	ReasonDiskFull           = "disk_full"
	ReasonInstallerBusy      = "installer_busy"
	ReasonRebootRequired     = "reboot_required"
	ReasonNotAvailable       = "not_available"
	ReasonVersionUnchanged   = "version_unchanged"
	ReasonUpdateByHand       = "update_by_hand"        // the old version cannot be removed without a question that nobody sees
	ReasonInstallerClosed    = "installer_closed"      // it had each permission that it needs
	ReasonClosedOrNotAllowed = "closed_or_not_allowed" // the exit code is the same for both
	ReasonVersionNotRead     = "version_not_read"      // so nothing was started
	ReasonUpdateFailed       = "update_failed"
)

// Updater is an optional interface of a package driver. Update brings one installed app to one
// version, and to no other. A package manager without exact versions takes its newest build. The status is
// StatusUpdated only when the app was seen with another version or build afterwards. The error
// explains StatusFailed for a log, without text of the package manager. The end of ctx stops
// questions, but never an update that has started: half an installation can break the app.
type Updater interface {
	// Installed reads the version of each copy of one app directly before its update. It gives none
	// when the app is not installed, and can contact a source of packages.
	Installed(ctx context.Context, ref string) ([]string, error)
	Update(ctx context.Context, request UpdateRequest) (UpdateResult, error)
}

// UpdateRequest names one app, the version that it gets, and what Installed gave for it.
type UpdateRequest struct {
	Ref       string
	Version   string
	Installed []string
	Watch     UpdateWatch
}

// UpdateWatch lets the caller follow the programs that an update starts. Each function can be nil.
type UpdateWatch struct {
	// Asking comes before a permission window that the driver opens itself. Windows gives a process
	// only after the answer.
	Asking func()
	// Starting comes directly before the start of a program that asks nobody, or that asks by itself.
	Starting func()
	// Started comes with the process of each program that changes the computer.
	Started func(process int)
	// Ended comes when that program has ended, before anybody reads its result. An installer that it
	// left behind can still work then, and the driver goes on when the function returns.
	Ended func()
}

// Ask calls Asking.
func (w UpdateWatch) Ask() {
	if w.Asking != nil {
		w.Asking()
	}
}

// Prepare calls Starting.
func (w UpdateWatch) Prepare() {
	if w.Starting != nil {
		w.Starting()
	}
}

// Start calls Started.
func (w UpdateWatch) Start(process int) {
	if w.Started != nil {
		w.Started(process)
	}
}

// End calls Ended.
func (w UpdateWatch) End() {
	if w.Ended != nil {
		w.Ended()
	}
}

// UpdateResult says how the update of one app ended.
type UpdateResult struct {
	Status         string
	Reason         string
	Version        string // the version that the app was seen with last, empty when a program ran and nobody could look after it
	RebootRequired bool
	// Begun says that the package manager had begun to change the app when something failed. Its list can then name a
	// version that is not there any more.
	Begun bool
}

// StateReader is an optional interface of a package driver. States reads the installed apps, by
// their name in lower case, from lists of this computer. It contacts no source of packages.
type StateReader interface {
	States(ctx context.Context) (map[string]AppState, error)
}

// AppState is one installed app.
type AppState struct {
	Name      string
	Versions  []string // of each copy
	Open      bool
	OpenKnown bool
	// NeedsPermission says that an update of the app asks for the rights of an administrator.
	NeedsPermission bool
	// NoPermission says that nobody can give them here. The package manager could take parts of the app away before it
	// fails, so such an update does not start.
	NoPermission bool
	// ByHand says that the engine does not know what an update of the app does, so none starts.
	ByHand bool
	// MayNeedPermission says that nobody knows beforehand whether the update asks for them.
	MayNeedPermission bool
}
