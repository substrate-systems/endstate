// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// hostOSFn is the engine's one source of the host OS: apply, verify, plan and
// rollback read host refs, pick backends and place apps through it, so a test
// that sets it moves every lane together.
var hostOSFn = func() string { return runtime.GOOS }

// hostPlacementOff turns placement on the host OS off. Validation mode and the
// command test fixtures set it, because their driver reads any ref on any host.
// It is a switch apart from hostOSFn, so turning placement off never changes the
// host OS that other lanes read.
var hostPlacementOff bool

// placementGOOS is the OS that apps and config entries are placed on, or ""
// when placement is off.
func placementGOOS() string {
	if hostPlacementOff {
		return ""
	}
	return hostOSFn()
}

// Warning codes for placing a manifest captured on another OS.
const (
	WarningSourceInventoryUnmapped    = "source_inventory_unmapped"
	WarningSourceInventoryDependency  = "source_inventory_dependencies"
	WarningConfigNotCarried           = "config_not_carried"
	WarningRestoreWithoutModule       = "restore_without_module"
	WarningCatalogUnavailable         = "module_catalog_unavailable"
	WarningAppFactsUnreadable         = "app_facts_unreadable"
	WarningRestoreFilterUnknownModule = "restore_filter_unknown_module"
	WarningRestoreEntriesNotSelected  = "restore_entries_not_selected"
	WarningRestoreEntryBesideModule   = "restore_entry_beside_module"
	WarningHomeSecretsNotPlaced       = "home_manager_secrets_not_placed"
)

// catalogDriverName is the item driver for an app that no backend received
// because the catalogue gave it no install on this OS.
const catalogDriverName = "catalog"

// PlatformMapping is how the catalogue placed an app on the host OS.
type PlatformMapping = modules.PlatformMapping

// hostPlacement is one command's placement of a manifest on the host OS.
type hostPlacement struct {
	goos     string
	mapped   map[string]modules.AppResolution
	skipped  []modules.AppResolution
	here     []appHere      // that no package manager can place, and that this computer has
	excluded []manifest.App // that the choices skip
	replaced []manifest.App // that the choices replace by another app
	warnings []CommandWarning
	// leftOut holds the modules of the apps that the choices excluded.
	leftOut map[string]bool
	// unmapped and dependencies are the source inventory packages without a row.
	unmapped, dependencies []string
}

// appHere is an app that the save knows without a package and that this computer has.
type appHere struct {
	id, name, version, expected string
	driver, ref                 string     // the package that it is here, or catalogDriverName and ""
	entry                       *arp.Entry // in the uninstall list, or nil
}

const messageHere = "It is on this computer already"

func (app appHere) verifyItem() VerifyItem {
	item := VerifyItem{Type: "app", ID: app.id, Driver: app.driver, Ref: app.ref, Name: app.name, Status: "pass", Version: app.version}
	if app.expected != "" && app.version == "" {
		item.Status = driver.StatusSkipped
		item.Reason = "version_unknown"
		item.Expected = app.expected
		item.Message = "Installed version is unknown"
	} else {
		item.reportVersionDrift(app.version, app.expected)
	}
	return item
}

// takeHere moves the apps that this computer has out of the skipped ones and notes them in mf, so that they get
// their preferences. The save knows such an app only by its uninstall entry, so the same key and publisher here
// prove it. Another installer or a package manager writes other ones, so the app of a module is also here as a
// program with the same name, when nothing speaks against that. An app with preferences is also here as a package
// that their module names, when the module expects all of its name. A row with an offer or a note says more than that.
func (p *hostPlacement) takeHere(mf *manifest.Manifest, catalog map[string]*modules.Module) {
	unknown := func(r modules.AppResolution) bool {
		return r.Reason == modules.ReasonNoPackageIdentity && r.Note == "" && len(r.Suggestions) == 0 && !r.Held
	}
	if !slices.ContainsFunc(p.skipped, unknown) {
		return
	}
	inventory, saved := readARPInventoryFn(), map[string]manifest.App{}
	for _, app := range mf.Apps {
		if _, twice := saved[app.ID]; twice {
			app = manifest.App{} // a row names its app only by the ID, so nobody knows which of the two it is
		}
		saved[app.ID] = app
	}
	users, found := newModuleUsers(catalog, mf.Settings), map[string]appHere{}
	var asked []manifest.App // the packages of the apps that the uninstall list does not have
	for _, r := range p.skipped {
		app := saved[r.AppID]
		if !unknown(r) || app.ID == "" {
			continue
		}
		entry, version := listedEntry(app, inventory), observeAppPresence(false, "", app, inventory).Version
		if entry == nil {
			if entry = users.otherEntry(app, inventory); entry != nil {
				version = entry.DisplayVersion
			}
		}
		if entry != nil {
			found[app.ID] = appHere{version: version, driver: catalogDriverName, entry: entry}
			continue
		}
		at := slices.IndexFunc(mf.Settings, func(s manifest.PortableSetting) bool { return s.AppID == app.ID })
		if at < 0 {
			continue
		}
		mod := catalog[mf.Settings[at].ModuleID]
		if mod == nil || !mod.IsApp(app) {
			continue // another program can have a name with the same start
		}
		for _, identity := range mod.SourceIdentities() {
			if manager, ref, _ := strings.Cut(identity, ":"); manager == "winget" || manager == "chocolatey" {
				asked = append(asked, manifest.App{ID: app.ID, Driver: manager, Refs: map[string]string{modules.PlatformWindows: ref}})
			}
		}
	}
	for _, is := range installedOf(asked) {
		if _, twice := found[is.ID]; !twice {
			found[is.ID] = appHere{version: is.InstalledVersion, driver: is.Driver, ref: is.Refs[modules.PlatformWindows]}
		}
	}
	p.skipped = slices.DeleteFunc(slices.Clone(p.skipped), func(r modules.AppResolution) bool {
		here, there := found[r.AppID]
		if !there || !unknown(r) {
			return false
		}
		app := saved[r.AppID]
		here.id, here.name, here.expected = r.AppID, r.Name, strings.TrimSpace(app.Version)
		p.here = append(p.here, here)
		app.Installed, app.InstalledVersion = true, here.version
		if here.ref != "" {
			app.Driver, app.Refs = here.driver, map[string]string{modules.PlatformWindows: here.ref}
		}
		mf.Here = append(mf.Here, app)
		return true
	})
}

