// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package planner

import (
	"fmt"
	"strings"
)

// ProjectConfigResolution creates the portable, envelope-facing result for a
// plan set. It may be called again after execution changes Reason or Status;
// presentation is always re-authored from the current machine state.
func ProjectConfigResolution(set PlanSet) ConfigResolution {
	projected := set.Resolution

	if hasSourceFacts(set.Source) {
		projected.CaptureID = set.Source.CaptureID
		projected.ModuleID = set.Source.ModuleID
		projected.ConfigSetID = set.Source.ConfigSetID
		projected.SourcePlatform = sourceCapturePlatform(set.Source)
		projected.SourceGeneration = set.Source.Generation
		projected.SourceGenerationFingerprint = set.Source.GenerationFingerprint
		projected.CaptureModuleRevision = set.Source.ModuleRevision
	}
	projected.SourceInstance = nil
	projected.SourceInstanceID = ""
	if set.Source.Instance.ID != "" {
		source := set.Source.Instance
		projected.SourceInstance = &source
		projected.SourceInstanceID = source.ID
	}

	projected.TargetCandidates = make([]TargetInstance, len(set.TargetInstances))
	for index, target := range set.TargetInstances {
		target.Root = ""
		projected.TargetCandidates[index] = target
	}
	projected.MigrationPath = append([]string{}, set.Resolution.MigrationPath...)
	projected.ResolvedTargets = append([]string{}, set.Resolution.ResolvedTargets...)
	if projected.Resolution == ResolutionLegacyUnverified {
		projected.SourceInstance = nil
		projected.SourceInstanceID = ""
		projected.TargetInstanceID = ""
		projected.TargetCandidates = []TargetInstance{}
		projected.SourcePlatform = ""
		projected.TargetPlatform = ""
		projected.SourceGeneration = ""
		projected.SourceGenerationFingerprint = ""
		projected.TargetGeneration = ""
		projected.MigrationPath = []string{}
		projected.CaptureModuleRevision = ""
		projected.RestoreModuleRevision = ""
	}
	if projected.Reason != nil {
		reason := *projected.Reason
		projected.Reason = &reason
	}

	if projected.Reason != nil && *projected.Reason != ReasonAlreadyUpToDate {
		projected.FolderVersion = "" // the settings are not in the folder
	}

	projected.Label = resolutionLabel(projected.Resolution)
	switch {
	case projected.Reason != nil && (*projected.Reason == ReasonOtherVersionChosen || *projected.Reason == ReasonOnlyAnotherFolderFits ||
		*projected.Reason == ReasonFirstStartNeeded):
		projected.Label = "Not restored"
	case projected.Resolution == ResolutionDirect && projected.OtherVersion != "":
		projected.Label = "Other version"
	}
	projected.Message, projected.Remediation = resolutionPresentation(projected)
	if projected.Reason == nil && set.Source.Message != "" {
		projected.Message = set.Source.Message
	}
	if set.CauseDetail != "" && projected.Reason != nil {
		switch *projected.Reason {
		case ReasonTargetDetectionFailed, ReasonDesktopChangeRefused, ReasonStagingValidationFailed:
			projected.Message += " Cause: " + set.CauseDetail
		case ReasonUnknownGeneration, ReasonMappedTargetIncompatible, ReasonRecoveryRequired, ReasonSettingConflict, ReasonHomeFilesWouldBeRemoved, ReasonConfigSetMissing,
			ReasonOtherVersionChosen, ReasonOnlyAnotherFolderFits, ReasonFirstStartNeeded, ReasonLinkedAppProtected:
			projected.Message = set.CauseDetail
		}
	}
	if set.ExecutionDetail != "" && projected.Reason != nil && *projected.Reason == ReasonSettingsStrategyUnavailable {
		projected.Message += " " + set.ExecutionDetail
	}
	if set.ExecutionRemediation != "" {
		projected.Remediation = presentationRemediation(set.ExecutionRemediation)
	}
	if projected.OtherFolders != "" {
		projected.Message += " " + projected.OtherFolders
	}
	if projected.OtherFoldersRemedy != "" {
		remedy := projected.OtherFoldersRemedy
		if projected.Remediation != nil {
			remedy = *projected.Remediation + " " + remedy
		}
		projected.Remediation = &remedy
	}
	return projected
}

func hasSourceFacts(source SourceCapture) bool {
	return source.CaptureID != "" || source.ModuleID != "" || source.ConfigSetID != "" ||
		source.Instance.ID != "" || source.Generation != "" || source.GenerationFingerprint != "" ||
		source.ModuleRevision != ""
}

