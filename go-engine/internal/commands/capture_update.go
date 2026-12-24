// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

const (
	warningUncertainMatch   = "uncertain_match"
	warningUncertainLeftOut = "uncertain_match_left_out"
	warningPinnedKept       = "pinned_version_kept"
	warningPinnedDropped    = "pinned_version_dropped"
)

// updates says that the run adds to an earlier save.
func (f CaptureFlags) updates() bool { return f.Update && f.Manifest != "" }

// saveUpdate joins an earlier save with what this computer has. It asks the comparison of scan which
// app is which, with the same knowledge about the sources, and has no rule of its own for that. So a
// scan right after an update says nothing that the update did not say.
type saveUpdate struct {
	c saveComparison
	matched
	flags     *CaptureFlags
	detected  []capturedApp     // the apps of this computer, which are the first ones of c.found
	picked    map[string]bool   // detected IDs that --only names, and nil without --only
	partner   map[string]int    // of an app that --only names by the ID of the save: which of saved it is
	twice     map[string]string // the ID of an app that the save has twice, and the one that stands for both
	aside     []asideApp
	out       []capturedApp         // the person left them out
	decided   map[*computerApp]bool // the person named it in this run
	extra     []manifest.LeftOutApp // apps of the save that leave it, and that this computer does not name
	ownerless []place               // entries that can belong to a package of the save, so they are not added
	warnings  []CommandWarning
}

// asideApp is an installed app that the save does not get. It is one of partners, which are IDs in the
// save, or could be.
type asideApp struct {
	capturedApp
	partners []string
}

// inSave gives the app the ID of the entry that keeps its place.
func (a asideApp) inSave() capturedApp {
	a.ID = a.partners[0]
	return a.capturedApp
}

// readSaveToUpdate loads the save that flags name and compares it. An ID of --only that only the save
// has becomes the one that this computer gives the app.
func readSaveToUpdate(flags *CaptureFlags, reading *installedReading) (*saveUpdate, *envelope.Error) {
	save, err := loadManifest(flags.Manifest)
	if err != nil {
		return nil, err
	}
	if save.CaptureOS != "" && save.CaptureOS != captureGOOSFn() {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Update a capture on its source system. Use a new capture for this host.")
	}
	if computer, _ := readComputerID(); computer == "" || save.ComputerID != computer {
		for i := range save.Apps { // these are the versions of another computer
			save.Apps[i].SeenVersion, save.Apps[i].SeenSource = "", ""
		}
	}
	u := &saveUpdate{c: comparisonWith(save, reading, flags.sources), flags: flags, detected: reading.apps,
		partner: map[string]int{}, twice: map[string]string{}, decided: map[*computerApp]bool{}}
	u.c.updating = true
	u.matched = u.c.match()
	u.findDoubles()
	u.translateOnly()
	return u, nil
}

// fileOrder gives the indexes of saved in the order of the file.
func (u *saveUpdate) fileOrder() []int {
	order := make([]int, len(u.saved))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return u.saved[a].position - u.saved[b].position })
	return order
}

// packageKey is what a setup installs for app on this system, or its uninstall entry.
func packageKey(app capturedApp) string {
	in := installPlace(app)
	if in.source == "nix" {
		in.ref = nixPackage(in.ref)
	}
	if in.ref != "" {
		return in.key()
	}
	if listed, ok := listedPlace(app.Fingerprint); ok {
		return listed.key()
	}
	return ""
}

// findDoubles finds the apps that the save has more than once, such as a Nix package with one entry
// for each version. The first one stays.
func (u *saveUpdate) findDoubles() {
	first := map[string]int{}
	for _, i := range u.fileOrder() {
		app := u.saved[i].capturedApp
		key := packageKey(app)
		if key == "" {
			continue
		}
		key += "\x00" + app.Version
		if at, twice := first[key]; !twice {
			first[key] = i
		} else if !namesOtherSystem(app) {
			u.here[at] = cmp.Or(u.here[at], u.here[i])
			u.twice[app.ID] = u.saved[at].ID
		}
	}
}

// namesOtherSystem says that app has a package of another system too, as in an edited save. No double
// may take that with it.
func namesOtherSystem(app capturedApp) bool {
	for goos, ref := range app.Refs {
		if goos != captureGOOSFn() && ref != "" {
			return true
		}
	}
	return false
}

