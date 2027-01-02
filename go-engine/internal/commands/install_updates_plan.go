// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// keptSavesFn gives the engine's own copies of the saves of this computer.
var keptSavesFn = func() *saves.Store { return saves.New(filepath.Join(config.UserDir(), "saves")) }

var hasAdministratorRightsFn = driver.HasAdministratorRights

// readSeenUpdates reads the updates that the person saw, and leaves only those that only names.
func readSeenUpdates(path, only string) ([]AvailableUpdate, *envelope.Error) {
	if path == "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The command needs --from with a file of updates.").
			WithRemediation("Run 'endstate updates --json' and give the file with its answer to --from.")
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, envelope.NewError(envelope.ErrPlanNotFound, "The file with the updates does not exist.").
			WithDetail(map[string]string{"path": path})
	}
	unusable := func(why string) *envelope.Error {
		return envelope.NewError(envelope.ErrPlanParseError, "The file with the updates cannot be used: "+why+".").
			WithDetail(map[string]string{"path": path}).
			WithRemediation("Run 'endstate updates --json' again and use its answer.")
	}
	if err != nil {
		return nil, unusable("it cannot be read")
	}
	var file struct {
		Updates []AvailableUpdate `json:"updates"`
		Data    struct {
			Updates []AvailableUpdate `json:"updates"`
		} `json:"data"`
	}
	if json.Unmarshal(plainText(raw), &file) != nil {
		return nil, unusable("it is not the JSON of updates")
	}
	rows := append(file.Updates, file.Data.Updates...)
	if len(rows) == 0 {
		return nil, unusable("it names no update")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		app := place{row.Source, row.Ref}
		switch {
		case row.Source == "" || !couldBeRef(row.Source, row.Ref):
			return nil, unusable("one of its apps has no usable name")
		case !couldBeVersion(row.Source, row.Available):
			return nil, unusable("one of its versions is none that a package manager writes")
		case seen[app.key()]:
			return nil, unusable("it names one app twice")
		}
		seen[app.key()] = true
	}
	return onlyThese(rows, only)
}

func onlyThese(rows []AvailableUpdate, only string) ([]AvailableUpdate, *envelope.Error) {
	if only == "" {
		return rows, nil
	}
	wanted := map[string]bool{}
	for _, name := range strings.Split(only, ",") {
		source, ref, _ := strings.Cut(strings.TrimSpace(name), ":")
		app := place{source, ref}
		if !slices.ContainsFunc(rows, func(row AvailableUpdate) bool { return place{row.Source, row.Ref}.key() == app.key() }) {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--only names an app that the file does not have.").
				WithDetail(map[string]string{"app": strings.TrimSpace(name)}).
				WithRemediation("Write each app as source:ref, for example winget:Example.Notes, with commas between them.")
		}
		wanted[app.key()] = true
	}
	return slices.DeleteFunc(rows, func(row AvailableUpdate) bool { return !wanted[place{row.Source, row.Ref}.key()] }), nil
}

// plainText also reads the two forms with a mark at the start that Windows PowerShell gives to a file.
func plainText(raw []byte) []byte {
	if body, marked := bytes.CutPrefix(raw, []byte("\xff\xfe")); marked && len(body)%2 == 0 {
		units := make([]uint16, len(body)/2)
		_, _ = binary.Decode(body, binary.LittleEndian, units)
		return []byte(string(utf16.Decode(units)))
	}
	return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
}

// A reference and an offered version become arguments of a package manager, so neither may look like
// an option or end its argument.
func couldBeRef(source, ref string) bool {
	return ref != "" && couldBeArgument(source, ref) && !strings.ContainsFunc(ref, unicode.IsSpace) &&
		(source != "chocolatey" || chocolatey.OnePackage(ref))
}

func couldBeVersion(source, version string) bool {
	// Only the manifests of Winget allow a space.
	return couldBeArgument(source, version) && (source == "winget" && version == strings.TrimSpace(version) || !strings.ContainsFunc(version, unicode.IsSpace))
}

func couldBeArgument(source, text string) bool {
	option := strings.HasPrefix(text, "-") || source == "chocolatey" && strings.HasPrefix(text, "/")
	return utf8.ValidString(text) && !option && !strings.ContainsFunc(text, func(r rune) bool {
		return r == '"' || r == '\'' || r == '`' || unicode.IsControl(r)
	})
}

