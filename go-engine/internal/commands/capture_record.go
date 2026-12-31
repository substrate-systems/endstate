// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// captureSources says how each source that a capture asked for apps ended, by its
// word for seenSource. A source that was not asked is absent.
type captureSources map[string]discovery.SourceState

func (s captureSources) answered(source string, err error) {
	switch {
	case err == nil:
		s.note(source, discovery.SourceSucceeded)
	case notInstalled(err):
		s.note(source, discovery.SourceNotAvailable)
	default:
		s.note(source, discovery.SourceFailed)
	}
}

func (s captureSources) note(source string, state discovery.SourceState) {
	if s != nil { // a caller that writes no save needs none
		s[source] = state
	}
}

// read says that source gave its whole list, or is not on this computer and the save holds no app of it.
// Most computers with Windows have no app from the Store, and there the Store is not available.
func (s captureSources) read(source string, held map[string]bool) bool {
	return s[source] == discovery.SourceSucceeded || s[source] == discovery.SourceNotAvailable && !held[source]
}

// noNixOnMac says that source is a Nix that this Mac does not have. A save does not name it as read.
func (s captureSources) noNixOnMac(source string) bool {
	return source == "nix" && s[source] == discovery.SourceNotAvailable && captureGOOSFn() == "darwin"
}

// sourceOf is the source that saw an app. An older save has no seenSource.
func sourceOf(seenSource, driver string) string { return cmp.Or(seenSource, driver, "nix") }

// stillUnread gives the marks of an earlier save whose sources this capture did not read either. The save
// holds apps of the sources in held.
func (s captureSources) stillUnread(before []string, held map[string]bool) (left []string) {
	for _, source := range before {
		if !s.read(source, held) {
			left = append(left, source)
		}
	}
	return left
}

// sourceTimeout is the time that a command gives each source for its list. detailsTimeout is the time
// that a capture gives each source of Winget for the details of its packages.
var (
	sourceTimeout  = 2 * time.Minute
	detailsTimeout = 5 * time.Minute
)

// run is the time that this run has. A look ends when another command wants the package managers.
func (f CaptureFlags) run() context.Context { return cmp.Or(f.until, context.Background()) }

func (f CaptureFlags) sourceContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(f.run(), sourceTimeout)
}

// detailsContext gives the details of Winget less time when a person waits for the answer.
func (f CaptureFlags) detailsContext() (context.Context, context.CancelFunc) {
	if f.looking {
		return f.sourceContext()
	}
	return context.WithTimeout(f.run(), detailsTimeout)
}

func (f CaptureFlags) winget(ctx context.Context) snapshot.Reader {
	if f.looking {
		return snapshot.Looking(ctx)
	}
	return snapshot.Within(ctx)
}

// answered takes over how source ended.
func (f CaptureFlags) answered(source string, err error) {
	f.sources.answered(source, err)
	if f.sources[source] == discovery.SourceFailed {
		f.failures[source] = failureReason(err)
	}
}

// listed takes over how a source of Windows ended that named count packages. Each of them certainly
// has one: Chocolatey is a package of its own, and every Windows with the Store has apps from it.
// Winget also lists nothing while another command uses its data.
func (f CaptureFlags) listed(source string, count int, err error) {
	if err == nil && count == 0 {
		err = discovery.ErrEmptyList
	}
	f.answered(source, err)
}

// failureReason names a failure in one word.
func failureReason(err error) string {
	switch {
	case errors.Is(err, errInstallerRuns):
		return "installer_running"
	case errors.Is(err, context.Canceled):
		return "stopped" // by another command
	case errors.Is(err, context.DeadlineExceeded):
		return "timed_out"
	case errors.Is(err, discovery.ErrEmptyList):
		return "empty_list"
	case errors.Is(err, driver.ErrUpdatesUnreadable):
		return "unreadable"
	case errors.Is(err, driver.ErrUpdatesUnreachable):
		return "unreachable"
	case errors.Is(err, driver.ErrUpdatesNeedAdministrator):
		return "needs_administrator"
	case errors.Is(err, driver.ErrUpdatesNeedPersonalAnswer):
		return "needs_answer"
	}
	return "command_failed"
}

func notInstalled(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, snapshot.ErrNoSource) || errors.Is(err, chocolatey.ErrChocolateyNotAvailable) ||
		errors.Is(err, brew.ErrBrewNotAvailable) || errors.Is(err, flatpak.ErrFlatpakNotAvailable)
}

