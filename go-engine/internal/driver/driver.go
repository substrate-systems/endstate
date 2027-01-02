// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package driver defines the abstract Driver interface used by all package
// manager adapters (e.g. winget) in the Endstate engine.
package driver

import "context"

// Status values for InstallResult. These match the item-event status values
// defined in the Endstate event contract v1.
const (
	// StatusInstalled means the package was freshly installed this run.
	StatusInstalled = "installed"
	// StatusPresent means the package was already present; nothing was done.
	StatusPresent = "present"
	// StatusSkipped means the package was intentionally skipped (filtered, etc.).
	StatusSkipped = "skipped"
	// StatusFailed means the installation attempt failed.
	StatusFailed = "failed"
)

// Reason values for InstallResult. These match the reason codes defined in the
// Endstate event contract v1.
const (
	// ReasonAlreadyInstalled means the package was detected before install was attempted.
	ReasonAlreadyInstalled = "already_installed"
	// ReasonInstallFailed means winget returned a non-zero, non-already-installed exit code.
	ReasonInstallFailed = "install_failed"
	// ReasonNotFound means the source has no package with this name.
	ReasonNotFound = "not_found"
	// ReasonUserDenied means heuristic output analysis detected a cancellation.
	// NOTE: per event-contract.md this detection is unreliable — winget provides
	// no standardised exit code for user cancellation.
	ReasonUserDenied = "user_denied"
	// ReasonCancelledByUser means the install was aborted because the user
	// declined or dismissed an elevation/permission prompt (e.g. UAC). Unlike
	// ReasonUserDenied this is derived from a documented allowlist of Windows/MSI
	// and winget exit codes — deterministic, not heuristic text matching. The
	// status stays "failed" (an install did not complete); the reason lets a
	// consumer present a calm "you cancelled this" instead of a scary failure.
	ReasonCancelledByUser = "cancelled_by_user"
	// ReasonMissing means the package was not detected during a verify check.
	ReasonMissing = "missing"
	// ReasonFiltered means the package was excluded by a filter/policy.
	ReasonFiltered = "filtered"
	// ReasonVersionDrift means the package is installed but at a version that
	// differs from the one declared by the manifest (a verify failure distinct
	// from "missing"). Only evaluated for apps that declare a version.
	ReasonVersionDrift = "version_drift"
	// ReasonConfigDrift means the active home-manager generation differs from the
	// most-recently recorded one: the configuration has drifted from the declared
	// state. Only evaluated on the realizer path when the manifest declares a
	// home-manager input.
	ReasonConfigDrift = "config_drift"
)

// InstallResult is returned by Driver.Install and carries the outcome of a
// single package installation attempt.
type InstallResult struct {
	// AddedOnFailure records a verified new package despite a failed transaction.
	AddedOnFailure bool
	// Status is one of the Status* constants above.
	Status string
	// Reason is one of the Reason* constants above, or empty when not applicable.
	Reason string
	// Message is a human-readable description of what happened.
	Message string
	// Tap is the Homebrew tap that the package came from, when the reference has none and
	// it is not Homebrew's own.
	Tap string
	// RebootRequired is true when the package manager completed successfully but
	// reported that Windows must reboot before the change is fully effective.
	RebootRequired bool
}

// Driver is the interface that all package-manager adapters must implement.
// Each driver wraps one package manager (e.g. winget) and exposes detection
// and installation capabilities in a uniform way.
type Driver interface {
	// Name returns the stable driver identifier (e.g. "winget").
	Name() string
	// Detect reports whether the package identified by ref is currently
	// installed on the system.  The second return value is the human-readable
	// display name extracted from the package manager output (empty string
	// when unavailable or package is not installed).  It returns a non-nil
	// error only for infrastructure failures (e.g. the tool binary is
	// missing); a package that is simply not installed returns (false, "", nil).
	Detect(ref string) (bool, string, error)
	// Install attempts to install the package identified by ref.  It never
	// returns a non-nil error for an expected failure (e.g. package not found);
	// those cases are encoded in InstallResult.  A non-nil error signals an
	// infrastructure problem (e.g. the driver binary is unavailable).
	Install(ref string) (*InstallResult, error)
}

// SourceDriver is implemented by package managers whose repositories are part
// of package identity. Callers use these methods whenever a manifest preserves
// a source; the core Driver interface remains backward compatible.
type SourceDriver interface {
	DetectSource(ref, source string) (bool, string, error)
	InstallSource(ref, source string) (*InstallResult, error)
}

// GroupChanger is a driver whose changes need the rights of an administrator. Together names the packages
// that the caller installs or removes next, each with a call of its own. The first of these calls can then
// change them all, so that the person answers one permission window.
type GroupChanger interface {
	Together(refs []string)
}

// Status values for UninstallResult.
const (
	// StatusUninstalled means the package was uninstalled this call.
	StatusUninstalled = "uninstalled"
	// StatusAbsent means the package was already not installed (a successful
	// no-op for rollback idempotency).
	StatusAbsent = "absent"
	// StatusLeft means that the installed package is not the one that the reference
	// means, or that nobody can say so. It stays, and Message says why.
	StatusLeft = "left"
	// StatusFailed (defined above) is reused for an uninstall that failed.
)

// UninstallResult is returned by Uninstaller.Uninstall and carries the outcome
// of a single package uninstall attempt.
type UninstallResult struct {
	// Status is one of StatusUninstalled, StatusAbsent, StatusLeft, or StatusFailed.
	Status string
	// Message is a human-readable description of what happened.
	Message string
	// Refused: Windows, or Homebrew on a Mac, asked for the rights of an administrator and did not get them. On a Mac the
	// package can be gone all the same, and parts of it stay.
	Refused bool
}