// updateFacts is what this computer knows about its apps without asking a source of packages.
type updateFacts struct {
	goos          string
	administrator bool
	hasSave       bool
	saved         map[string]capturedApp // the apps of the newest save, by where a setup gets them
	listed        []arp.Entry
	states        map[string]map[string]driver.AppState // by source
	failures      map[string]error                      // of a source whose list could not be read
	catalog       map[string]*modules.Module
	processes     configrestore.ProcessObserver
	restarts      map[string]bool // the apps that certainly wait for a restart
	closable      bool            // a program of the Windows services does not count, because nobody can close it
}

func readUpdateFacts(ctx context.Context, rows []AvailableUpdate) (updateFacts, *envelope.Error) {
	facts := updateFacts{
		goos: hostOSFn(), administrator: hasAdministratorRightsFn(), saved: map[string]capturedApp{},
		states: map[string]map[string]driver.AppState{}, failures: map[string]error{}, restarts: map[string]bool{},
	}
	due, _ := dueRestarts() // a record that nobody can read or check blocks no app
	for _, app := range due {
		if app.Reason == "" {
			facts.restarts[place{app.Source, app.Ref}.key()] = true
		}
	}
	if err := facts.readSave(); err != nil {
		return facts, err
	}
	if facts.goos == "windows" {
		facts.listed = readARPInventoryFn()
		// Without the catalogue, the uninstall list still names the program of many apps.
		facts.catalog, _ = loadModuleCatalogFn(resolveRepoRootFn())
	}
	facts.look(ctx, rows)
	return facts, nil
}

// look reads what can change while a run goes on.
func (f *updateFacts) look(ctx context.Context, rows []AvailableUpdate) {
	names, err := settingProcesses.RunningProcessBasenames(ctx)
	f.processes = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return names, err })
	for _, source := range platformBackendsFor(f.goos).DriverNames() {
		if !slices.ContainsFunc(rows, func(row AvailableUpdate) bool { return row.Source == source }) {
			continue
		}
		delete(f.failures, source)
		manager, err := updateDriverFn(f.goos, source)
		if err != nil {
			f.failures[source] = err
			continue
		}
		if reader, ok := manager.(driver.StateReader); ok {
			f.states[source], f.failures[source] = reader.States(ctx)
		}
	}
}

func (f *updateFacts) readSave() *envelope.Error {
	store := keptSavesFn()
	list, err := store.Read()
	if errors.Is(err, saves.ErrNewer) || list.ReadOnly() {
		return envelope.NewError(envelope.ErrSchemaIncompatible, "A newer version of Endstate wrote the list of saves.").
			WithRemediation("Update Endstate, then try again.")
	}
	current, there := list.CurrentSave()
	if err == nil && !there {
		return nil
	}
	var save *manifest.Manifest
	if err == nil && current.File == nil {
		err = saves.ErrDamaged
	}
	if err == nil {
		save, err = manifest.LoadManifestOrBundle(store.Path(*current.File))
	}
	if err != nil {
		return envelope.NewError(envelope.ErrManifestParseError, "The list of saves is damaged, so Endstate does not know which apps you keep on their version.").
			WithRemediation("Save this computer again. Endstate puts the damaged list aside and deletes nothing.")
	}
	f.hasSave = true
	for _, app := range save.Apps {
		saved := savedAppOf(app).capturedApp
		if from := installPlaceOn(f.goos, saved); from.ref != "" {
			f.saved[from.key()] = saved
		}
	}
	return nil
}

