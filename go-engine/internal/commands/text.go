// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// What a person reads of plan, capture and verify without --json. text_runs.go has the texts
// of the commands that change something. Each text comes from the result that --json prints.
// A list of the result that a warning repeats word for word (unmapped, dependencies,
// networkPaths) shows only as that warning.

// Text is what a person reads of the result of a command without --json, or "" for a result
// without a text of its own. After an error only a run that can have changed something shows
// its result.
func Text(result interface{}, failed bool) string {
	switch r := result.(type) {
	case *ApplyResult:
		if r != nil {
			return r.text(failed)
		}
	case *RebuildResult:
		if r != nil {
			return r.text(failed)
		}
	case *RestoreData:
		if r != nil {
			return r.text(failed)
		}
	default:
		if failed {
			return ""
		}
	}
	switch r := result.(type) {
	case *PlanResult, *CaptureResult, *VerifyResult, *DoctorResult, *BootstrapData, VersionData, *LinksResult, *LinkLook, *LockedSaveResult:
		return fmt.Sprint(r)
	}
	return ""
}

// page is a text of titled lists. Only the page itself ends a line: every text that it gets
// passes terminal.Line, so a value of a setup cannot look like a line of Endstate.
type page struct {
	out    strings.Builder
	hidden bool         // FILE stands in a command
	alone  RestoreFlags // restores the settings of one module of the setup, with its --restore-filter
}

// textRow is the text about one thing: a line, and the lines below it.
type textRow []string

// put writes text as one line behind indent.
func (p *page) put(indent, text string) {
	p.out.WriteString(indent + strings.TrimSpace(terminal.Line(text)) + "\n")
}

func (p *page) line(text string) { p.put("", text) }

// section is line below an empty line.
func (p *page) section(text string) {
	p.out.WriteByte('\n')
	p.line(text)
}

// list writes title with the number of names, and each row below it: first rows, one for
// each name, then those of shared. Without a name it writes nothing.
func (p *page) list(title string, rows []textRow, shared ...*byReason) {
	n := len(rows)
	for _, b := range shared {
		for _, reason := range b.order {
			n += len(b.names[reason])
			rows = append(rows, textRow{reason + ": " + strings.Join(b.names[reason], ", ")})
		}
	}
	if n == 0 {
		return
	}
	p.section(fmt.Sprintf("%s (%d):", title, n))
	for _, r := range rows {
		for i, text := range r {
			indent := "  "
			if i > 0 {
				indent = "    "
			}
			p.put(indent, text)
		}
	}
}

// names is list with one line for each name.
func (p *page) names(title string, names []string) {
	var rows []textRow
	for _, name := range names {
		rows = append(rows, textRow{name})
	}
	p.list(title, rows)
}

// inline writes the names in the line of title.
func (p *page) inline(title string, names []string) {
	if len(names) > 0 {
		p.section(fmt.Sprintf("%s (%d): %s", title, len(names), strings.Join(names, ", ")))
	}
}

// warnings writes each message with its hint. A text that is there twice shows once.
func (p *page) warnings(warnings []CommandWarning) {
	var rows []textRow
	for _, w := range warnings {
		text := textRow{cmp.Or(w.plain, w.Message)}
		// A command stands alone in its line, so a person can copy the line. Only the
		// messages that Endstate writes itself end with one.
		if w.Code == warningUserBin || strings.HasPrefix(w.Code, "backend_setup_") {
			if start := strings.Index(w.Message, ": `"); start >= 0 && strings.HasSuffix(w.Message, "`") {
				text = textRow{w.Message[:start+1], w.Message[start+3 : len(w.Message)-1]}
			}
		}
		if w.TerminalHint != "" {
			text = append(text, w.TerminalHint)
		}
		if len(w.UndoCommands) > 0 {
			text = append(append(text, "To take the lasting right back later:"), w.UndoCommands...)
		}
		if !slices.ContainsFunc(rows, func(other textRow) bool { return slices.Equal(other, text) }) {
			rows = append(rows, text)
		}
	}
	p.list("Warnings", rows)
}

func (p *page) String() string { return strings.TrimRight(p.out.String(), "\n") }

