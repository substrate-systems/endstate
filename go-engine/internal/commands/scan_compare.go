// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// ScanApp is one app: an installed one, or a saved one that this computer lacks.
type ScanApp struct {
	Source  string `json:"source"` // where the installed app came from, or "by_hand"
	Ref     string `json:"ref"`    // its name there
	Name    string `json:"name"`
	Group   string `json:"group,omitempty"` // "manual" when only a module knows the app
	Maker   string `json:"maker,omitempty"`
	Version string `json:"version,omitempty"` // on this computer
	Icon    string `json:"icon,omitempty"`    // a small PNG as a data address
	modules.About
	// Installed says whether this computer has the app. It is absent when the engine cannot say.
	Installed *bool `json:"installed,omitempty"`
	// NeededByEndstate is a package manager that Endstate works with.
	NeededByEndstate bool `json:"neededByEndstate,omitempty"`
	// Change is absent without a save. Direction belongs to "moved", and Reason to
	// "not_checked".
	Change    string    `json:"change,omitempty"`
	Direction string    `json:"direction,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Saved     *SavedApp `json:"saved,omitempty"`
	// InNewestSave says of a changed app whether the newest kept save already has it as it is now. It is
	// absent without a kept save, when nothing compares the two, and when the kept save has an app that
	// could be this one under another key.
	InNewestSave *bool `json:"inNewestSave,omitempty"`

	app *capturedApp // nil without an installed app
}

// SavedApp is the app in the save. Source and Ref are there when a setup would install
// it from another place than the one it came from.
type SavedApp struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Held    bool   `json:"held,omitempty"` // the person asked for this version
	Source  string `json:"source,omitempty"`
	Ref     string `json:"ref,omitempty"`
}

// ScanChanges sums up a comparison.
type ScanChanges struct {
	SavedAt      string     `json:"savedAt,omitempty"`
	SameComputer *bool      `json:"sameComputer,omitempty"` // absent when the save names no computer
	Counts       ScanCounts `json:"counts"`
}

// ScanCounts has one number for each change. Their sum is the number of rows.
type ScanCounts struct {
	Gone       int `json:"gone"`
	New        int `json:"new"`
	Moved      int `json:"moved"`
	Same       int `json:"same"`
	LeftOut    int `json:"leftOut"`
	NotChecked int `json:"notChecked"`
}

// The reasons of "not_checked".
const (
	reasonSourceFailed  = "source_failed"
	reasonOtherComputer = "other_computer"
	reasonOlderSave     = "older_save"
	reasonNoVersion     = "no_version"
	reasonOtherSource   = "other_source"
	reasonOtherSystem   = "other_system"
	reasonUncertain     = "uncertain_match"
)

// savedApp is an app of a save with what this computer says about it.
type savedApp struct {
	capturedApp
	manualPath string                // the path that proves an app installed by hand
	pathExists *bool                 // on this computer, and nil when nobody could look
	mapped     *packagecatalog.Entry // it in the package catalogue
	module     string                // as in foundApp
	position   int                   // in the save
	nameInFile string                // the name in the save, which the package catalogue does not replace
	nameApart  string                // as manifest.App.ShownName
}

func savedAppOf(app manifest.App) savedApp {
	saved := savedApp{capturedApp: capturedApp{
		ID: app.ID, Refs: app.Refs, Driver: app.Driver, Source: app.Source, Version: app.Version, Name: app.DisplayName,
		Equivalents: app.Equivalents, Fingerprint: app.Fingerprint, SeenVersion: app.SeenVersion, Manual: app.Manual, Download: app.Download,
		SeenSource: strings.ToLower(strings.TrimSpace(app.SeenSource)), // a file that a person edited can have capitals
	}, nameInFile: app.DisplayName, nameApart: app.ShownName}
	if app.Manual != nil {
		saved.manualPath = app.Manual.VerifyPath
	}
	return saved
}

// foundApp is an installed app.
type foundApp struct {
	capturedApp
	module string // the module that saves its settings, when no source has it as a package
	// canBePackage says that Chocolatey can have the app of module all the same.
	canBePackage bool
	mapped       *packagecatalog.Entry // its other names, outside Windows
	ids          []string              // of the package catalogue, for a comparison with a left-out app
}

// leftOutApp is an app that the person left out of the save.
type leftOutApp struct {
	manifest.LeftOutApp
	ids  []string     // that a save outside Windows can give it, in small letters
	also []leftOutApp // its other names
}

// computerApp is an installed app with what the save says about it.
type computerApp struct {
	foundApp
	identity
	readings []int // its indexes in saveComparison.found
	saved    *savedApp
	likeness bool  // the uninstall entry only has the name and publisher of saved
	leftOut  []int // its entries in saveComparison.leftOut
	// Nothing proves that it is one of these: indexes of matched.saved and of saveComparison.leftOut.
	couldBe, couldBeOut []int
}

// saveComparison is all that a comparison needs, so that it reads nothing itself.
type saveComparison struct {
	catalog   map[string]*modules.Module
	save      *manifest.Manifest
	saved     []savedApp
	waiting   []waitingApp // the apps that wait in the save, which it has in no list
	leftOut   []leftOutApp
	found     []foundApp
	computer  string         // the ID of this computer, and empty when it has none
	sources   captureSources // how each source ended now
	listed    []arp.Entry    // every uninstall entry, also when the reading skipped the list
	unread    []place        // apps that are here and that their source could not read
	modules   []manualModule
	settings  map[string]bool // the modules whose settings the save holds
	updating  bool            // an update also keeps the apps that have no row
	excluded  []string        // what --exclude of this update names
	noCatalog bool            // nobody knows the other names of an app
	apps      []capturedApp   // the reading of besideSave, and what it says of owners
	owners    map[string][]string
	unowned   []capturedApp // as in the reading of besideSave
}

// place is an app in a source, such as Example.Notes in winget.
type place struct{ source, ref string }

func (p place) key() string {
	key := p.source + "\x00" + strings.ToLower(p.ref)
	if key == "msstore\x009nblggh4nns1" {
		return appInstaller
	}
	return key
}

// appInstaller has Winget. Both sources of Winget list it, the Store under a product ID.
const appInstaller = "winget\x00microsoft.appinstaller"

// canBe says whether p, an app that its source could not read, can be app. For an uninstall entry
// only its key is known.
func (p place) canBe(app capturedApp, mapped *packagecatalog.Entry) bool {
	if p.source == "uninstall_list" {
		return app.Fingerprint != nil && strings.EqualFold(app.Fingerprint.Key, p.ref) ||
			slices.ContainsFunc(app.entries, func(entry arp.Entry) bool { return strings.EqualFold(entry.Key, p.ref) })
	}
	if app.Manual != nil && p.holds(app.Manual.VerifyPath) {
		return true
	}
	return slices.Contains(identityOf(app, mapped)[byPackage], p.key()) ||
		mapped != nil && slices.ContainsFunc(mapped.Aliases[p.source], func(ref string) bool { return strings.EqualFold(ref, p.ref) })
}

// installPlace is where a setup gets app from on this system. Both are empty when the
// save names no package for it.
func installPlace(app capturedApp) place { return installPlaceOn(captureGOOSFn(), app) }

func installPlaceOn(goos string, app capturedApp) place {
	ref := strings.TrimSpace(app.Refs[goos])
	switch {
	case ref == "":
		return place{}
	case goos == "windows":
		return place{effectiveCapturedSource(app), ref}
	case app.Driver == "":
		return place{"nix", ref}
	}
	return place{strings.ToLower(app.Driver), ref}
}

func listedPlace(fingerprint *manifest.InstallFingerprint) (place, bool) {
	identity := captureFingerprintIdentity(fingerprint)
	return place{"uninstall_list", identity}, identity != "" && captureGOOSFn() == "windows"
}

// cameFrom names app in the source that it came from. Several names mean that the save
// does not say which one it was, and none that it says nothing.
func cameFrom(app capturedApp, mapped *packagecatalog.Entry) (places []place) {
	install, source := installPlace(app), app.SeenSource
	listed, isListed := listedPlace(app.Fingerprint)
	switch {
	case source == "uninstall_list" || source == "" && install.ref == "":
		if isListed {
			places = append(places, listed)
		} else if source == "" && app.Manual != nil && captureGOOSFn() == "darwin" { // of a person, or of another Mac
			places = append(places, place{"other", app.ID})
		}
	case source == "nix", source == "nix_user", source == "other":
		places = append(places, place{source, cmp.Or(app.detectedID, app.ID)})
		if install.ref != "" { // a save of another system names no package for this one
			places = append(places, place{source, nixPackage(install.ref)})
		}
	case app.seenRef != "":
		places = append(places, place{source, app.seenRef})
	case source == "" || source == install.source:
		places = append(places, install)
	default:
		names := slices.Clone(app.Equivalents[source])
		if mapped != nil {
			names = append(names, mapped.Aliases[cmp.Or(distro.Manager(source).AliasSource(), source)]...)
		}
		for _, ref := range names {
			places = append(places, place{source, ref})
		}
	}
	return places
}

var nixOutput = regexp.MustCompile(`^(legacyPackages|packages)\.[^.]+\.`)

// nixPackage is the package that an installable names, without the revision of its
// flake. An upgrade changes the revision and the store path, and not the app.
func nixPackage(ref string) string {
	flake, attribute, found := strings.Cut(ref, "#")
	if !found {
		flake, attribute = "github:NixOS/nixpkgs", ref
	}
	flake, _, _ = strings.Cut(flake, "?")
	if parts := strings.SplitN(flake, "/", 3); len(parts) == 3 && !strings.Contains(flake, "://") {
		flake = parts[0] + "/" + parts[1]
	}
	return flake + "#" + nixOutput.ReplaceAllString(attribute, "")
}

// identity is every name under which a save and a computer can know one app, the
// strongest first.
type identity [5][]string

const (
	byReference = iota // the exact package, with the source it came from
	byOrigin           // where it came from
	byPackage          // everything that installs it, and its uninstall entry
	byID
	byModule // a new version can have another uninstall entry
)

func identityOf(app capturedApp, mapped *packagecatalog.Entry) (id identity) {
	install := installPlace(app)
	for _, from := range cameFrom(app, mapped) {
		id[byOrigin] = append(id[byOrigin], from.key())
	}
	if app.bareRef != "" {
		id[byOrigin] = append(id[byOrigin], place{"brew", app.bareRef}.key())
	}
	if install.source == "brew" && isCaskRef(install.ref) && !strings.Contains(install.ref, "/") && !app.tapUnknown {
		// A person can write Homebrew's own tap before the token. The cask of another tap is not that one.
		id[byOrigin] = append(id[byOrigin], place{"brew", "cask:homebrew/cask/" + caskToken(install.ref)}.key())
	}
	if install.ref != "" {
		if app.SeenSource != "" {
			id[byReference] = append(id[byReference], app.SeenSource+"\x00"+install.key())
		}
		if install.source == "nix" {
			install.ref = nixPackage(install.ref)
		}
		id[byPackage] = append(id[byPackage], install.key())
	}
	for manager, names := range app.Equivalents {
		for _, name := range names {
			id[byPackage] = append(id[byPackage], place{manager, name}.key())
		}
	}
	if listed, ok := listedPlace(app.Fingerprint); ok {
		id[byPackage] = append(id[byPackage], listed.key())
	}
	for _, entry := range app.entries {
		if listed, ok := listedPlace(&manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher}); ok {
			id[byPackage] = append(id[byPackage], listed.key())
		}
	}
	for _, name := range app.macNames {
		id[byPackage] = append(id[byPackage], place{"other", name}.key())
	}
	id[byPackage] = append(id[byPackage], id[byOrigin]...)
	// On Windows the ID is made of the name in one source, so it proves nothing there.
	// Elsewhere the package catalogue gives one app one ID in all sources.
	if captureGOOSFn() != "windows" && len(id[byPackage]) > 0 {
		id[byID] = []string{strings.ToLower(app.ID)}
		if mapped != nil {
			id[byID] = append(id[byID], strings.ToLower(mapped.ID))
		}
	}
	return id
}

func overlap(a, b []string) bool {
	return slices.ContainsFunc(a, func(key string) bool { return slices.Contains(b, key) })
}

// neverListed is an app that has no row: a runtime, and Endstate itself, also when it
// was installed from its website.
func neverListed(app capturedApp) bool {
	ref := app.Refs["windows"]
	if ref == "" && app.Fingerprint != nil {
		// Winget names the entry of a program without an installer "<package>_<source>".
		ref, _, _ = strings.Cut(app.Fingerprint.Key, "_")
		return app.Name == "Endstate" || isEndstateItself(ref)
	}
	return snapshot.IsRuntimePackage(ref) || isEndstateItself(ref)
}

func (c saveComparison) sameComputer() bool {
	return c.save.ComputerID != "" && c.save.ComputerID == c.computer
}

func (c saveComparison) answers(source string) bool {
	return c.sources[source] == discovery.SourceSucceeded
}

// knowsBothCasks says that the token alone is another cask than app: the save names app with its tap, or the
// cask with the token alone is here too.
func (c saveComparison) knowsBothCasks(app capturedApp) bool {
	full := app.Refs["darwin"]
	return slices.ContainsFunc(c.saved, func(was savedApp) bool { return strings.EqualFold(was.Refs["darwin"], full) }) ||
		slices.ContainsFunc(c.leftOut, func(left leftOutApp) bool { return left.Source == "brew" && strings.EqualFold(left.Ref, full) }) ||
		slices.ContainsFunc(c.found, func(other foundApp) bool { return strings.EqualFold(other.Refs["darwin"], app.bareRef) })
}

// formerRefOf gives the former references of a renamed cask that can mean it in the save. A row with the name of
// today is the cask, and then no other row is. Of several former names the first one that the save has is the cask.
func (c saveComparison) formerRefOf(app capturedApp) []string {
	inSave := func(ref string) bool {
		return slices.ContainsFunc(c.saved, func(was savedApp) bool { return sameCask(was.Refs["darwin"], ref) }) ||
			slices.ContainsFunc(c.leftOut, func(left leftOutApp) bool { return left.Source == "brew" && sameCask(left.Ref, ref) })
	}
	if len(app.formerRefs) == 0 || inSave(app.Refs["darwin"]) {
		return nil
	}
	others := app.otherRefs()
	if at := slices.IndexFunc(others, inSave); at >= 0 {
		others = others[at : at+1]
	}
	return slices.DeleteFunc(others, func(ref string) bool { return ref == bareCaskRef(app.Refs["darwin"]) })
}

// matched says which app of this computer is which app of the save.
type matched struct {
	found      []*computerApp
	saved      []savedApp
	identities []identity     // of saved
	here       []*computerApp // what each of saved is on this computer. Two entries can be one app
	doubtful   []bool         // a saved app can be here under another name
}

func (c saveComparison) match() matched {
	saved := slices.Clone(c.saved)
	nameManualApps(saved, c.modules)
	var found []*computerApp
	origins := map[string]*computerApp{}
	for n, app := range c.found {
		if !c.updating && neverListed(app.capturedApp) {
			continue
		}
		if app.bareRef != "" && c.knowsBothCasks(app.capturedApp) {
			app.bareRef = ""
		}
		id := identityOf(app.capturedApp, nil)
		for _, ref := range c.formerRefOf(app.capturedApp) {
			for _, key := range []string{place{"brew", ref}.key(), place{"brew", "cask:homebrew/cask/" + caskToken(ref)}.key()} {
				id[byOrigin], id[byPackage] = append(id[byOrigin], key), append(id[byPackage], key)
			}
		}
		if app.module != "" {
			id[byModule] = []string{app.module}
		}
		// Discovery can report one app twice, as itself and as the app of the catalogue. A profile of Nix
		// can also have one package twice, with two revisions.
		origin := ""
		if from := id[byOrigin]; len(from) > 0 {
			origin = from[0]
			if in := installPlace(app.capturedApp); in.source == "nix" && strings.HasPrefix(app.SeenSource, "nix") {
				origin = place{app.SeenSource, nixPackage(in.ref)}.key()
			}
		}
		if same := origins[origin]; origin != "" && same != nil {
			for i := range id {
				same.identity[i] = append(same.identity[i], id[i]...)
			}
			same.readings = append(same.readings, n)
			same.ids = append(same.ids, app.ids...)
			continue
		}
		entry := &computerApp{foundApp: app, identity: id, readings: []int{n}}
		found, origins[origin] = append(found, entry), entry
	}

	// A package can come without the uninstall entry that the save has of the same app.
	for _, module := range c.modules {
		if slices.ContainsFunc(found, func(app *computerApp) bool { return app.module == module.ID }) {
			continue
		}
		for _, app := range found {
			if app.Driver == "chocolatey" && module.isPackage(app.capturedApp) {
				app.identity[byModule] = append(app.identity[byModule], module.ID)
			}
		}
	}

	// A save can also hold one app twice. The entry that names the package that was
	// there comes first, because it says more.
	saved = slices.DeleteFunc(saved, func(app savedApp) bool { return !c.updating && neverListed(app.capturedApp) })
	slices.SortStableFunc(saved, func(a, b savedApp) int {
		elsewhere := func(app savedApp) int {
			if installPlace(app.capturedApp).source == app.SeenSource {
				return 0
			}
			return 1
		}
		return elsewhere(a) - elsewhere(b)
	})
	identities := make([]identity, len(saved))
	here := make([]*computerApp, len(saved))
	for i, app := range saved {
		identities[i] = identityOf(app.capturedApp, app.mapped)
		if in := installPlace(app.capturedApp); app.SeenSource == "uninstall_list" && in.ref != "" {
			// Only its uninstall entry was here for a while. The package comes first again, before what this entry is now.
			identities[i][byReference] = append(identities[i][byReference], in.source+"\x00"+in.key())
		}
		if app.module != "" {
			identities[i][byModule] = []string{app.module}
		}
	}
	// No app of the save becomes a package that the person left out, because of an uninstall entry of both
	// or because the package catalogue gives both one ID.
	left := map[*computerApp]bool{}
	for _, app := range found {
		left[app] = slices.ContainsFunc(c.leftOut, app.isLeftOutItself)
	}
	for by := byReference; by <= byModule; by++ {
		owners := map[string]*computerApp{}
		for _, app := range found {
			if left[app] && by > byOrigin || by == byModule && slices.ContainsFunc(c.leftOut, app.isLeftOut) {
				continue
			}
			for _, key := range app.identity[by] {
				if owners[key] == nil || owners[key].saved != nil {
					owners[key] = app
				}
			}
		}
		for i := range saved {
			for _, key := range identities[i][by] {
				app := owners[key]
				if here[i] != nil || app == nil || by == byPackage && !slices.Contains(app.proven(), key) && c.apart(app, saved[i]) {
					continue
				}
				if by >= byID && len(app.macCask) > 0 && saved[i].Refs["darwin"] == "" && strings.HasSuffix(strings.ToLower(saved[i].manualPath), ".app") {
					continue // an app of a cask is the one of the save only at its place
				}
				sameSource := cmp.Or(saved[i].SeenSource, installPlace(saved[i].capturedApp).source) == app.SeenSource
				switch {
				case app.saved == nil && (by != byID || !sameSource): // one source gives two apps two names
					app.saved, here[i] = &saved[i], app
				case app.saved != nil && (overlap(identities[i][byOrigin], app.identity[byOrigin]) || sameSource && len(identities[i][byOrigin]) == 0):
					here[i] = app
				case app.saved != nil && by == byPackage && isEntry(saved[i]) && app.SeenSource != "uninstall_list" && slices.Contains(app.proven(), key):
					here[i] = app // an earlier save did not know that this entry belongs to a package
				case app.saved != nil && by == byPackage && slices.Contains(app.macNames, saved[i].ID):
					here[i] = app // it knew the app of a cask as one without a package
				}
			}
		}
	}
	// The save can have the uninstall entry of a left-out package as an app, from a run in which nobody could
	// say that the two are one. The save holds that program, so the package is it. A second entry of the
	// package is the same app.
	for i, app := range saved {
		if here[i] != nil || !isEntry(app) {
			continue
		}
		for _, row := range found {
			if left[row] && (row.saved == nil || isEntry(*row.saved)) && overlap(identities[i][byOrigin], row.proven()) {
				here[i] = row
				if row.saved == nil {
					row.saved = &saved[i]
				}
				break
			}
		}
	}

	for i := range saved {
		if row := c.bareRowOf(saved, i, found); row != nil && here[i] == nil {
			here[i] = row
		}
	}

	m := matched{found, saved, identities, here, make([]bool, len(saved))}
	c.matchTheRest(&m)
	return m
}

// bareRowOf gives the installed cask that the row i of the save means too. The save has the row beside the one with the
// tap, because Homebrew could not read the cask at an earlier update, or beside the one with the name of today, because
// an earlier engine took a former name for a cask. Homebrew keeps one cask of a token, so the row stands for nothing
// else. A row that a person wrote or changed is not such a row, and neither is one of another computer, where nobody
// can tell.
func (c saveComparison) bareRowOf(saved []savedApp, i int, found []*computerApp) *computerApp {
	was := saved[i]
	ref := strings.TrimSpace(was.Refs["darwin"])
	if !c.sameComputer() || was.SeenSource != "brew" || !isCaskRef(ref) || len(was.Refs) > 1 || was.Manual != nil || ownName(ref, was.ID, was.nameInFile) != "" {
		return nil
	}
	for _, row := range found {
		if row.saved == nil || row.tapUnknown {
			continue
		}
		names := append([]string{row.Refs["darwin"]}, row.otherRefs()...)
		at := func(ref string) int {
			return slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, ref) })
		}
		if other := at(strings.TrimSpace(row.saved.Refs["darwin"])); other >= 0 && at(ref) > other {
			return row
		}
	}
	return nil
}

// isEntry says that the save has app only as an uninstall entry that belongs to no package.
func isEntry(app savedApp) bool {
	return app.SeenSource == "uninstall_list" && installPlace(app.capturedApp).ref == ""
}

// rows gives each app of this computer and of the save one row.
func (c saveComparison) rows() ([]ScanApp, ScanChanges) {
	m := c.match()
	found, saved, identities := m.found, m.saved, m.identities
	inSave := func(module string) bool {
		return slices.ContainsFunc(saved, func(app savedApp) bool { return app.module == module })
	}
	rows := []ScanApp{}
	for _, app := range found {
		row := c.installedRow(app)
		if other := app.sameProgram(found); row.Change == "new" && other != nil {
			row.Change, row.Saved = "same", other.saved.inRow(row) // another package manager knows it too
		}
		if row.Change == "new" && c.settings[app.module] && !inSave(app.module) {
			row.Change, row.Reason = "not_checked", reasonNoVersion // only its program was there, or only its settings
		}
		rows = append(rows, row)
	}
	named := map[string]bool{}
	for i := range saved {
		if m.here[i] != nil {
			for _, key := range identities[i][byOrigin] {
				named[key] = true
			}
		}
	}
	for i, app := range saved {
		if m.here[i] != nil || slices.ContainsFunc(identities[i][byOrigin], func(key string) bool { return named[key] }) {
			continue
		}
		for _, key := range identities[i][byOrigin] {
			named[key] = true
		}
		rows = append(rows, c.missingRow(app, m.doubtful[i], found))
	}
	slices.SortStableFunc(rows, func(a, b ScanApp) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref))
	})

	var changes ScanChanges
	if _, err := time.Parse(time.RFC3339, c.save.Captured); err == nil { // a person can have written it
		changes.SavedAt = c.save.Captured
	}
	if c.save.ComputerID != "" {
		changes.SameComputer = new(c.sameComputer())
	}
	counts := map[string]*int{"gone": &changes.Counts.Gone, "new": &changes.Counts.New, "moved": &changes.Counts.Moved,
		"same": &changes.Counts.Same, "left_out": &changes.Counts.LeftOut, "not_checked": &changes.Counts.NotChecked}
	for _, row := range rows {
		*counts[row.Change]++
	}
	return rows, changes
}

// sameProgram gives the row of found with an app of the save that has the same uninstall entry as app.
func (app *computerApp) sameProgram(found []*computerApp) *computerApp {
	for _, other := range found {
		if other != app && other.saved != nil && app.sharesEntry(other) {
			return other
		}
	}
	return nil
}

// scanRow is the row of an installed app without a comparison.
func scanRow(app foundApp) ScanApp {
	from := leftOutEntry(app.capturedApp)
	return ScanApp{Source: from.Source, Ref: from.Ref, Name: cmp.Or(app.Name, from.Ref), Group: app.group(), Version: app.SeenVersion,
		NeededByEndstate: neededByEndstate(from.Source, from.Ref), Installed: new(true), app: &app.capturedApp}
}

func (app foundApp) group() string {
	if app.canBePackage || app.module == "" {
		return ""
	}
	return "manual"
}

// ofModule is an app of the module with id, and says whether Chocolatey can have it.
func (c saveComparison) ofModule(id string) foundApp {
	apps := make([]capturedApp, len(c.found))
	for i, row := range c.found {
		apps[i] = row.capturedApp
	}
	return foundApp{module: id, canBePackage: slices.ContainsFunc(c.modules, func(module manualModule) bool {
		return module.ID == id && module.canBePackage(apps, c.sources["chocolatey"] == discovery.SourceFailed)
	})}
}

func (c saveComparison) installedRow(app *computerApp) ScanApp {
	row := scanRow(app.foundApp)
	var id, name string
	if app.saved != nil {
		row.Saved = app.saved.inRow(row)
		id, name = app.saved.ID, app.saved.nameOfCask()
	}
	switch tapped := nameOfTap(row.Ref) != ""; {
	case tapped && ownName(row.Ref, id, name) == "":
		row.Name = shownName(row.Ref, "", app.Name) // the one of Homebrew
		if app.saved != nil && row.Name == nameOfTap(row.Ref) {
			row.Name = cmp.Or(app.saved.nameApart, row.Name)
		}
	case tapped, isCaskRef(row.Ref):
		row.Name = shownName(row.Ref, id, name)
	}
	switch {
	case !c.sameComputer():
		row.Change, row.Reason = "not_checked", reasonOtherComputer
		if c.save.ComputerID == "" {
			row.Reason = reasonOlderSave
		}
	case app.saved != nil:
		row.Change, row.Direction, row.Reason = c.versions(app.foundApp, *app.saved)
	case app.leftOut != nil:
		row.Change = "left_out"
	case row.Source == "other" && captureGOOSFn() != "darwin": // there it is a folder, the same for every run
		// Another terminal or a scheduled run can have another PATH, so the program
		// could have been there at the save.
		row.Change, row.Reason = "not_checked", reasonNoVersion
	case !c.saveCouldHave(app.foundApp), row.Source == "uninstall_list" && !c.knowsOwners(), app.nameless():
		row.Change, row.Reason = "not_checked", reasonSourceFailed
	case len(app.couldBe)+len(app.couldBeOut) > 0:
		row.Change, row.Reason = "not_checked", reasonUncertain
	default:
		row.Change = "new"
	}
	return row
}

// saveCouldHave says that the save would name app if it had been there: the save has read its source
// and each one that could have it under another name. A save that has read the whole uninstall list
// knows every app with an entry.
func (c saveComparison) saveCouldHave(app foundApp) bool {
	listed := app.Fingerprint != nil || slices.ContainsFunc(app.entries, func(entry arp.Entry) bool { return entryIdentity(entry) != "" })
	witness := captureGOOSFn() == "windows" && listed && slices.Contains(c.save.ReadSources, "uninstall_list")
	return slices.Contains(c.save.ReadSources, app.SeenSource) &&
		!c.saveUnreadApp(app) &&
		(witness || !slices.ContainsFunc(c.saveUnread(), func(source string) bool { return c.canHave(source, app.capturedApp, app.mapped) }))
}

// isUnread says that app can be one that is here and that its source could not read.
func (c saveComparison) isUnread(app capturedApp, mapped *packagecatalog.Entry) bool {
	return slices.ContainsFunc(c.unread, func(p place) bool { return p.canBe(app, mapped) })
}

// saveUnreadApp is the same for the time of the save. An uninstall entry that is no longer here can have
// become any app under another key, because the save has no name for it.
func (c saveComparison) saveUnreadApp(app foundApp) bool {
	return slices.ContainsFunc(c.save.UnreadApps, func(left manifest.LeftOutApp) bool {
		was := place{left.Source, left.Ref}
		return was.canBe(app.capturedApp, app.mapped) || left.Source == "uninstall_list" && !slices.Contains(c.unread, was) &&
			!slices.ContainsFunc(c.listed, func(entry arp.Entry) bool { return strings.EqualFold(entry.Key, left.Ref) })
	})
}

// canHave says whether source can have app, also under another name. On Windows each one can.
// Elsewhere the package catalogue knows the names, and without one of them no reading of source
// could say that it is this app.
func (c saveComparison) canHave(source string, app capturedApp, mapped *packagecatalog.Entry) bool {
	if captureGOOSFn() != "linux" || c.noCatalog || source == app.SeenSource || source == installPlace(app).source || len(app.Equivalents[source]) > 0 {
		return true
	}
	nix := strings.HasPrefix(source, "nix")
	if mapped == nil {
		return nix && (strings.HasPrefix(app.SeenSource, "nix") || installPlace(app).source == "nix")
	}
	return nix || source == "other" || len(mapped.Aliases[cmp.Or(distro.Manager(source).AliasSource(), source)]) > 0
}

// saveUnread gives the sources of this computer that the save has not read.
func (c saveComparison) saveUnread() []string {
	sources := slices.Collect(maps.Keys(c.sources))
	if captureGOOSFn() == "windows" {
		sources = append(sources, "uninstall_list") // a scan can skip it
	}
	return slices.DeleteFunc(sources, func(source string) bool {
		// Without a trace of Nix, no new app of Homebrew can have been there from it.
		return slices.Contains(c.save.ReadSources, source) || c.sources.noNixOnMac(source)
	})
}

// saveReadAll says whether the save has read every source of this computer. If not, an app that it
// does not name can have been there from another source.
func (c saveComparison) saveReadAll() bool {
	return len(c.saveUnread()) == 0
}

// knowsOwners says whether an uninstall entry without a package is an app of its own. It can also
// belong to a saved app whose package manager did not answer now.
func (c saveComparison) knowsOwners() bool {
	for _, source := range []string{"winget", "msstore", "chocolatey"} {
		owns := func(from, ref string) bool {
			// The Store installs a program with an uninstall entry only for a product ID with XP.
			return from == source && (source != "msstore" || strings.HasPrefix(strings.ToUpper(ref), "XP"))
		}
		if !c.answers(source) && (slices.ContainsFunc(c.saved, func(app savedApp) bool {
			in := installPlace(app.capturedApp)
			return owns(cmp.Or(app.SeenSource, in.source), in.ref)
		}) || slices.ContainsFunc(c.waiting, func(w waitingApp) bool {
			in := installPlace(savedAppOf(w.entry).capturedApp)
			return owns(cmp.Or(w.entry.SeenSource, in.source), in.ref)
		}) || slices.ContainsFunc(c.leftOut, func(app leftOutApp) bool { return owns(app.Source, app.Ref) })) {
			return false
		}
	}
	return true
}

func leftOutKeys(app leftOutApp) (keys []string) {
	key := app.Key
	if app.Source == "uninstall_list" {
		key = cmp.Or(key, app.Ref)
	} else {
		keys = append(keys, place{app.Source, app.Ref}.key())
	}
	if listed, ok := listedPlace(&manifest.InstallFingerprint{Key: key, Publisher: app.Publisher}); ok {
		keys = append(keys, listed.key())
	}
	for _, also := range app.also {
		keys = append(keys, leftOutKeys(also)...)
	}
	return keys
}

// proven gives the names of app that nobody guessed. The name of a package does not prove that an uninstall
// entry with this name is its own.
func (app *computerApp) proven() []string {
	if !app.byName {
		return app.identity[byPackage]
	}
	return slices.DeleteFunc(slices.Clone(app.identity[byPackage]), func(key string) bool { return strings.HasPrefix(key, "uninstall_list\x00") })
}

// sharesEntry says that both have one uninstall entry.
func (app *computerApp) sharesEntry(other *computerApp) bool {
	return slices.ContainsFunc(app.proven(), func(key string) bool {
		return strings.HasPrefix(key, "uninstall_list\x00") && slices.Contains(other.proven(), key)
	})
}

// apart says that app only has the name of the uninstall entry of was, and does not take it over all the
// same: --exclude names one of the two, or the list is not complete, and the entry that the record of app
// names can be missing there. What besideSave leaves with app else goes on as app.
func (c saveComparison) apart(app *computerApp, was savedApp) bool {
	return app.byName && (c.sources["uninstall_list"] != discovery.SourceSucceeded || isNamedBy(c.excluded, app.capturedApp) || isNamedBy(c.excluded, was.capturedApp))
}

// isLeftOut says that the person left out app, by a name that both sides have.
func (app *computerApp) isLeftOut(left leftOutApp) bool {
	// One source gives two apps two names, so the ID counts only between two sources.
	return overlap(leftOutKeys(left), app.proven()) ||
		left.Source != app.SeenSource && (overlap(left.ids, app.identity[byID]) || overlap(left.ids, app.ids)) || slices.ContainsFunc(left.also, app.isLeftOut)
}

// isLeftOutItself says that the person left out the package that app is, and not only an uninstall entry
// that it has now.
func (app *computerApp) isLeftOutItself(left leftOutApp) bool {
	return app.SeenSource != "uninstall_list" && left.Source != "uninstall_list" && slices.Contains(app.identity[byOrigin], place{left.Source, left.Ref}.key()) ||
		slices.ContainsFunc(left.also, app.isLeftOutItself)
}

// waitingAs finds the app of the save that waits and that app is: its package, or its uninstall entry when
// no package manager knows it.
func (c saveComparison) waitingAs(app *computerApp) *manifest.App {
	for i, w := range c.waiting {
		saved := savedAppOf(w.entry).capturedApp
		in := installPlace(saved)
		if in.source == "nix" {
			in.ref = nixPackage(in.ref)
		}
		own, listed := listedPlace(saved.Fingerprint)
		if in.ref != "" && slices.Contains(app.identity[byOrigin], in.key()) || in.ref == "" && listed && slices.Contains(app.proven(), own.key()) {
			return &c.waiting[i].entry
		}
	}
	return nil
}

// matchTheRest marks the installed apps that the person left out. On Windows it also compares what
// has no common name with the save by the rule of arp.Match, because the key of an uninstall entry can
// change with an update, and an app can come from another source now.
//
// An app that waits in the save is no left-out one by its name alone: nobody took it out. It can be one,
// and then the answer says so.
func (c saveComparison) matchTheRest(m *matched) {
	saved := m.saved
	named := map[string]bool{} // uninstall entries that the save knows, of an app that has its row
	owners := map[string]*computerApp{}
	var known []arp.Known
	var from []string // the source of each known app
	for i := range saved {
		if m.here[i] != nil {
			for _, key := range m.identities[i][byPackage] {
				named[key] = true
			}
		}
	}
	var gone []int // entries of c.leftOut
	for n, left := range c.leftOut {
		here := false
		for _, app := range m.found {
			if app.saved != nil || !app.isLeftOut(left) {
				continue
			}
			here = true
			if left.Source == "other" && left.Key != "" && !overlap(leftOutKeys(left), app.proven()) {
				app.couldBeOut = append(app.couldBeOut, n) // an app in a folder of a Mac, of which the package only has the name
			} else {
				app.leftOut = append(app.leftOut, n)
			}
		}
		if !here {
			gone = append(gone, n)
			continue
		}
		for _, key := range leftOutKeys(left) {
			named[key] = true
		}
	}
	if captureGOOSFn() != "windows" {
		return
	}
	// The person could leave out a package while nobody read its uninstall entry. The package of another
	// manager with that entry is the same installation.
	same := map[*computerApp][]int{}
	for _, app := range m.found {
		for _, other := range m.found {
			if app != other && app.saved == nil && app.leftOut == nil && other.leftOut != nil && app.sharesEntry(other) {
				same[app] = append(same[app], other.leftOut...)
			}
		}
	}
	for app, left := range same {
		app.leftOut = left
	}

	list, rows, bare := []arp.Entry{}, []*computerApp{}, 0
	for _, app := range m.found {
		if len(app.entries) == 0 {
			list, rows = append(list, app.withoutEntry()), append(rows, app)
			bare++
		}
		for _, entry := range app.entries {
			if listed := (place{"uninstall_list", entryIdentity(entry)}).key(); owners[listed] == nil {
				owners[listed] = app
			}
		}
	}
	for _, entry := range c.listed {
		if listed := (place{"uninstall_list", entryIdentity(entry)}).key(); !named[listed] {
			list, rows = append(list, entry), append(rows, owners[listed])
		}
	}
	var unmatched []int
	for i, app := range saved {
		if m.here[i] != nil {
			continue
		}
		known, from, unmatched = append(known, app.known()), append(from, cmp.Or(app.SeenSource, installPlace(app.capturedApp).source)), append(unmatched, i)
	}
	var leftOut []int // the entry of c.leftOut of each other one of known
	for _, n := range gone {
		names := map[string]bool{}
		for _, left := range append([]leftOutApp{c.leftOut[n]}, c.leftOut[n].also...) {
			one := knownLeftOut(left.LeftOutApp)
			if name := one.Title(); !names[name] { // with one name twice, nobody could say which one a new entry is
				names[name] = true
				known, from, leftOut = append(known, one), append(from, left.Source), append(leftOut, n)
			}
		}
	}
	// An entry that is still there under its key is no other one now. Another app of the save has it, or a
	// left-out one.
	others, taken := slices.Clone(known), map[int]bool{}
	for n, one := range known {
		if listed, ok := listedPlace(&manifest.InstallFingerprint{Key: one.Key, Publisher: one.Publisher}); ok && named[listed.key()] &&
			slices.ContainsFunc(c.listed, func(entry arp.Entry) bool { return entryIdentity(entry) == listed.ref }) {
			others[n], taken[n] = arp.Known{}, true
		}
	}
	for n, match := range arp.Match(others, list) {
		if taken[n] || match.Sure && !slices.ContainsFunc(match.Entries, func(entry int) bool { return rows[entry] != nil }) {
			// Nobody says whose entry it is. A package that does not name its entries can have it.
			match = arp.Found{Entries: append(match.Entries, arp.Match(known[n:n+1], list[:bare])[0].Entries...)}
		}
		for _, entry := range match.Entries {
			app := rows[entry]
			free := app != nil && app.saved == nil && app.leftOut == nil
			if app != nil && !free && len(app.entries) == 0 && from[n] != "uninstall_list" {
				continue // the save names both packages
			}
			// A likeness places a reading: an app of the save follows to the only entry that is like it. It
			// moves no choice: an entry that is like an app which the person left out can be that app, and
			// the answer asks, however much alike they are. Neither does an app that waits in the save follow.
			// It follows only when the uninstall list shows that the app itself is gone.
			ofSave := n < len(unmatched)
			sure := ofSave && free && match.Sure && !app.byName && c.waitingAs(app) == nil && c.answers("uninstall_list") && !c.isUnread(saved[unmatched[n]].capturedApp, nil)
			if sure {
				app.couldBe, app.couldBeOut = nil, nil
			}
			switch {
			case sure:
				app.saved, m.here[unmatched[n]] = &saved[unmatched[n]], app
				app.likeness = arp.OtherKey(known[n].Key, list[entry].Key)
			case ofSave:
				m.doubtful[unmatched[n]] = true
				if free {
					app.couldBe = append(app.couldBe, unmatched[n])
				}
			case free:
				app.couldBeOut = append(app.couldBeOut, leftOut[n-len(unmatched)])
			}
		}
	}
	for _, app := range m.found {
		if app.saved != nil || app.leftOut != nil || len(app.couldBe)+len(app.couldBeOut) > 0 {
			continue
		}
		for n, left := range c.leftOut {
			if app.isCopyOf(left) && !c.isBeside(app, m.found, n) {
				app.couldBeOut = append(app.couldBeOut, n)
			}
		}
	}
}

// isBeside says that app is another program than the entry n of leftOut: that one still has its key in the
// uninstall list, and app has a key of its own there. Once the key of the left-out one is gone, app can be
// its next version.
func (c saveComparison) isBeside(app *computerApp, found []*computerApp, n int) bool {
	if len(app.entries) == 0 || app.byName {
		return false // nobody knows its key
	}
	keys := map[string]bool{}
	for _, other := range found { // it can have been left out while nobody read its key
		if slices.Contains(other.leftOut, n) && !other.byName {
			for _, entry := range other.entries {
				keys[strings.ToLower(entry.Key)] = entry.Key != ""
			}
		}
	}
	for _, name := range c.leftOut[n].Names() {
		key := name.Key
		if name.Source == "uninstall_list" {
			key = cmp.Or(key, name.Ref)
		}
		keys[strings.ToLower(key)] = key != ""
	}
	has := func(entry arp.Entry) bool { return keys[strings.ToLower(entry.Key)] }
	return slices.ContainsFunc(c.listed, has) && !slices.ContainsFunc(app.entries, has)
}

// isCopyOf says that app is like an app that the person left out, so it can be a second copy of it while
// that one is still here.
func (app *computerApp) isCopyOf(left leftOutApp) bool {
	listed := append(slices.Clone(app.entries), app.withoutEntry())
	// The entries of the left-out app are known, so a longer name is not a part of it. Match asks for a
	// part only without a key.
	known := knownLeftOut(left.LeftOutApp)
	known.Key = cmp.Or(known.Key, left.Ref)
	return known.Title() != "" && len(arp.Match([]arp.Known{known}, listed)[0].Entries) > 0 ||
		slices.ContainsFunc(left.also, app.isCopyOf)
}

// held says whether the person asked for one version. Only these two install one.
func (s savedApp) held() bool {
	source := installPlace(s.capturedApp).source
	return readVersion(s.Version) != "" && (source == "winget" || source == "chocolatey")
}

func (s savedApp) inRow(row ScanApp) *SavedApp {
	saved := &SavedApp{ID: s.ID, Version: s.SeenVersion}
	if s.held() {
		saved.Version, saved.Held = s.Version, true
	}
	// A Nix package has its ID as its name, and its reference has a revision.
	if in := installPlace(s.capturedApp); in.ref != "" && (in.source != row.Source || in.source != "nix" && !strings.EqualFold(in.ref, row.Ref)) {
		saved.Source, saved.Ref = in.source, in.ref
	}
	return saved
}

// versions compares an app that this computer and the save have.
func (c saveComparison) versions(app foundApp, saved savedApp) (change, direction, reason string) {
	from, before, now := saved.SeenSource, saved.SeenVersion, app.SeenVersion
	if saved.held() {
		from, before = installPlace(saved.capturedApp).source, saved.Version
	}
	programOnly := app.module != "" && app.SeenSource == "other" // no source has a version of it
	switch {
	case from == "": // the app was not installed at the save
		return "not_checked", "", reasonNoVersion
	case from != app.SeenSource && (c.isUnread(saved.capturedApp, saved.mapped) || c.saveUnreadApp(app)),
		from != app.SeenSource && app.SeenSource == "other" && !c.answers(from), from != app.SeenSource && !programOnly && !c.bothRead(from, app.SeenSource):
		return "not_checked", "", reasonSourceFailed
	case from != app.SeenSource && !programOnly:
		return "not_checked", "", reasonOtherSource
	case before == "" || now == "":
		return "not_checked", "", reasonNoVersion
	case before == now:
		return "same", "", ""
	}
	order, err := modules.CompareNumericVersions(now, before)
	switch {
	case err != nil:
		return "moved", "", ""
	case order > 0:
		return "moved", "newer", ""
	case order < 0:
		return "moved", "older", ""
	}
	return "same", "", ""
}

// bothRead says that this computer has read the source of the save, and the save the source of now.
// Else nobody can say that an app came from another source.
func (c saveComparison) bothRead(before, now string) bool {
	if now == "uninstall_list" && c.anyFailed() || before == "uninstall_list" && !c.saveReadAll() {
		return false // the entry can belong to a package that nobody listed
	}
	return c.answers(before) && slices.Contains(c.save.ReadSources, now)
}

func (c saveComparison) anyFailed() bool {
	return slices.Contains(slices.Collect(maps.Values(c.sources)), discovery.SourceFailed)
}

func (c saveComparison) missingRow(app savedApp, doubtful bool, found []*computerApp) ScanApp {
	row := ScanApp{Name: cmp.Or(app.shown(), app.ID), Group: c.ofModule(app.module).group()}
	row.Source, row.Ref = c.savedPlace(app)
	row.NeededByEndstate = neededByEndstate(row.Source, row.Ref)
	row.Saved = app.inRow(row)
	row.Change, row.Reason = c.missing(app, found)
	if row.Change == "gone" && doubtful {
		row.Change, row.Reason = "not_checked", reasonUncertain
	}
	switch {
	case row.Change == "gone":
		row.Installed = new(false)
	case row.Reason == reasonNoVersion:
		row.Installed = app.pathExists
	}
	return row
}

// savedPlace names app by the save alone, as installedRow does by the computer. The save
// can be from another system. A row whose source has no name in the save shows the one that the package
// catalogue has for it; a list of left-out apps never holds a name that the row does not have.
func (c saveComparison) savedPlace(app savedApp) (source, ref string) {
	source, ref, label := placeBySave(app)
	if label && app.mapped != nil && app.SeenSource != "" && app.SeenSource != "uninstall_list" {
		if names := app.mapped.Aliases[cmp.Or(distro.Manager(app.SeenSource).AliasSource(), app.SeenSource)]; len(names) > 0 {
			return app.SeenSource, names[0]
		}
	}
	return source, ref
}

// savedName is the one way in which the row of app names it in a list: in leftOut, in the kept lists and
// in an answer about them. It reads the row alone and the systems in a fixed order, so every system and
// every command gives one row one name.
//
//   - The uninstall list names an app that came from it, and an app without a source and without a
//     package that has an entry there: the reference is the key.
//   - nix, nix_user and other name an app by the ID that the capture gave it.
//   - Any other source names it by the reference that the capture read there, else by the first package
//     that the row declares for that source.
//   - A row without a source is named by each package that it declares. The first one is its name and
//     the others follow. The reference of a Nix package has a revision, so the ID stands for it.
//
// label says that the row has none of these. Its name is then its ID under the source by_hand: a label
// of this save, and no package of any system.
func savedName(app capturedApp) (names []place, label bool) {
	source := app.SeenSource
	var declared []place
	for _, goos := range []string{"windows", "linux", "darwin"} {
		if in := installPlaceOn(goos, app); in.ref != "" {
			declared = append(declared, in)
		}
	}
	switch {
	case source == "uninstall_list", source == "" && len(declared) == 0 && app.Fingerprint != nil:
		if app.Fingerprint != nil && app.Fingerprint.Key != "" {
			names = append(names, place{"uninstall_list", app.Fingerprint.Key})
		}
	case source == "nix", source == "nix_user", source == "other":
		names = append(names, place{source, cmp.Or(app.detectedID, app.ID)})
	case source != "" && app.seenRef != "":
		names = append(names, place{source, app.seenRef})
	case source != "":
		if at := slices.IndexFunc(declared, func(in place) bool { return in.source == source }); at >= 0 {
			names = append(names, declared[at])
		} else if known := app.Equivalents[source]; len(known) > 0 {
			names = append(names, place{source, known[0]})
		}
	default:
		for _, in := range declared {
			if in.source == "nix" {
				in.ref = app.ID
			}
			if !slices.Contains(names, in) {
				names = append(names, in)
			}
		}
	}
	if len(names) == 0 {
		return []place{{"by_hand", app.ID}}, true
	}
	return names, false
}

// placeBySave names app by the save alone, with the name of savedName. label says that the save names no
// package and no uninstall entry for it: ref is then the ID of its row, which only this save gives it, or
// empty.
func placeBySave(app savedApp) (source, ref string, label bool) {
	names, label := savedName(app.capturedApp)
	switch {
	case !label:
		return names[0].source, names[0].ref, false
	case app.Fingerprint != nil && (app.SeenSource == "uninstall_list" || app.SeenSource == ""):
		return "uninstall_list", "", true // its entry has no key
	}
	return cmp.Or(app.SeenSource, "by_hand"), app.ID, true
}

// listPlace names app in leftOut by the save alone, for an app that this computer does not name. The
// kept lists name it the same way. An app that the save names by nothing but the ID of its row has the
// source by_hand: the reference is then a label of this save, and no package of any system.
func listPlace(app savedApp) (source, ref string) {
	source, ref, label := placeBySave(app)
	if label {
		return "by_hand", app.ID
	}
	return source, ref
}

// missing says whether an app without a row of this computer is gone. It is, only when
// the engine could have found it.
func (c saveComparison) missing(app savedApp, found []*computerApp) (change, reason string) {
	install := installPlace(app.capturedApp)
	listed, isListed := listedPlace(app.Fingerprint)
	from := cmp.Or(app.SeenSource, install.source)
	if from == "" && isListed {
		from = "uninstall_list"
	}
	if app.manualPath != "" && install.ref == "" {
		otherSystem := c.save.CaptureOS != "" && c.save.CaptureOS != captureGOOSFn()
		switch {
		case otherSystem || captureGOOSFn() != "windows" && strings.ContainsAny(app.manualPath, `%\`):
			return "not_checked", reasonOtherSystem
		case c.isUnread(app.capturedApp, nil):
			return "not_checked", reasonSourceFailed
		case app.pathExists != nil && !*app.pathExists:
			return "gone", ""
		case app.SeenSource == "other" && c.sources["other"] == discovery.SourceFailed:
			return "not_checked", reasonSourceFailed
		}
		return "not_checked", reasonNoVersion
	}

	inList := slices.ContainsFunc(c.listed, func(entry arp.Entry) bool { return entryIdentity(entry) == listed.ref })
	// Every app with an uninstall entry leaves the list, whichever source it comes from now.
	// An update keeps an entry that the app no longer has without its version, and that one proves nothing.
	unlisted := isListed && (app.Fingerprint.Version != "" || from == "uninstall_list") && !inList && len(c.listed) > 0 && c.sources["uninstall_list"] != discovery.SourceFailed
	others := []string{install.source}
	for manager := range app.Equivalents {
		others = append(others, manager)
	}
	switch {
	case app.Download != nil && install.ref == "" && !isListed && captureGOOSFn() == "windows":
		return "not_checked", reasonNoVersion // no source lists an app from a link
	case install.ref == "" && !isListed && len(app.Equivalents) == 0:
		return "not_checked", reasonOtherSystem
	case from == "other":
		return "not_checked", reasonNoVersion
	case app.SeenSource == "" && from == "nix" && captureGOOSFn() == "linux":
		return "not_checked", reasonOlderSave // it can have been a program alone
	case c.isUnread(app.capturedApp, app.mapped), c.canBeUnnamed(app, found):
		return "not_checked", reasonSourceFailed
	case !unlisted && slices.ContainsFunc(slices.Collect(maps.Keys(c.sources)), func(source string) bool {
		return c.sources[source] == discovery.SourceFailed && c.canHave(source, app.capturedApp, app.mapped)
	}):
		return "not_checked", reasonSourceFailed // the app can come from that source now
	case isListed && inList:
		owner := "winget" // it filters the runtimes
		for _, other := range found {
			if slices.Contains(other.identity[byPackage], listed.key()) {
				owner = other.SeenSource
			}
		}
		if c.answers("uninstall_list") && c.bothRead(from, owner) {
			return "not_checked", reasonOtherSource
		}
		return "not_checked", reasonSourceFailed
	case c.answers(from), from == "uninstall_list" && unlisted: // the reading can skip that list as a source
		return "gone", ""
	case !c.sameComputer() && distro.IsManager(from) && slices.ContainsFunc(others, c.answers):
		return "gone", "" // the save is from another distribution
	}
	return "not_checked", reasonSourceFailed
}

// canBeUnnamed says that app can be a package without a name, or an uninstall entry with another key
// that a package can own.
func (c saveComparison) canBeUnnamed(app savedApp, found []*computerApp) bool {
	if slices.ContainsFunc(found, func(other *computerApp) bool { return other.nameless() && other.saved == nil && other.leftOut == nil }) {
		return true
	}
	entries := slices.DeleteFunc(slices.Clone(c.listed), func(entry arp.Entry) bool {
		return !slices.Contains(c.unread, place{"uninstall_list", entry.Key})
	})
	return app.couldHave(entries)
}

// couldHave says that one of entries has the name or the key of app.
func (app capturedApp) couldHave(entries []arp.Entry) bool {
	return len(arp.Match([]arp.Known{app.known()}, entries)[0].Entries) > 0
}

// withoutEntry gives an installed app by its name alone, for arp.Match.
func (app capturedApp) withoutEntry() arp.Entry {
	return arp.Entry{DisplayName: app.Name, DisplayVersion: app.SeenVersion, Package: app.SeenSource == "chocolatey"}
}

// known gives an app of a save as arp.Match compares it. A Chocolatey package has its ID as its name.
func (app capturedApp) known() arp.Known {
	one := arp.Known{Name: app.Name, Version: app.versionInName()}
	if in := installPlace(app); in.source == "chocolatey" {
		one.Name, one.Package = cmp.Or(one.Name, in.ref), true
	}
	if app.Fingerprint != nil {
		one.Key, one.Publisher = app.Fingerprint.Key, app.Fingerprint.Publisher
	}
	return one
}

// knownLeftOut is known for a name of a left-out app.
func knownLeftOut(left manifest.LeftOutApp) arp.Known {
	one := arp.Known{Key: left.Key, Publisher: left.Publisher, Name: left.Name, Version: left.Version}
	switch left.Source {
	case "uninstall_list":
		one.Key = cmp.Or(one.Key, left.Ref)
	case "chocolatey":
		one.Name, one.Package = cmp.Or(one.Name, left.Ref), true
	}
	return one
}