// otherEntry finds app, which a module knows, among the entries that listedEntry does not take: the newest one with its
// name that is this app by IsAgain.
func (users moduleUsers) otherEntry(app manifest.App, inventory []arp.Entry) (found *arp.Entry) {
	if modules.OfStore(app.Fingerprint) {
		return nil
	}
	fits := users.of(app)
	for i, e := range inventory {
		if !arp.SameProgram(e.DisplayName, app.DisplayName) || found != nil && arp.NewerFirst(e.DisplayVersion, found.DisplayVersion) >= 0 {
			continue
		}
		for id := range fits {
			if m := users.windows[id]; m != nil && m.IsAgain(app.Fingerprint, &manifest.InstallFingerprint{Key: e.Key, Publisher: e.Publisher}) {
				found = &inventory[i]
			}
		}
	}
	return found
}

// installedOf gives those of apps that their package managers have, with their versions. A manager
// that does not answer has none.
func installedOf(apps []manifest.App) (there []manifest.App) {
	lanes, routed, err := resolvePackageDriverLanes(apps)
	if err != nil {
		return nil
	}
	found := detectPackageDriverLanes(lanes)
	for _, route := range routed {
		if is := found[route.laneKey].results[route.ref]; is.Installed && is.Err == nil {
			app := route.app
			app.Installed, app.InstalledVersion = true, is.Version
			there = append(there, app)
		}
	}
	return there
}

func (p *hostPlacement) leftOutModules() map[string]bool {
	if p == nil {
		return nil
	}
	return p.leftOut
}

// waitingFor is the app whose row decides whether some settings come.
type waitingFor struct {
	app    string
	reason string // of the row
}

// isAsked reports whether the row still has its question. Else the answer was no yes.
func (w waitingFor) isAsked() bool {
	return w.reason != modules.ReasonExcluded && w.reason != modules.ReasonUnknownChoice
}

// The last sentence of a row whose settings do not come: before an answer, and after one that is no yes.
const (
	noteSettingsWait = "Its settings in the save come only then too."
	noteSettingsStay = "Its settings in the save stay out too."
)

// holdSettings takes the settings that wait for an answer, or that stay out after a no, from what the run restores, and
// says so on their rows. only and the result are as in onlySettings.holdBack. apps are those that p placed.
func (p *hostPlacement) holdSettings(only *onlySettings, apps []manifest.App, catalog map[string]*modules.Module, owners func(map[string]*modules.Module) *restoreEntryOwners) *onlySettings {
	if p == nil {
		return only
	}
	held := p.waitingSettings(apps)
	only = only.holdBack(held, catalog, owners)
	for i := range p.skipped {
		r := &p.skipped[i]
		row := waitingFor{reason: r.Reason}
		if !slices.ContainsFunc(r.SettingsWait, func(id string) bool { return held[id].app != "" && held[id].isAsked() == row.isAsked() }) {
			continue
		}
		if row.isAsked() {
			for j, offer := range r.Suggestions {
				if offer.Note == r.Note { // the offer holds the question too
					r.Suggestions[j].Note += " " + noteSettingsWait
				}
			}
			r.Note += " " + noteSettingsWait
			continue
		}
		r.Note = strings.TrimSpace(r.Note + " " + noteSettingsStay)
	}
	return only
}

// waitingSettings gives the modules whose settings wait for the answer to the question of a row. A yes to one of several
// such rows is enough.
func (p *hostPlacement) waitingSettings(apps []manifest.App) map[string]waitingFor {
	if p == nil {
		return nil
	}
	waiting := map[string]waitingFor{}
	for _, r := range p.skipped {
		for _, id := range r.SettingsWait {
			if before, ok := waiting[id]; !ok || !before.isAsked() { // a row that still asks counts more
				waiting[id] = waitingFor{app: cmp.Or(strings.TrimSpace(r.Name), r.AppID), reason: r.Reason}
			}
		}
	}
	for _, app := range apps {
		for _, id := range app.SettingsWait {
			delete(waiting, id)
		}
	}
	return waiting
}

// needsHostResolution reports whether any app lacks a ref for goos, or the
// manifest carries a source inventory, so the catalogue must be consulted.
func needsHostResolution(mf *manifest.Manifest, goos string) bool {
	if goos == "" {
		return false
	}
	if len(mf.SourceInventory) > 0 {
		return true
	}
	for _, app := range mf.Apps {
		if (app.Manual == nil || app.OwnPackage != "") && strings.TrimSpace(app.Refs[goos]) == "" {
			return true
		}
	}
	return false
}