// discoverySourceWords are the words for the sources of Linux.
var discoverySourceWords = map[string]string{
	(discovery.RealizerInventoryAdapter{}).ID(): "nix",
	(discovery.NixUserProfileAdapter{}).ID():    "nix_user",
	(discovery.FlatpakAdapter{}).ID():           "flatpak",
	(discovery.SnapAdapter{}).ID():              "snap",
	(discovery.RPMAdapter{}).ID():               string(distro.DNF),
	(discovery.ZypperAdapter{}).ID():            string(distro.Zypper),
	(discovery.DebianAdapter{}).ID():            string(distro.APT),
	(discovery.ArchAdapter{}).ID():              string(distro.Pacman),
	(discovery.DesktopAdapter{}).ID():           "other",
	(discovery.CatalogExecutableAdapter{}).ID(): "other",
}

// discovered takes over how the sources of Linux ended. Two of them find a program
// that no package manager reports: one that failed counts for both, and one that
// answered counts for one that is not there.
func (f CaptureFlags) discovered(sources []discovery.SourceStatus) {
	for _, source := range sources {
		word := discoverySourceWords[source.ID]
		was := f.sources[word]
		if word == "" || was == discovery.SourceFailed || was != "" && source.State == discovery.SourceNotAvailable {
			continue
		}
		f.sources.note(word, source.State)
		if source.State == discovery.SourceFailed {
			f.failures[word] = "unreadable"
			if source.Diagnostic != nil && slices.Contains([]string{"command_failed", "timed_out", "empty_list"}, source.Diagnostic.Code) {
				f.failures[word] = source.Diagnostic.Code
			}
		}
	}
}

// leftOutEntry names app by the source that saw it, with the reference that savedName gives its row. A
// capture reads that reference on this computer; a row of a save has it from the system that wrote it.
func leftOutEntry(app capturedApp) manifest.LeftOutApp {
	entry := manifest.LeftOutApp{Source: app.SeenSource, Name: app.Name, Version: versionOfName(app.Name, app.versionInName())}
	if app.Fingerprint != nil {
		entry.Key, entry.Publisher = app.Fingerprint.Key, app.Fingerprint.Publisher
	} else if app.SeenSource == "other" && app.Manual != nil {
		entry.Key = app.Manual.VerifyPath // it tells two copies of one app apart, see nameMacApps
	}
	// The row gives the reference, as it does in every list. The entry has none when the row names the app
	// by nothing but its ID or by another source, and without a source it has the first package of the row.
	if names, label := savedName(app); !label && (names[0].source == app.SeenSource || app.SeenSource == "" && names[0].source != "uninstall_list") {
		entry.Ref = names[0].ref
	}
	own, title := captureFingerprintIdentity(app.Fingerprint), arp.Known{Name: app.Name, Version: app.versionInName()}.Title()
	for _, listed := range app.entries { // each one still finds the app when its package manager no longer names it
		if identity := entryIdentity(listed); identity != "" && !app.byName &&
			(identity != own || arp.Known{Name: listed.DisplayName, Version: listed.DisplayVersion}.Title() != title) { // its name finds the app under its next key
			entry.Also = append(entry.Also, manifest.LeftOutApp{Source: "uninstall_list", Ref: listed.Key, Key: listed.Key, Publisher: listed.Publisher,
				Name: listed.DisplayName, Version: versionOfName(listed.DisplayName, listed.DisplayVersion), By: manifest.BySource})
		}
	}
	return entry
}

// leftOutBy is the entry of app with the word for who gave its name: the person who took the app out, or
// a source that named it for an app that is left out.
func leftOutBy(app capturedApp, by string) manifest.LeftOutApp {
	entry := leftOutEntry(app)
	entry.By = by
	return entry
}

// joinLeftOut joins two readings of one app that the person left out. It is now, and it keeps every
// name that was has. A name that both have keeps the word of manifest.JoinedBy for who gave it.
func joinLeftOut(was, now manifest.LeftOutApp) manifest.LeftOutApp {
	return joinAllLeftOut([]manifest.LeftOutApp{was}, now)
}