// Uninstaller is an optional interface that drivers can implement to remove a
// package. Callers type-assert their Driver to Uninstaller, exactly like
// BatchDetector; a driver that does not implement it has no uninstall path (and
// therefore no best-effort rollback). It is deliberately kept off the core
// Driver interface so install and uninstall stay distinct capabilities.
type Uninstaller interface {
	// Uninstall removes the package identified by ref. It returns a non-nil
	// error only for an infrastructure failure (e.g. the tool binary is
	// missing); an already-absent package is reported as StatusAbsent, not an
	// error, and a refused/failed uninstall is reported as StatusFailed.
	Uninstall(ref string) (*UninstallResult, error)
}

// SourceUninstaller is an optional interface of a driver that starts the uninstallers of the makers. Such an
// uninstaller can wait for the person, or go on after its package manager. So the caller follows it with watch,
// and asks Copies whether the app is gone.
type SourceUninstaller interface {
	UninstallSource(ref, source string, watch UpdateWatch) (*UninstallResult, error)
	// Copies reads the version of each installed copy of one app. It gives none, and no error, only for an app
	// that is not installed.
	Copies(ctx context.Context, ref, source string) ([]string, error)
}

// VersionedInstaller is an optional interface that drivers can implement to
// install a specific version of a package (version pinning). Callers
// type-assert their Driver to VersionedInstaller, exactly like BatchDetector /
// Uninstaller; a driver that does not implement it has no pinning path and the
// caller falls back to Install (latest). It is kept off the core Driver
// interface so pinning stays an opt-in capability that not every backend needs.
type VersionedInstaller interface {
	// InstallVersion installs the exact given version of the package identified
	// by ref. It follows Install's contract: a non-nil error signals an
	// infrastructure problem (e.g. the tool binary is missing); an expected
	// failure — including the requested version being unavailable — is encoded
	// in InstallResult as StatusFailed/ReasonInstallFailed.
	InstallVersion(ref, version string) (*InstallResult, error)
	// ReinstallVersion force-reinstalls the exact given version over an already-
	// installed (drifted) one — the convergence step of `apply --repin`. It is
	// InstallVersion plus a force flag, so a package installed at a different
	// version is changed to the declared version rather than reported as already
	// installed. Same failure contract as InstallVersion.
	ReinstallVersion(ref, version string) (*InstallResult, error)
}

type SourceVersionedInstaller interface {
	InstallVersionSource(ref, version, source string) (*InstallResult, error)
	ReinstallVersionSource(ref, version, source string) (*InstallResult, error)
}

// DetectResult holds the outcome of a batch detection check for a single ref.
type DetectResult struct {
	// Installed is true if the package is currently installed.
	Installed bool
	// DisplayName is the human-readable name from the package manager output.
	DisplayName string
	// Version is the installed version reported by the package manager, or ""
	// when the manager exposes none (best-effort capture).
	Version string
	// Err is set when the package manager did not say whether this package is
	// installed. Installed is false then, and does not mean "missing".
	Err error
}

// BatchDetector is an optional interface that drivers can implement to detect
// multiple packages in a single operation. Callers should type-assert their
// Driver to BatchDetector; if unsupported, fall back to per-ref Detect calls.
type BatchDetector interface {
	// DetectBatch checks multiple refs at once. Returns a map of ref →
	// DetectResult. A ref absent from the map means not installed, unless the
	// call has an error.
	DetectBatch(refs []string) (map[string]DetectResult, error)
}

type SourceBatchDetector interface {
	DetectBatchSource(refs []string, source string) (map[string]DetectResult, error)
}

// InstalledPackage is the package-manager-neutral record returned by installed
// package enumeration. Ref is the stable manager-specific package identifier;
// DisplayName and Version are best-effort evidence exposed by that manager.
type InstalledPackage struct {
	Ref                        string
	DisplayName                string
	Version                    string
	Source                     string
	InventoryLocalIdentifiers  []string
	InventoryRelationshipKnown bool
	// StorePackage is the full name that Windows gives to an installed app package, when the manager reports it.
	StorePackage string
	// Dependency is true for a package that is there only because another one needs it.
	Dependency bool
	// TapUnknown is true for a Cask that Homebrew cannot read, so that it does not say which tap the Cask is from.
	// DisplayName and Ref have the token alone then, and another computer can have another app under it.
	TapUnknown bool
	// FormerRefs are the references that a renamed Cask had before, each with the tap of Ref. A save can have one.
	FormerRefs []string
	// Unreadable is true for a package that is on the computer and that the manager could not read. Only
	// its Ref is known then.
	Unreadable bool
}

// InstalledEnumerator is an optional driver capability for capture. It reports
// the manager's installed-package ledger without applying cross-manager
// deduplication or changing the manager's configured sources.
type InstalledEnumerator interface {
	EnumerateInstalled() ([]InstalledPackage, error)
}

// TimedEnumerator is an optional capability of an InstalledEnumerator: reading the
// ledger with an end. When ctx ends, it ends the package manager with everything
// that this started. What it returns then can lack a part.
type TimedEnumerator interface {
	EnumerateInstalledWithin(ctx context.Context) ([]InstalledPackage, error)
}

// EnumerateInstalled reads the ledger of e, and only until the deadline of ctx if it has one.
func EnumerateInstalled(ctx context.Context, e InstalledEnumerator) ([]InstalledPackage, error) {
	timed, ok := e.(TimedEnumerator)
	if _, limited := ctx.Deadline(); !ok || !limited {
		return e.EnumerateInstalled()
	}
	installed, err := timed.EnumerateInstalledWithin(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return installed, err
}