// entry gives the ID that stands for id, when the save has one app twice.
func (u *saveUpdate) entry(id string) string {
	if u == nil {
		return id
	}
	return cmp.Or(u.twice[id], id)
}

// reading gives an installed app as this computer has it. A module that only finds a program names no
// app that a save could have.
func (u *saveUpdate) reading(n int) (capturedApp, bool) {
	if n < len(u.detected) {
		return u.detected[n], true
	}
	return u.c.found[n].capturedApp, u.c.found[n].module == ""
}

// rowsOf gives the rows with an app that is says yes to.
func (u *saveUpdate) rowsOf(is func(capturedApp) bool) (rows []*computerApp) {
	for _, row := range u.found {
		if slices.ContainsFunc(row.readings, func(n int) bool { app, ok := u.reading(n); return ok && app.detectedID != "" && is(app) }) {
			rows = append(rows, row)
		}
	}
	return rows
}

func (u *saveUpdate) translateOnly() {
	ids := parseOnlyIDs(u.flags.Only)
	for n, id := range ids {
		if slices.ContainsFunc(u.detected, func(app capturedApp) bool { return app.detectedID == id }) {
			continue
		}
		at := slices.IndexFunc(u.saved, func(app savedApp) bool { return app.ID == u.entry(id) })
		if at < 0 {
			continue
		}
		var rows []*computerApp
		for _, row := range u.found {
			if row == u.here[at] || u.here[at] == nil && row.saved == nil && slices.Contains(row.couldBe, at) {
				rows = append(rows, row)
			}
		}
		if len(rows) != 1 {
			continue
		}
		for _, reading := range rows[0].readings {
			if app, ok := u.reading(reading); ok && app.detectedID != "" {
				ids[n], u.partner[app.detectedID] = app.detectedID, at
				break
			}
		}
	}
	u.flags.Only = strings.Join(ids, ",")
}

// join gives the apps of the new save. selected are the detected apps, or those that --only names. The
// others then stay as the save has them.
func (u *saveUpdate) join(selected []capturedApp) (saved []capturedApp) {
	if u.flags.Only != "" {
		u.picked = map[string]bool{}
		for _, app := range selected {
			u.picked[app.detectedID] = true
		}
		for _, row := range u.rowsOf(func(app capturedApp) bool { return u.picked[app.detectedID] }) {
			u.decided[row] = true
		}
		u.takePartners()
	}

	usedIDs, claimed := map[string]bool{}, map[int]string{} // by which entry
	missed := map[*computerApp][]string{}
	for _, i := range u.fileOrder() {
		was, row := u.saved[i], u.here[i]
		picked := u.decided[row]
		if u.twice[was.ID] != "" && (u.picked == nil || picked) {
			continue
		}
		app := was.capturedApp
		if u.picked == nil && captureGOOSFn() != "windows" && was.Refs["windows"] == "" {
			app.Version = "" // only a package manager of Windows can hold it
		}
		if n, isApp := u.readingFor(i, row); isApp {
			now, _ := u.reading(n)
			next, taken := app, false
			switch {
			case u.picked != nil && !picked:
			case claimed[n] != "" && !was.held() && !namesOtherSystem(was.capturedApp):
				u.twice[was.ID] = claimed[n]
				continue
			case claimed[n] == "":
				claimed[n] = was.ID
				next, taken = u.update(was, now, picked)
			}
			if app = next; !taken {
				missed[row] = append(missed[row], was.ID)
			}
		}
		saved = append(saved, app)
		usedIDs[strings.ToLower(strings.TrimSpace(app.ID))] = true
	}
	for i, setting := range u.c.save.Settings {
		if !slices.ContainsFunc(saved, func(app capturedApp) bool { return app.ID == setting.AppID }) {
			u.c.save.Settings[i].AppID = u.entry(setting.AppID)
		}
	}

	for _, row := range u.found {
		if partners := missed[row]; len(partners) > 0 {
			u.setAside(row, partners)
		}
		if row.saved != nil {
			continue
		}
		for _, n := range row.readings {
			app, ok := u.reading(n)
			if !ok || app.detectedID == "" {
				continue
			}
			unclear := len(row.couldBe)+len(row.couldBeOut) > 0
			isOut := len(row.leftOut) > 0 || len(row.couldBe) == 0 && unclear
			switch id := cmp.Or(app.Driver, app.Source, app.Backend, "winget"); {
			case u.picked[app.detectedID], u.picked == nil && !isOut && !unclear && !u.unknownOwner(app):
				app.ID = deterministicCaptureID(app.ID, id, usedIDs)
				saved = append(saved, app)
			case u.picked == nil && isOut:
				app.ID = deterministicCaptureID(app.ID, id, usedIDs)
				u.out = append(u.out, app)
			case u.picked == nil && !unclear && app.Fingerprint != nil:
				u.ownerless = append(u.ownerless, place{"uninstall_list", app.Fingerprint.Key})
			}
		}
		if len(row.couldBe) > 0 && !u.decided[row] {
			var partners []string
			for _, i := range row.couldBe {
				partners = append(partners, u.saved[i].ID)
			}
			u.setAside(row, partners)
		}
	}
	return saved
}