// byReason collects names below the reason that they share.
type byReason struct {
	order []string
	names map[string][]string
}

func (b *byReason) add(reason, name string) {
	reason = strings.TrimSuffix(reason, ".")
	if b.names == nil {
		b.names = map[string][]string{}
	}
	if b.names[reason] == nil {
		b.order = append(b.order, reason)
	}
	b.names[reason] = append(b.names[reason], name)
}

// runStopped is the reason of a preference that a run with an error did not get to. It is
// in no answer.
const runStopped = "run_stopped"

// reasonWords are the reasons and statuses that come without a message of their own.
var reasonWords = map[string]string{
	"account_bound":             "belongs to your account, so a file for others does not have it",
	"app_identity_unavailable":  "the system lists the app, but no package of it",
	"app_migration_pending":     "start the app once and close it, then run again",
	"app_running":               "the app is open; close it, then run again",
	"app_version_unsupported":   "the installed version keeps its settings in another way",
	"choose_in_system_settings": "choose it in the settings of the system",
	"choose_playback_device":    "choose a playback device first",
	"config_drift":              "another value than in the setup",
	"conflicting_handlers":      "two apps of the setup claim the same place",
	"copy_missing":              "the app is not installed",
	"copy_other":                "the app comes from a source whose settings Endstate does not change",
	"copy_unknown":              "nobody can say from where the app comes",
	"drift":                     "not written",
	"duplicate_settings":        "another module saved the same settings",
	"failed":                    "Endstate itself failed",
	"filtered":                  "left out",
	"handler_unavailable":       "the app is not installed yet",
	"mapping_missing":           "Endstate knows no package of it for another computer",
	"missing":                   "not installed",
	"network_path_not_checked":  "on another computer of the network, so the preview did not look at it",
	"no_restore":                "nothing would put these settings back",
	"not_checked":               "not checked, because it is not chosen",
	"not_found":                 "no saved settings on this computer",
	"not_readable":              "could not be read",
	"not_supported":             "Endstate cannot save this kind of settings",
	"planned":                   "the run did not get to it",
	"required_file_missing":     "a file or value that the settings need is not there",
	"restore_disabled":          "restore is off",
	"restore_filtered":          "left out by your options",
	"restore_not_enabled":       "restore is off",
	runStopped:                  "the run stopped before it",
	"setting_owner_unavailable": "Endstate did not find the app",
	"setting_unavailable":       "not available on this system",
	"setting_unreadable":        "the settings file or its value could not be understood",
	"setting_value_not_carried": "Endstate does not carry this value",
	"setting_write_failed":      "the settings file could not be written",
	"settings_file_missing":     "the app has not made its settings file yet",
	"skipped_missing_source":    "the setup does not have the file",
	"two_copies":                "two copies of the app are installed",
	"unsafe_location":           "a link, no plain file, or outside the folders that Endstate reads",
	"version_drift":             "another version than in the setup",
	"build_not_supported":       "another build of the app, or one that starts in another way, than Endstate knows",
	"version_not_supported":     "the version of the app is unknown or not supported",
	"withheld":                  "kept private",
	"":                          "no reason given",
}

// placementWords are the reasons for which the catalogue installs an app not at all. The
// messages of these reasons are for the log: they name modules and the catalogue.
var placementWords = map[string]string{
	modules.ReasonNeedsConsent:            "needs your approval in the choices",
	modules.ReasonNeedsUnfree:             "needs your approval for nonfree software in the choices",
	modules.ReasonExcluded:                "left out by the choices",
	modules.ReasonConflictingChoices:      "the choices say two different things about it",
	modules.ReasonUnknownChoice:           "the choices name a program that Endstate does not offer for it",
	modules.ReasonNoPackageIdentity:       "the setup does not say which package it is",
	modules.ReasonConflictingInstallClaim: "Endstate knows two different packages for it",
	modules.ReasonAmbiguousInstall:        "Endstate knows several packages for it and prefers none",
	modules.ReasonDuplicatePackage:        "comes with the package of another app of the setup",
	modules.UnsupportedOnReason("linux"):  "Endstate knows no package of it for Linux",
	modules.UnsupportedOnReason("darwin"): "Endstate knows no package of it for macOS",
	"native_metadata_missing":             "no package of your system fits this distribution and processor",
	"native_preview_required":             "a package of your system, which needs the administrator password and a command of its own",
	"native_approval_unavailable":         "your system could not promise the exact package, so nothing was changed",
	"native_missing":                      "the repositories of your system do not have it",
	"native_ambiguous":                    "several packages of your system fit it",
	"native_unknown":                      "Endstate could not find out whether the package exists",
}