// placementCatalogOf reads the catalogue that a run with these choices needs to place
// mf on goos, or nothing when the file says it all.
func placementCatalogOf(mf *manifest.Manifest, choices, repoRoot, goos string) map[string]*modules.Module {
	if choices == "" && len(mf.Settings) == 0 && !needsHostConfigProjection(mf) && !needsHostResolution(mf, goos) {
		return nil
	}
	return hostCatalog(nil, repoRoot)
}

// addModuleRows gives mf an app for each of its configuration modules that is known by
// a folder instead of a package and that no app of mf certainly uses, notes the packages
// of withOwnPackage, and returns the modules of goos. Every command that lists the rows
// of a file or takes their IDs calls it before it reads --only, so an ID that one command
// shows is an ID for all of them.
// read is a catalogue of goos that the run has read before, placement the one from
// placementCatalogOf; both can be nil.
func addModuleRows(mf *manifest.Manifest, placement, read map[string]*modules.Module, repoRoot, goos string) map[string]*modules.Module {
	catalog := read
	switch {
	case len(catalog) > 0:
	case placement != nil:
		catalog = modules.FilterCatalogForPlatform(placement, goos)
	case repoRoot != "":
		if loaded, err := loadModuleCatalogFn(repoRoot); err == nil && len(loaded) > 0 {
			catalog = loaded
		}
	}
	root := cmp.Or(repoRoot, resolveRepoRootFn())
	var here moduleUsers
	if goos == modules.PlatformWindows {
		here = newModuleUsers(catalog, mf.Settings).withPublishers(root)
		mf.Apps = withOwnPackage(mf, here)
	}
	if len(mf.ConfigModules) > 0 {
		owned, there := modulesOfRows(mf, catalog, nil), *mf
		there.ConfigModules = slices.DeleteFunc(slices.Clone(mf.ConfigModules), func(id string) bool { return len(owned[id]) != 0 })
		modules.SynthesizeAppsFromModules(&there, catalog)
		mf.Apps = there.Apps
	}
	switch {
	case goos == modules.PlatformWindows:
		mf.Apps = withOwnPackage(mf, here) // of the rows for modules
	case mf.CaptureOS == modules.PlatformWindows && len(placement) > 0:
		// The Windows package finds the version or the replacement for this system.
		users := newModuleUsers(placement, mf.Settings).withPublishers(root).onAnotherSystem(goos, placement, modules.NamedPackages(root), modules.ListedPrograms(root))
		mf.Apps = withOwnPackage(mf, users)
		if goos == modules.PlatformLinux {
			mf.Apps = withRowsOfSettings(mf, placement, users, goos)
			mf.Apps = withOwnPackage(mf, users)
		}
	}
	if len(placement) == 0 {
		placement = catalog
	}
	noteWaitingSettings(mf, placement, root)
	return catalog
}

// noteWaitingSettings notes which apps are the question whether the settings of a module in mf come: only an app of
// another publisher holds them, so they can be those of another program. The settings that an app of a store seems to
// have are those of no app, and come without an answer as such settings do.
func noteWaitingSettings(mf *manifest.Manifest, catalog map[string]*modules.Module, root string) {
	if !slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return app.AnotherMaker }) {
		return
	}
	saved := append(modulesWithFiles(mf), mf.DroppedModules...)
	for _, s := range mf.Settings {
		saved = append(saved, s.ModuleID)
	}
	owned, users := modulesOfRows(mf, catalog, nil), newModuleUsers(catalog, mf.Settings).withPublishers(root)
	for id, rows := range owned {
		doubtful := func(app manifest.App) bool { return app.AnotherMaker && users.holds(app, id) == arp.Doubtful }
		if !slices.Contains(saved, id) || slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return slices.Contains(rows, app.ID) && !doubtful(app) }) {
			continue
		}
		for i, app := range mf.Apps {
			if slices.Contains(rows, app.ID) {
				mf.Apps[i].SettingsWait = append(app.SettingsWait, id)
			}
		}
	}
}

// withOwnPackage notes on each app that the file names without a package the Windows one of its module, and whether
// only the name says so, or why the app does not get it.
func withOwnPackage(mf *manifest.Manifest, users moduleUsers) []manifest.App {
	apps := slices.Clone(mf.Apps)
	for i, app := range apps {
		module := users.ownPackage(app)
		if module == "" {
			continue
		}
		is := arp.Proven // a row for settings, and a program that the facts describe
		if app.StandsFor == "" && !users.names[module].noModule {
			is = users.judge(app, module)
			if is == arp.Doubtful && users.names[module].explains { // see onlyAnother
				is = arp.Named
			}
		}
		if why := users.noPackage(app, module, mf); why != "" && is >= arp.Named {
			apps[i].NoPackage, apps[i].Manual = why, nil // a settings folder is no app to look for
			continue
		}
		apps[i].OwnPackage, apps[i].AnotherMaker = users.names[module].own, is < arp.Named
		if !users.crossing {
			if app.StandsFor == "" {
				apps[i].EntryNote = users.notes[module]
			}
			if apps[i].LanguagePackage, apps[i].AnotherForm = users.names[module].form(app); apps[i].AnotherForm != "" {
				is = min(is, arp.Named)
			}
		}
		if is != arp.Proven {
			apps[i].NamedLike = module
		}
	}
	return apps
}