// unknownOwner says that app can belong to a package of the save whose manager did not answer.
func (u *saveUpdate) unknownOwner(app capturedApp) bool {
	return app.SeenSource == "uninstall_list" && !u.c.knowsOwners()
}

// takePartners lets the person decide: an app that --only names is the one of the save that it could be.
func (u *saveUpdate) takePartners() {
	for _, row := range u.found {
		if row.saved != nil || !u.decided[row] {
			continue
		}
		could := slices.Clone(row.couldBe)
		slices.SortFunc(could, func(a, b int) int { return u.saved[a].position - u.saved[b].position })
		for _, n := range row.readings {
			if app, ok := u.reading(n); ok {
				if i, named := u.partner[app.detectedID]; named {
					could = slices.Insert(could, 0, i)
				}
			}
		}
		for _, i := range could {
			if u.here[i] == nil {
				u.here[i], row.saved = row, &u.saved[i]
				for other := range u.saved {
					if u.twice[u.saved[other].ID] == u.saved[i].ID {
						u.here[other] = row
					}
				}
				break
			}
		}
	}
}

// readingFor gives the installed app of row that is most surely the entry i of the save.
func (u *saveUpdate) readingFor(i int, row *computerApp) (reading int, ok bool) {
	if row == nil {
		return 0, false
	}
	best := 0
	for _, n := range row.readings {
		app, isApp := u.reading(n)
		if !isApp {
			continue
		}
		rank := 0
		for id := identityOf(app, nil); rank < len(id) && !overlap(id[rank], u.identities[i][rank]); {
			rank++
		}
		if !ok || rank < best {
			reading, ok, best = n, true, rank
		}
	}
	return reading, ok
}

// update gives the entry was all that this computer says about its app, or leaves it as it is. picked
// says that the person named the app.
func (u *saveUpdate) update(was savedApp, now capturedApp, picked bool) (capturedApp, bool) {
	before := installPlace(was.capturedApp)
	if from := cmp.Or(was.SeenSource, before.source); !picked && from != "" && from != now.SeenSource &&
		(!u.c.answers(from) || u.c.isUnread(was.capturedApp, was.mapped) || now.SeenSource == "uninstall_list" && u.c.anyFailed()) {
		return was.capturedApp, false // the app can still be there too
	}

	app, goos := now, captureGOOSFn()
	app.ID, app.Manual, app.Version, app.Refs = was.ID, was.Manual, was.Version, maps.Clone(was.Refs)
	if app.Refs == nil {
		app.Refs = map[string]string{}
	}
	if ref := now.Refs[goos]; ref != "" && installPlace(now).key() != before.key() {
		app.Refs[goos] = ref
	} else { // without a package of now, a setup can still install the one of the save
		app.Driver, app.Source = was.Driver, was.Source
	}
	if goos != "windows" {
		app.Fingerprint = was.Fingerprint
		if was.Refs["windows"] == "" {
			app.Version = ""
		}
		return app, true
	}
	app.Equivalents = was.Equivalents
	if app.Fingerprint == nil {
		app.Fingerprint = u.stillListed(was.Fingerprint, now)
	}

	after := installPlace(app)
	canHold := after.source == packagesource.Winget || after.source == "chocolatey"
	switch {
	case u.flags.Pin && canHold && readVersion(now.InstalledVersion) != "":
		app.Version = now.InstalledVersion
	case !was.held():
		if u.flags.Pin && !canHold || before.key() != after.key() {
			app.Version = "" // it holds nothing, such as the text "Unknown"
		}
	case !picked && (now.Refs[goos] == "" || before.key() != after.key()):
		u.warnPinned(warningPinnedKept, was, now, fmt.Sprintf("The save keeps its package from %s and version %s.", before.source, was.Version))
		return was.capturedApp, false
	case before.key() != after.key():
		u.warnPinned(warningPinnedDropped, was, now, fmt.Sprintf("The save has this package now, and no longer version %s from %s.", was.Version, before.source))
		app.Version = ""
	default:
		if change, _, _ := u.c.versions(foundApp{capturedApp: now}, was); change == "moved" {
			u.warnPinned(warningPinnedKept, was, now, fmt.Sprintf("The save keeps version %s.", was.Version))
		}
	}
	return app, true
}