// nativeListsLoading are the words for native_unknown after a refresh that ran out of time.
const nativeListsLoading = "Endstate could not find out whether the package exists; trying again in a few minutes can help, because the package lists may still be loading"

// placed is because for an app row. The words for a reason of the catalogue go before its
// message, unless the message has a note that m does not repeat.
func placed(message, reason string, m *modules.PlatformMapping) string {
	if reason == modules.ReasonNoPackageIdentity && m != nil && m.Note != "" {
		if m.Outcome == modules.OutcomeSameApp {
			return "the setup does not show that you had this app, so it comes only when you choose it"
		}
		return m.Note // it says why this app gets no package
	}
	if m != nil && m.Native != nil && m.Native.ListsLoading && reason == "native_unknown" {
		return nativeListsLoading
	}
	if words, ok := placementWords[reason]; ok && (m != nil || !strings.Contains(message, ": ")) {
		return words
	}
	return because(message, reason)
}

// because gives message, or the words for the code reason. A code without words shows as it is.
func because(message, reason string) string {
	if message != "" {
		return message
	}
	if words, ok := reasonWords[reason]; ok {
		return words
	}
	if words, ok := placementWords[reason]; ok {
		return words
	}
	return strings.ReplaceAll(reason, "_", " ")
}

// label is name, with the parts that say more than it in brackets.
func label(name string, parts ...string) string {
	var more []string
	for _, part := range parts {
		if part != "" && part != name && !slices.Contains(more, part) {
			more = append(more, part)
		}
	}
	if len(more) == 0 {
		return name
	}
	return name + " (" + strings.Join(more, ", ") + ")"
}

// mappingLines are the catalogue notes and suggestions that the row still needs.
func mappingLines(m *modules.PlatformMapping, said string) (lines []string) {
	if m == nil {
		return nil
	}
	add := func(prefix, text string) {
		if text != "" && !strings.Contains(said, text) && !slices.Contains(lines, prefix+text) {
			lines = append(lines, prefix+text)
		}
	}
	about := func(f *modules.Facts) {
		if f != nil {
			for _, text := range []string{f.Lose, f.Need, f.Do, f.Risk} {
				add("", text)
			}
		}
	}
	add("", m.Note)
	if m.Note == "" { // the note is complete, the short texts are parts of it
		about(m.Facts)
	}
	left := 0
	for _, s := range m.Suggestions {
		if s.ID != m.Alternative {
			left++
		}
		if s.ID == m.Alternative || s.SameApp && s.Note != "" && s.Note == m.Note {
			continue // it is chosen already, or the line before says it all
		}
		name := label(s.Name, s.ID)
		if s.Installed {
			name += ", which is here already"
		}
		if s.Note != "" {
			name += ": " + s.Note
		}
		add("Instead of it: ", name)
	}
	if m.SourceID != "" && (left > 0 || m.Reason == modules.ReasonNeedsConsent || m.Reason == modules.ReasonNeedsUnfree) {
		add("To choose, name it in a file for --choices: ", m.SourceID)
	}
	if m.Native != nil && m.Reason == "native_preview_required" {
		look, _ := nativePreviewCommand(runtime.GOOS, m.Native.Ref).line()
		add("To look at it: ", look)
	}
	return lines
}

// oneReason is reason with the note of the catalogue, when the catalogue has no more than that
// to say. The apps with the same one share a line.
func oneReason(reason string, more []string, m *modules.PlatformMapping) (string, bool) {
	switch {
	case len(more) == 0:
		return reason, true
	case len(more) == 1 && more[0] == m.Note:
		return reason + ": " + m.Note, true
	}
	return "", false
}