func resolutionLabel(resolution Resolution) string {
	switch resolution {
	case ResolutionDirect:
		return "Compatible"
	case ResolutionMigrate:
		return "Will be upgraded"
	case ResolutionIncompatible:
		return "Not supported"
	case ResolutionUnknown, ResolutionLegacyUnverified:
		return "Compatibility unknown"
	default:
		return "Compatibility unknown"
	}
}

func resolutionPresentation(resolution ConfigResolution) (string, *string) {
	if resolution.Reason != nil {
		if message, remediation, known := reasonPresentation(*resolution.Reason); known {
			return message, remediation
		}
	}

	switch resolution.Resolution {
	case ResolutionDirect:
		if resolution.OtherVersion != "" {
			return resolution.OtherVersion, nil
		}
		return "Settings are compatible with the selected target.", nil
	case ResolutionMigrate:
		if resolution.SourceGeneration != "" && resolution.TargetGeneration != "" {
			return strings.TrimSpace(fmt.Sprintf("Settings will be upgraded from %s to %s before restore. %s",
				resolution.SourceGeneration, resolution.TargetGeneration, resolution.OtherVersion)), nil
		}
		return "Settings will be upgraded before restore.", nil
	case ResolutionIncompatible:
		return "These settings cannot be restored to the selected target.",
			presentationRemediation("Choose a compatible target version or restore without these settings.")
	case ResolutionLegacyUnverified:
		return "The compatibility of these settings could not be verified.",
			presentationRemediation("Review these settings and enable restore only if you trust this backup.")
	case ResolutionUnknown:
		return "Settings compatibility could not be verified.",
			presentationRemediation("Review the compatibility details or choose another detected target.")
	default:
		return "Settings compatibility could not be verified.",
			presentationRemediation("Review the compatibility details before restoring.")
	}
}

