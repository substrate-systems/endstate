// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	warningLinkRecord   = "link_record_unusable"
	warningLinkNotAdded = "link_not_added"
)

// linkedApps are the apps of this computer that came from a link. No package manager knows them, so a capture
// takes them from the record. A nil one is a capture that has nothing to do with them.
type linkedApps struct {
	computer applinks.Computer
	apps     []linkedApp
	said     []CommandWarning
}

type linkedApp struct {
	capturedApp
	number  int
	out     string // why the save has no link of it, or nothing
	inSave  bool   // the earlier save has its row, and the comparison goes over that one
	decided bool   // this run looked at its row
	stays   bool   // it gets no row of its own
	why     string // for a person, why it gets none
}

// isLinkRow says that only a link brought the app of this row.
func isLinkRow(download *manifest.Download, manual *manifest.ManualApp) bool {
	return download != nil || manual != nil && manual.From != nil
}

// withoutLinked gives the apps that settings can belong to. A stranger chose the name of an app from a link, and
// that name must not bring in the settings of another app.
func withoutLinked(apps []capturedApp) []capturedApp {
	return matching(apps, func(app capturedApp) bool { return !app.linked && !isLinkRow(app.Download, app.Manual) })
}

func readLinkedApps() *linkedApps {
	if captureGOOSFn() != modules.PlatformWindows || currentValidationMode != nil || linkRoot() == "" {
		return nil
	}
	l := &linkedApps{computer: linksHere()}
	apps, err := l.computer.ForSave()
	if err != nil {
		l.said = append(l.said, CommandWarning{Code: warningLinkRecord,
			Message: fmt.Sprintf("This save takes over no app that came from a link, and no change of one, because Endstate cannot read its record of them: %s.", applinks.InWords(err))})
	}
	for _, app := range apps {
		if addresses.HoldsLogin(app.App.Manual.Launch) {
			app.App.Manual.Launch = ""
			l.said = append(l.said, CommandWarning{Code: warningInputProvenance, Ref: app.App.ID,
				Message: fmt.Sprintf("The page of %q is not in the save, because its address can hold a password or a token.", cmp.Or(app.App.DisplayName, app.App.ID))})
		}
		row := savedAppOf(app.App).capturedApp
		if appHoldsLogin(row) {
			l.said = append(l.said, leftOutForLogin(row.ID))
			continue
		}
		row.linked = true
		l.apps = append(l.apps, linkedApp{capturedApp: row, number: app.Number, out: app.Out})
	}
	for i := range l.apps {
		l.apps[i].called(l.apps[i].ID)
	}
	return l
}

// called gives the app the ID that its row has in the save.
func (app *linkedApp) called(id string) { app.ID, app.detectedID = id, id }

// has gives the app with the ID of a row. Two rows whose IDs differ only in capitals would be one app.
func (l *linkedApps) has(id string) *linkedApp {
	at := slices.IndexFunc(l.apps, func(app linkedApp) bool { return strings.EqualFold(app.ID, id) })
	if at < 0 {
		return nil
	}
	return &l.apps[at]
}

// named brings the names of --only or --exclude to the IDs of the apps. leftOut names an app by_hand.
func (l *linkedApps) named(list *string) map[string]bool {
	ids, named := parseOnlyIDs(*list), map[string]bool{}
	for n, id := range ids {
		if app := l.has(strings.TrimPrefix(excludeUnescapes.Replace(id), "by_hand:")); app != nil {
			ids[n] = app.ID
			if strings.Contains(app.ID, ",") || id != excludeUnescapes.Replace(id) {
				ids[n] = excludeEscapes.Replace(app.ID)
			}
		}
		named[excludeUnescapes.Replace(ids[n])] = true
	}
	if len(ids) > 0 { // a list without a name stays as it is, and is refused
		*list = strings.Join(ids, ",")
	}
	return named
}

