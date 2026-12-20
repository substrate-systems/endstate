// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// configRestoreDesktopFailure is a desktop backend refusal as a config set reports
// it: the stable reason, the bounded cause for the resolution message, and the
// refusal itself for an item error.
type configRestoreDesktopFailure struct {
	Reason planner.ResolutionReason
	Cause  string
	Err    *desktopsettings.Error
}

// classifyConfigRestoreDesktopFailure is the one mapping from a desktop refusal to
// the reason a set reports, used when targets are detected and when a set is
// prepared, so one cause reports one reason whichever key or stage meets it. A
// desktop that could not be read at all (no session, schema or database) is a
// detection failure. Any other refusal means the desktop was read and the backend
// will not make the change, because its write policy cannot undo it, a lock makes
// the desktop ignore it, the session tier cannot write it, or the writer's scope or
// the stored value is unproven; that is a refused change, and so is every code a
// later backend adds. It reports false for an error that is no desktop refusal.
func classifyConfigRestoreDesktopFailure(err error) (configRestoreDesktopFailure, bool) {
	var refusal *desktopsettings.Error
	if !errors.As(err, &refusal) {
		return configRestoreDesktopFailure{}, false
	}
	reason := planner.ReasonDesktopChangeRefused
	switch refusal.Reason {
	case desktopsettings.ReasonRuntimeUnavailable, desktopsettings.ReasonSchemaUnavailable, desktopsettings.ReasonDatabaseUnavailable:
		reason = planner.ReasonTargetDetectionFailed
	}
	return configRestoreDesktopFailure{Reason: reason, Cause: sanitizeConfigRestoreRefusal(refusal.Error()), Err: refusal}, true
}