// withRowsOfSettings gives mf, a save from another system, a row for each module whose settings it holds and that no
// app of it uses, when the catalogue has an install of the module for goos. Resolution makes it an offer. A row that
// installs the same package already is enough.
func withRowsOfSettings(mf *manifest.Manifest, catalog map[string]*modules.Module, users moduleUsers, goos string) []manifest.App {
	apps, taken := slices.Clone(mf.Apps), map[string]bool{} // rows, modules and packages
	install := func(id string) string {
		if p := catalog[id].PlatformFor(goos); p != nil && p.Install != nil && p.Class != modules.ClassUnsupported {
			return modules.PackageIdentity(goos, p.Install.Driver, p.Install.Ref)
		}
		return ""
	}
	for _, app := range mf.Apps {
		taken[app.ID] = true
		for id := range users.of(app) {
			taken[id], taken[install(id)] = true, true
		}
	}
	rowOf, saved := map[string]string{}, slices.Concat(modulesWithFiles(mf), mf.DroppedModules)
	for _, s := range mf.Settings {
		rowOf[s.ModuleID], saved = s.AppID, append(saved, s.ModuleID)
	}
	for _, id := range saved {
		row, pack := cmp.Or(rowOf[id], modules.InventoryAppID(id)), install(id)
		if pack == "" || users.names[id].own == "" || taken[row] || taken[id] || taken[pack] {
			continue
		}
		taken[row], taken[id], taken[pack] = true, true, true
		apps = append(apps, manifest.App{ID: row, DisplayName: catalog[id].DisplayName, StandsFor: id})
	}
	return apps
}

// markAppsHere notes which apps with a package of their module this computer has. A folder is no
// answer: a restore of the same save writes there. So it asks the uninstall list, where a name counts as
// moduleUsers.judge says, and for an app that would be an offer also the package manager.
func markAppsHere(mf *manifest.Manifest, catalog map[string]*modules.Module) {
	if !slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return app.OwnPackage != "" }) {
		return
	}
	users, inventory := newModuleUsers(catalog, nil).withPublishers(resolveRepoRootFn()), readARPInventoryFn()
	mf.Apps = slices.Clone(mf.Apps)
	var asked []manifest.App // with the index in mf.Apps as the ID
	var come []string        // the modules whose settings wait for no answer any more
	for i := range mf.Apps {
		app := &mf.Apps[i]
		if app.OwnPackage == "" {
			continue
		}
		module, seen := users.onlyModuleOf(*app), observeAppPresence(false, "", *app, inventory)
		if at := users.entryOf(*app, module, inventory); !seen.Present && at >= 0 {
			seen = appPresence{Present: true, Version: inventory[at].DisplayVersion}
			if app.AnotherMaker && !app.SaidYes { // it got another key, and takeHere looks for the saved one
				app.Fingerprint = &manifest.InstallFingerprint{Key: inventory[at].Key, Publisher: inventory[at].Publisher}
			}
		}
		if app.AnotherMaker && !app.SaidYes {
			if listedEntry(*app, inventory) != nil { // the program of the save itself, which has no package
				come = append(come, app.SettingsWait...)
				app.OwnPackage, app.NamedLike, app.AnotherMaker, app.SettingsWait = "", "", false, nil
			}
			continue // a package of the module would be the other program
		}
		app.Installed, app.InstalledVersion = seen.Present, seen.Version
		if p := catalog[module].PlatformFor(modules.PlatformWindows); !seen.Present && (app.StandsFor != "" || app.NamedLike != "") && p != nil && p.Install != nil {
			asked = append(asked, manifest.App{ID: strconv.Itoa(i), Driver: p.Install.Driver, Refs: map[string]string{modules.PlatformWindows: cmp.Or(strings.TrimPrefix(app.LanguagePackage, "winget:"), p.Install.Ref)}})
		}
	}
	for i, app := range mf.Apps {
		mf.Apps[i].SettingsWait = slices.DeleteFunc(slices.Clone(app.SettingsWait), func(id string) bool { return slices.Contains(come, id) })
	}
	for _, is := range installedOf(asked) {
		at, _ := strconv.Atoi(is.ID)
		mf.Apps[at].Installed, mf.Apps[at].InstalledVersion = true, is.InstalledVersion
	}
}

// holdsForeignPackages reports whether the manifest names packages that only
// the module catalogue can place on goos: an app with a ref for another OS and
// none for goos, or a source inventory that is all the manifest has to act on.
// An app with no ref at all (one found only in the uninstall list) is no such
// package; it stays a visible skip. An inventory beside apps that already carry
// a ref for goos is extra: those apps still install without the catalogue.
func holdsForeignPackages(mf *manifest.Manifest, goos string) bool {
	hostApps := false
	for _, app := range mf.Apps {
		if app.Manual != nil {
			continue
		}
		if strings.TrimSpace(app.Refs[goos]) != "" {
			hostApps = true
			continue
		}
		for _, ref := range app.Refs {
			if strings.TrimSpace(ref) != "" {
				return true
			}
		}
	}
	return len(mf.SourceInventory) > 0 && !hostApps
}

