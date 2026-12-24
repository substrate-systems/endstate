// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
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

// sourceTimeout is the time that a command gives each source for its whole answer.
var sourceTimeout = 2 * time.Minute

func (f CaptureFlags) sourceContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), sourceTimeout)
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

// leftOutEntry names app by where it came from on this computer. The reference in a
// save can name another install, or the revision of a package set.
func leftOutEntry(app capturedApp) manifest.LeftOutApp {
	entry := manifest.LeftOutApp{Source: app.SeenSource, Name: app.Name, Version: versionOfName(app.Name, app.versionInName())}
	if app.Fingerprint != nil {
		entry.Key, entry.Publisher = app.Fingerprint.Key, app.Fingerprint.Publisher
	}
	switch app.SeenSource {
	case "uninstall_list":
		entry.Ref = entry.Key // empty in an edited save
	case "nix", "nix_user", "other":
		entry.Ref = cmp.Or(app.detectedID, app.ID)
	default:
		entry.Ref = cmp.Or(app.seenRef, app.Refs[captureGOOSFn()])
	}
	return entry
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
	names := func(app capturedApp) []string {
		names := []string{captureFingerprintIdentity(app.Fingerprint)}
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
		if app.SeenSource != "" {
			held[entryName(leftOutEntry(app))] = true
		}
		sources[cmp.Or(app.SeenSource, app.Driver, "nix")] = true // an older save has no SeenSource
	}
	delete(held, "")

	listed := map[string]bool{}
	leave := func(entry manifest.LeftOutApp) {
		if addresses.HoldsLogin(entry.Ref) || addresses.HoldsLogin(entry.Name) {
			return // a warning names it, as for an app of the save
		}
		if name := entryName(entry); entry.Ref != "" && !held[name] && !listed[name] {
			listed[name] = true
			record.LeftOut = append(record.LeftOut, entry)
		}
	}
	for _, app := range found {
		if !slices.ContainsFunc(names(app), func(name string) bool { return held[name] }) {
			leave(leftOutEntry(app))
		}
	}
	for _, entry := range earlier.LeftOut {
		leave(entry)
	}
	slices.SortFunc(record.LeftOut, func(a, b manifest.LeftOutApp) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Publisher, b.Publisher))
	})
	for source, state := range flags.sources {
		if state == discovery.SourceSucceeded || state == discovery.SourceNotAvailable && !sources[source] {
			record.ReadSources = append(record.ReadSources, source)
		}
	}
	slices.Sort(record.ReadSources)
	for _, app := range slices.Concat(flags.unread, flags.ownerless) {
		if addresses.HoldsLogin(app.ref) {
			continue
		}
		record.UnreadApps = append(record.UnreadApps, manifest.LeftOutApp{Source: app.source, Ref: app.ref})
	}
	if resolveRepoRootFn() == "" {
		record.UnreadSettings = []string{manifest.AllSettings}
	}
	record.ComputerID = computerID()
	return record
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