// stillListed gives the uninstall entry was with its version of now, if it still belongs to app.
func (u *saveUpdate) stillListed(was *manifest.InstallFingerprint, app capturedApp) *manifest.InstallFingerprint {
	entries := app.entries
	if u.c.sources["uninstall_list"] != discovery.SourceSucceeded {
		entries = u.c.listed // nobody knows which of them belong to app
	}
	for _, entry := range entries {
		if id := entryIdentity(entry); id != "" && id == captureFingerprintIdentity(was) {
			return &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion}
		}
	}
	if u.c.sources["uninstall_list"] == discovery.SourceFailed || was != nil && u.c.isUnread(capturedApp{Fingerprint: was}, nil) {
		return was
	}
	return nil
}

func (u *saveUpdate) setAside(row *computerApp, partners []string) {
	for i, id := range partners {
		partners[i] = u.entry(id)
	}
	slices.Sort(partners)
	partners = slices.Compact(partners)
	for _, n := range row.readings {
		if app, ok := u.reading(n); ok && app.detectedID != "" {
			u.aside = append(u.aside, asideApp{app, partners})
		}
	}
}

func (u *saveUpdate) warn(code string, app capturedApp, message string) {
	entry := leftOutEntry(app)
	u.warnings = append(u.warnings, CommandWarning{Code: code, Message: message, Driver: cmp.Or(app.Driver, app.Backend), Source: entry.Source, Ref: entry.Ref})
}

func (u *saveUpdate) warnPinned(code string, was savedApp, now capturedApp, rest string) {
	u.warn(code, now, fmt.Sprintf("%s (%s) is held at version %s from %s, and this computer has version %s from %s. %s",
		cmp.Or(now.Name, was.Name, was.ID), was.ID, was.Version, installPlace(was.capturedApp).source, cmp.Or(now.SeenVersion, "unknown"), now.SeenSource, rest))
}

// warnUncertain names an app that nothing proves to be the one of the save that it is like. scan says
// "uncertain_match" of the same apps.
func (u *saveUpdate) warnUncertain(row *computerApp) {
	if len(row.couldBe)+len(row.couldBeOut) == 0 {
		return
	}
	app, _ := u.reading(row.readings[0])
	if u.unknownOwner(app) {
		return // scan says that a source failed
	}
	name := func(name, id string) string { return fmt.Sprintf("%s (%s)", cmp.Or(name, id), id) }
	now := name(app.Name, app.detectedID)
	var could []string
	if len(row.couldBe) > 0 {
		for _, i := range row.couldBe {
			could = append(could, name(u.saved[i].Name, u.saved[i].ID))
		}
		u.warn(warningUncertainMatch, app, fmt.Sprintf("%s on this computer can be %s of the save, and nothing proves it. The save stays as it was and does not get this app a second time. To give the save the app of this computer, run capture --update --only %s.", now, strings.Join(could, " or "), app.detectedID))
		return
	}
	for _, n := range row.couldBeOut {
		could = append(could, cmp.Or(u.c.leftOut[n].Name, u.c.leftOut[n].Ref))
	}
	u.warn(warningUncertainLeftOut, app, fmt.Sprintf("%s on this computer can be %s, which an earlier save left out, and nothing proves it. It stays out too. To save it, run capture --update --only %s.", now, strings.Join(could, " or "), app.detectedID))
}

// partial says that the save lists less than the computer has.
func (u *saveUpdate) partial() bool { return u != nil && len(u.aside) > 0 }

