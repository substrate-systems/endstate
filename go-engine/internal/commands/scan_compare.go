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
}

func savedAppOf(app manifest.App) savedApp {
	saved := savedApp{capturedApp: capturedApp{
		ID: app.ID, Refs: app.Refs, Driver: app.Driver, Source: app.Source, Version: app.Version, Name: app.DisplayName,
		Equivalents: app.Equivalents, Fingerprint: app.Fingerprint, SeenVersion: app.SeenVersion, SeenSource: app.SeenSource, Manual: app.Manual,
	}}
	if app.Manual != nil {
		saved.manualPath = app.Manual.VerifyPath
	}
	return saved
}

// foundApp is an installed app.
type foundApp struct {
	capturedApp
	module string                // the module that saves its settings, when no package manager knows it
	mapped *packagecatalog.Entry // its other names, outside Windows
}

// leftOutApp is an app that the person left out of the save.
type leftOutApp struct {
	manifest.LeftOutApp
	ids []string // that a save outside Windows can give it, in small letters
}

// computerApp is an installed app with what the save says about it.
type computerApp struct {
	foundApp
	identity
	readings []int // its indexes in saveComparison.found
	saved    *savedApp
	leftOut  []int // its entries in saveComparison.leftOut
	// Nothing proves that it is one of these: indexes of matched.saved and of saveComparison.leftOut.
	couldBe, couldBeOut []int
}

// saveComparison is all that a comparison needs, so that it reads nothing itself.
type saveComparison struct {
	save      *manifest.Manifest
	saved     []savedApp
	leftOut   []leftOutApp
	found     []foundApp
	computer  string         // the ID of this computer, and empty when it has none
	sources   captureSources // how each source ended now
	listed    []arp.Entry    // every uninstall entry, also when the reading skipped the list
	unread    []place        // apps that are here and that their source could not read
	modules   []manualModule
	settings  map[string]bool // the modules whose settings the save holds
	updating  bool            // an update also keeps the apps that have no row
	noCatalog bool            // nobody knows the other names of an app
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
		}
	case source == "nix", source == "nix_user", source == "other":
		places = append(places, place{source, cmp.Or(app.detectedID, app.ID)}, place{source, nixPackage(install.ref)})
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
		id := identityOf(app.capturedApp, nil)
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
			continue
		}
		entry := &computerApp{foundApp: app, identity: id, readings: []int{n}}
		found, origins[origin] = append(found, entry), entry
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
		if app.module != "" {
			identities[i][byModule] = []string{app.module}
		}
	}
	for by := byReference; by <= byModule; by++ {
		owners := map[string]*computerApp{}
		for _, app := range found {
			for _, key := range app.identity[by] {
				if owners[key] == nil || owners[key].saved != nil {
					owners[key] = app
				}
			}
		}
		for i := range saved {
			for _, key := range identities[i][by] {
				app := owners[key]
				if here[i] != nil || app == nil {
					continue
				}
				sameSource := cmp.Or(saved[i].SeenSource, installPlace(saved[i].capturedApp).source) == app.SeenSource
				switch {
				case app.saved == nil && (by != byID || !sameSource): // one source gives two apps two names
					app.saved, here[i] = &saved[i], app
				case app.saved != nil && (overlap(identities[i][byOrigin], app.identity[byOrigin]) || sameSource && len(identities[i][byOrigin]) == 0):
					here[i] = app
				}
			}
		}
	}

	m := matched{found, saved, identities, here, make([]bool, len(saved))}
	c.matchTheRest(&m)
	return m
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

// scanRow is the row of an installed app without a comparison.
func scanRow(app foundApp) ScanApp {
	from := leftOutEntry(app.capturedApp)
	return ScanApp{Source: from.Source, Ref: from.Ref, Name: cmp.Or(app.Name, from.Ref), Group: groupOf(app.module), Version: app.SeenVersion,
		NeededByEndstate: neededByEndstate(from.Source, from.Ref), Installed: new(true), app: &app.capturedApp}
}

func groupOf(module string) string {
	if module == "" {
		return ""
	}
	return "manual"
}

