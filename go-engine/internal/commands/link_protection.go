// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// linkedAppPlaces are the files and folders that no setting may change, because the engine trusts
// them: the folder of the apps from links, their entries in the start menu, and the record. They
// count before the first such app too, or a setup could prepare a folder or a record for one.
func linkedAppPlaces() []string {
	if hostOSFn() != modules.PlatformWindows {
		return nil
	}
	places := []string{applinks.RecordPath(state.StateDir())}
	if root := linkRoot(); root != "" {
		places = append(places, root)
	}
	record, err := applinks.ReadRecord(linkRoot(), state.StateDir())
	if err != nil { // nothing tells which entries are the ones of these apps
		if menu, _ := startMenuFn(); menu != "" {
			places = append(places, menu)
		}
		return places
	}
	for _, app := range record.Installations {
		if app.Active() && app.Entry.Path != "" {
			places = append(places, app.Entry.Path)
		}
	}
	return places
}

func linkedAppBlock(place string) configRestoreBlock {
	return configRestoreBlock{reason: planner.ReasonLinkedAppProtected, cause: applinks.Shown(place) + " is of the apps that Endstate installs from links, and no setting of a setup changes them.",
		remedy: "Copy the files that you want to use yourself."}
}

// unknownPlaceBlock is for a target whose place Windows does not tell: it can be one of these places.
var unknownPlaceBlock = configRestoreBlock{reason: planner.ReasonLinkedAppProtected,
	cause:  "Windows does not tell which file or folder this is, so it can be of the apps that Endstate installs from links.",
	remedy: "Copy the files that you want to use yourself."}