var systemNames = map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}

var planModuleFileWords = map[string]string{
	planFilesRestored: "come back when restore is on",
	planFilesPartly:   "some come back when restore is on, and the rest stay behind",
	planFilesByHand:   "you take them from the file by hand",
	planFilesStay:     "do not go to another system",
	planFilesUnknown:  "only the new computer can tell",
}

func (r *PlanResult) String() string {
	var p page
	title := "Plan for " + label(cmp.Or(r.Manifest.Name, r.Manifest.Path), r.Manifest.Path)
	if r.Target != "" {
		title += " on a new computer with " + systemNames[r.Target]
	}
	p.line(title)
	p.unread(r.Unread)

	setup := r.waitsFor()
	var install, links, byHand, waits, out, unknown, other, notChosen []textRow
	var present []string
	var outShared, unknownShared byReason // the apps of which only the reason is to say
	for _, a := range r.Actions {
		name := nameOf(a.Link, cmp.Or(a.DisplayName, a.Ref, a.ID), a.ID)
		status, list, here := "", &out, false
		var about []string // what the person needs for a decision
		switch {
		case a.PlannedAction == "install" && a.Link != nil && a.Link.State == manifest.LinkCanInstall:
			status, list = "waits for your approval", &links
			about = linkLines(a.ID, a.DisplayName, a.Link)
		case a.PlannedAction == "install" && a.Link != nil && a.Link.State != manifest.LinkNotSupported:
			status = "not installed"
		case a.PlannedAction == "install" && a.Driver == "manual":
			status, list = "you install it", &byHand
			if a.Message != "" {
				name += ": " + a.Message
			}
		case a.PlannedAction == "install":
			name = label(cmp.Or(a.DisplayName, a.Ref, a.ID), a.ID, a.Driver, a.OtherSource, a.Version)
			status, list = "would be installed", &install
			if a.Message != "" {
				name += ": " + a.Message
			}
		case success(a.CurrentStatus, a.Reason, false):
			status, here = "is here already", true
		case a.CurrentStatus == driver.StatusPresent:
			list = &other
		case a.Reason == "backend_unavailable" && setup != "":
			status, list = "waits for the setup", &waits
		case a.CurrentStatus != driver.StatusSkipped && a.CurrentStatus != "missing":
			list = &unknown
		}
		chosen, said := a.Selected == nil || *a.Selected, a.Message
		reason := placed(a.Message, a.Reason, a.Mapping)
		if list == &unknown {
			reason = placed(a.Message, cmp.Or(a.Reason, a.CurrentStatus), a.Mapping)
		}
		if list == &out || list == &unknown || list == &other {
			said = reason
		}
		more := mappingLines(a.Mapping, said)
		if !here && (list == &out || list == &unknown) {
			if text, ok := oneReason(reason, more, a.Mapping); chosen && ok {
				map[*[]textRow]*byReason{&out: &outShared, &unknown: &unknownShared}[list].add(text, name)
				continue
			}
			name += ": " + reason
		} else if list == &other {
			name += ": " + reason
		}
		if !chosen {
			if list = &notChosen; status != "" {
				name += ", " + status
			}
		} else if here { // it needs no choice
			present = append(present, name)
			continue
		}
		*list = append(*list, append(append(textRow{name}, about...), more...))
	}
	p.list("Will be installed", install)
	p.list("Come from a link, and nobody checked them", links)
	p.list("You install these yourself", byHand)
	p.inline("Here already", present)
	p.list("Here, but in another version than in the setup", other)
	p.list("Installs after the setup that the warning below names", waits)
	p.list("Stays out", out, &outShared)
	p.list("Could not be checked", unknown, &unknownShared)

	var open byReason
	arriving := map[string]bool{}
	for _, a := range r.Actions {
		arriving[a.ID] = arriving[a.ID] || a.PlannedAction == "install" && a.Driver != "manual"
	}
	set, late, _, preferences := p.preferences(r.Settings, "Preferences that apply sets with --enable-restore", true, preferenceWaits{arriving, r.afterSetup}, &open)
	writes := restoreWrites(r.RestoreEntries, &open)
	p.names("Saved settings that apply can write with --enable-restore", writes)

	var files byReason
	for _, m := range r.Modules {
		files.add(cmp.Or(planModuleFileWords[m.Files], m.Files), m.DisplayName)
	}
	p.list("Saved files of the apps", nil, &files)
	p.additions(r.Additions, true)
	p.list("Left out by your options", notChosen, &open)
	p.warnings(r.Warnings)

	var apps, saved tally
	apps.always(len(install), "to install")
	apps.always(len(present), "here already")
	apps.add(len(other), "in another version")
	apps.add(len(waits), "waiting for the setup")
	apps.add(len(links), "waiting for your approval")
	apps.add(len(byHand), "for you to install")
	apps.always(len(out)+outShared.count(), "not installed")
	apps.add(len(unknown)+unknownShared.count(), "that could not be checked")
	apps.add(len(notChosen), "left out")
	saved.add(len(writes), "to write")
	saved.add(len(open.names[openSaved]), "left out")
	p.closing("Nothing was changed.", apps, preferences, saved)
	r.next(&p, setup, set+late+len(writes) > 0)
	p.fileWord()
	return p.String()
}

