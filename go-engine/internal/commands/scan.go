// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// ScanResult is the data of `scan`: the apps of this computer now.
type ScanResult struct {
	Apps    []ScanApp    `json:"apps"`
	Changes *ScanChanges `json:"changes,omitempty"` // only with a save
	Sources []ScanSource `json:"sources"`
	// SystemPackages is absent when the packages of the distribution cannot be counted.
	SystemPackages *int `json:"systemPackages,omitempty"`
	// RestartDue is absent when Endstate cannot read its own record, and empty when no restart is due.
	RestartDue []DueRestart `json:"restartDue,omitzero"`
	// Interrupted is an update that was cut off.
	Interrupted *InterruptedUpdate `json:"interrupted,omitempty"`
	// Warnings say why uninstall entries could not be assigned. Sources does not say it, because each one
	// answered.
	Warnings []CommandWarning `json:"warnings,omitempty"`
}

// ScanSource says whether a source answered.
type ScanSource struct {
	Source string `json:"source"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"` // only for the status failed
}

// ScanFlags holds the parsed flags of the scan command.
type ScanFlags struct {
	// Manifest is the save to compare with. Without it, the answer names no change.
	Manifest string
	// Events controls streaming event output. The command sends events when it waits, and for the programs
	// that the uninstall list of Windows names.
	Events string
	// Icons adds the icons.
	Icons bool
}