// joinAllLeftOut is joinLeftOut for each of was, one after the other.
func joinAllLeftOut(was []manifest.LeftOutApp, now manifest.LeftOutApp) manifest.LeftOutApp {
	by := map[leftOutPlace]string{} // who gave each name
	for _, one := range append([]manifest.LeftOutApp{now}, was...) {
		for _, name := range one.Names() {
			said, there := by[placeOfLeftOut(name)]
			if there {
				name.By = manifest.JoinedBy(said, name.By)
			}
			by[placeOfLeftOut(name)] = name.By
		}
	}
	names := now.Also
	now.Also = nil
	for _, one := range was {
		if now.Source != one.Source || !strings.EqualFold(now.Ref, one.Ref) {
			continue
		}
		if now.Key == "" {
			now.Key, now.Publisher = one.Key, one.Publisher
		}
		if now.Name == "" {
			now.Name, now.Version = one.Name, one.Version
		}
	}
	said := saidNames{}
	said.add(now)
	add := func(names []manifest.LeftOutApp) {
		for _, name := range names {
			name.Also = nil
			if name.Source == "other" && name.Key != "" && now.Key != "" && placeOfLeftOut(name) == placeOfLeftOut(now) {
				continue // the path before the app moved
			}
			if !said.has(name) {
				said.add(name)
				now.Also = append(now.Also, name)
			}
		}
	}
	for _, one := range slices.Backward(was) {
		add(one.Names())
	}
	add(names)
	now.By = by[placeOfLeftOut(now)]
	for i, name := range now.Also {
		now.Also[i].By = by[placeOfLeftOut(name)]
	}
	return now
}

// leftOutPlace is where an entry of leftOut comes from, equal for the letter cases of a name.
type leftOutPlace struct{ source, ref string }

func placeOfLeftOut(app manifest.LeftOutApp) leftOutPlace {
	return leftOutPlace{app.Source, bundle.FoldCase(app.Ref)}
}

// saidNames has what some names say. A name adds each part of what it says, so that one lookup finds
// whether another name says nothing more.
type saidNames map[saidName]bool

type saidName struct {
	leftOutPlace
	hasKey, hasPublisher, hasName bool
	key, publisher, title         string
}

func (s saidNames) add(app manifest.LeftOutApp) {
	place, title := placeOfLeftOut(app), arp.Known{Name: app.Name, Version: app.Version}.Title()
	key, publisher := bundle.FoldCase(app.Key), bundle.FoldCase(app.Publisher)
	for part := range 8 {
		said := saidName{leftOutPlace: place, hasKey: part&1 != 0, hasPublisher: part&2 != 0, hasName: part&4 != 0}
		if said.hasKey {
			said.key = key
		}
		if said.hasPublisher {
			said.publisher = publisher
		}
		if said.hasName {
			said.title = title
		}
		s[said] = true
	}
}

// has says that one of the names says all that app says.
func (s saidNames) has(app manifest.LeftOutApp) bool {
	said := saidName{leftOutPlace: placeOfLeftOut(app), hasKey: app.Key != "", hasPublisher: app.Publisher != "", hasName: app.Name != "",
		key: bundle.FoldCase(app.Key), publisher: bundle.FoldCase(app.Publisher)}
	if said.hasName {
		said.title = arp.Known{Name: app.Name, Version: app.Version}.Title()
	}
	return s[said]
}

// versionInName is the version that the name of app can hold. The uninstall list makes the name, and
// Winget can count the versions of a package in another way.
func (app capturedApp) versionInName() string {
	if app.Fingerprint != nil && app.Fingerprint.Version != "" {
		return app.Fingerprint.Version
	}
	return app.SeenVersion
}

// versionOfName is version when only it says which part of name is a version, as in Example Notes 2.
func versionOfName(name, version string) string {
	if (arp.Known{Name: name, Version: version}).Title() == (arp.Known{Name: name}).Title() {
		return ""
	}
	return version
}