// decide says what a run does with one app now. A run asks again directly before the app.
func (f *updateFacts) decide(update AvailableUpdate) UpdatedApp {
	app := UpdatedApp{Source: update.Source, Ref: update.Ref, Name: update.Name, Version: update.Version, Available: update.Available,
		Newest: update.Source == "flatpak", Permission: permissionNotNeeded, Status: updateToDo}
	skip := func(reason string) UpdatedApp {
		app.Status, app.Reason = driver.StatusSkipped, reason
		return app
	}
	if !slices.Contains([]string{"winget", "chocolatey", "flatpak", "brew"}, app.Source) || !slices.Contains(platformBackendsFor(f.goos).DriverNames(), app.Source) {
		return skip(driver.ReasonNotSupported)
	}
	saved, state := f.saved[place{app.Source, app.Ref}.key()], f.states[app.Source][strings.ToLower(app.Ref)]
	waits := f.restarts[place{app.Source, app.Ref}.key()]
	entry := f.entry(update, saved)
	app.Name = cmp.Or(app.Name, state.Name, entry.DisplayName, saved.Name)
	app.Permission = f.permission(app.Source, state, entry)

	switch {
	case app.Source == "winget" && isEndstateItself(app.Ref):
		return skip("endstate_itself")
	case place{app.Source, app.Ref}.key() == appInstaller:
		return skip("package_manager_itself")
	case saved.Version != "" && app.Source != "flatpak": // Flatpak has no version to hold
		return skip("held_in_save")
	case update.Held:
		return skip(driver.ReasonHeldByManager)
	case update.newVersionUnknown():
		return skip(driver.ReasonNewVersionUnknown)
	}
	if err := f.failures[app.Source]; errors.Is(err, exec.ErrNotFound) || errors.Is(err, chocolatey.ErrChocolateyNotAvailable) {
		app.Status, app.Reason = driver.StatusFailed, driver.ReasonNotAvailable
		return app
	} else if err == nil && app.Source != "winget" {
		// Winget has no list of its own on this computer, so only a run compares its versions.
		if status, reason := compareInstalled(update, state.Versions); status == driver.StatusPresent || status != "" && !waits {
			app.Status, app.Reason = status, reason
			return app
		}
	}
	if waits { // a second update before the restart could mix two versions
		app.Status, app.Reason, app.CanRetry = driver.StatusFailed, driver.ReasonRebootRequired, true
		app.Message = waitsForRestart(app.title())
		return app
	}
	if state.ByHand {
		app.Status, app.Reason = driver.StatusFailed, driver.ReasonUpdateByHand
		app.Message = "Endstate cannot update " + app.title() + " safely, so it started nothing. Update it in the app itself or with Homebrew."
		return app
	}
	if state.NoPermission { // closing the app would not help
		app.Status, app.Reason = driver.StatusFailed, driver.ReasonNeedsAdministrator
		app.Message = "The update of " + app.title() + " needs the password of an administrator, and Endstate could not ask for it." + app.stays()
		return app
	}
	// Some installers close an open app, and so does Homebrew.
	closes := f.goos == "windows" || app.Source == "brew"
	if app.Open = f.open(app.Source, app.Ref, state, entry); closes && app.Open != nil && *app.Open {
		app.CanRetry = true
		app.Message = isOpen(app.title())
		return skip(driver.ReasonAppOpen)
	}
	if closes && app.Open == nil {
		app.Message = "Endstate cannot tell whether " + app.title() + " is open. Save your work and close it first."
	}
	return app
}

// compareInstalled answers "" when the app has the version that the person saw.
func compareInstalled(update AvailableUpdate, installed []string) (status, reason string) {
	others := func(version string) bool {
		return slices.ContainsFunc(installed, func(other string) bool { return !sameVersion(update.Source, version, other) })
	}
	switch {
	case len(installed) == 0:
		return driver.StatusSkipped, driver.ReasonNotInstalled
	case slices.Contains(installed, "") || !others(update.Version):
		return "", ""
	case update.Available != "" && !others(update.Available):
		return driver.StatusPresent, driver.ReasonAlreadyCurrent
	case update.Source == "flatpak":
		return "", "" // it takes the newest version, whatever the person saw
	}
	return driver.StatusSkipped, "version_changed"
}

// entry finds the app in the uninstall list of Windows, for its rights and its program alone. An
// installer can write another version or key there, so a missing entry does not mean that the app is gone.
func (f *updateFacts) entry(update AvailableUpdate, saved capturedApp) arp.Entry {
	identity := captureFingerprintIdentity(saved.Fingerprint)
	for _, entry := range f.listed {
		if update.Listed != nil && strings.EqualFold(entry.LocalIdentifier, update.Listed.ID) {
			return entry
		}
	}
	for _, entry := range f.listed {
		if identity != "" && identity == captureFingerprintIdentity(&manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher}) {
			return entry
		}
	}
	return arp.Entry{}
}

const (
	permissionNeeded    = "needed"
	permissionNotNeeded = "not_needed"
	permissionUnknown   = "unknown"
)