// catalogUnavailableError says why the module catalogue is empty. A folder
// that does not exist means the person runs a bare binary, so the remedy is the
// release archive. A folder that exists but loaded nothing is damaged or
// unreadable, and unpacking an archive again is the wrong lead: name the path.
func catalogUnavailableError(goos, repoRoot string) *envelope.Error {
	if repoRoot != "" {
		modulesDir := filepath.Join(repoRoot, "modules")
		if _, err := os.Stat(modulesDir); !errors.Is(err, fs.ErrNotExist) {
			return envelope.NewError(envelope.ErrModuleCatalogUnavailable,
				fmt.Sprintf("This manifest holds apps or packages from another system, and the module catalog that places them on %s could not be loaded.", goos)).
				WithRemediation(fmt.Sprintf("The module catalog folder %s exists but is damaged or unreadable. Restore it by unpacking the release archive again over the same folder, or set ENDSTATE_ROOT to an intact copy.", modulesDir))
		}
	}
	return envelope.NewError(envelope.ErrModuleCatalogUnavailable,
		fmt.Sprintf("This manifest holds apps or packages from another system, and the module catalog that places them on %s is not available.", goos)).
		WithRemediation("Download the release archive for your system (the .tar.gz asset, not the bare binary), unpack it, and run endstate from the unpacked folder or set ENDSTATE_ROOT to it. The archive carries the catalog next to the binary.")
}

// placeOnHost resolves mf.Apps for the host OS through the catalogue and
// replaces them with the apps the host acts on. A nil catalogue maps nothing,
// so apps without a host ref are reported skipped rather than dropped.
func placeOnHost(mf *manifest.Manifest, catalog map[string]*modules.Module, choices string, preview bool, skipScope *manifest.Manifest) (*hostPlacement, *envelope.Error) {
	return placeOn(placementGOOS(), true, mf, catalog, choices, preview, skipScope, false)
}

// hostPreferences reads the choices and what the catalogue says about apps, for
// placing mf on goos. ask is that of placeOn.
func hostPreferences(mf *manifest.Manifest, goos string, ask bool, catalog map[string]*modules.Module, choices string, warn func(CommandWarning)) (modules.Preferences, *envelope.Error) {
	prefs, err := modules.LoadPreferences(resolveRepoRootFn(), goos, choices, catalog)
	if err != nil {
		return prefs, envelope.NewError(envelope.ErrManifestValidationError, err.Error())
	}
	prefs.Sections = mf.SourceInventorySections
	if ask && goos == modules.PlatformLinux {
		prefs.Installed = func(app manifest.App) bool {
			// Without an answer from the distribution the person is asked.
			found, _, err := distributionCopies([]manifest.App{app})
			if len(found) == 0 && err != nil {
				warn(packageQueryWarning(err, missingAsAbsent))
			}
			return len(found) > 0
		}
	}
	return prefs, nil
}

// placeOn is placeOnHost for the system goos. Without ask it queries nothing of
// this computer: no app is there, and every native package needs its own step. noSkips passes over each
// choice that leaves out an app.
func placeOn(goos string, ask bool, mf *manifest.Manifest, catalog map[string]*modules.Module, choices string, preview bool, skipScope *manifest.Manifest, noSkips bool) (*hostPlacement, *envelope.Error) {
	if goos == "" || (choices == "" && !needsHostResolution(mf, goos)) {
		return nil, nil
	}
	if len(catalog) == 0 && holdsForeignPackages(mf, goos) {
		// Without the catalogue every app from another system would read as
		// unsupported, and a person would take a bare binary's empty plan for
		// the truth. Refuse, and say what is wrong with the catalogue.
		return nil, catalogUnavailableError(goos, resolveRepoRootFn())
	}
	placement := &hostPlacement{goos: goos, mapped: map[string]modules.AppResolution{}}
	prefs, err := hostPreferences(cmp.Or(skipScope, mf), goos, ask, catalog, choices, func(w CommandWarning) { placement.warnings = append(placement.warnings, w) })
	if err != nil {
		return nil, err
	}
	prefs.SkipScope = skipScope
	if noSkips {
		maps.DeleteFunc(prefs.Choices, func(_ string, choice modules.Choice) bool { return choice.Skip })
	}
	if len(prefs.FactsProblems) > 0 {
		placement.warnings = append(placement.warnings, CommandWarning{Code: WarningAppFactsUnreadable,
			Message: "Endstate leaves out what it cannot read in catalog/app-facts.json. Because of that, an app that was installed by hand can wait for your choice, and nothing else installs: " + strings.Join(prefs.FactsProblems, "; ")})
	}
	mf.Apps = slices.Clone(mf.Apps)
	for i, app := range mf.Apps {
		mf.Apps[i].SaidYes = app.AnotherMaker && prefs.SaysYes(app, catalog[app.NamedLike], goos)
	}
	if ask && goos == modules.PlatformWindows {
		markAppsHere(mf, catalog)
	} else if ask && goos == modules.PlatformLinux {
		markAppsOfSettings(mf, catalog)
	}
	resolved := modules.ResolveWithPreferences(catalog, mf.Apps, mf.SourceInventory, goos, prefs)
	for _, note := range resolved.SkipNotices {
		placement.warnings = append(placement.warnings, CommandWarning{Code: note.Code, Message: note.Message})
	}
	if !ask {
		skipNativeTargets(&resolved)
	} else if goos == "linux" {
		if err := resolveNativeTargets(&resolved, preview); err != nil {
			placement.warnings = append(placement.warnings, packageQueryWarning(err, "Endstate installs none of the native packages that the distribution did not report."))
		}
	}
	placement.skipped, placement.leftOut = resolved.Skipped, resolved.LeftOut
	if ask && goos == modules.PlatformWindows {
		placement.takeHere(mf, catalog)
	}
	placement.unmapped, placement.dependencies = resolved.UnmappedInventory, resolved.Dependencies
	// An app the person excluded takes its preferences with it; they are not a gap.
	excluded := map[string]bool{}
	for _, s := range resolved.Skipped {
		if s.Held {
			excluded[s.AppID] = true
		}
	}
	substituted := map[string]bool{}
	for _, r := range resolved.Mapped {
		substituted[r.AppID] = r.Alternative != ""
	}
	for _, app := range mf.Apps {
		if substituted[app.ID] {
			placement.replaced = append(placement.replaced, app)
		}
	}
	if len(excluded) > 0 {
		for _, app := range mf.Apps {
			if excluded[app.ID] {
				placement.excluded = append(placement.excluded, app)
			}
		}
		kept := mf.Settings[:0:0]
		for _, s := range mf.Settings {
			if !excluded[s.AppID] {
				kept = append(kept, s)
			}
		}
		mf.Settings = kept
	}
	mf.Apps = resolved.Apps
	if len(catalog) == 0 {
		// Without the catalogue every skip below reads as "unsupported"; say why.
		placement.warnings = append(placement.warnings, CommandWarning{
			Code:    WarningCatalogUnavailable,
			Message: fmt.Sprintf("the module catalog could not be loaded, so apps without a %s ref were not placed", goos),
		})
	}
	for _, r := range resolved.Mapped {
		placement.mapped[r.AppID] = r
	}
	if n := len(resolved.Dependencies); n > 0 {
		// Advisory only: nothing is missing, so this never makes an apply partial.
		placement.warnings = append(placement.warnings, CommandWarning{
			Code: WarningSourceInventoryDependency,
			Message: fmt.Sprintf("Endstate does not install %d %s of the source computer by name: libraries, fonts or debug files that other programs bring. Add a font yourself if you miss one: %s",
				n, plural(n, "package", "packages"), strings.Join(resolved.Dependencies, ", ")),
		})
	}
	if n := len(resolved.UnmappedInventory); n > 0 {
		placement.warnings = append(placement.warnings, CommandWarning{
			Code: WarningSourceInventoryUnmapped,
			Message: fmt.Sprintf("%d %s behind, because Endstate knows none for %s on %s: %s", n,
				plural(n, "package of the source computer stays", "packages of the source computer stay"), plural(n, "it", "them"), systemNames[goos], strings.Join(resolved.UnmappedInventory, ", ")),
		})
	}
	return placement, nil
}