// beside gives what is installed and not in the save, for the search for settings. With --only the
// settings of the other apps stay as they were.
func (u *saveUpdate) beside() (apps []capturedApp) {
	if u == nil || u.picked != nil {
		return nil
	}
	for _, app := range u.aside {
		apps = append(apps, app.inSave())
	}
	return append(apps, u.out...)
}

// settingsToKeep are the settings of a save that an update with --only takes over as they are.
type settingsToKeep struct {
	save        string // the path of the earlier save
	others      []manifest.App
	preferences []manifest.PortableSetting
}

// toRead gives those of apps whose settings files this run reads. The files of the others come from the
// earlier save when --only names some apps, and keep is nil when nothing comes from there. A file for
// others takes nothing from there: it holds the settings of the named apps only.
func (u *saveUpdate) toRead(apps []capturedApp) (read []manifest.App, keep *settingsToKeep) {
	if u == nil || u.picked == nil || u.flags.Share || u.flags.Sanitize || u.flags.Portable {
		return buildModuleMatchApps(apps), nil
	}
	picked := func(app capturedApp) bool { return u.picked[app.detectedID] }
	others := slices.DeleteFunc(slices.Clone(apps), picked)
	return buildModuleMatchApps(matching(apps, picked)), &settingsToKeep{save: u.flags.Manifest, others: buildModuleMatchApps(others), preferences: u.c.save.Settings}
}

// from says what the new save takes over. catalog are the modules that this run reads: what they have in
// the earlier save goes, except when an app uses one too that nobody named. Then it goes only for
// something newer.
func (k *settingsToKeep) from(prepared *captureConfigPreparation, exclusion captureExclusion) *bundle.KeptSettings {
	if k == nil {
		return nil
	}
	drop := maps.Clone(exclusion.modules)
	if drop == nil {
		drop = map[string]bool{}
	}
	users, used := newModuleUsers(prepared.Everything, k.preferences), map[string]bool{}
	for _, app := range k.others {
		maps.Copy(used, users.of(app))
	}
	for id := range prepared.Catalog {
		drop[id] = drop[id] || !used[id]
	}
	return &bundle.KeptSettings{Save: k.save, Catalog: modules.FilterCatalogForPlatform(prepared.Everything, captureGOOSFn()), Drop: drop}
}

// leftOut gives the apps that the person left out of the earlier save: those of this computer, and those
// that it does not name now. Their settings can still be here.
func (u *saveUpdate) leftOut() (here []capturedApp, absent []manifest.App) {
	if u == nil || u.picked != nil {
		return nil, nil
	}
	for n, left := range u.c.leftOut {
		if slices.ContainsFunc(u.found, func(row *computerApp) bool { return slices.Contains(row.leftOut, n) }) {
			continue
		}
		app := manifest.App{ID: left.Ref, DisplayName: left.Name, Refs: map[string]string{}}
		switch goos := captureGOOSFn(); {
		case left.Source == "uninstall_list", left.Source == "other":
		case left.Source == packagesource.Winget, left.Source == packagesource.MSStore:
			app.Refs[goos], app.Driver, app.Source = left.Ref, "winget", left.Source
		case distro.IsManager(left.Source):
			app.ID = modules.InventoryIdentity(left.Source, left.Ref)
		case left.Source == "nix_user":
			app.Refs[goos], app.Driver = left.Ref, "nix"
		default:
			app.Refs[goos], app.Driver = left.Ref, left.Source
		}
		absent = append(absent, app)
	}
	return u.out, absent
}

// names says that the person left out an app with this ID in an earlier save.
func (u *saveUpdate) names(id string) bool {
	return u != nil && slices.ContainsFunc(u.c.leftOut, func(left leftOutApp) bool {
		return id == left.Source+":"+strings.TrimSpace(left.Ref) || strings.EqualFold(id, wingetIDToManifestID(left.Ref)) || slices.Contains(left.ids, strings.ToLower(id))
	})
}

// decide notes that the person named apps in this run.
func (u *saveUpdate) decide(apps []capturedApp) {
	if u == nil {
		return
	}
	for _, app := range apps {
		if row := u.rowWith(app.detectedID); row != nil {
			u.decided[row] = true
		}
	}
}