func (c saveComparison) installedRow(app *computerApp) ScanApp {
	row := scanRow(app.foundApp)
	if app.saved != nil {
		row.Saved = app.saved.inRow(row)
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
	case row.Source == "other":
		// Another terminal or a scheduled run can have another PATH, so the program
		// could have been there at the save.
		row.Change, row.Reason = "not_checked", reasonNoVersion
	case !c.saveCouldHave(app.foundApp), row.Source == "uninstall_list" && !c.knowsOwners():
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

// saveUnreadApp is the same for the time of the save.
func (c saveComparison) saveUnreadApp(app foundApp) bool {
	return slices.ContainsFunc(c.save.UnreadApps, func(left manifest.LeftOutApp) bool {
		return place{left.Source, left.Ref}.canBe(app.capturedApp, app.mapped)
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
	return slices.DeleteFunc(sources, func(source string) bool { return slices.Contains(c.save.ReadSources, source) })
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
	return keys
}

// isLeftOut says that the person left out app, by a name that both sides have.
func (app *computerApp) isLeftOut(left leftOutApp) bool {
	// One source gives two apps two names, so the ID counts only between two sources.
	return overlap(leftOutKeys(left), app.identity[byPackage]) ||
		left.Source != app.SeenSource && overlap(left.ids, app.identity[byID])
}

// matchTheRest marks the installed apps that the person left out. On Windows it also compares what
// has no common name with the save by the rule of arp.Match, because the key of an uninstall entry can
// change with an update, and an app can come from another source now.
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
			if app.saved == nil && app.isLeftOut(left) {
				app.leftOut, here = append(app.leftOut, n), true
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

	list, rows, bare := []arp.Entry{}, []*computerApp{}, 0
	for _, app := range m.found {
		if len(app.entries) == 0 {
			list, rows = append(list, arp.Entry{DisplayName: app.Name, DisplayVersion: app.SeenVersion}), append(rows, app)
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
		one := arp.Known{Name: app.Name, Version: app.versionInName()}
		if app.Fingerprint != nil {
			one.Key, one.Publisher = app.Fingerprint.Key, app.Fingerprint.Publisher
		}
		known, from, unmatched = append(known, one), append(from, cmp.Or(app.SeenSource, installPlace(app.capturedApp).source)), append(unmatched, i)
	}
	for _, n := range gone {
		left := c.leftOut[n]
		key := left.Key
		if left.Source == "uninstall_list" {
			key = cmp.Or(key, left.Ref)
		}
		known, from = append(known, arp.Known{Key: key, Publisher: left.Publisher, Name: left.Name, Version: left.Version}), append(from, left.Source)
	}
	for n, match := range arp.Match(known, list) {
		if match.Sure && !slices.ContainsFunc(match.Entries, func(entry int) bool { return rows[entry] != nil }) {
			// Nobody says whose entry it is. A package that does not name its entries can have it.
			match = arp.Found{Entries: append(match.Entries, arp.Match(known[n:n+1], list[:bare])[0].Entries...)}
		}
		for _, entry := range match.Entries {
			app := rows[entry]
			free := app != nil && app.saved == nil && app.leftOut == nil
			if app != nil && !free && len(app.entries) == 0 && from[n] != "uninstall_list" {
				continue // the save names both packages
			}
			sure := free && match.Sure
			if sure {
				app.couldBe, app.couldBeOut = nil, nil
			}
			switch {
			case n < len(unmatched) && sure:
				app.saved, m.here[unmatched[n]] = &saved[unmatched[n]], app
			case n < len(unmatched):
				m.doubtful[unmatched[n]] = true
				if free {
					app.couldBe = append(app.couldBe, unmatched[n])
				}
			case sure:
				app.leftOut = append(app.leftOut, gone[n-len(unmatched)])
			case free:
				app.couldBeOut = append(app.couldBeOut, gone[n-len(unmatched)])
			}
		}
	}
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
	switch {
	case from == "": // the app was not installed at the save
		return "not_checked", "", reasonNoVersion
	case from != app.SeenSource && (c.isUnread(saved.capturedApp, saved.mapped) || c.saveUnreadApp(app)),
		from != app.SeenSource && app.SeenSource == "other" && !c.answers(from), from != app.SeenSource && app.module == "" && !c.bothRead(from, app.SeenSource):
		return "not_checked", "", reasonSourceFailed
	case from != app.SeenSource && app.module == "":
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
	row := ScanApp{Name: cmp.Or(app.Name, app.ID), Group: groupOf(app.module)}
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
// can be from another system.
func (c saveComparison) savedPlace(app savedApp) (source, ref string) {
	source = app.SeenSource
	if places := cameFrom(app.capturedApp, app.mapped); len(places) > 0 {
		source, ref = places[0].source, places[0].ref
	}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		if in := installPlaceOn(goos, app.capturedApp); ref == "" && in.ref != "" && (source == "" || source == in.source) {
			source, ref = in.source, in.ref
		}
	}
	switch {
	case app.Fingerprint != nil && (source == "uninstall_list" || ref == "" && source == ""):
		return "uninstall_list", app.Fingerprint.Key
	case source == "nix": // the reference has a revision
		return source, app.ID
	}
	return cmp.Or(source, "by_hand"), cmp.Or(ref, app.ID) // a person described how to install it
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
		case app.pathExists != nil && !*app.pathExists:
			return "gone", ""
		}
		return "not_checked", reasonNoVersion
	}

	inList := slices.ContainsFunc(c.listed, func(entry arp.Entry) bool { return entryIdentity(entry) == listed.ref })
	// Every app with an uninstall entry leaves the list, whichever source it comes from now.
	unlisted := isListed && !inList && len(c.listed) > 0 && c.sources["uninstall_list"] != discovery.SourceFailed
	others := []string{install.source}
	for manager := range app.Equivalents {
		others = append(others, manager)
	}
	switch {
	case install.ref == "" && !isListed && len(app.Equivalents) == 0:
		return "not_checked", reasonOtherSystem
	case from == "other":
		return "not_checked", reasonNoVersion
	case app.SeenSource == "" && from == "nix" && captureGOOSFn() == "linux":
		return "not_checked", reasonOlderSave // it can have been a program alone
	case c.isUnread(app.capturedApp, app.mapped):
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