func (f *updateFacts) permission(source string, state driver.AppState, entry arp.Entry) string {
	scope, _, _ := strings.Cut(strings.TrimPrefix(strings.ToUpper(entry.LocalIdentifier), `ARP\`), `\`)
	switch {
	case f.administrator || source == "flatpak":
		return permissionNotNeeded
	case source == "brew" && (state.MayNeedPermission || f.failures[source] != nil):
		return permissionUnknown
	case source == "brew" && !state.NeedsPermission:
		return permissionNotNeeded
	case source == "chocolatey" || source == "brew" || scope == "MACHINE":
		return permissionNeeded
	case scope == "USER":
		return permissionNotNeeded
	}
	return permissionUnknown
}

// open is nil when nobody knows the program of the app.
func (f *updateFacts) open(source, ref string, state driver.AppState, entry arp.Entry) *bool {
	if state.OpenKnown {
		return &state.Open
	}
	if f.goos != "windows" {
		return nil
	}
	programs, folder := f.programs(source, ref), ""
	fromIcon := false
	if len(programs) == 0 {
		var program string
		if folder, program = programOf(entry.DisplayIcon); program != "" {
			programs, fromIcon = []string{program}, true
		}
	}
	err := configrestore.PreflightAppClosure(context.Background(), true, programs, f.processes)
	var failure *configrestore.Error
	if open := errors.As(err, &failure) && failure.Code == configrestore.CodeAppRunning; open || err == nil {
		if !open && fromIcon && runsBelow(folder, f.closable) {
			return nil // the icon can be of a program that only starts the app
		}
		return &open
	}
	return nil
}

// runsBelow says whether a program in the folder or below it runs, also when nobody can compare the folder: it
// is missing, or it has a variable or a short name. A program without a readable path does not count, because
// each Windows has some. With closable, a program of the Windows services does not count either.
func runsBelow(folder string, closable bool) bool {
	if folder == "" || strings.ContainsAny(folder, "%~") {
		return true
	}
	list, err := processListFn()
	return err != nil || slices.ContainsFunc(list, func(p proclist.Process) bool {
		if closable && p.Service {
			return false
		}
		path := processPathFn(p.ID)
		return len(path) > len(folder) && strings.EqualFold(path[:len(folder)], folder)
	})
}

// programs gives the programs of an app as its module names them.
func (f *updateFacts) programs(source, ref string) []string {
	identity := modules.PackageIdentity("windows", source, ref)
	for _, id := range slices.Sorted(maps.Keys(f.catalog)) {
		m := f.catalog[id]
		if slices.ContainsFunc(m.SourceIdentities(), func(known string) bool { return strings.EqualFold(known, identity) }) {
			return m.ProcessNames("windows")
		}
	}
	return nil
}

// nosemgrep: ep-word-search-go -- names of program files, not free text
var installerProgram = regexp.MustCompile(`(?i)^(unins|uninst|setup|install|update|msiexec|rundll32|explorer|cmd|powershell)`)

// programOf gives the program that an uninstall entry shows its icon from, and its folder, unless it is an installer:
// that one never runs, and would say that the app is closed.
func programOf(displayIcon string) (folder, program string) {
	file := strings.ReplaceAll(strings.TrimSpace(strings.ReplaceAll(displayIcon, `"`, "")), "/", `\`)
	if comma := strings.LastIndexByte(file, ','); comma >= 0 {
		if _, err := strconv.Atoi(strings.TrimSpace(file[comma+1:])); err == nil {
			file = strings.TrimSpace(file[:comma])
		}
	}
	place, name := file[:strings.LastIndexAny(file, `\/`)+1], file[strings.LastIndexAny(file, `\/`)+1:]
	folder = strings.ToLower(place)
	if !strings.HasSuffix(strings.ToLower(name), ".exe") || installerProgram.MatchString(name) || modules.ValidateProcessPattern(name) != nil ||
		strings.Contains(folder, `\package cache\`) || strings.Contains(folder, `\installer\`) || strings.ContainsAny(name, "*?[]") {
		return "", ""
	}
	return place, name
}

// planUpdates decides each app, puts them in the order of a run and counts the windows that can open.
func (f *updateFacts) planUpdates(rows []AvailableUpdate) ([]UpdatedApp, []PermissionAsk) {
	apps := make([]UpdatedApp, 0, len(rows))
	for _, row := range rows {
		apps = append(apps, f.decide(row))
	}
	order := func(app UpdatedApp) int {
		if app.Source == "chocolatey" && strings.EqualFold(app.Ref, "chocolatey") {
			return 3 // the program that updates the others
		}
		return slices.Index([]string{permissionNeeded, permissionUnknown, permissionNotNeeded}, app.Permission)
	}
	slices.SortStableFunc(apps, func(a, b UpdatedApp) int { return cmp.Compare(order(a), order(b)) })
	asks := []PermissionAsk{}
	for i := range apps {
		if app := &apps[i]; app.Status == updateToDo && app.Permission != permissionNotNeeded {
			app.Ask = len(asks) + 1
			asks = append(asks, permissionAsk(app.Ask, *app))
		}
	}
	return apps, asks
}

// permissionAsk is certain for Chocolatey, whose window Endstate opens itself. An installer of Winget
// can fail instead of asking.
func permissionAsk(number int, app UpdatedApp) PermissionAsk {
	return PermissionAsk{Number: number, Certain: app.Source == "chocolatey", Apps: []AppName{{app.Source, app.Ref}}}
}
