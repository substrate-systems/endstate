// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// captureReasons gives every diagnostic of a config set its public reason.
// TestEveryCaptureCauseHasAReason fails for a code that is not here.
var captureReasons = map[string]string{
	modules.GenerationUnknown:      bundle.CaptureReasonVersionNotSupported,
	modules.GenerationAmbiguous:    bundle.CaptureReasonVersionNotSupported,
	CapturePlanningNoCapture:       bundle.CaptureReasonNotSupported,
	CapturePlanningDiscoveryFailed: bundle.CaptureReasonFailed,
	CapturePlanningSelectionFailed: bundle.CaptureReasonFailed,

	bundle.ConfigCaptureInvalidPlan:          bundle.CaptureReasonFailed,
	bundle.ConfigCaptureUnsafePath:           bundle.CaptureReasonUnsafeLocation,
	bundle.ConfigCaptureMissingRequired:      bundle.CaptureReasonRequiredFileMissing,
	bundle.ConfigCaptureDestinationCollision: bundle.CaptureReasonFailed,
	bundle.ConfigCaptureLinkUnsupported:      bundle.CaptureReasonUnsafeLocation,
	bundle.ConfigCaptureIO:                   bundle.CaptureReasonNotReadable,
	bundle.ConfigCaptureRegistryUnsupported:  bundle.CaptureReasonNotSupported,
	bundle.ConfigCaptureContentPolicy:        bundle.CaptureReasonNotSupported,
	bundle.CaptureBundleDiagnosticEmpty:      bundle.CaptureReasonNotFound,
	bundle.CaptureBundleDiagnosticFailed:     bundle.CaptureReasonFailed,

	// These concern Endstate's own copy, after the settings were read.
	bundle.IntegrityUnsafePath:           bundle.CaptureReasonFailed,
	bundle.IntegrityLinkUnsupported:      bundle.CaptureReasonFailed,
	bundle.IntegrityNotRegular:           bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadMissing:       bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadExtra:         bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadSizeMismatch:  bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadHashMismatch:  bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadDuplicate:     bundle.CaptureReasonFailed,
	bundle.IntegrityPayloadInvalidEntry:  bundle.CaptureReasonFailed,
	bundle.IntegritySnapshotMissing:      bundle.CaptureReasonFailed,
	bundle.IntegritySnapshotHashMismatch: bundle.CaptureReasonFailed,
	bundle.IntegritySnapshotConflict:     bundle.CaptureReasonFailed,
}

// captureReasonOrder decides which reason an entry shows when its settings were
// left out for several: first what the person can act on.
var captureReasonOrder = []string{
	bundle.CaptureReasonAccountBound,
	bundle.CaptureReasonDuplicateSettings,
	bundle.CaptureReasonNoRestore,
	bundle.CaptureReasonNotReadable,
	bundle.CaptureReasonRequiredFileMissing,
	bundle.CaptureReasonUnsafeLocation,
	bundle.CaptureReasonVersionNotSupported,
	bundle.CaptureReasonNotSupported,
	bundle.CaptureReasonWithheld,
	bundle.CaptureReasonFailed,
	bundle.CaptureReasonNotFound,
}

// captureModuleReason returns the one reason of a module's entry. diagnostics
// are those of its config sets, and plainReason is that of its plain files. An entry that
// was saved has none for a set that this computer does not have: nothing was
// lost. An entry that was not saved always has one.
func captureModuleReason(status, plainReason string, diagnostics []bundle.CaptureBundleDiagnostic) string {
	reasons := []string{plainReason}
	for _, diagnostic := range diagnostics {
		// Without a capture ID the catalogue refused another file with this module
		// ID, unless the search for the app's copies itself failed.
		if diagnostic.CaptureID == "" && diagnostic.Code != CapturePlanningDiscoveryFailed {
			continue
		}
		reason := captureReasons[diagnostic.Code]
		if diagnostic.Withheld {
			reason = bundle.CaptureReasonWithheld
		}
		if reason == "" {
			reason = bundle.CaptureReasonFailed
		}
		reasons = append(reasons, reason)
	}
	for _, reason := range captureReasonOrder {
		if !slices.Contains(reasons, reason) || status == CaptureConfigStatusCaptured && reason == bundle.CaptureReasonNotFound {
			continue
		}
		return reason
	}
	if status == CaptureConfigStatusCaptured {
		return ""
	}
	return bundle.CaptureReasonNotFound
}
