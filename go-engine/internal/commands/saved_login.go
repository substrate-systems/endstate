// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// sayLogins says of each app whose saved settings have an address with a login where that is and what to do. The
// save has the files, so this is a message at the settings of the app and no warning of a loss. An app of an
// update can have no row for its settings, and a file can belong to no app. Then the sentence is a warning, since
// a person has no other place to read it. share says that the save is for others. Such a save leaves out an address
// that can hold a login, and each app that had one says so in the same way.
func sayLogins(save *bundle.CaptureBundleResult, catalog map[string]*modules.Module, share bool, rows []CaptureModuleResult) (all []string, warnings []CommandWarning) {
	all = save.CaptureWarnings
	for i, login := range slices.Concat(save.Logins, save.Cut) {
		app := ""
		if login.ModuleID != "" {
			app = appName(login.ModuleID, catalog[login.ModuleID])
		}
		message := savedLoginMessage(login, app, share)
		if i >= len(save.Logins) {
			message = cutLoginMessage(login, app)
		}
		at := slices.IndexFunc(rows, func(row CaptureModuleResult) bool { return app != "" && row.ID == login.ModuleID })
		if at < 0 {
			warnings = append(warnings, CommandWarning{Code: "earlier_settings_unchecked", ModuleID: login.ModuleID, Message: message})
			continue
		}
		rows[at].Warnings = append(slices.Clone(rows[at].Warnings), message)
		all = append(all, message)
	}
	slices.Sort(all)
	return all, warnings
}

// savedLoginMessage has only words of Endstate and of the module, and no name from the computer.
func savedLoginMessage(login bundle.SavedLogin, app string, share bool) string {
	settings, address := "The saved settings have", " an address with a login in "
	if login.ModuleID != "" {
		settings = "The saved settings of " + app + " have"
	}
	if login.Files > 1 {
		address = " addresses with a login in "
	}
	begin := settings + address + filesOf(login, "") + ". "
	if share {
		return begin + "Everyone who gets this save gets the login too. Take it out there and save again before you give the save to anyone."
	}
	return begin + "Keep the save private, or take the login out there and save again."
}

// cutLoginMessage has only such words too.
func cutLoginMessage(login bundle.SavedLogin, app string) string {
	address := "an address that can hold a login and the rest of its line or text"
	if login.Files > 1 {
		address = "addresses that can hold a login and the rest of their lines or texts"
	}
	return "This save for others leaves out " + address + ", in " + filesOf(login, " of the settings of "+app) + ". Tell the person who gets the save that something is missing there."
}

// filesOf says how many files login is about, whose they are and where the first one is. ofApp stands for the files
// of an app.
func filesOf(login bundle.SavedLogin, ofApp string) string {
	files, belong, at := "one file", " that belongs to no app", ", at "
	if login.Files > 1 {
		files, belong, at = fmt.Sprintf("%d files", login.Files), " that belong to no app", ", the first at "
	}
	if login.Home {
		belong = " for Home Manager"
	} else if login.ModuleID != "" {
		belong = ofApp
	}
	if login.Place == "" {
		at = ""
	}
	return files + belong + at + login.Place
}
