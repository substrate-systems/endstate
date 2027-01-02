// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

const (
	warningUncertainMatch   = "uncertain_match"
	warningUncertainLeftOut = "uncertain_match_left_out"
	warningNoDetails        = "winget_details_unavailable"
	warningUnowned          = "inventory_union_skipped"
	warningManualText       = "manual_text_dropped"
	warningLeftOutJoined    = "left_out_joined"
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
	guessed   map[int]bool      // of saved: --only says which app it is, and nothing proves it
	twice     map[string]string // the ID of an app that the save has twice, and the one that stands for both
	aside     []asideApp
	out       []capturedApp               // the person left them out
	decided   map[*computerApp]bool       // the person named it in this run
	renewed   map[*computerApp]bool       // its entry in the save has what this computer says now
	gone      *excludedApps               // what --exclude takes out of the save, and nil without any
	extra     []manifest.LeftOutApp       // the same apps, with the names that the save and this computer give them
	ownerless []place                     // what nobody can say now which app it is, so it is not added
	tokens    map[string]bool             // of --only that name an entry of leftOut, and no app of this computer
	takenIn   map[int]bool                // the entries of leftOut that --only took a name from
	joins     map[int]manifest.LeftOutApp // the name that an entry of leftOut lost, because the save holds that app
	warnings  []CommandWarning
}

// asideApp is an installed app that the save does not get. It is one of partners, which are IDs in the
// save, or could be.
type asideApp struct {
	capturedApp
	partners []string
	certain  bool // it is one of them, and the entry stays as it was for another reason
}