func reasonPresentation(reason ResolutionReason) (string, *string, bool) {
	message := ""
	remediation := ""
	switch reason {
	case ReasonUnknownGeneration:
		message = "The target version does not match a known configuration generation."
		remediation = "Install or select a supported target version, or update the module catalog."
	case ReasonAmbiguousGeneration:
		message = "The target version matches more than one configuration generation."
		remediation = "Update the module catalog so the target version matches exactly one generation."
	case ReasonDowngradeUnsupported:
		message = "Settings cannot be restored to an older configuration generation."
		remediation = "Choose a target with the same or a newer supported configuration generation."
	case ReasonPlatformMappingMissing:
		message = "No supported mapping exists between the source and target platforms."
		remediation = "Restore on the source platform or add a reviewed cross-platform mapping."
	case ReasonMigrationPathMissing:
		message = "No supported migration path exists between the source and target generations."
		remediation = "Choose a compatible target version or add a reviewed forward migration to the module catalog."
	case ReasonAmbiguousTargetInstance:
		message = "More than one compatible target instance was detected."
		remediation = "Choose the version that gets the settings with --restore-target <captureId>=<targetInstanceId>, then retry."
	case ReasonTargetNotDetected:
		message = "No target instance was detected for these settings."
		remediation = "Install the application and start it once, or select a detected target, then retry."
	case ReasonMappedTargetNotDetected:
		message = "The selected target instance is no longer detected."
		remediation = "Refresh detection and select an available target instance."
	case ReasonMappedTargetIncompatible:
		message = "The selected target instance is not compatible with these settings."
		remediation = "Select a compatible target instance."
	case ReasonTargetCollision:
		message = "This config set overlaps another selected restore target."
		remediation = "Restore only one of the colliding config sets or change the target selection."
	case ReasonPayloadIntegrityFailed:
		message = "The captured settings payload failed integrity verification."
		remediation = "Create a new backup or use an untampered backup."
	case ReasonUnsupportedModuleSchema:
		message = "The current engine cannot safely interpret this module schema."
		remediation = "Update Endstate or use a module schema supported by this engine."
	case ReasonCatalogModuleMissing:
		message = "The current module catalog does not contain this application module."
		remediation = "Install or update the module catalog, then retry."
	case ReasonConfigSetMissing:
		message = "This version of Endstate does not know these settings, so it does not restore them."
		remediation = "Update Endstate. If it still does not know them, set them in the app itself. The saved files stay in the setup."
	case ReasonSourceGenerationUnknown:
		message = "The current module does not recognize the captured configuration generation."
		remediation = "Update the module catalog with the captured generation history."
	case ReasonSourceGenerationDefinitionChanged:
		message = "The captured generation fingerprint is not accepted by the current module."
		remediation = "Use a catalog that accepts this historical fingerprint or create a new backup."
	case ReasonAppRunning:
		message = "The application must be closed before these settings can be restored."
		remediation = "Close the application and retry."
	case ReasonProcessObservationFailed:
		message = "Endstate could not read the list of running apps, so it cannot tell whether the application is closed."
		remediation = "Close the application and retry."
	case ReasonRecoveryRequired:
		message = "A previous config restore requires recovery before new changes can begin."
		remediation = "Review the recovery failure, restore a safe state, and retry."
	case ReasonRestoreFiltered:
		message = "This config set was excluded by the restore filter."
		remediation = "Change the restore filter to include this module and retry."
	case ReasonRestoreNotEnabled:
		message = "Settings restore is not enabled for this invocation."
		remediation = "Enable settings restore and retry."
	case ReasonTargetDetectionFailed:
		message = "Target detection failed, so compatibility could not be determined."
		remediation = "Review the detection failure, resolve its cause, and retry."
	case ReasonHomeFilesWouldBeRemoved:
		message = "Activating only the selected settings would remove files of the active Home Manager configuration."
		remediation = "Name in the filter every module that placed these files. If they come from your own Home Manager configuration, leave the selected settings out of the filter."
	case ReasonDesktopChangeRefused:
		message = "Endstate did not change this desktop setting, because it cannot make or undo the change safely, or the desktop would ignore it."
		remediation = "Follow the remedy in the cause, or leave this setting out of the restore, then retry."
	case ReasonSettingConflict:
		message = "A desktop setting of this config set changed after an interrupted restore, so this command leaves it as it is."
		remediation = "To write over the setting, run the command again after this one."
	case ReasonLinkedAppProtected:
		message = "These settings would change an app that Endstate installs from a link, so they stay out."
		remediation = "Copy the files that you want to use yourself."
	case ReasonStagingValidationFailed:
		message = "The staged settings failed validation before target changes began."
		remediation = "Review the staging validation failure, resolve its cause, and retry."
	case ReasonBackupFailed:
		message = "Required target backups could not be created."
		remediation = "Review the backup failure, resolve its cause, and retry."
	case ReasonJournalIntentFailed:
		message = "The restore journal could not be written before target changes began."
		remediation = "Review the journal storage failure, resolve its cause, and retry."
	case ReasonCommitFailed:
		message = "The settings transaction failed while writing the target configuration."
		remediation = "Review the target write failure, resolve its cause, and retry."
	case ReasonTargetValidationFailed:
		message = "The restored target configuration failed validation."
		remediation = "Review the target validation failure before retrying."
	case ReasonJournalCompletionFailed:
		message = "The restore journal could not record transaction completion."
		remediation = "Review the journal storage failure before retrying."
	case ReasonSettingsStrategyUnavailable:
		message = "The declared settings writer is unavailable for this config set."
		remediation = "Use apply or rebuild with a supported Home Manager backend and file placement."
	case ReasonHomeManagerImportRequired:
		message = "These captured settings require an import into the declared Home Manager configuration."
		remediation = "Import the generated module into that configuration, then activate it."
	case ReasonNotChecked:
		message = "Endstate did not check these settings, because they are not chosen and the answer is not on this computer."
		remediation = "Choose these settings to check them."
	case ReasonOtherVersionChosen:
		message = "Endstate restored another saved version of these settings."
		remediation = "To restore this version instead, name it with --restore-target <captureId>=<targetInstanceId>."
	case ReasonOnlyAnotherFolderFits:
		message = "These settings fit only a folder that they do not go into by themselves."
		remediation = "To restore them there, name the folder with --restore-target <captureId>=<targetInstanceId>."
	case ReasonFirstStartNeeded:
		message = "This application makes its settings folder at the first start, and the folder is not there yet."
		remediation = "Start the application once and close it. Then restore its settings alone."
	case ReasonAppNotInSetup:
		message = "This setup does not install the application, and Endstate did not find it on this computer."
		remediation = "If you use it, install it, start it once and close it. Then restore its settings alone."
	case ReasonAlreadyUpToDate:
		return "The target already has the desired settings.", nil, true
	default:
		return "", nil, false
	}
	return message, presentationRemediation(remediation), true
}

func presentationRemediation(value string) *string { return &value }
