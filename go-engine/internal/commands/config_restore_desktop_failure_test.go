// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// A set that cannot change the desktop reports why: the desktop could not be read (a
// detection failure), the backend refused the change (a refused change), or
// something else broke while the backups were made (a backup failure). One cause
// reports one reason at both stages, so a person never sees two reasons for the same
// refusal depending on which key meets it. It catches a refusal that a wrapper hides
// behind a backup failure, and a stage that classifies on its own.
func TestDesktopFailureReportsTheSameReasonWhenDetectedAndWhenPrepared(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		reason planner.ResolutionReason
		status planner.TerminalStatus
	}{
		{"runtime unavailable", desktopsettings.Refuse(desktopsettings.ReasonRuntimeUnavailable, "no existing user session bus"), planner.ReasonTargetDetectionFailed, planner.StatusSkipped},
		{"schema unavailable", desktopsettings.Refuse(desktopsettings.ReasonSchemaUnavailable, "schema is not installed"), planner.ReasonTargetDetectionFailed, planner.StatusSkipped},
		{"database unavailable", desktopsettings.Refuse(desktopsettings.ReasonDatabaseUnavailable, "cannot inspect the user database"), planner.ReasonTargetDetectionFailed, planner.StatusSkipped},
		{"profile unsupported", desktopsettings.Refuse(desktopsettings.ReasonProfileUnsupported, "a lower layer defines the key"), planner.ReasonDesktopChangeRefused, planner.StatusSkipped},
		{"scope unproven", desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "the writer scope is not proven"), planner.ReasonDesktopChangeRefused, planner.StatusSkipped},
		{"value unsupported", desktopsettings.Refuse(desktopsettings.ReasonValueUnsupported, "the stored value is outside the grammar"), planner.ReasonDesktopChangeRefused, planner.StatusSkipped},
		{"not a desktop refusal", errors.New("snapshot publication path already exists"), planner.ReasonBackupFailed, planner.StatusFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The transaction wraps what the backend returned when a set is prepared.
			prepared := prepareFailedConfigRestoreSet(fmt.Errorf("config restore action[2] failed (backup_failed): %w", test.err))
			if prepared.Reason == nil || *prepared.Reason != test.reason || prepared.Status != test.status {
				t.Fatalf("prepare reported %v/%v, want %v/%v", prepared.Reason, prepared.Status, test.reason, test.status)
			}
			if desktopRefusal := test.reason != planner.ReasonBackupFailed; desktopRefusal != (prepared.Refusal != "") {
				t.Fatalf("refusal cause %q for reason %v", prepared.Refusal, test.reason)
			}
			// Target discovery returns the refusal on its own, or wrapped.
			detected := classifyConfigRestoreTargetFailure(fmt.Errorf("discover targets: %w", test.err))
			wantDetected := test.reason
			if wantDetected == planner.ReasonBackupFailed {
				wantDetected = planner.ReasonTargetDetectionFailed
			}
			if detected.Reason != wantDetected {
				t.Fatalf("detection reported %v, want %v", detected.Reason, wantDetected)
			}
			if test.reason != planner.ReasonBackupFailed && detected.Cause != prepared.Refusal {
				t.Fatalf("detection cause %q differs from the prepare cause %q", detected.Cause, prepared.Refusal)
			}
		})
	}
}

// A failure that is no desktop refusal keeps its host paths out of the cause, while a
// desktop refusal names its file as the backend worded it.
func TestTargetFailureCauseRedactsHostPathsOnlyForOtherFailures(t *testing.T) {
	other := classifyConfigRestoreTargetFailure(errors.New("read /home/alice/.config/app/rc: permission denied"))
	if other.Reason != planner.ReasonTargetDetectionFailed || strings.Contains(other.Cause, "/home/alice") {
		t.Fatalf("a host path reached the cause of a detection failure: %+v", other)
	}
	desktop := classifyConfigRestoreTargetFailure(desktopsettings.Refuse(desktopsettings.ReasonProfileUnsupported, "/etc/xdg/kdeglobals defines the key"))
	if desktop.Reason != planner.ReasonDesktopChangeRefused || !strings.Contains(desktop.Cause, "/etc/xdg/kdeglobals") {
		t.Fatalf("a desktop refusal lost the file that it names: %+v", desktop)
	}
}