// leaveTogether lets --exclude decide for both apps of a pair that nothing proves to be one. leaving are
// the IDs of saved that leave, and it adds the ones that could only be an app that --exclude names. It
// gives the installed apps that leave with them.
func (u *saveUpdate) leaveTogether(leaving map[string]bool, saved []capturedApp) (together []capturedApp) {
	if u == nil {
		return nil
	}
	named := func(app asideApp) bool { return u.decided[u.rowWith(app.detectedID)] }
	for _, app := range saved {
		others, open := false, false
		for _, aside := range u.aside {
			if slices.Contains(aside.partners, u.entry(app.ID)) {
				others, open = true, open || !named(aside)
			}
		}
		if others && !open && !leaving[app.ID] {
			leaving[app.ID] = true
			together = append(together, app)
		}
	}
	left := func(id string) bool {
		return !slices.ContainsFunc(saved, func(app capturedApp) bool { return u.entry(app.ID) == id && !leaving[app.ID] })
	}
	var stay []asideApp
	for _, aside := range u.aside {
		partners := slices.DeleteFunc(slices.Clone(aside.partners), left)
		if len(partners) > 0 && !named(aside) {
			aside.partners = partners
			stay = append(stay, aside)
			continue
		}
		together = append(together, aside.capturedApp)
		u.decide([]capturedApp{aside.capturedApp})
	}
	// Someone who leaves out an app of the save does so for good, also when nobody can say now whether
	// this computer has it.
	for _, i := range u.fileOrder() {
		app := u.saved[i]
		if !leaving[app.ID] || slices.ContainsFunc(saved, func(own capturedApp) bool { return own.ID == app.ID && own.detectedID != "" }) {
			continue
		}
		recorded, open := false, false
		for _, aside := range u.aside {
			if slices.Contains(aside.partners, u.entry(app.ID)) {
				recorded, open = true, open || !named(aside)
			}
		}
		if change, _ := u.c.missing(app, u.found); open || !recorded && (change != "gone" || u.doubtful[i]) {
			u.extra = append(u.extra, u.leftOutOf(app))
		}
	}
	u.aside = stay
	return together
}

func (u *saveUpdate) rowWith(id string) *computerApp {
	for _, row := range u.rowsOf(func(app capturedApp) bool { return app.detectedID == id }) {
		return row
	}
	return nil
}

// leftOutOf names an app of the save that this computer does not name now.
func (u *saveUpdate) leftOutOf(app savedApp) manifest.LeftOutApp {
	entry := leftOutEntry(app.capturedApp)
	entry.Source, entry.Ref = u.c.savedPlace(app)
	return entry
}

// keptAside gives the apps set aside whose entry stays in the save.
func (u *saveUpdate) keptAside() (apps []capturedApp) {
	if u != nil && u.picked == nil {
		for _, app := range u.aside {
			apps = append(apps, app.inSave())
		}
	}
	return apps
}

// record gives the apps of this computer that the save says to be left out, and brings the ones of the
// earlier save up to date. store are the apps that --exclude-store-apps keeps out. The warnings say what
// the person can still decide.
func (u *saveUpdate) record(store []capturedApp) (found []capturedApp, warnings []CommandWarning) {
	open := map[int]bool{}
	drop := map[int]bool{}
	for _, row := range u.found {
		for _, n := range row.leftOut {
			drop[n] = u.picked == nil || u.decided[row] || drop[n]
		}
		for _, n := range row.couldBeOut {
			drop[n] = true
			open[n] = open[n] || !u.decided[row]
		}
	}
	u.c.save.LeftOut = u.extra
	for n, left := range u.c.leftOut {
		if !drop[n] || open[n] {
			u.c.save.LeftOut = append(u.c.save.LeftOut, left.LeftOutApp)
		}
	}
	for _, app := range u.detected {
		row := u.rowWith(app.detectedID)
		unproven := row.saved == nil && len(row.leftOut) == 0 && len(row.couldBeOut) > 0
		if u.flags.exclusion.names(app) && (u.decided[row] || !unproven) {
			found = append(found, app) // the record has the other app, which it could be
		}
	}
	if u.picked == nil {
		found = append(found, store...)
		for _, row := range u.found {
			if !u.decided[row] {
				u.warnUncertain(row)
			}
		}
	}
	return found, u.warnings
}