// emit opens the command's first phase and reports each skipped app, and has
// each lossy app's later item events carry its module's note.
func (p *hostPlacement) emit(emitter *events.Emitter, phase string) {
	if p == nil {
		return
	}
	emitter.EmitPhase(phase)
	// Verify computes its final counts after placement and preference checks.
	if phase != "verify" {
		emitter.AddPhaseSkips(phase, len(p.skipped))
		emitter.AddPhasePresent(phase, len(p.here))
	}
	for _, app := range p.here {
		status, reason, message := driver.StatusPresent, driver.ReasonAlreadyInstalled, messageHere
		if phase == "verify" {
			item := app.verifyItem()
			reason = item.Reason
			switch item.Status {
			case "fail":
				status, message = driver.StatusFailed, item.Message
			case driver.StatusSkipped:
				status, message = driver.StatusSkipped, item.Message
			}
		}
		emitter.EmitItem(app.id, catalogDriverName, status, reason, message, app.name)
	}
	for _, r := range p.skipped {
		if phase == "verify" && missingNative(r) {
			emitter.EmitItem(r.AppID, modules.NativeDriver, "failed", "missing", "The native package is not installed.", r.Name)
		} else {
			emitter.EmitItem(r.AppID, catalogDriverName, driver.StatusSkipped, r.Reason, p.skipMessage(r), r.Name)
		}
	}
	notes := map[string]string{}
	for _, r := range p.mapped {
		if r.Class == modules.ClassLossy && r.Note != "" {
			// Lane item events are keyed by the host ref. Resolution always
			// gives a mapped app one, so brewEventID's app-ID fallback never
			// applies to it and its filtered and missing events carry the note.
			notes[r.Ref] = "lossy on " + p.goos + ": " + r.Note
		}
	}
	if len(notes) > 0 {
		emitter.SetItemNotes(notes)
	}
}

func missingNative(s modules.AppResolution) bool {
	return s.Native != nil && (s.Native.Status == "available" || s.Native.Status == "missing" || s.Native.Status == "ambiguous" || s.Native.NotInstalled)
}