// inSave gives the app the ID of the entry that keeps its place.
func (a asideApp) inSave() capturedApp {
	a.ID, a.ofSave = a.partners[0], a.certain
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
	warnings := leaveOutSavedLogins(save)
	flags.incompleteInventory = flags.incompleteInventory || len(warnings) > 0
	var excluded []string
	for _, id := range parseOnlyIDs(flags.Exclude) {
		excluded = append(excluded, excludeUnescapes.Replace(id))
	}
	flags.links.update(save, flags)
	c := comparisonWith(save, reading, flags.sources, excluded...)
	u := &saveUpdate{warnings: warnings, c: c, flags: flags, detected: c.apps,
		partner: map[string]int{}, guessed: map[int]bool{}, twice: map[string]string{}, decided: map[*computerApp]bool{}, renewed: map[*computerApp]bool{}, tokens: map[string]bool{}}
	u.c.updating = true
	u.matched = u.c.match()
	u.findDoubles()
	u.findBareRows()
	u.findOwnedEntries()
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

// findBareRows finds the rows of bareRowOf. They leave the save.
func (u *saveUpdate) findBareRows() {
	for i, app := range u.saved {
		if row := u.c.bareRowOf(u.saved, i, u.found); row != nil && row == u.here[i] && u.twice[app.ID] == "" {
			u.twice[app.ID] = u.entry(row.saved.ID)
		}
	}
}

// findOwnedEntries finds the uninstall entries that the save has as apps of their own beside their
// package, or beside another entry of it, because the earlier reading had no details. What the person
// says of one of them holds for all.
func (u *saveUpdate) findOwnedEntries() {
	stays := map[*computerApp]int{}
	for _, i := range u.fileOrder() {
		row := u.here[i]
		if row == nil || u.twice[u.saved[i].ID] != "" {
			continue
		}
		if at, there := stays[row]; !there || isEntry(u.saved[at]) && !isEntry(u.saved[i]) {
			stays[row] = i
		}
	}
	for i, app := range u.saved {
		at, there := stays[u.here[i]]
		if there && isEntry(u.saved[at]) && !u.c.answers("uninstall_list") {
			continue // the package does not come into the save in this run, so each entry keeps its place
		}
		if there && at != i && isEntry(app) && !namesOtherSystem(app.capturedApp) && u.twice[app.ID] == "" {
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

// had says that the app that the earlier save has as id has the exact name there.
func (u *saveUpdate) had(id, name string) bool {
	return u != nil && slices.ContainsFunc(u.saved, func(was savedApp) bool { return was.ID == id && exactName(was.capturedApp) == name })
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
			ids[n] = u.leftOutNamed(id)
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

// namesEntry says that token, such as winget:Example.Notes, is a name of entry.
func namesEntry(token string, entry manifest.LeftOutApp) bool {
	source, ref, _ := strings.Cut(excludeUnescapes.Replace(token), ":")
	return ref != "" && slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool {
		return name.Source == source && strings.EqualFold(strings.TrimSpace(name.Ref), ref)
	})
}

// leftOutNamed gives the ID on this computer of the app that id names as an entry of leftOut, such as
// winget:Example.Notes. It is the app with exactly this name, or the one that the same source has under a
// new name now. Without such an app, id itself stands for the entry. It stands for nothing while the app can
// be here all the same: the run would take the entry away and add no app.
func (u *saveUpdate) leftOutNamed(id string) string {
	source, ref, _ := strings.Cut(excludeUnescapes.Replace(id), ":")
	state := u.c.sources[source]
	hidden := state == discovery.SourceFailed || state == "" && (captureGOOSFn() == "windows" || source != "other") || // it was not asked
		u.isUnreadPlace(source, ref) ||
		source == "uninstall_list" && slices.ContainsFunc(u.c.listed, func(entry arp.Entry) bool { return strings.EqualFold(entry.Key, ref) })
	named := func(left leftOutApp) bool { return namesEntry(id, left.LeftOutApp) }
	if !slices.ContainsFunc(u.c.leftOut, named) {
		return id
	}
	var exact, renamed []string // detected IDs, one for each app
	for _, row := range u.found {
		itself, sameSource, hasEntry, detected := false, false, false, ""
		for _, r := range row.readings {
			if app, ok := u.reading(r); ok && app.detectedID != "" {
				detected = cmp.Or(detected, app.detectedID)
				itself = itself || app.SeenSource == source && namesEntry(id, leftOutEntry(app))
				sameSource = sameSource || app.SeenSource == source
				hasEntry = hasEntry || source == "uninstall_list" && place{source, ref}.canBe(app, nil)
			}
		}
		// Only its own name takes in an app that has an entry of its own in the list.
		isIts := slices.ContainsFunc(row.leftOut, func(n int) bool { return named(u.c.leftOut[n]) }) &&
			!slices.ContainsFunc(u.c.leftOut, func(left leftOutApp) bool { return !named(left) && row.isLeftOutItself(left) })
		switch {
		case detected == "":
		case itself, hasEntry && isIts:
			exact = append(exact, detected)
		case sameSource && isIts:
			renamed = append(renamed, detected)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0]
	case hidden:
		return id
	case len(exact) == 0 && len(renamed) == 1:
		return renamed[0]
	}
	u.tokens[id] = true
	return id
}

func (u *saveUpdate) isUnreadPlace(source, ref string) bool {
	return slices.ContainsFunc(u.c.unread, func(p place) bool { return p.source == source && strings.EqualFold(p.ref, ref) })
}

// withTokens adds to known what --only names and no app of this computer has.
func (u *saveUpdate) withTokens(known map[string]bool) map[string]bool {
	if u == nil || len(u.tokens) == 0 {
		return known
	}
	all := maps.Clone(u.tokens)
	maps.Copy(all, known)
	return all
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
	for _, was := range u.saved {                           // so that a new app never looks like one that left
		usedIDs[strings.ToLower(strings.TrimSpace(was.ID))] = true
	}
	for _, id := range u.flags.links.newIDs() {
		usedIDs[strings.ToLower(id)] = true
	}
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
			case claimed[n] != "" && !was.held() && !namesOtherSystem(was.capturedApp) && (!isEntry(was) || u.renewed[row]):
				u.twice[was.ID] = claimed[n]
				continue
			case claimed[n] == "":
				claimed[n] = was.ID
				next, taken = u.update(was, now, picked)
				if taken && row.likeness && row.saved == &u.saved[i] && next.Fingerprint != nil &&
					captureFingerprintIdentity(next.Fingerprint) != captureFingerprintIdentity(was.Fingerprint) {
					next.likeness = keep.LikenessMessage(cmp.Or(was.Name, was.ID))
				}
				u.renewed[row] = u.renewed[row] || taken
			}
			if app = next; !taken {
				missed[row] = append(missed[row], was.ID)
			}
		} else if u.picked == nil && isEntry(was) {
			app = u.withEntryOfNow(app)
		}
		app.ofSave = true
		saved = append(saved, app)
	}
	saved = u.settle(saved, nil)
	kept := map[string]bool{}
	for _, app := range saved {
		kept[app.ID] = true
	}
	for i, setting := range u.c.save.Settings {
		if !kept[setting.AppID] {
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
			case u.picked == nil && !isOut && !unclear && app.nameless():
				u.ownerless = append(u.ownerless, installPlace(app))
			case u.picked[app.detectedID], u.picked == nil && !isOut && !unclear && !u.unknownOwner(app):
				if was := u.c.waitingAs(row); was != nil && !usedIDs[strings.ToLower(strings.TrimSpace(was.ID))] {
					// An app that waited comes back as the save knew it, with its ID and the version that it holds.
					app, _ = u.update(savedAppOf(*was), app, u.picked[app.detectedID])
					usedIDs[strings.ToLower(strings.TrimSpace(app.ID))] = true
				} else {
					app.ID = deterministicCaptureID(app.ID, id, usedIDs)
				}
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

// withEntryOfNow brings an app that the save has as an uninstall entry up to date, while a package can
// own the entry.
func (u *saveUpdate) withEntryOfNow(app capturedApp) capturedApp {
	for _, now := range u.flags.unowned {
		if captureFingerprintIdentity(now.Fingerprint) == captureFingerprintIdentity(app.Fingerprint) {
			app.Name, app.Fingerprint = cmp.Or(now.Name, app.Name), now.Fingerprint
			app.saw(now.SeenVersion, now.SeenSource)
		}
	}
	return app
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
		for _, i := range u.fileOrder() { // a package of the save stays an app of its own beside a left-out one
			if u.here[i] == nil && len(row.leftOut) > 0 && isEntry(u.saved[i]) && overlap(u.identities[i][byPackage], row.identity[byPackage]) {
				could = append(could, i)
			}
		}
		for _, n := range row.readings {
			if app, ok := u.reading(n); ok {
				if i, named := u.partner[app.detectedID]; named {
					could = slices.Insert(could, 0, i)
				}
			}
		}
		for _, i := range could {
			if u.here[i] == nil {
				u.here[i], u.guessed[i], row.saved = row, true, &u.saved[i]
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

// settle is the last word on what leaves the save. It goes over each app of the earlier save that saved, the
// apps of the new one, does not have or that leaving takes out. The app may go when the person named it, or
// when it is certainly the same installation as one that stays or that the person named. Every other one goes
// back as it was, and a warning names it. leaving says after this only what is true, and is nil before
// --exclude had its turn.
func (u *saveUpdate) settle(saved []capturedApp, leaving *excludedApps) (kept []capturedApp) {
	if leaving == nil {
		leaving = &excludedApps{}
	}
	kept = leaving.without(saved)
	stays, before, now := map[string]bool{}, map[string]int{}, map[string]int{} // by ID, the last two with their place
	for _, app := range kept {
		stays[app.ID] = true
	}
	for i := len(u.saved) - 1; i >= 0; i-- {
		before[u.saved[i].ID] = i
	}
	for i := len(saved) - 1; i >= 0; i-- {
		now[saved[i].ID] = i
	}
	for _, i := range u.fileOrder() {
		was, one := u.saved[i], u.entry(u.saved[i].ID)
		if stays[was.ID] {
			continue
		}
		j := before[one]
		proven := samePackage(was.capturedApp, u.saved[j].capturedApp) && i != j || u.isProven(i) && u.here[i] == u.here[j] && u.isProven(j)
		named := cmp.Or(leaving.saved[was.ID], leaving.saved[one])
		at, joined := now[one]
		switch {
		case named == "" && proven && i != j && joined:
			continue // it goes on under the other name
		case leaving.isNamed(was.capturedApp), joined && saved[at].detectedID == was.ID && leaving.isNamed(saved[at]):
			if joined && was.ID == one {
				leaving.packageToo(saved[at], named)
				if was.Fingerprint != nil && packageKey(was.capturedApp) != packageKey(saved[at]) { // two packages have the entry
					leaving.packageToo(was.capturedApp, cmp.Or(named, titleOf(saved[at].shown(), exactName(saved[at]))))
				}
			}
			continue
		case named != "" && (proven || leaving.sure[was.ID]):
			leaving.alsoOut(was.capturedApp, named)
			continue
		}
		delete(u.twice, was.ID)
		kept, stays[was.ID] = append(kept, was.capturedApp), true
		if joined && named != "" {
			delete(leaving.saved, was.ID)
			leaving.like(saved[at], was.ID)
			continue
		}
		u.warn(warningUncertainMatch, was.capturedApp, fmt.Sprintf("%s stays in the save as it was. It could be %s, and nothing proves it.", titleOf(was.shown(), was.ID), titleOf(u.saved[j].shown(), one)))
	}
	return kept
}

// isProven says that more than a similar name or the word of the person makes the app i of the save the one
// of this computer that it goes with.
func (u *saveUpdate) isProven(i int) bool {
	row := u.here[i]
	return row != nil && (!row.byName && !u.guessed[i] || overlap(u.identities[i][byPackage], row.proven()) || overlap(u.identities[i][byOrigin], row.identity[byOrigin]))
}

// samePackage says that the save has one package, or one uninstall entry, under two names.
func samePackage(a, b capturedApp) bool {
	return packageKey(a) != "" && packageKey(a) == packageKey(b)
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
	if isLinkRow(was.Download, was.Manual) {
		return was.capturedApp, true // a link and a package in one row would make both unusable
	}
	before := installPlace(was.capturedApp)
	if from := cmp.Or(was.SeenSource, before.source); !picked && from != "" && from != now.SeenSource &&
		(!u.c.answers(from) || u.c.isUnread(was.capturedApp, was.mapped) || now.SeenSource == "uninstall_list" && u.c.anyFailed()) {
		return was.capturedApp, false // the app can still be there too
	}

	app, goos := now, captureGOOSFn()
	app.Name = cmp.Or(now.Name, was.Name)
	switch ref, name := now.Refs["darwin"], was.nameOfCask(); {
	case nameOfTap(ref) != "":
		// The name of Homebrew takes the place of the reference that an earlier engine saved, and not of a name of a person.
		if ownName(ref, was.ID, name) != "" || name != "" && name != was.ID && was.SeenSource != "brew" {
			app.Name = name
		}
	case isCaskRef(ref) && now.Name == caskToken(ref) && name != was.ID:
		app.Name = cmp.Or(name, now.Name) // a token takes the place of no name that says more
	}
	app.ID, app.Manual, app.Version, app.Refs = was.ID, was.Manual, was.Version, maps.Clone(was.Refs)
	switch {
	case now.Manual != nil && was.Manual != nil: // an app of a Mac can have moved
		app.Manual = new(*was.Manual)
		app.Manual.VerifyPath = now.Manual.VerifyPath
		if own := app.Manual.Instructions; own == "" || own == fromAppStore { // no text of a person
			app.Manual.Instructions = now.Manual.Instructions
		}
	case len(now.macCask) > 0 && was.SeenSource == "other":
		app.Manual = nil       // Homebrew brings it now
		if was.Manual != nil { // a row that a person changed can have none
			u.warnManualText(now, was)
		}
	}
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
	if app.Fingerprint == nil && !(now.byName && isEntry(was)) { // a name alone gives no package the entry of a program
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

// stillListed gives the uninstall entry was with its version of now. Without a version the entry stands
// for its key alone, because app no longer has it.
func (u *saveUpdate) stillListed(was *manifest.InstallFingerprint, app capturedApp) *manifest.InstallFingerprint {
	entries := app.entries
	if app.blind || u.c.sources["uninstall_list"] != discovery.SourceSucceeded {
		entries = u.c.listed // nobody knows which of them belong to app
	}
	for _, entry := range entries {
		if id := entryIdentity(entry); id != "" && id == captureFingerprintIdentity(was) {
			return &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion}
		}
	}
	if was == nil || u.c.sources["uninstall_list"] == discovery.SourceFailed || u.c.isUnread(capturedApp{Fingerprint: was}, nil) {
		return was
	}
	return &manifest.InstallFingerprint{Key: was.Key, Publisher: was.Publisher}
}

func (u *saveUpdate) setAside(row *computerApp, partners []string) {
	for i, id := range partners {
		partners[i] = u.entry(id)
	}
	slices.Sort(partners)
	partners = slices.Compact(partners)
	for _, n := range row.readings {
		if app, ok := u.reading(n); ok && app.detectedID != "" {
			u.aside = append(u.aside, asideApp{app, partners, row.saved != nil})
		}
	}
}

func (u *saveUpdate) warn(code string, app capturedApp, message string) {
	entry := leftOutEntry(app)
	u.warnings = append(u.warnings, CommandWarning{Code: code, Message: message, Driver: cmp.Or(app.Driver, app.Backend), Source: entry.Source, Ref: entry.Ref})
}

// warnManualText says that a person wrote words for an app that Homebrew installs now. The row of a package has no place
// for them. It names only the fields: in words of a person, nobody can tell a password.
func (u *saveUpdate) warnManualText(now capturedApp, was savedApp) {
	var fields []string
	for _, field := range []struct{ name, text string }{
		{"manual.launch", was.Manual.Launch}, {"manual.instructions", was.Manual.Instructions}, {"manual.fallback", was.Manual.Fallback},
	} {
		if text := strings.TrimSpace(field.text); text != "" && text != fromAppStore {
			fields = append(fields, field.name)
		}
	}
	if len(fields) > 0 {
		u.warn(warningManualText, now, fmt.Sprintf("Homebrew installs %s now, so the save no longer has your own text on how to install it (%s). An earlier save that you kept still has it.",
			cmp.Or(was.Name, was.ID), strings.Join(fields, ", ")))
	}
}

func (u *saveUpdate) warnPinned(code string, was savedApp, now capturedApp, rest string) {
	u.warn(code, now, fmt.Sprintf("%s (%s) is held at version %s from %s, and this computer has version %s from %s. %s",
		cmp.Or(now.Name, was.Name, was.ID), was.ID, was.Version, installPlace(was.capturedApp).source, cmp.Or(now.SeenVersion, "unknown"), now.SeenSource, rest))
}

// warnUncertain names an app that nothing proves to be the one of the save that it is like. scan says
// "uncertain_match" of the same apps.
func (u *saveUpdate) warnUncertain(row *computerApp) {
	if len(row.couldBe)+len(row.couldBeOut) == 0 {
		u.warnNamesakes(row)
		return
	}
	app, _ := u.reading(row.readings[0])
	if u.unknownOwner(app) {
		return // scan says that a source failed
	}
	now := titleOf(app.shown(), app.detectedID)
	var could, out []string
	for _, i := range row.couldBe {
		if was := u.saved[i]; u.gone != nil && u.gone.has(u.entry(was.ID)) {
			out = append(out, titleOf(was.shown(), was.ID))
		} else {
			could = append(could, titleOf(was.shown(), was.ID))
		}
	}
	if len(could) > 0 {
		u.warn(warningUncertainMatch, app, fmt.Sprintf("%s on this computer can be %s of the save, and nothing proves it. The save stays as it was and does not get this app a second time.", now, strings.Join(could, " or ")))
		u.warnings[len(u.warnings)-1].TerminalHint = fmt.Sprintf("To give the save the app of this computer, run capture --update --only %s.", app.detectedID)
		return
	}
	for _, n := range row.couldBeOut {
		left := u.c.leftOut[n]
		out = append(out, cmp.Or(shownName(left.Ref, "", left.Name), left.Ref))
	}
	u.warn(warningUncertainLeftOut, app, fmt.Sprintf("%s on this computer can be %s, which you left out of the save, and nothing proves it. It stays out too.", now, strings.Join(out, " or ")))
	u.warnings[len(u.warnings)-1].TerminalHint = fmt.Sprintf("To save it, run capture --update --only %[1]s. To leave it out for good, run capture --update --exclude %[1]s.", app.detectedID)
}

// warnNamesakes names a package that comes into the save beside a program that only shares its name. The
// next update finds the package in the save, so it says nothing of the two any more.
func (u *saveUpdate) warnNamesakes(row *computerApp) {
	if row.saved != nil || len(row.leftOut) > 0 {
		return
	}
	var programs []string
	for _, entry := range row.namesakes {
		programs = append(programs, titleOf(entry.DisplayName, entry.Key))
	}
	if len(programs) == 0 {
		return
	}
	stays := "which stays"
	if len(programs) > 1 {
		stays = "which stay"
	}
	u.warn(warningUncertainMatch, row.capturedApp, fmt.Sprintf("%s is new in the save. It only shares its name with %s, %s there too, because nothing proves that they are one app.", titleOf(row.shown(), row.detectedID), strings.Join(programs, " and "), stays))
	u.warnings[len(u.warnings)-1].TerminalHint = fmt.Sprintf("If they are one app, run capture --update --exclude %s to leave the package out.", excludeEscapes.Replace(exactName(row.capturedApp)))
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

// settingsToKeep are the settings of a save that an update takes over.
type settingsToKeep struct {
	save        string // the path of the earlier save
	leaveOut    bool   // without --only: see bundle.KeptSettings
	others      []manifest.App
	preferences []manifest.PortableSetting
	modules     []string // those of the earlier save
	earlier     *manifest.Manifest
}

// toRead gives those of apps whose settings files this run reads. With --only, the files of the others come
// from the earlier save. Without it, only those of the apps that are not on this computer do, where nobody
// can read them again.
func (u *saveUpdate) toRead(apps []capturedApp) (read []manifest.App, keep *settingsToKeep) {
	if u == nil {
		return buildModuleMatchApps(apps), nil
	}
	keep = &settingsToKeep{save: u.flags.Manifest, leaveOut: u.picked == nil, preferences: u.c.save.Settings, modules: slices.Clone(u.c.save.ConfigModules), earlier: u.c.save}
	for _, capture := range u.c.save.ConfigCaptures {
		keep.modules = append(keep.modules, capture.ModuleID)
	}
	if u.picked == nil {
		for _, app := range apps {
			if !app.Installed {
				keep.others = append(keep.others, buildModuleMatchApps([]capturedApp{app})...)
			}
		}
		return buildModuleMatchApps(apps), keep
	}
	picked := func(app capturedApp) bool { return u.picked[app.detectedID] }
	keep.others = buildModuleMatchApps(slices.DeleteFunc(slices.Clone(apps), picked))
	return buildModuleMatchApps(matching(apps, picked)), keep
}

// from says what the new save takes over. The modules of prepared.Catalog are those that this run looks
// for: what it finds of them replaces what they have in the earlier save. A module that one of others uses
// too is not in Read, because what the save has can be of that app.
func (k *settingsToKeep) from(prepared *captureConfigPreparation, exclusion captureExclusion, owners *settingsOwners) *bundle.KeptSettings {
	if k == nil {
		return nil
	}
	read, excluded := map[string]bool{}, map[string]bool{}
	users, used := newModuleUsers(prepared.Everything, k.preferences).among(owners), map[string]bool{}
	for _, app := range k.others {
		maps.Copy(used, users.of(app))
	}
	for id, m := range prepared.Catalog {
		read[id] = !used[id] || owners != nil && owners.of(m).here
	}
	maps.Copy(excluded, exclusion.modules)
	for _, id := range k.modules { // without the module, only its name can say that the person left its app out
		if prepared.Everything[id] == nil && exclusion.named(moduleDirName(id)) {
			excluded[id] = true
		}
	}
	return &bundle.KeptSettings{Save: k.save, Catalog: modules.FilterCatalogForPlatform(prepared.Everything, captureGOOSFn()),
		KeptOnlyCatalog: prepared.Everything, Read: read, Excluded: excluded, LeaveOut: k.leaveOut}
}

// leftOut gives the apps that the person left out of the earlier save: those of this computer, and those
// that it does not name now. Their settings can still be here.
func (u *saveUpdate) leftOut() (here []capturedApp, absent []manifest.App) {
	if u == nil || u.picked != nil {
		return nil, nil
	}
	for n, left := range u.c.leftOut {
		if slices.ContainsFunc(u.found, func(row *computerApp) bool {
			return slices.Contains(row.leftOut, n) || row.saved != nil && row.isLeftOutItself(left)
		}) {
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
	var is func(left leftOutApp) bool
	is = func(left leftOutApp) bool {
		return id == left.Source+":"+strings.TrimSpace(left.Ref) || strings.EqualFold(id, wingetIDToManifestID(left.Ref)) || slices.Contains(left.ids, strings.ToLower(id)) ||
			slices.ContainsFunc(left.also, is)
	}
	return u != nil && slices.ContainsFunc(u.c.leftOut, is)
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

// leaveTogether lets --exclude decide for both names of one app: an installed app that is not in the save,
// and the entry of the save that it certainly is. When nothing proves that the two are one, each stays
// where it is, except the one that --exclude names. leaving are the apps of saved that leave, and it adds
// those that are a named app. kept are the apps that stay. together are the apps that leave with the named
// ones. beside are installed apps that could only be an app that leaves: no app of the save uses their
// settings any more.
func (u *saveUpdate) leaveTogether(leaving *excludedApps, saved []capturedApp) (kept, together, beside []capturedApp) {
	if u == nil {
		return leaving.without(saved), nil, nil
	}
	named := func(app asideApp) bool { return u.decided[u.rowWith(app.detectedID)] }
	for _, aside := range u.aside {
		if !named(aside) {
			continue
		}
		for _, app := range saved {
			switch {
			case !slices.Contains(aside.partners, u.entry(app.ID)) || leaving.has(app.ID):
			case aside.certain:
				leaving.add(app.ID, titleOf(aside.shown(), exactName(aside.capturedApp)))
				together = append(together, app)
			default:
				leaving.like(aside.capturedApp, app.ID)
			}
		}
	}
	together = append(together, u.leaveOneInstallation(leaving, saved)...)
	kept = u.settle(saved, leaving)
	together = slices.DeleteFunc(together, func(app capturedApp) bool { return !leaving.has(app.ID) })
	left := func(id string) bool {
		return !slices.ContainsFunc(kept, func(app capturedApp) bool { return u.entry(app.ID) == id })
	}
	var stay []asideApp
	for _, aside := range u.aside {
		partners := slices.DeleteFunc(slices.Clone(aside.partners), left)
		switch {
		case named(aside), len(partners) == 0 && aside.certain:
			together = append(together, aside.capturedApp)
			u.decide([]capturedApp{aside.capturedApp})
		case len(partners) == 0:
			beside = append(beside, aside.capturedApp)
		default:
			aside.partners = partners
			stay = append(stay, aside)
		}
	}
	u.gone = leaving
	// Someone who leaves out an app of the save does so for good, also when this computer does not have it.
	inSave, onComputer := map[string]capturedApp{}, map[string]capturedApp{}
	for _, app := range u.detected {
		onComputer[app.detectedID] = app
	}
	for _, own := range saved {
		if now, here := onComputer[own.detectedID]; here && own.detectedID != "" {
			inSave[own.ID] = now
		}
	}
	for _, app := range u.saved {
		if !leaving.has(app.ID) {
			continue
		}
		entry := u.leftOutOf(app)
		entry.By = manifest.ByPerson
		if now, here := inSave[app.ID]; here {
			entry = joinLeftOut(entry, leftOutBy(now, manifest.ByPerson))
		}
		u.extra = append(u.extra, entry)
	}
	u.aside = stay
	return kept, together, beside
}

// leaveOneInstallation takes out what the save has beside a program that leaves, for a package that is no
// longer here: both name the uninstall entry that the program is now.
func (u *saveUpdate) leaveOneInstallation(leaving *excludedApps, saved []capturedApp) (together []capturedApp) {
	named := map[string]string{} // by the uninstall entry, the app that --exclude names
	for _, row := range u.found {
		if row.saved != nil && row.SeenSource == "uninstall_list" && leaving.has(row.saved.ID) {
			named[captureFingerprintIdentity(row.Fingerprint)] = leaving.saved[row.saved.ID]
		}
	}
	delete(named, "")
	for i, app := range u.saved {
		if by := named[captureFingerprintIdentity(app.Fingerprint)]; by != "" && u.here[i] == nil && !leaving.has(app.ID) {
			leaving.add(app.ID, by)
			leaving.sure[app.ID] = true
			together = append(together, matching(saved, func(own capturedApp) bool { return own.ID == app.ID })...)
		}
	}
	return together
}

// owned gives those of apps that own the uninstall entry id by what the save says of them.
func (u *saveUpdate) owned(id string, apps []capturedApp) []capturedApp {
	if u == nil {
		return nil
	}
	return matching(apps, func(app capturedApp) bool { return slices.Contains(u.c.owners[id], app.detectedID) })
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
	entry.Source, entry.Ref = listPlace(app)
	if names, label := savedName(app.capturedApp); !label {
		for _, name := range names[1:] { // each further package that the row declares
			entry.Also = append(entry.Also, manifest.LeftOutApp{Source: name.source, Ref: name.ref, By: manifest.BySource})
		}
	}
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
	u.c.save.LeftOut = append(u.extra, u.choices()...)
	for _, app := range u.detected {
		row := u.rowWith(app.detectedID)
		unproven := row.saved == nil && len(row.leftOut) == 0 && len(row.couldBe)+len(row.couldBeOut) > 0
		if u.flags.exclusion.names(app) && (u.decided[row] || !unproven) {
			// The record has the other app, which it could be. An app that only the earlier save left out
			// has its name of now from its source: the person did not name it in this run.
			app.leftEarlier = !u.decided[row]
			found = append(found, app)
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

// isPackageManager says that source names its apps itself. The uninstall list and a program on the PATH do
// not say which package brought them.
func isPackageManager(source string) bool { return source != "uninstall_list" && source != "other" }

// takenApp is an app that leaves leftOut: --only names it, or the save holds it.
type takenApp struct {
	row     *computerApp // nil for one that is not here
	sources []string     // the package managers that name it
	owns    func(name manifest.LeftOutApp) bool
}

func (u *saveUpdate) takenRow(row *computerApp) takenApp {
	taken := takenApp{row: row}
	for _, n := range row.readings {
		if app, ok := u.reading(n); ok && isPackageManager(app.SeenSource) {
			taken.sources = append(taken.sources, app.SeenSource)
		}
	}
	taken.owns = func(name manifest.LeftOutApp) bool {
		if name.Source == "uninstall_list" {
			return overlap(leftOutKeys(leftOutApp{LeftOutApp: name}), row.proven())
		}
		return slices.Contains(row.identity[byOrigin], place{name.Source, name.Ref}.key())
	}
	return taken
}

// without gives what stays of entry when app leaves it, and nil when nothing does. The name of another
// package is a choice of its own, whatever its manager says now: two managers can know one installation by
// one uninstall entry. So it stays, except when it is an earlier name of app itself.
func (u *saveUpdate) without(entry manifest.LeftOutApp, app takenApp) (rest *manifest.LeftOutApp) {
	names := entry.Names()
	hasOwn, packages := slices.ContainsFunc(names, app.owns), map[string]bool{}
	for _, name := range names {
		if isPackageManager(name.Source) {
			packages[place{name.Source, name.Ref}.key()] = true
		}
	}
	stays := func(name manifest.LeftOutApp) bool {
		key := place{name.Source, name.Ref}.key()
		switch {
		case app.owns(name):
			return false
		case !isPackageManager(name.Source):
			return true
		case len(app.sources) == 0: // an uninstall entry, whose one package is known from before
			return len(packages) > 1 || !hasOwn
		}
		return !slices.Contains(app.sources, name.Source) || u.isUnreadPlace(name.Source, name.Ref) ||
			slices.ContainsFunc(u.found, func(row *computerApp) bool { return row != app.row && slices.Contains(row.identity[byOrigin], key) })
	}
	names = slices.DeleteFunc(names, func(name manifest.LeftOutApp) bool { return !stays(name) })
	if !slices.ContainsFunc(names, func(name manifest.LeftOutApp) bool { return isPackageManager(name.Source) }) {
		return nil
	}
	names[0].Also = names[1:]
	return &names[0]
}

// choices gives the entries of leftOut that stay. An app that --only names loses its names there, and so
// does one that the save holds. No other step takes one away. Several entries of one app become one, which
// has the names of now.
func (u *saveUpdate) choices() (stay []manifest.LeftOutApp) {
	entries := map[int]*manifest.LeftOutApp{} // nil for one that left
	for n, left := range u.c.leftOut {
		entries[n] = &left.LeftOutApp
	}
	u.takenIn, u.joins = map[int]bool{}, map[int]manifest.LeftOutApp{}
	take := func(n int, app takenApp, joins bool) {
		if entries[n] == nil {
			return
		}
		names := entries[n].Names()
		rest := u.without(*entries[n], app)
		if rest != nil && len(rest.Names()) == len(names) {
			return
		}
		entries[n] = rest
		at := slices.IndexFunc(names, app.owns)
		switch {
		case !joins || at < 0:
			u.takenIn[n] = true
		case rest == nil || slices.ContainsFunc(names, func(name manifest.LeftOutApp) bool { return isPackageManager(name.Source) && app.owns(name) }):
			u.joins[n] = names[at]
		default: // another package keeps the entry, and only shares an uninstall entry with the save
			u.takenIn[n] = true
		}
	}
	for token := range u.tokens {
		app := takenApp{owns: func(name manifest.LeftOutApp) bool { return namesEntry(token, name) }}
		if source, _, _ := strings.Cut(token, ":"); isPackageManager(source) {
			app.sources = []string{source}
		}
		for n, left := range u.c.leftOut {
			if namesEntry(token, left.LeftOutApp) {
				take(n, app, false)
			}
		}
	}
	isPicked := func(row *computerApp) bool {
		return slices.ContainsFunc(row.readings, func(n int) bool {
			app, ok := u.reading(n)
			return ok && u.picked[app.detectedID] && !u.flags.exclusion.names(app)
		})
	}
	for _, row := range u.found {
		// An app of the save that --exclude names leaves the save, and stays in the list.
		holds := row.saved != nil && u.renewed[row] && !u.decided[row]
		if !holds && !isPicked(row) {
			continue
		}
		app := u.takenRow(row)
		if owns := app.owns; holds { // a second uninstall entry of the package is not the app of the save
			app.owns = func(name manifest.LeftOutApp) bool {
				return owns(name) && (name.Source != "uninstall_list" || row.Fingerprint != nil && strings.EqualFold(cmp.Or(name.Key, name.Ref), row.Fingerprint.Key))
			}
		}
		// With an ID of the save, the person named another form of the app than the one in the list.
		byTheSave := slices.ContainsFunc(row.readings, func(n int) bool {
			now, ok := u.reading(n)
			_, named := u.partner[now.detectedID]
			return ok && named
		})
		for n, left := range u.c.leftOut {
			if slices.ContainsFunc(left.Names(), app.owns) || slices.Contains(row.leftOut, n) {
				take(n, app, holds || byTheSave)
			}
		}
	}
	numbers := map[*manifest.LeftOutApp][]int{} // of the entries that became this one
	for n, entry := range entries {
		if entry != nil {
			numbers[entry] = []int{n}
		}
	}
	for _, row := range u.found {
		if len(row.leftOut) == 0 || isPicked(row) {
			continue
		}
		// A source gives the name of now for an entry that it has by its package or its key. An app that
		// only looks like an entry is no row here: it has no entry, and the answer asks about it.
		var now *manifest.LeftOutApp // what this computer says about the app
		for _, n := range row.readings {
			if app, ok := u.reading(n); ok && app.detectedID != "" {
				entry := leftOutBy(app, manifest.BySource)
				if now != nil {
					entry = joinLeftOut(entry, *now) // the first reading is the best one
				}
				now = &entry
			}
		}
		if now == nil || u.picked != nil && !u.decided[row] && !slices.ContainsFunc(row.leftOut, func(n int) bool { return u.takenIn[n] }) {
			continue
		}
		itself := func(row *computerApp, n int) bool { return row.isLeftOutItself(u.c.leftOut[n]) }
		hasOwn := slices.ContainsFunc(row.leftOut, func(n int) bool { return itself(row, n) })
		var one *manifest.LeftOutApp
		var others []manifest.LeftOutApp
		for _, n := range row.leftOut {
			switch {
			case hasOwn && !itself(row, n) && slices.ContainsFunc(u.found, func(other *computerApp) bool { return itself(other, n) }):
				// It is the entry of another package with the same uninstall entry.
			case entries[n] == nil: // it was the entry of two apps, and the other one left the list
			case one == nil:
				one = entries[n]
			case one != entries[n]:
				other := entries[n]
				others = append(others, *other)
				for _, n := range numbers[other] {
					entries[n] = one
				}
				numbers[one] = append(numbers[one], numbers[other]...)
			}
		}
		if one == nil {
			stay = append(stay, *now)
			continue
		}
		*one = joinLeftOut(joinAllLeftOut(others, *one), *now)
	}
	written := map[*manifest.LeftOutApp]bool{}
	for n := range u.c.leftOut {
		if one := entries[n]; one != nil && !written[one] {
			written[one] = true
			stay = append(stay, *one)
		}
	}
	return stay
}

// joined names each entry of leftOut that the new save does not have, because the save holds the same app.
// It was left out once, when nobody could say that the two are one. saved are the apps of the new
// save, and stay is its leftOut.
func (u *saveUpdate) joined(saved []capturedApp, stay []manifest.LeftOutApp) (warnings []CommandWarning) {
	if u == nil || u.flags.Share || u.flags.Portable || u.flags.Sanitize { // a file for others has no leftOut
		return nil
	}
	stays, holds := map[leftOutPlace]bool{}, map[leftOutPlace]int{} // holds has the first app of saved
	for _, other := range stay {
		for _, name := range other.Names() {
			stays[placeOfLeftOut(name)] = true
		}
	}
	for at, app := range slices.Backward(saved) {
		its := leftOutEntry(app)
		for _, name := range its.Names() {
			holds[placeOfLeftOut(name)] = at
		}
		if its.Key != "" {
			holds[placeOfLeftOut(manifest.LeftOutApp{Source: "uninstall_list", Ref: its.Key})] = at
		}
	}
	stayOut := func(entry manifest.LeftOutApp) bool {
		return slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool { return name.Ref != "" && stays[placeOfLeftOut(name)] })
	}
	entries := make([]manifest.LeftOutApp, 0, len(u.c.leftOut))
	for _, left := range u.c.leftOut {
		entries = append(entries, left.LeftOutApp)
	}
	for _, app := range u.flags.exclusion.apps { // what this run names never stays in the save without a word
		entries = append(entries, leftOutEntry(app))
	}
	for n, entry := range entries {
		if name, joins := u.joins[n]; joins {
			entry = name
		} else if u.takenIn[n] || entry.Ref == "" || listedWithLogin(entry) || stayOut(entry) {
			continue
		}
		at := len(saved)
		for _, name := range entry.Names() {
			if first, there := holds[placeOfLeftOut(name)]; there && name.Ref != "" {
				at = min(at, first)
			}
		}
		if at == len(saved) {
			continue
		}
		app := saved[at]
		was := leftOutEntry(app)
		warnings = append(warnings, CommandWarning{Code: warningLeftOutJoined, Driver: cmp.Or(app.Driver, app.Backend), Source: was.Source, Ref: was.Ref,
			Message: fmt.Sprintf("Endstate found that these two are one app: %s, which the save has, and %s, which the save left out. The app stays in the save.",
				cmp.Or(app.shown(), app.ID), cmp.Or(shownName(entry.Ref, "", entry.Name), entry.Ref)),
			TerminalHint: "Add --exclude " + app.ID + " to capture --update to leave it out."})
	}
	return warnings
}