// captureRecord is what a save says about this capture. found are the apps of this computer that the
// person decided about, saved those of the save, and earlier is the save that --update reads. A
// file for others says none of it. Neither does a validation run: it replaces the
// sources, and may not write to the folder of the person.
func captureRecord(flags CaptureFlags, found, saved []capturedApp, earlier *manifest.Manifest) (record manifest.CaptureRecord) {
	if flags.Share || flags.Portable || flags.Sanitize || currentValidationMode != nil {
		return record
	}
	// The names under which the save can hold an app: where it came from, what installs
	// it, and its uninstall entry. --only can keep an app of the earlier save that this
	// computer has too, so the ID alone does not say it.
	names := func(app capturedApp) (names []string) {
		if app.detectedID != "" {
			names = append(names, "id:"+app.detectedID)
		}
		if ref := app.Refs[captureGOOSFn()]; ref != "" {
			names = append(names, captureIdentity(app.Driver, ref, app.Source))
		}
		return names
	}
	entryName := func(entry manifest.LeftOutApp) string {
		if entry.Source == "uninstall_list" {
			return captureFingerprintIdentity(&manifest.InstallFingerprint{Key: entry.Ref, Publisher: entry.Publisher})
		}
		return "entry:" + entry.Source + "\x00" + strings.ToLower(entry.Ref)
	}
	held, sources := map[string]bool{}, map[string]bool{}
	for _, app := range saved {
		for _, name := range names(app) {
			held[name] = true
		}
		held[captureFingerprintIdentity(app.Fingerprint)] = true
		if app.SeenSource != "" {
			held[entryName(leftOutEntry(app))] = true
		}
		// An update names an app that this computer does not name by the save alone: by the package of
		// another system, or by the ID of its row.
		if source, ref := listPlace(savedApp{capturedApp: app}); source != "uninstall_list" {
			held[entryName(manifest.LeftOutApp{Source: source, Ref: ref})] = true
		}
		sources[sourceOf(app.SeenSource, app.Driver)] = true
	}
	delete(held, "")
	// Two package managers can have one uninstall entry, and the person can leave out the package of one of
	// them. So the entry says only of an app without a package that the save holds it.
	isHeld := func(app capturedApp) bool {
		return slices.ContainsFunc(names(app), func(name string) bool { return held[name] }) ||
			installPlace(app).ref == "" && held[captureFingerprintIdentity(app.Fingerprint)]
	}

	listed := map[string]int{} // by its place in the list
	leave := func(entry manifest.LeftOutApp) {
		if entry.Source == "uninstall_list" && held[entryName(entry)] { // another package with this entry stays out
			its := entry.Names()
			if at := slices.IndexFunc(its, func(name manifest.LeftOutApp) bool {
				return name.Source != "uninstall_list" && name.Ref != "" && !held[entryName(name)]
			}); at > 0 {
				entry = its[at]
				entry.Also = slices.Delete(its, at, at+1)
			}
		}
		name := entryName(entry)
		at, twice := listed[name]
		switch {
		case listedWithLogin(entry): // a warning names it, as for an app of the save
		case entry.Ref == "" || held[name]:
		case twice:
			record.LeftOut[at] = joinLeftOut(entry, record.LeftOut[at])
		default:
			listed[name] = len(record.LeftOut)
			record.LeftOut = append(record.LeftOut, entry)
		}
	}
	for _, entry := range earlier.LeftOut {
		leave(entry)
	}
	for _, app := range found {
		if !isHeld(app) {
			// The person gave the name with an option of this run. An app that only the earlier save left
			// out has the name from its source, and the entry keeps the word that it had for it.
			by := manifest.ByPerson
			if app.leftEarlier {
				by = manifest.BySource
			}
			leave(leftOutBy(app, by))
		}
	}
	// A name that --exclude itself has is the choice of the person, also when a source gives it as a further
	// name of another app that leaves: an uninstall entry of a package.
	said := map[string]bool{}
	for _, id := range parseOnlyIDs(flags.Exclude) {
		said[excludeUnescapes.Replace(id)] = true
	}
	for _, app := range earlier.Apps {
		if said[app.ID] {
			said[exactName(savedAppOf(app).capturedApp)] = true
		}
	}
	named := func(name *manifest.LeftOutApp) {
		if said[name.Source+":"+strings.TrimSpace(name.Ref)] {
			name.By = manifest.ByPerson
		}
	}
	for i := range record.LeftOut {
		entry := &record.LeftOut[i]
		named(entry)
		entry.Also = slices.Clone(entry.Also)
		for j := range entry.Also {
			named(&entry.Also[j])
		}
	}
	slices.SortFunc(record.LeftOut, func(a, b manifest.LeftOutApp) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Publisher, b.Publisher))
	})
	// An app that waits goes on waiting until the save holds it again or the person leaves it out itself.
	out := map[string]bool{}
	for _, entry := range record.LeftOut {
		for _, name := range entry.Names() {
			out[entryName(name)] = true
		}
	}
	for _, w := range earlier.WaitingApps {
		entry, ok := w.Entry()
		if app := savedAppOf(entry).capturedApp; !ok || !isHeld(app) && !out[entryName(leftOutEntry(app))] && !waitsWithLogin(w) {
			record.WaitingApps = append(record.WaitingApps, w)
		}
	}
	for source := range flags.sources {
		if flags.sources.read(source, sources) && !flags.sources.noNixOnMac(source) {
			record.ReadSources = append(record.ReadSources, source)
		}
	}
	slices.Sort(record.ReadSources)
	record.ComputerID = computerID()
	if earlier.ComputerID == record.ComputerID { // the marks of another computer say nothing about this one
		record.UnreadSources = flags.sources.stillUnread(earlier.UnreadSources, sources)
	}
	for source, state := range flags.sources {
		if state == discovery.SourceFailed {
			record.UnreadSources = append(record.UnreadSources, source)
		}
	}
	slices.Sort(record.UnreadSources)
	record.UnreadSources = slices.Compact(record.UnreadSources)
	for _, app := range slices.Concat(flags.unread, flags.ownerless) {
		if addresses.HoldsLogin(app.ref) {
			continue
		}
		record.UnreadApps = append(record.UnreadApps, manifest.LeftOutApp{Source: app.source, Ref: app.ref})
	}
	if resolveRepoRootFn() == "" {
		record.UnreadSettings = []string{manifest.AllSettings}
	}
	return record
}