// update brings the rows of save up to date that came from a link of this computer, before the comparison
// reads them. Every other row stays as it is written, also one with a link of another computer.
func (l *linkedApps) update(save *manifest.Manifest, flags *CaptureFlags) {
	if l == nil {
		return
	}
	for _, row := range save.Apps {
		if app := l.has(row.ID); app != nil && isLinkRow(row.Download, row.Manual) {
			app.called(row.ID)
			app.inSave = true
		}
	}
	picked, excluded := l.named(&flags.Only), l.named(&flags.Exclude)
	save.LeftOut = slices.DeleteFunc(save.LeftOut, func(entry manifest.LeftOutApp) bool {
		app := l.has(entry.Ref)
		return entry.Source == "by_hand" && app != nil && picked[app.ID] // the person wants it again
	})
	var rows []manifest.App
	for _, row := range save.Apps {
		if isLinkRow(row.Download, row.Manual) && !excluded[row.ID] && (flags.Only == "" || picked[row.ID]) {
			if !l.bring(&row) {
				continue
			}
		}
		rows = append(rows, row)
	}
	save.Apps = rows
}

// bring gives row what the record says of its app. It says no when the row leaves the save.
func (l *linkedApps) bring(row *manifest.App) bool {
	sum, program := linkKey(*row)
	app, ended := l.has(row.ID), l.computer.Ended(row.ID, sum, program)
	name := cmp.Or(row.DisplayName, row.ID)
	gone := func(format string, parts ...any) {
		l.said = append(l.said, CommandWarning{Code: applinks.OutGone, Ref: row.ID, Message: fmt.Sprintf(format, parts...)})
	}
	if app == nil {
		switch ended {
		case "":
		case applinks.StepRemoved:
			gone("You removed %q, so this save does not have it any more.", name)
			return false
		default:
			gone("%q is not an app of Endstate any more, so this save has it without its link, as an app to install by hand.", name)
			byHand := manifest.ManualApp{}
			if row.Manual != nil {
				byHand = *row.Manual
			}
			byHand.From = nil
			byHand.VerifyPath = cmp.Or(byHand.VerifyPath, applinks.PlaceInSetup(name, sum, program))
			row.Download, row.Manual = nil, &byHand
		}
		return true
	}
	hereSum, hereProgram := linkKey(manifest.App{Download: app.Download, Manual: app.Manual})
	same := strings.EqualFold(sum, hereSum) && program == hereProgram
	if app.out == applinks.OutGone { // its row names no file
		same = l.computer.Is(app.number, sum, program)
	}
	app.decided = true
	switch {
	case same && row.Download != nil && (app.out == "" || app.out == applinks.OutNoAnswer):
		app.out = "" // the save has the link, and nothing speaks against it
	case !same && ended == "":
		app.out, app.why = "", "the save has another file under its ID, which did not come from this computer"
	default:
		now := *app.Manual
		if row.Manual != nil { // the words of a person
			now.Instructions, now.Fallback = row.Manual.Instructions, row.Manual.Fallback
		}
		*row = manifest.App{ID: row.ID, DisplayName: app.Name, Refs: map[string]string{}, Manual: &now, Download: app.Download}
	}
	return true
}

// linkKey is the file and the program that the row of an app from a link names.
func linkKey(row manifest.App) (sum, program string) {
	switch {
	case row.Download != nil:
		return row.Download.SHA256, row.Download.Program
	case row.Manual != nil && row.Manual.From != nil:
		return row.Manual.From.SHA256, row.Manual.From.Program
	}
	return "", ""
}

// candidates gives the apps that this run can choose from, beside the packages in detected. It settles first
// which of them get no row: a second row with one ID, one address or one file would make both unusable.
func (l *linkedApps) candidates(flags *CaptureFlags, detected []capturedApp, earlier *manifest.Manifest) (apps []capturedApp) {
	if l == nil {
		return nil
	}
	picked := l.named(&flags.Only)
	l.named(&flags.Exclude)
	for i := range l.apps {
		app := &l.apps[i]
		if !app.inSave {
			app.decided = true
			l.place(app, detected, earlier, picked[app.ID])
		}
		named := app.capturedApp // leftOut and --exclude name it this way
		named.SeenSource, named.seenRef = "by_hand", app.ID
		apps = append(apps, named)
	}
	return apps
}

