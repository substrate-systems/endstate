// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package commands contains the handler implementations for each Endstate CLI
// command. Each handler returns (data interface{}, err *envelope.Error) so that
// main.go can wrap the result in a standard envelope.
package commands

import (
	"context"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"runtime"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/backup"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/personalfiles"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// CapabilitiesData is the data payload returned by the capabilities command.
// It matches the shape defined in docs/contracts/cli-json-contract.md and
// docs/contracts/gui-integration-contract.md.
type CapabilitiesData struct {
	SupportedSchemaVersions SchemaVersionRange     `json:"supportedSchemaVersions"`
	Commands                map[string]CommandInfo `json:"commands"`
	Features                FeaturesInfo           `json:"features"`
	Platform                PlatformInfo           `json:"platform"`
	GitCommit               *string                `json:"gitCommit"`
	GitDirty                bool                   `json:"gitDirty"`
	BootstrapTimestamp      *string                `json:"bootstrapTimestamp"`
}

// SchemaVersionRange expresses the inclusive range of JSON schema versions this
// CLI supports.
type SchemaVersionRange struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

// CommandInfo describes a single supported command and the flags it accepts.
type CommandInfo struct {
	Supported bool     `json:"supported"`
	Flags     []string `json:"flags"`
}

// FeaturesInfo is the features capability map returned in the capabilities response.
type FeaturesInfo struct {
	Streaming         bool `json:"streaming"`
	ParallelInstall   bool `json:"parallelInstall"`
	ConfigModules     bool `json:"configModules"`
	JSONOutput        bool `json:"jsonOutput"`
	ManualApps        bool `json:"manualApps"`
	ProfileInspection bool `json:"profileInspection"`
	// ProfileArchives says that profile validate and inspect take a save as its archive, and that
	// plan, apply, verify and restore use the files in it.
	ProfileArchives bool `json:"profileArchives"`
	// Additions says that a save names the extensions and command-line tools that a person added, that plan and
	// apply answer for each, and that --install-added installs them.
	Additions      bool                  `json:"additions"`
	HostedBackup   HostedBackupFeature   `json:"hostedBackup"`
	Schedule       ScheduleFeature       `json:"schedule"`
	LinuxDiscovery LinuxDiscoveryFeature `json:"linuxDiscovery"`
	// DesktopSettings says whether this engine captures and restores GNOME and
	// KDE Plasma settings.
	DesktopSettings DesktopSettingsFeature `json:"desktopSettings"`
	RestoreFilter   RestoreFilterFeature   `json:"restoreFilter"`
	// CaptureNames says that the answer of capture has names, excludeId and moduleIds at each
	// app, and modulesWithoutApp, so a client can compare two answers.
	CaptureNames bool `json:"captureNames"`
	// PreviewNetworkPaths says that apply --dry-run has networkPaths, and with --show-left-out the
	// warning about secrets that do not come, so a client needs no plan beside it.
	PreviewNetworkPaths bool                 `json:"previewNetworkPaths"`
	PersonalFiles       PersonalFilesFeature `json:"personalFiles"`
}

// PersonalFilesFeature says that this engine takes the files of a person along on a disk.
type PersonalFilesFeature struct {
	Supported bool     `json:"supported"`
	Commands  []string `json:"commands"`
	Places    []string `json:"places"`
}

// RestoreFilterFeature says that --restore-filter limits everything that a restore
// writes. ManifestEntries is the word that selects what belongs to no module.
type RestoreFilterFeature struct {
	ManifestEntries string `json:"manifestEntries"`
}

// LinuxDiscoveryFeature is the complete engine-owned handshake used by a thin
// GUI. Adapters report per-host availability in capture results; this block
// advertises the discovery vocabulary compiled into the engine without probing
// or mutating the machine during the capabilities command.
type LinuxDiscoveryFeature struct {
	Supported                   bool     `json:"supported"`
	SchemaVersion               string   `json:"schemaVersion,omitempty"`
	Adapters                    []string `json:"adapters"`
	PlatformModuleSchemaVersion int      `json:"platformModuleSchemaVersion,omitempty"`
	SettingsCaptureWithoutNix   bool     `json:"settingsCaptureWithoutNix"`
	ImmutableInputs             bool     `json:"immutableInputs"`
	NixpkgsRevision             string   `json:"nixpkgsRevision,omitempty"`
	HomeManagerRevision         string   `json:"homeManagerRevision,omitempty"`
}

// DesktopSettingsFeature describes the desktop-value support of this build and
// platform. It does not look at the session: a missing session or an unproved
// desktop release is a result of the command that needs it.
type DesktopSettingsFeature struct {
	Supported bool     `json:"supported"`
	Backends  []string `json:"backends"`
}

// ScheduleFeature advertises the scheduled drift-check capability. The GUI gates
// its "Scheduled setup checks" card on this block. Additive in schema 1.x.
type ScheduleFeature struct {
	Registration schedule.Availability `json:"registration"`
	// Supported describes shared manual operations, independently of registration.
	Supported bool `json:"supported"`
	// AutoPush indicates that schedule run supports --auto-push via the
	// persisted keychain session.
	AutoPush bool `json:"autoPush"`
	// BundleManifestSupported gates feeding captured .endstate/.zip artifacts
	// into schedule enable on engines that understand bundle baselines.
	BundleManifestSupported bool `json:"bundleManifestSupported"`
}

// HostedBackupFeature is the GUI-facing capability advertisement for the
// Hosted Backup feature. The GUI gates its hosted-backup UI on this block
// (contract §11). Issuer/Audience are populated at runtime so a self-host
// configuration shows up correctly without rebuilding the engine.
type HostedBackupFeature struct {
	Supported        bool   `json:"supported"`
	MinSchemaVersion string `json:"minSchemaVersion"`
	IssuerURL        string `json:"issuerUrl"`
	Audience         string `json:"audience"`
	// ProviderKind is an additive managed-offer discriminator. GUI clients
	// must treat an absent or unknown value as ineligible for Endstate Cloud
	// invitations and subscription offers.
	ProviderKind string `json:"providerKind"`
	// Rename advertises that the engine supports `backup rename` (mutable
	// backup labels via PATCH). The GUI gates its rename affordance on this
	// so it stays hidden against an older engine.
	Rename bool `json:"rename"`
	// IfChanged advertises that the engine supports `--if-changed` on
	// `backup push` (skip upload when the manifest hash is unchanged). The
	// GUI gates its conditional auto-backup flow on this flag rather than
	// probing commands.backup.flags — contract §advertise-if-changed-capability.
	IfChanged bool `json:"ifChanged"`
}

// PlatformInfo describes the host operating system and available package manager
// drivers.
type PlatformInfo struct {
	OS      string   `json:"os"`
	Drivers []string `json:"drivers"`
}

// RunCapabilities executes the capabilities command and returns the data payload.
// It never fails; any future dynamic enrichment (git SHA, bootstrap timestamp)
// that errors is silently omitted so the handshake always succeeds.
func RunCapabilities() (interface{}, *envelope.Error) {
	data := CapabilitiesData{
		SupportedSchemaVersions: SchemaVersionRange{
			Min: "1.0",
			Max: "1.0",
		},
		Commands: map[string]CommandInfo{
			"capabilities": {
				Supported: true,
				Flags:     []string{"--json"},
			},
			"apply": {
				Supported: true,
				Flags:     []string{"--manifest", "--choices", "--expect-manifest-hash", "--dry-run", "--show-left-out", "--enable-restore", "--restore-filter", "--restore-target", "--only", "--install-added", "--bootstrap-backends", "--no-bootstrap", "--json", "--events"},
			},
			"verify": {
				Supported: true,
				Flags:     []string{"--manifest", "--choices", "--only", "--no-restore", "--restore-filter", "--json", "--events"},
			},
			"capture": {
				Supported: true,
				Flags:     []string{"--profile", "--out", "--name", "--sanitize", "--portable", "--update", "--include-runtimes", "--include-store-apps", "--exclude-store-apps", "--minimize", "--manifest", "--json", "--events", "--pin", "--driver", "--only", "--exclude", "--without-kept", "--share"},
			},
			"plan": {
				Supported: true,
				Flags:     []string{"--manifest", "--choices", "--only", "--restore-filter", "--show-left-out", "--target", "--json", "--events"},
			},
			"native": {
				Supported: runtime.GOOS == "linux",
				Flags:     []string{"--ref", "--run-id", "--dry-run", "--approve", "--json"},
			},
			"catalog-plan": {
				Supported: true,
				Flags:     []string{"--bundle", "--json", "--events"},
			},
			"restore": {
				Supported: true,
				Flags:     []string{"--manifest", "--restore-filter", "--restore-target", "--json", "--events"},
			},
			"report": {
				Supported: true,
				Flags:     []string{"--run-id", "--latest", "--last", "--json"},
			},
			"doctor": {
				Supported: true,
				Flags:     []string{"--json"},
			},
			"scan": {
				Supported: true,
				Flags:     []string{"--manifest", "--json", "--events"},
			},
			"updates": {
				Supported: true,
				Flags:     []string{"--json", "--events"},
			},
			"install-updates": {
				Supported: true,
				Flags:     []string{"--from", "--only", "--dry-run", "--stop-file", "--json", "--events"},
			},
			"saves": {
				Supported: true,
				Flags:     []string{"--from", "--locked", "--local-only", "--by-hand", "--id", "--to", "--dry-run", "--json", "--events"},
			},
			"lock": {
				Supported: true,
				Flags:     []string{"--from", "--out", "--json"},
			},
			"unlock": {
				Supported: true,
				Flags:     []string{"--from", "--out", "--json"},
			},
			"profile": {
				Supported: true,
				Flags:     []string{"--json"},
			},
			"bootstrap": {
				Supported: true,
				Flags:     []string{"--json"},
			},
			"export-config": {
				Supported: true,
				Flags:     []string{"--manifest", "--export", "--dry-run", "--json", "--events"},
			},
			"validate-export": {
				Supported: true,
				Flags:     []string{"--manifest", "--export", "--json", "--events"},
			},
			"revert": {
				Supported: true,
				Flags:     []string{"--dry-run", "--skip-pending", "--json", "--events"},
			},
			"backup": {
				Supported: true,
				Flags:     []string{"--email", "--backup-id", "--version-id", "--profile", "--name", "--if-changed", "--to", "--confirm", "--json", "--events"},
			},
			"account": {
				Supported: true,
				Flags:     []string{"--confirm", "--json"},
			},
			"schedule": {
				Supported: true,
				Flags:     []string{"--save-changes", "--if-due", "--manifest", "--interval", "--time", "--auto-push", "--backup-id", "--artifact-sha256", "--confirm", "--root", "--state-root", "--json"},
			},
			"rollback": {Supported: true, Flags: []string{"--to", "--run-id", "--remove-apps", "--enable-restore", "--dry-run", "--confirm", "--events", "--json"}},
			"rebuild": {
				Supported: true,
				Flags:     []string{"--from", "--choices", "--dry-run", "--confirm", "--no-restore", "--restore-filter", "--restore-target", "--bootstrap-backends", "--no-bootstrap", "--json", "--events", "--only", "--install-added"},
			},
			"import": {
				Supported: true,
				Flags:     []string{"--from", "--path", "--out", "--pin", "--json"},
			},
			"files": {
				Supported: true,
				Flags:     []string{"--path", "--quick", "--disk", "--disk-id", "--only", "--add", "--setup", "--setup-record", "--from", "--to", "--run-id", "--dry-run", "--json", "--events"},
			},
			"version": {
				Supported: true,
				Flags:     []string{"--json"},
			},
		},
		Features: FeaturesInfo{
			Streaming:         false,
			ParallelInstall:   true,
			ConfigModules:     true,
			JSONOutput:        true,
			ManualApps:        true,
			ProfileInspection: true,
			ProfileArchives:   true,
			Additions:         true,
			HostedBackup: HostedBackupFeature{
				Supported:        true,
				MinSchemaVersion: "1.0",
				IssuerURL:        backup.IssuerURL(),
				Audience:         backup.Audience(),
				ProviderKind:     backup.ProviderKind(),
				Rename:           true,
				IfChanged:        true,
			},
			Schedule: ScheduleFeature{
				Supported:               schedule.ManualSupported(),
				Registration:            scheduleRegistrationAvailability(),
				AutoPush:                true,
				BundleManifestSupported: true,
			},
			LinuxDiscovery:  linuxDiscoveryFeatureFor(runtime.GOOS),
			DesktopSettings: desktopSettingsFeatureFor(runtime.GOOS),
			RestoreFilter:   RestoreFilterFeature{ManifestEntries: manifestEntriesWord},
			CaptureNames:    true,

			PreviewNetworkPaths: true,
			PersonalFiles: PersonalFilesFeature{Supported: true, Commands: []string{"places", "scan", "copy", "restore", "undo"},
				Places: personalfiles.PlaceIDs()},
		},
		Platform:           platformInfoFor(runtime.GOOS),
		GitCommit:          nil,
		GitDirty:           false,
		BootstrapTimestamp: nil,
	}

	return data, nil
}

func desktopSettingsFeatureFor(goos string) DesktopSettingsFeature {
	if goos != "linux" {
		return DesktopSettingsFeature{Backends: []string{}}
	}
	return DesktopSettingsFeature{Supported: true, Backends: []string{"gsettings", "kconfig"}}
}

func linuxDiscoveryFeatureFor(goos string) LinuxDiscoveryFeature {
	feature := LinuxDiscoveryFeature{Adapters: []string{}}
	if goos != "linux" {
		return feature
	}
	feature.Supported = true
	feature.SchemaVersion = discovery.SchemaVersion
	feature.PlatformModuleSchemaVersion = 3
	feature.SettingsCaptureWithoutNix = true
	feature.Adapters = []string{
		(discovery.RealizerInventoryAdapter{}).ID(),
		(discovery.NixUserProfileAdapter{}).ID(),
		(discovery.DebianAdapter{}).ID(),
		(discovery.RPMAdapter{}).ID(),
		(discovery.ZypperAdapter{}).ID(),
		(discovery.ArchAdapter{}).ID(),
		(discovery.FlatpakAdapter{}).ID(),
		(discovery.DesktopAdapter{}).ID(),
		(discovery.HomeManagerAdapter{}).ID(),
		(discovery.CatalogConfigAdapter{}).ID(),
		(discovery.CatalogExecutableAdapter{}).ID(),
	}
	if inputs, err := releaseinputs.Load(); err == nil {
		feature.ImmutableInputs = true
		feature.NixpkgsRevision = inputs.Nixpkgs.Revision
		feature.HomeManagerRevision = inputs.HomeManager.Revision
	}
	return feature
}

// platformInfoFor builds the capabilities PlatformInfo for the given OS. The OS
// string and available drivers are derived dynamically so the handshake
// reflects the host rather than a fixed Windows/winget literal.
func platformInfoFor(goos string) PlatformInfo {
	return PlatformInfo{OS: goos, Drivers: driversFor(goos)}
}

// driversFor returns the statically supported package backends in registry
// order. It deliberately does not resolve a backend factory or probe installed
// executables: capabilities advertises engine support, not current machine state.
func driversFor(goos string) []string {
	return platformBackendsFor(goos).SupportedNames()
}

func scheduleRegistrationAvailability() schedule.Availability {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	availability := scheduleRegistrarFn().Availability(ctx, nil)
	// Enable refuses an executable that runs from an AppImage mount before it
	// touches the scheduler, so the handshake reports that refusal up front.
	if exePath, err := scheduleExecutableFn(); err == nil {
		if refusal := scheduleEphemeralExecutableError(exePath); refusal != nil {
			availability.Supported = false
			availability.Reason = scheduleEphemeralExecutableReason
			availability.Detail = refusal.Message
			availability.Remedy = refusal.Remediation
		}
	}
	return availability
}