// preferences lists what a run does with settings. It returns how many it sets, how many wait for
// something in a preview, whether the same command can help, and the closing line. Those that the
// options leave out go to open.
func (p *page) preferences(settings []portable.Result, title string, preview bool, waits preferenceWaits, open *byReason) (n, late int, again bool, counted tally) {
	var stay, failed, wait byReason
	var set, same []string
	for _, s := range settings {
		name := s.ModuleID + " " + s.ID
		if len(s.PlaybackDevices) > 0 {
			name += " (" + strings.Join(s.PlaybackDevices, ", ") + ")"
		}
		switch {
		case s.Selected != nil && !*s.Selected:
			if s.Reason != "" {
				name += " (" + because("", s.Reason) + ")"
			}
			open.add("preferences", name)
		case success(s.Status, s.Reason, preview):
			if s.Reason != "" {
				name += " (" + because("", s.Reason) + ")"
			}
			if s.Status == "present" {
				same = append(same, name)
			} else {
				set = append(set, name)
			}
		case s.Status == "failed":
			failed.add(because("", s.Reason), name)
		case waits.why(s) != "":
			wait.add(waits.why(s), name)
		default:
			again = again || s.Status != "skipped" || s.Reason == runStopped
			stay.add(because("", cmp.Or(s.Reason, s.Status)), name)
		}
	}
	p.names(title, set)
	p.names("Preferences that are as in the setup already", same)
	p.list("Preferences that failed", nil, &failed)
	p.list("Preferences that wait", nil, &wait)
	p.list("Preferences that stay as they are", nil, &stay)
	words := "set"
	if preview {
		words = "to set"
	}
	counted.add(len(set), words)
	counted.add(len(same), "as in the setup already")
	counted.add(failed.count(), "failed")
	counted.add(wait.count(), "waiting")
	counted.add(stay.count(), "not set")
	counted.add(len(open.names["preferences"]), "left out")
	return len(set), wait.count(), again || failed.count() > 0, counted
}

// openSaved is the name under which the options leave out saved settings.
const openSaved = "saved settings"

// restoreWrites says what a restore of rows can write. What the options leave out goes to open.
func restoreWrites(rows []RestoreEntryRow, open *byReason) (writes []string) {
	places := map[string]int{}
	var names []string
	for _, row := range rows {
		name := cmp.Or(row.DisplayName, row.Module)
		if row.Selected != nil && !*row.Selected {
			open.add(openSaved, cmp.Or(name, restorePlace(row)))
			continue
		}
		if name == "" || row.Pattern != "" || row.SourceLeadsTo != "" {
			writes = append(writes, strings.TrimPrefix(name+": ", ": ")+restorePlace(row))
			continue
		}
		if places[name]++; places[name] == 1 {
			names = append(names, name)
		}
	}
	for _, name := range names {
		text := name + ": 1 place"
		if n := places[name]; n > 1 {
			text = fmt.Sprintf("%s: %d places", name, n)
		}
		writes = append(writes, text)
	}
	return writes
}