func (l *linkedApps) place(app *linkedApp, detected []capturedApp, earlier *manifest.Manifest, picked bool) {
	sum, program := linkKey(manifest.App{Download: app.Download, Manual: app.Manual})
	isIts := func(id string) bool { return strings.EqualFold(id, app.ID) }
	if slices.ContainsFunc(detected, func(other capturedApp) bool { return isIts(other.ID) }) ||
		slices.ContainsFunc(earlier.Apps, func(row manifest.App) bool { return isIts(row.ID) }) {
		app.stays, app.why = true, "another app of the save has its ID"
		return
	}
	for _, row := range earlier.Apps {
		rowSum, rowProgram := linkKey(row)
		oneFile := rowSum != "" && strings.EqualFold(rowSum, sum)
		switch {
		case oneFile && rowProgram == program:
			app.stays = true // the save has the app, under the ID that a person gave it
			return
		case row.Download != nil && app.Download != nil && (oneFile || row.Download.AddressKey() == app.Download.AddressKey()):
			app.stays, app.why = true, fmt.Sprintf("the link of %q in the save has the same address or file", row.ID)
			return
		}
	}
	if !picked && slices.ContainsFunc(earlier.LeftOut, func(entry manifest.LeftOutApp) bool { return entry.Source == "by_hand" && isIts(entry.Ref) }) {
		app.stays = true // the person left it out
	}
}

// newIDs are the IDs that the new rows take, so that no new package gets one of them.
func (l *linkedApps) newIDs() (ids []string) {
	if l != nil {
		for _, app := range l.apps {
			if !app.stays {
				ids = append(ids, app.ID)
			}
		}
	}
	return ids
}

// splitLinked takes the apps from a link out of the apps that the run chose.
func splitLinked(chosen []capturedApp) (packages, linked []capturedApp) {
	for _, app := range chosen {
		if app.linked {
			linked = append(linked, app)
		} else {
			packages = append(packages, app)
		}
	}
	return packages, linked
}

// join adds the chosen apps to saved, and marks the rows of an earlier save that are apps of this computer.
func (l *linkedApps) join(saved, chosen []capturedApp) []capturedApp {
	if l == nil {
		return saved
	}
	saved = slices.Clone(saved)
	for _, one := range chosen {
		app := l.has(one.ID)
		if app.inSave {
			for i := range saved {
				if saved[i].ID == app.ID {
					saved[i].detectedID, saved[i].linked = app.ID, true
				}
			}
		} else if !app.stays {
			saved = append(saved, app.capturedApp)
		}
	}
	return saved
}

// warnings names each app of this run whose link is not in the save, with the reason.
func (l *linkedApps) warnings(saved, chosen []capturedApp, exclusion captureExclusion) []CommandWarning {
	if l == nil {
		return nil
	}
	warnings := l.said
	for _, one := range chosen {
		app := l.has(one.ID)
		name := cmp.Or(app.Name, app.ID)
		if !app.decided || exclusion.names(one) {
			continue
		}
		if app.why != "" {
			warnings = append(warnings, CommandWarning{Code: warningLinkNotAdded, Ref: app.ID,
				Message: fmt.Sprintf("%q came from a link and is not in this save: %s.", name, app.why)})
			continue
		}
		if app.out == "" || !slices.ContainsFunc(saved, func(row capturedApp) bool { return row.linked && row.ID == app.ID }) {
			continue
		}
		w := CommandWarning{Code: app.out, Ref: app.ID}
		switch app.out {
		case applinks.OutNoAnswer:
			w.Message = fmt.Sprintf("The link of %q is not in this save, because you did not answer whether the app started.", name)
			w.TerminalHint = "Start it. If it works, run " + linksLine("answer", strconv.Itoa(app.number), "yes") + ", and then capture again."
		case applinks.OutNotStarted:
			w.Message = fmt.Sprintf("The link of %q is not in this save, because you answered that the app did not start.", name)
		case applinks.OutChanged:
			w.Message = fmt.Sprintf("The link of %q is not in this save, because its program files are not the ones of that link any more. An app can do that when it updates itself.", name)
		case applinks.OutGone:
			w.Message = fmt.Sprintf("The link of %q is not in this save, because the folder of the app is gone.", name)
		}
		w.Message += " The save has it as an app to install by hand."
		warnings = append(warnings, w)
	}
	return warnings
}