func (p *hostPlacement) skipMessage(r modules.AppResolution) string {
	var message string
	switch r.Reason {
	case "native_metadata_missing":
		message = "No matching native package for this distribution and architecture"
	case "native_preview_required":
		message = "Use native --ref " + r.Ref + " --dry-run to check the separate administrator transaction"
	case "native_approval_unavailable":
		message = "Cannot commit the exact package preview; nothing changed. Preview again with native --ref " + r.Ref + " --dry-run"
	case "native_missing":
		message = "No matching package in the configured repositories"
	case "native_ambiguous":
		message = "Several repository packages match this target"
	case "native_unknown":
		message = "Endstate could not find out whether the package exists"
		if r.Native != nil && r.Native.ListsLoading {
			message = "Endstate could not find out whether the package exists. Trying again in a few minutes can help, because the package lists may still be loading"
		}
	case modules.ReasonExcluded:
		message = "Excluded by the destination profile"
	case modules.ReasonConflictingChoices:
		message = "The destination profile gives different choices for this app's package identities"
	case modules.ReasonUnknownChoice:
		message = "The selected alternative is unavailable for this source"
	case modules.ReasonNeedsUnfree:
		message = "This package needs separate nonfree software consent"
	case modules.ReasonNeedsConsent:
		message = "This mapping needs approval in the destination profile"
	case modules.ReasonNoPackageIdentity:
		if r.Note != "" {
			return r.Note
		}
		message = "No package identity to map onto " + p.goos
	case modules.ReasonConflictingInstallClaim:
		message = "Catalogue modules disagree on the " + p.goos + " install"
	case modules.ReasonAmbiguousInstall:
		message = "The catalogue lists several " + p.goos + " packages and names none to install"
	case modules.ReasonDuplicatePackage:
		message = "Shares one package with another app"
	default:
		message = "No " + p.goos + " install in the catalogue"
	}
	if r.ModuleID != "" {
		message += " (module " + r.ModuleID + ")"
	}
	if r.Note != "" {
		message += ": " + r.Note
	}
	return message
}