// waitsFor is the code of the warning about the one-time setup that programs of the plan
// wait for, or "".
func (r *PlanResult) waitsFor() string {
	return setupThatWaits(r.Warnings)
}

func setupThatWaits(warnings []CommandWarning) string {
	for _, w := range warnings {
		if w.Code == WarningBackendSetupRequired || w.Code == WarningBackendSetupManual {
			return w.Code
		}
	}
	return ""
}

// next writes the commands after a plan.
func (r *PlanResult) next(p *page, setup string, settings bool) {
	f := PlanFlags{Manifest: r.Manifest.Path, Target: r.Target}
	if r.flags != nil {
		f = *r.flags
	}
	if f.Only == NoIDs {
		p.line("Your list chooses nothing, so there is nothing to do.")
		return
	}
	goos := runtime.GOOS
	apply := f.apply().live(setup == WarningBackendSetupRequired)
	switch {
	case r.Target != "":
		f.Target = ""
		p.command("On the new computer, look again with", f.command(r.Target))
		return
	case setup == WarningBackendSetupManual:
		p.command("After the command of the warning, look again with", f.command(goos))
		return
	case r.Plan.ToInstall > 0 || setup != "":
		p.command("To install", apply.command(goos))
		if settings {
			p.command("To install, and to put back the settings too", apply.restoring().command(goos))
		}
	case settings:
		p.command("To put back the settings", apply.restoring().command(goos))
	default:
		check := apply.check()
		check.NoRestore = f.RestoreFilter == NoIDs
		p.command("To check the setup", check.command(goos))
	}
	if added := readyAdditions(r.Additions, false); added != "" {
		apply.InstallAdded = added
		p.command("To install the extensions too, or only those of them that you name", apply.command(goos))
	}
	if added := readyAdditions(r.Additions, true); added != "" {
		apply.InstallAdded = added
		p.command("To install the tools too. This gives each name in the line to the public shop, so take out the private ones", apply.command(goos))
	}
}