// RunScan reads the installed apps as capture does, and writes nothing. A source that
// fails is named, and the command still succeeds.
func RunScan(flags ScanFlags) (interface{}, *envelope.Error) {
	save := &manifest.Manifest{}
	if flags.Manifest != "" {
		var loadErr *envelope.Error
		if save, loadErr = loadManifestFor(flags.Manifest, ""); loadErr != nil {
			return nil, loadErr
		}
	}
	capture := CaptureFlags{Events: flags.Events, Icons: flags.Icons, looking: true, savedFromStore: hasStoreApp(save)}
	emitter := events.NewEmitter(buildRunID("scan"), flags.Events == "jsonl")
	first := startFirstLook(capture, emitter, "scan")
	defer first.end()
	read := readInstalledApps
	until, release, busy := lookWithPackageManagers(emitter, "scan")
	if busy == nil {
		defer release()
		capture.until = until
	} else if captureGOOSFn() == "windows" {
		read = readAppsBesideInstaller // the person must see their computer, and what is in the way
	}
	reading, readErr := read(&capture, events.NewEmitter("", false))
	if busy == nil {
		release() // the rest of the answer needs no package manager
	}
	first.end()
	if readErr != nil {
		return nil, readErr
	}
	comparison := comparisonWith(save, reading, capture.sources)
	comparison.takeSavedEntries()
	var saved []capturedApp
	for _, app := range comparison.saved {
		saved = append(saved, app.capturedApp)
	}
	unowned := reading.warnUnowned(reading.unowned, saved, save, false)
	for _, warning := range slices.Concat(reading.warnings, unowned) {
		fmt.Fprintln(os.Stderr, "Warning: "+terminal.Line(warning.Message))
	}

	apps, changes := comparison.rows()
	if flags.Manifest != "" {
		sayWhatIsKept(apps, save, reading, capture.sources)
	}
	looks := newLookReader(flags.Icons)
	looks.goOnAfter(first)
	for i := range apps {
		apps[i].hideLogins()
	}
	var words *describer
	if flags.Icons {
		words = newDescriber(comparison.catalog)
	}
	for i := range apps {
		apps[i].Kind = kindOf(apps[i].Source, apps[i].Ref, apps[i].Name, nil)
		if apps[i].app != nil {
			apps[i].Kind = cmp.Or(apps[i].Kind, kindOfApp(*apps[i].app))
			look := looks.read(*apps[i].app)
			apps[i].Maker, apps[i].Icon = looks.takeMaker(look.Maker), iconAddress(look.Icon) // read counted the icon
			words.describe(&apps[i].About, buildModuleMatchApps([]capturedApp{*apps[i].app})[0], saysHere(*apps[i].app))
		} else {
			app := appOfRow(captureGOOSFn(), apps[i].Source, apps[i].Ref, apps[i].Name)
			app.Fingerprint = &manifest.InstallFingerprint{Key: apps[i].Ref} // the reference of an uninstall entry is its key
			words.describe(&apps[i].About, app, nil)
		}
	}
	result := ScanResult{Apps: apps, Changes: &changes, Sources: scanSources(reading, capture), SystemPackages: systemPackages(reading, capture.sources)}
	result.RestartDue, _ = dueRestarts()
	result.Interrupted = interruptedUpdate()
	for _, warning := range reading.warnings {
		if warning.Code == warningNoDetails {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	result.Warnings = slices.Concat(result.Warnings, reading.silent, unowned)
	for _, app := range reading.unread {
		if app.source == "other" {
			result.Warnings = append(result.Warnings, unreadAppWarning(app))
		}
	}
	if flags.Manifest == "" {
		result.Changes = nil
		for i := range apps {
			apps[i].Change, apps[i].Reason = "", ""
		}
	}
	return result, nil
}

// hasStoreApp says whether save names an app from the Store, also one that it left out or could not read.
func hasStoreApp(save *manifest.Manifest) bool {
	return slices.ContainsFunc(slices.Concat(save.LeftOut, save.UnreadApps), func(app manifest.LeftOutApp) bool {
		return app.Source == packagesource.MSStore
	}) || slices.ContainsFunc(save.Apps, func(app manifest.App) bool {
		return app.SeenSource == packagesource.MSStore || packagesource.IsStoreID(app.Refs["windows"])
	})
}

// sayWhatIsKept says of each changed app whether the newest kept save already has it as it is now. For
// that, the same reading is compared with that save.
func sayWhatIsKept(apps []ScanApp, save *manifest.Manifest, reading *installedReading, sources captureSources) {
	store := keptSavesFn()
	list, err := store.Read()
	current, there := list.CurrentSave()
	if err != nil || !there {
		return
	}
	newest, err := readKept(store, current)
	if err != nil {
		return
	}
	comparison := comparisonWith(newest.save, reading, sources)
	comparison.takeSavedEntries()
	rows, _ := comparison.rows()
	installed := map[[3]string]string{} // what the newest save says of each version here
	for _, row := range rows {
		if row.app != nil {
			installed[row.nameHere()] = row.Change
		}
	}
	for i := range apps {
		app := &apps[i]
		switch app.Change {
		case "new", "moved":
			if change, there := installed[app.nameHere()]; there && change != "not_checked" {
				app.InNewestSave = new(change == "same")
			}
		case "gone":
			was := slices.IndexFunc(save.Apps, func(was manifest.App) bool { return was.ID == app.Saved.ID })
			if was >= 0 {
				app.InNewestSave = isGoneFrom(newest.save, save, was)
			}
		}
	}
}

// nameHere names an installed app the same way whichever save it is compared with. The ID of an app of a Mac can
// come from the save.
func (row ScanApp) nameHere() [3]string {
	return [3]string{row.Source, cmp.Or(row.app.macApp.saved, row.Ref), row.Version}
}

// isGoneFrom says whether newest has no longer the app that save has at was. The answer is nil when newest
// has an app that could be the same one with another key.
func isGoneFrom(newest, save *manifest.Manifest, was int) *bool {
	before, now := keptContent(save).Apps, keptContent(newest).Apps
	app := before[was]
	if slices.ContainsFunc(now, app.IsHere) {
		return new(false)
	}
	same := func(a, b string) bool { return a != "" && strings.EqualFold(a, b) }
	for i, other := range now {
		could := same(newest.Apps[i].ID, save.Apps[was].ID) || app.MayBeNamed(other) || same(other.Key, app.Key)
		if could && !slices.ContainsFunc(before, other.IsHere) {
			return nil
		}
	}
	return new(true)
}

// comparisonWith reads what a comparison needs beside the installed apps. A catalogue
// that cannot be read costs only what it knows.
func comparisonWith(save *manifest.Manifest, reading *installedReading, sources captureSources, excluded ...string) saveComparison {
	reading = reading.besideSave(save, sources, excluded)
	root := resolveRepoRootFn()
	moduleCatalog, _ := loadModuleCatalogFn(root)
	packages, err := packagecatalog.Load(filepath.Join(root, "catalog", "packages"))
	computer, _ := readComputerID()

	c := saveComparison{catalog: moduleCatalog, save: save, computer: computer, sources: sources, listed: reading.listed, unread: slices.Concat(reading.unread, reading.closed, reading.unsaved, sourcePlaces(reading.unowned)), modules: manualModules(moduleCatalog), settings: map[string]bool{}, noCatalog: err != nil,
		excluded: excluded, owners: reading.owners, unowned: reading.unowned}
	for _, id := range modulesWithFiles(save) {
		c.settings[id] = true
	}
	for _, left := range save.LeftOut {
		c.leftOut = append(c.leftOut, leftOutAppOf(packages, left))
	}
	c.waiting = waitingOf(save)
	mac := reading.mac
	if mac.copies == nil {
		mac = newMacLook()
	}
	reading = reading.withTapsOf(save, c.waiting)
	c.found, c.apps = reading.withManualApps(c.modules), reading.apps
	for i, app := range save.Apps {
		saved := savedAppOf(app)
		saved.position = i
		saved.mapped = inCatalog(packages, saved.capturedApp)
		if saved.manualPath != "" {
			if _, exists, onShare, err := lookForManualApp(app, true, mac); err == nil && !onShare {
				saved.pathExists = &exists
			}
		}
		c.saved = append(c.saved, saved)
	}
	c.found = append(c.found, reading.dependenciesOf(c.saved)...)
	if captureGOOSFn() != "windows" { // there an app has its ID as its name
		for i := range c.found {
			c.found[i].Name = nameInCatalog(packages, c.found[i].capturedApp)
			c.found[i].mapped = inCatalog(packages, c.found[i].capturedApp)
			// Beside another copy an app has an ID of its own, such as Notes-flatpak.
			c.found[i].ids = catalogIDs(packages, leftOutEntry(c.found[i].capturedApp))
			if c.found[i].mapped != nil {
				c.found[i].ids = append(c.found[i].ids, strings.ToLower(c.found[i].mapped.ID))
			}
		}
		for i := range c.saved {
			c.saved[i].Name = nameInCatalog(packages, c.saved[i].capturedApp)
		}
	}
	return c
}

// withTapsOf gives each installed cask whose tap Homebrew does not name the reference that save has for its token.
// It is that one when the save has exactly one of the token: as an app, as one that is left out or as one that waits.
func (r *installedReading) withTapsOf(save *manifest.Manifest, waiting []waitingApp) *installedReading {
	if !slices.ContainsFunc(r.apps, func(app capturedApp) bool { return app.tapUnknown }) {
		return r
	}
	refs := map[string][]string{} // by token
	add := func(ref string) {
		if isCaskRef(ref) {
			token := strings.ToLower(lastPart(caskToken(ref)))
			refs[token] = append(refs[token], ref)
		}
	}
	for _, app := range save.Apps {
		add(app.Refs["darwin"])
	}
	for _, app := range waiting {
		add(app.entry.Refs["darwin"])
	}
	for _, left := range save.LeftOut {
		if left.Source == "brew" {
			add(left.Ref)
		}
	}
	known := *r
	known.apps = slices.Clone(r.apps)
	for i, app := range known.apps {
		if !app.tapUnknown {
			continue
		}
		var saved []string
		for _, ref := range append([]string{app.Refs["darwin"]}, app.formerRefs...) {
			saved = append(saved, refs[strings.ToLower(caskToken(ref))]...)
		}
		if len(saved) == 1 {
			known.apps[i].Refs = maps.Clone(app.Refs)
			known.apps[i].Refs["darwin"] = strings.TrimSpace(saved[0])
		}
	}
	return &known
}

// takeSavedEntries takes the entries that the save has as programs of their own. Nobody knows whether a
// package has them now, but the same key is still the same program.
func (c *saveComparison) takeSavedEntries() {
	own := map[string]bool{}
	for _, app := range c.saved {
		if app.SeenSource == "uninstall_list" {
			own[captureFingerprintIdentity(app.Fingerprint)] = true
		}
	}
	modules := map[string]foundApp{}
	for _, module := range c.modules {
		if entry := module.app(c.listed); entry >= 0 {
			modules[entryIdentity(c.listed[entry])] = c.ofModule(module.ID)
		}
	}
	for _, app := range c.unowned {
		if id := captureFingerprintIdentity(app.Fingerprint); own[id] {
			row := modules[id]
			row.capturedApp = app
			if module := row.module; module != "" { // its program is no app beside it
				c.found = slices.DeleteFunc(c.found, func(row foundApp) bool { return row.module == module && row.SeenSource == "other" })
			}
			c.found = append(c.found, row)
			c.unread = slices.DeleteFunc(c.unread, func(p place) bool { return p == place{"uninstall_list", app.Fingerprint.Key} })
		}
	}
}

// leftOutAppOf adds the IDs that a save would give the app: the one of the package catalogue, which
// is the same in every source, or else its name.
func leftOutAppOf(packages *packagecatalog.Catalog, left manifest.LeftOutApp) leftOutApp {
	app := leftOutApp{LeftOutApp: left}
	for _, also := range left.Also {
		app.also = append(app.also, leftOutAppOf(packages, also))
	}
	if left.Name != "" {
		app.ids = append(app.ids, strings.ToLower(left.Name))
	}
	if left.Source == "brew" && isCaskRef(left.Ref) { // its ID comes from the token, whatever its name is
		app.ids = append(app.ids, strings.ToLower(caskToken(left.Ref)))
	}
	app.ids = append(app.ids, catalogIDs(packages, left)...)
	return app
}

// catalogIDs gives the ID that the package catalogue has for the app of entry, in small letters. The
// name of a Nix package or of a program is the ID itself.
func catalogIDs(packages *packagecatalog.Catalog, entry manifest.LeftOutApp) []string {
	if slices.Contains([]string{"nix", "nix_user", "other"}, entry.Source) {
		return []string{strings.ToLower(entry.Ref)}
	}
	if app, known := packages.Resolve(cmp.Or(distro.Manager(entry.Source).AliasSource(), entry.Source), entry.Ref); known {
		return []string{strings.ToLower(app.ID)}
	}
	return nil
}

func inCatalog(packages *packagecatalog.Catalog, app capturedApp) *packagecatalog.Entry {
	if entry, known := packages.Entry(app.ID); known {
		return entry
	}
	entry, _ := packages.Resolve("flatpak", app.Refs["linux"])
	return entry
}

func nameInCatalog(packages *packagecatalog.Catalog, app capturedApp) string {
	if entry, known := packages.Entry(app.ID); known && entry.DisplayName != "" {
		return entry.DisplayName
	}
	return app.Name
}

// unknownDistribution stands in for the package manager of a Linux that Endstate does not know. Its
// packages are not looked for, and the answer must not read as if there were none.
const unknownDistribution = "distribution"

// scanSources lists the sources of this system in one order.
func scanSources(reading *installedReading, capture CaptureFlags) []ScanSource {
	list := []ScanSource{}
	for _, source := range []string{"winget", "msstore", "chocolatey", "uninstall_list", "flatpak", "snap", "dnf", "apt", "zypper", "pacman", unknownDistribution, "brew", "nix", "nix_user", "other"} {
		state, asked := capture.sources[source]
		row := ScanSource{Source: source, Status: string(state)}
		switch {
		case source == "uninstall_list" && captureGOOSFn() == "windows" && !asked:
			row.Status = "not_checked"
		case source == unknownDistribution && captureGOOSFn() == "linux" && !slices.ContainsFunc(list, func(row ScanSource) bool { return distro.IsManager(row.Source) }):
			row.Status = "not_checked"
		case !asked, distro.IsManager(source) && state == discovery.SourceNotAvailable:
			continue // no source of this system
		case state == discovery.SourceFailed:
			row.Reason = cmp.Or(capture.failures[source], "command_failed")
		}
		list = append(list, row)
	}
	return list
}

// systemPackages counts the packages that the person chose and that are no app of
// Endstate. It is nil when a package manager of the distribution did not answer.
func systemPackages(reading *installedReading, sources captureSources) *int {
	for source, state := range sources {
		if distro.IsManager(source) && state == discovery.SourceFailed {
			return nil
		}
	}
	if !reading.inventoryRead {
		return nil
	}
	count := 0
	for _, packages := range reading.inventory {
		count += len(packages)
	}
	return &count
}

// neededByEndstate says that Endstate works with this package manager, so nobody may
// remove it or install it again while Endstate runs.
func neededByEndstate(source, ref string) bool {
	return slices.Contains([]string{
		appInstaller,
		"winget\x00chocolatey.chocolatey", "chocolatey\x00chocolatey",
	}, place{source, ref}.key())
}
