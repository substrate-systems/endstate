// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

var flatpakUserAppBirthTime = flatpak.UserAppBirthTime

func flatpakRollbackCopy(ref string, g *provision.Generation) (bool, CommandWarning) {
	created, absent := flatpakUserAppBirthTime(ref)
	if absent {
		return true, CommandWarning{}
	}
	start := rollbackRunStart(g.RunID)
	finished, _ := time.Parse(time.RFC3339, g.Timestamp)
	if !created.IsZero() && !start.IsZero() && !finished.IsZero() &&
		!created.Before(start) && created.Before(finished.Truncate(time.Second).Add(time.Second)) {
		return false, CommandWarning{}
	}

	message := fmt.Sprintf("Endstate leaves %s. It cannot tell whether the setup installed this copy, so it can be one that you installed yourself. If you do not need it, remove it yourself.", ref)
	if !created.IsZero() {
		setupTime := "an unknown time"
		if !start.IsZero() {
			setupTime = start.Local().Format(time.DateTime)
		} else if !finished.IsZero() {
			setupTime = finished.Local().Format(time.DateTime)
		}
		message = fmt.Sprintf("Endstate leaves %s. Its folder on this computer is from %s, and the setup ran at %s. So it can be a copy that you installed yourself. If you do not need it, remove it yourself.", ref, created.Local().Format(time.DateTime), setupTime)
	}
	return false, CommandWarning{Code: "package_left", Driver: "flatpak", Ref: ref, Message: message}
}

// Provisioning run IDs have a UTC start stamp, with milliseconds on newer runs.
func rollbackRunStart(runID string) time.Time {
	const layout = "20060102-150405"
	parts := strings.Split(runID, "-")
	if len(parts) == 3 {
		start, _ := time.Parse(layout, parts[1]+"-"+parts[2])
		return start
	}
	if len(parts) == 5 && len(parts[3]) == 3 && len(parts[4]) == 8 {
		start, _ := time.Parse(layout+".000", parts[1]+"-"+parts[2]+"."+parts[3])
		return start
	}
	return time.Time{}
}