// restorePlace says of one row what it writes, or what it deletes.
func restorePlace(row RestoreEntryRow) string {
	place := row.Target
	if row.Key != "" {
		place = strings.TrimSuffix(row.Key+`\`+row.ValueName, `\`)
	}
	place = cmp.Or(place, row.CaptureID, row.Type)
	if row.Pattern != "" {
		place = "deletes " + row.Pattern + " in " + place
	}
	if row.OtherTarget != "" {
		place += ", or " + row.OtherTarget
	}
	if row.SourceLeadsTo != "" {
		place += ", from " + row.SourceLeadsTo + " outside the setup"
	}
	if row.ClaimedModule != "" {
		place += ", which the setup counts to " + row.ClaimedModule
	}
	return place
}

func (r *CaptureResult) String() string {
	var p page
	p.line("Saved in " + r.OutputPath)
	var apps, settings []string
	for _, app := range r.AppsIncluded {
		name := label(cmp.Or(app.Name, app.ID), app.ManifestID, app.Source)
		apps = append(apps, name)
		if len(app.SettingIDs) > 0 {
			settings = append(settings, cmp.Or(app.Name, app.ID)+": "+strings.Join(app.SettingIDs, ", "))
		}
	}
	p.names("Apps in the save", apps)
	var packages []string
	for _, manager := range slices.Sorted(maps.Keys(r.SourceInventoryCounts)) {
		packages = append(packages, fmt.Sprintf("%s: %d", manager, r.SourceInventoryCounts[manager]))
	}
	p.names("Packages of the system that the save lists, by package manager", packages)

	var not byReason
	var partly, notAtAll []textRow
	var byHand []string
	rowOf, said := map[string]bool{}, map[string]bool{}
	for _, m := range r.ConfigModules {
		name := cmp.Or(m.DisplayName, m.ID)
		rowOf[m.ID], rowOf[m.AppID], rowOf[strings.TrimPrefix(m.ID, "apps.")] = true, true, true
		if len(m.ByHand) > 0 {
			byHand = append(byHand, name+": "+strings.Join(m.ByHand, ", "))
		}
		details := slices.Concat(m.Errors, m.Warnings)
		for _, detail := range details {
			said[detail] = true
		}
		if !success(m.Status, m.Reason, false) {
			reason := because("", cmp.Or(m.Reason, m.Status))
			if len(details) == 0 {
				not.add(reason, name)
			} else {
				notAtAll = append(notAtAll, append(textRow{name + ": " + reason}, details...))
			}
			continue
		}
		settings = append(settings, name)
		if m.Reason != "" {
			details = append([]string{because("", m.Reason)}, details...)
		}
		if len(details) > 0 {
			partly = append(partly, append(textRow{name}, details...))
		}
	}
	for _, m := range r.ModulesWithoutApp {
		if len(m.SettingIDs) > 0 {
			settings = append(settings, m.DisplayName+": "+strings.Join(m.SettingIDs, ", "))
		}
	}
	for _, id := range r.ConfigsSkipped {
		if !rowOf[id] {
			not.add("skipped", id)
		}
	}
	p.names("Settings in the save", settings)
	p.names("Saved, but you put them back by hand", byHand)
	p.list("Saved in part, or with a note", partly)
	p.list("Settings that are not in the save", notAtAll, &not)

	var out []string
	for _, m := range r.LeftOutModules {
		out = append(out, "settings of "+m.DisplayName)
	}
	p.names("Left out by --exclude", out)
	c := r.Counts
	var counted []string
	for _, row := range []struct {
		n    int
		what string
	}{{c.FilteredRuntimes, "runtimes, which --include-runtimes saves too"}, {c.FilteredStoreApps, "apps of the Microsoft Store"},
		{c.Skipped - c.FilteredRuntimes - c.FilteredStoreApps, "apps that your options leave out"}, {c.SensitiveExcludedCount, "secrets, which a save never holds"}} {
		if row.n > 0 {
			counted = append(counted, fmt.Sprintf("%d %s", row.n, row.what))
		}
	}
	p.savedAdditionsText(r.Additions)
	p.names("Not in the save", counted)
	if r.namesLeftOut {
		p.section("The file names the apps that your options leave out. For somebody else, make one with --share: it names only what you selected.")
	}
	for _, w := range r.Warnings {
		said[w.Message] = true
	}
	p.discovered(r.Discovery, said)

	var problems []string
	add := func(row, message string) {
		if !said[message] && !slices.Contains(problems, row) {
			problems = append(problems, row)
		}
	}
	for _, message := range slices.Concat(r.ConfigsCaptureErrors, r.CaptureWarnings) {
		add(message, message)
	}
	if config := r.ConfigCapture; config != nil && config.generationAware {
		for _, set := range config.ConfigSets {
			reason := ""
			if set.Reason != nil {
				reason = *set.Reason
			}
			if !success(set.Status, reason, false) {
				add(label(cmp.Or(set.DisplayName, set.ConfigSetID), set.ModuleID)+": not in the save, "+because("", cmp.Or(reason, set.Status)), "")
			}
		}
		for _, d := range config.Diagnostics {
			add(label(d.ConfigSetID, d.ModuleID)+": "+because(d.Detail, d.Code), "")
		}
	}
	p.names("Notes about the settings", problems)
	p.warnings(r.Warnings)
	if len(r.PrivateContent) > 0 {
		var private []string
		for _, app := range r.PrivateContent {
			name := app.DisplayName
			if app.Reason == privateFound {
				name += ": an address with a login is in it"
			}
			private = append(private, name)
		}
		p.names("Saved settings in which people can keep a login", private)
	}
	// A save without such an app gets the suggestion too: an empty list proves nothing. lock takes no plain list.
	if manifest.IsBundlePath(r.OutputPath) {
		p.line("This file opens without a password.")
		p.command("Before you send it, or copy it to a stick or a cloud folder, lock a copy with", newCommand(runtime.GOOS, "lock").
			with("--from", r.OutputPath).with("--out", strings.TrimSuffix(r.OutputPath, filepath.Ext(r.OutputPath))+"-locked.endstate"))
	}

	var kept, saved tally
	kept.always(c.Included, "in the save")
	saved.add(len(settings), "in the save")
	saved.add(len(partly), "of them in part or with a note")
	saved.add(len(notAtAll)+not.count(), "not in the save")
	p.closing("", kept, nil, saved)
	p.command("To see what it sets up on a computer", PlanFlags{Manifest: r.OutputPath}.command(runtime.GOOS))
	p.fileWord()
	return p.String()
}

// discovered says what the search on Linux could not read or place. said has the messages
// that the warnings show.
func (p *page) discovered(found *discovery.Result, said map[string]bool) {
	if found == nil {
		return
	}
	var sources, unplaced, notes byReason
	for _, source := range found.Sources {
		switch {
		case source.State == discovery.SourceNotAvailable:
			sources.add("not on this computer", source.ID)
		case !success(string(source.State), source.Reason, false):
			reason := because(source.Message, cmp.Or(source.Reason, "not_readable"))
			if source.Diagnostic != nil {
				reason = label(strings.TrimSuffix(reason, "."), source.Diagnostic.Code)
			}
			sources.add(reason, source.ID)
		}
	}
	for _, item := range found.Unresolved {
		reason := cmp.Or(reasonWords[item.Reason], placementWords[item.Reason], because(item.Message, item.Reason))
		if item.InSave != nil && *item.InSave {
			reason = "the save lists the package, for this kind of system only"
		}
		unplaced.add(reason, cmp.Or(item.DisplayName, item.ID))
	}
	for _, w := range found.Warnings {
		if !said[w.Message] {
			notes.add(because(w.Message, w.Code), cmp.Or(w.ItemID, w.Source))
		}
	}
	p.list("Programs that another computer does not get by themselves", nil, &unplaced)
	p.list("Sources of apps without an answer", nil, &sources)
	p.list("Notes about the search", nil, &notes)
}

func (r *VerifyResult) String() string {
	var p page
	p.line("Check of " + label(cmp.Or(r.Manifest.Name, r.Manifest.Path), r.Manifest.Path))
	f := VerifyFlags{Manifest: r.Manifest.Path}
	if r.flags != nil {
		f = *r.flags
	}
	failed, differs := r.body(&p)
	if failed > 0 {
		p.command("To see what would change", f.plan().command(runtime.GOOS))
	}
	if differs > 0 {
		sentence := "To change the versions that differ"
		if failed > 0 {
			sentence = "To install what is missing and change the versions that differ"
		}
		p.command(sentence, f.plan().apply().converging().command(runtime.GOOS))
	}
	p.fileWord()
	return p.String()
}

// body is shared with rebuild. Its counts guide the commands Endstate can offer.
func (r *VerifyResult) body(p *page) (failed, differs int) {
	var pass []string
	var fail, skip []textRow
	for _, item := range r.Results {
		name := nameOf(item.Link, cmp.Or(item.Name, item.ID, item.Ref, item.Type), item.ID)
		if success(item.Status, item.Reason, false) {
			pass = append(pass, name)
			continue
		}
		reason := placed(item.Message, item.Reason, item.Mapping)
		if item.Status != "fail" {
			reason = placed(item.Message, cmp.Or(item.Reason, item.Status), item.Mapping)
		}
		text := name + ": " + reason
		if item.Expected != "" {
			text += fmt.Sprintf(" (version %s, the setup wants %s)", cmp.Or(item.Version, "unknown"), item.Expected)
		}
		about := append(textRow{text}, mappingLines(item.Mapping, reason)...)
		if item.Status == "fail" {
			fail = append(fail, about)
			if item.Reason != driver.ReasonVersionDrift {
				failed++
			} else if item.Driver != catalogDriverName {
				differs++
			}
		} else {
			skip = append(skip, about)
		}
	}
	p.list("Not as in the setup", fail)
	p.list("Not checked", skip)
	p.inline("As in the setup", pass)
	p.warnings(r.Warnings)
	p.section(fmt.Sprintf("Checks: %d ok, %d failed, %d not checked.", len(pass), len(fail), len(skip)))
	return failed, differs
}