// decorate adds the placement to a command result: the mapping on each mapped
// app, a skipped item for each unplaced app, and the warnings.
func (p *hostPlacement) decorate(result interface{}) {
	if p == nil {
		return
	}
	mapping := func(id string) *PlatformMapping {
		if r, ok := p.mapped[id]; ok {
			return r.Mapping()
		}
		return nil
	}
	appendCommandWarnings(result, p.warnings)
	switch r := result.(type) {
	case *ApplyResult:
		for i := range r.Actions {
			r.Actions[i].Mapping = mapping(r.Actions[i].ID)
		}
		for _, app := range p.here {
			var ref *string
			if app.ref != "" {
				ref = &app.ref
			}
			r.Actions = append(r.Actions, ApplyAction{ID: app.id, Driver: app.driver, Ref: ref, Name: app.name, Listed: app.entry,
				Status: driver.StatusPresent, Reason: driver.ReasonAlreadyInstalled, Message: messageHere, Version: app.version})
		}
		for _, s := range p.skipped {
			r.Actions = append(r.Actions, ApplyAction{
				ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, Name: s.Name,
				Status: driver.StatusSkipped, Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
		// This summary counts an app that is here already as skipped, whatever finds it.
		r.Summary.Total += len(p.skipped) + len(p.here)
		r.Summary.Skipped += len(p.skipped) + len(p.here)
	case *VerifyResult:
		for i := range r.Results {
			r.Results[i].Mapping = mapping(r.Results[i].ID)
		}
		for _, app := range p.here {
			r.Results = append(r.Results, app.verifyItem())
		}
		for _, s := range p.skipped {
			if missingNative(s) {
				r.Results = append(r.Results, VerifyItem{Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: modules.NativeDriver, Name: s.Name, Ref: s.Native.Package, Status: "fail", Reason: "missing", Message: "The native package is not installed."})
				continue
			}
			r.Results = append(r.Results, VerifyItem{
				Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, Name: s.Name,
				Status: driver.StatusSkipped, Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
	case *PlanResult:
		r.Unmapped, r.Dependencies = p.unmapped, p.dependencies
		for i := range r.Actions {
			r.Actions[i].Mapping = mapping(r.Actions[i].ID)
		}
		for _, app := range p.here {
			r.Actions = append(r.Actions, planner.PlanAction{Type: "app", ID: app.id, Driver: app.driver, Ref: app.ref, DisplayName: app.name,
				Version: app.version, Copy: manifest.InstalledCopy{Version: app.version}, CurrentStatus: driver.StatusPresent, PlannedAction: "none", Message: messageHere})
		}
		for _, s := range p.skipped {
			r.Actions = append(r.Actions, planner.PlanAction{
				Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, DisplayName: s.Name,
				CurrentStatus: driver.StatusSkipped, PlannedAction: "skip", Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
		r.Plan.Total += len(p.skipped) + len(p.here)
		r.Plan.AlreadyPresent += len(p.here)
		r.Plan.Skipped += len(p.skipped)
	}
}

// needsHostConfigProjection reports whether the manifest's config entries
// must be projected for a non-Windows host.
func needsHostConfigProjection(mf *manifest.Manifest) bool {
	return needsConfigProjection(mf, placementGOOS())
}

func needsConfigProjection(mf *manifest.Manifest, goos string) bool {
	return mf.DroppedConfig || goos != "" && goos != modules.PlatformWindows && len(mf.Restore)+len(mf.Verify) > 0
}

// projectHostConfig rewrites the manifest's config entries for the host OS
// and returns a warning for what it could not carry.
func projectHostConfig(mf *manifest.Manifest, catalog map[string]*modules.Module) []CommandWarning {
	return projectConfig(mf, catalog, placementGOOS())
}

// notCarriedOn returns the warnings of projectConfig for a file that says no system, or that
// has something of Windows beside its own, and leaves mf as it is.
func notCarriedOn(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []CommandWarning {
	ofWindows := slices.ContainsFunc(mf.Restore, func(entry manifest.RestoreEntry) bool { return originOf(entry, "") == modules.PlatformWindows }) ||
		slices.ContainsFunc(mf.Verify, func(check manifest.VerifyEntry) bool { return modules.WindowsOnlyVerify(check.Type, check.Path) })
	if mf.DroppedConfig || mf.CaptureOS != "" && !ofWindows || !needsConfigProjection(mf, goos) {
		return nil
	}
	host := *mf
	return projectConfig(&host, catalog, goos)
}

func projectConfig(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []CommandWarning {
	if mf.DroppedConfig {
		return droppedConfigWarnings(mf, catalog, goos)
	}
	report := bundle.ProjectConfigForHost(mf, catalog, goos)
	acts := restoreEntryCounts(mf.Restore, catalog)
	for _, entry := range report.Unnamed {
		id := resolveRestoreEntryModule(entry, catalog)
		if id != "" && acts[id] == 0 {
			report.DroppedEntries-- // the module says it
			if !slices.Contains(report.NotCarried, id) {
				report.NotCarried = append(report.NotCarried, id)
			}
		}
		reason := manifest.StaysNoPlace
		if id == "" {
			reason = manifest.StaysForAnother
		}
		mf.Staying = append(mf.Staying, manifest.Staying{ModuleID: id, Path: entryInSave(entry), Reason: reason})
	}
	leaveOutWhatComes(mf)
	sayWhatStays(mf.Staying, catalog, goos)
	mf.DroppedModules, mf.UnknownRestores = report.NotCarried, report.Unknown
	var warnings []CommandWarning
	if len(report.NotCarried) > 0 {
		warnings = append(warnings, notCarriedWarning(report.NotCarried, catalog, goos))
	}
	if report.DroppedEntries > 0 {
		warnings = append(warnings, CommandWarning{
			Code:    WarningConfigNotCarried,
			Message: fmt.Sprintf("Entries of the setup that are only for Windows and do not come to %s: %d.", systemName(goos), report.DroppedEntries),
		})
	}
	return warnings
}

// droppedConfigWarnings names what does not come of mf, a save from another system: the modules
// without a file and without a preference here, and the checks without a module.
func droppedConfigWarnings(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) (warnings []CommandWarning) {
	var gone []string
	for _, id := range mf.DroppedModules {
		if !slices.ContainsFunc(mf.Settings, func(s manifest.PortableSetting) bool { return s.ModuleID == id }) {
			gone = append(gone, id)
		}
	}
	if len(gone) > 0 {
		warnings = append(warnings, notCarriedWarning(gone, catalog, goos))
	}
	if mf.DroppedChecks {
		warnings = append(warnings, CommandWarning{Code: WarningConfigNotCarried, Message: "The setup's own checks and Home Manager configuration are for the old computer and do not come to this system."})
	}
	return warnings
}

func notCarriedWarning(ids []string, catalog map[string]*modules.Module, goos string) CommandWarning {
	return CommandWarning{
		Code:    WarningConfigNotCarried,
		Message: fmt.Sprintf("Endstate cannot bring the settings files of %s to %s, so they stay in the save.", appNames(ids, catalog), systemName(goos)),
	}
}

// Placement needs source identities on every platform. Only the projected
// host catalog may authorize executable config modules.
var loadPlacementCatalogFn = modules.GetCatalog

func hostCatalog(loaded map[string]*modules.Module, repoRoot string) map[string]*modules.Module {
	if loaded != nil || repoRoot == "" {
		return loaded
	}
	if catalog, err := loadPlacementCatalogFn(repoRoot); err == nil {
		return catalog
	}
	return nil
}

// Cross-system transfers use the source package identity and local catalogue.
// Rebuilding an allowlist keeps future machine-local fields out of this path.
func projectTransfer(m *manifest.Manifest, host string) {
	if host == "" || m.CaptureOS == "" || host == m.CaptureOS {
		return
	}
	out := manifest.Manifest{Version: m.Version, Name: m.Name, CaptureOS: m.CaptureOS, Captured: m.Captured, Settings: m.Settings, SourceInventory: m.SourceInventory, SourceInventorySections: m.SourceInventorySections, AdditiveOnly: true, Additions: m.Additions}
	out.DroppedConfig = m.HomeManager != nil || len(m.Restore)+len(m.Verify)+len(m.ConfigModules)+len(m.ConfigCaptures)+len(m.LegacyConfigLanes) > 0
	out.DroppedModules, out.DroppedHome, out.Hash = modulesWithFiles(m), m.HomeManager, m.Hash
	out.Elsewhere = &manifest.SavedElsewhere{Restore: m.Restore, ConfigCaptures: m.ConfigCaptures, LegacyConfigLanes: m.LegacyConfigLanes, Verify: m.Verify, HomeManager: m.HomeManager != nil, Version: m.Version}
	// No run acts on an app that waits. It names it, also here.
	out.WaitingApps = m.WaitingApps
	// Capture gaps still describe the source setup after its install and settings are projected.
	out.UnreadApps, out.UnreadSettings, out.UnreadSources, out.MissingSettings = m.UnreadApps, m.UnreadSettings, m.UnreadSources, m.MissingSettings
	if len(m.UnreadApps)+len(m.UnreadSources) > 0 {
		out.Elsewhere.Apps, out.Elsewhere.LeftOut = m.Apps, m.LeftOut
	}
	for _, a := range m.Apps {
		projected := manifest.App{ID: a.ID, DisplayName: a.DisplayName, Driver: a.Driver, Refs: map[string]string{m.CaptureOS: a.Refs[m.CaptureOS]}}
		if m.CaptureOS == modules.PlatformWindows && a.Manual == nil {
			projected.Fingerprint = a.Fingerprint // it finds the package of an app installed by hand
		}
		out.Apps = append(out.Apps, projected)
	}
	out.LeftOut = m.LeftOut // such an app gets no package
	*m = out
}