// nameUnreadUninstallEntries keeps a label from the list when the key has one
// name. An entry set aside because its owner is unclear stays unmatched.
func (r *installedReading) nameUnreadUninstallEntries(unread []manifest.LeftOutApp, ownerless []place) {
	if len(unread) == 0 {
		return
	}
	names, unmatched := map[string]string{}, map[string]bool{}
	for _, entry := range r.listed {
		key := strings.ToLower(entry.Key)
		name := entry.DisplayName
		if before, seen := names[key]; seen && before != name || addresses.HoldsLogin(name) {
			name = ""
		}
		names[key] = name
	}
	for _, app := range ownerless {
		if app.source == "uninstall_list" {
			unmatched[strings.ToLower(app.ref)] = true
		}
	}
	for i, entry := range unread {
		if entry.Source == "uninstall_list" {
			key := strings.ToLower(entry.Ref)
			unread[i].Name, unread[i].Unmatched = names[key], unmatched[key]
		}
	}
}

const computerIDFile = "computer-id"

// readComputerID returns an empty text for a file that holds no ID.
func readComputerID() (string, error) {
	data, err := os.ReadFile(filepath.Join(config.UserDir(), computerIDFile))
	id := strings.TrimSpace(string(data))
	if raw, decodeErr := hex.DecodeString(id); decodeErr != nil || len(raw) != 16 {
		id = ""
	}
	return id, err
}

// computerID returns the random ID of this user on this computer, and creates it if it
// is missing or damaged. It says nothing about the computer. The text is empty when the
// file cannot be read or written, because a save does not fail for it. Only a capture
// calls it, and the lock on the package managers lets one run at a time.
func computerID() string {
	if config.UserDir() == "" {
		return ""
	}
	id, err := readComputerID()
	if id != "" || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return id
	}
	raw := make([]byte, 16)
	rand.Read(raw)
	id = hex.EncodeToString(raw)
	if os.MkdirAll(config.UserDir(), 0o755) != nil || safepath.AtomicWriteFile(filepath.Join(config.UserDir(), computerIDFile), []byte(id+"\n"), 0o600) != nil {
		return ""
	}
	return id
}

// sayUnowned adds to err, about an ID that nobody knows, that some entries of the uninstall list cannot be
// named now. A new save has them, so the advice to look there would lead back to the same error.
func (flags CaptureFlags) sayUnowned(err *envelope.Error) *envelope.Error {
	if len(flags.unowned) == 0 {
		return err
	}
	number, them := "1 entry", "it"
	if len(flags.unowned) > 1 {
		number, them = fmt.Sprintf("%d entries", len(flags.unowned)), "them"
	}
	return err.WithRemediation(err.Remediation + fmt.Sprintf(" %s of the installed-software list cannot be named now, because a package that does not say which entries it has can own %s.", number, them))
}
