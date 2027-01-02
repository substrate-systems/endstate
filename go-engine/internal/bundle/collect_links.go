// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// linkedSettings judges the captured files of one module. It opens a file, asks the system
// which file that is and where it lies, and only then decides. So what the module withholds or
// leaves out stays out of the save under every name.
type linkedSettings struct {
	patterns []string // of the files that the module withholds
	secrets  secretPatterns
	excludes []string
	keptOnly *keptOnlyCollector
	entries  []capturedPlace
	off      bool // a validation run refuses links
	// The files of a folder are judged side by side, so lock guards what the first of them looks up.
	lock     sync.Mutex
	withheld *withheldFiles
	folders  map[string]string // where each captured folder lies
	// left gets what a save leaves out although the module does not say so.
	left *[]leftOut
}

// capturedPlace is a file or folder that a module captures, and where it lies.
type capturedPlace struct {
	source, place string
	folder        bool
	include       []string
}

// leftOut is a name in the settings that a save does not hold. name has the captured file or
// folder first.
type leftOut struct {
	name, why string
	without   string // with whySavedWithout, what the save does not have of name
}

const (
	whyLinkedFolder  = "it is a link to a folder. Copy that folder yourself."
	whyLostLink      = "it is a link that leads to no file."
	whyConnection    = "it is a connection or a device of the computer and no file."
	whyTooLarge      = "it is too large to be set up."
	whyUnreadable    = "this account cannot read it, or another program holds it."
	whyUnsearched    = "a link of these settings, %q, leads to more files than a save looks through. Take that link away and save again."
	whyOtherName     = "it is a link to a file with a name that Endstate does not save for this app. Copy that file yourself."
	whyPrivateLink   = "a link of the app, whose content stays private, leads to this folder."
	whyUnknownFile   = "the system does not say which file it is. Close the app and save again."
	whyPossibleLogin = "it can hold a login that Endstate cannot take out."
	whyNotOnWindows  = "Windows cannot store its name, and a save opens there too. Give it another name and save again."
	whySameOnWindows = "its name differs only in capital letters from %q beside it, and Windows takes both for one. Give it another name and save again."
	whySavedWithout  = "saved without a part of it"
)

// These are the failures of settings that a module needs, for the same reasons.
var (
	errLinkedFolder = errors.New("the settings are a link to a folder, which a save does not follow")
	errConnection   = errors.New("the settings are a connection or a device and no file")
	errUnknownFile  = errors.New("the system does not say which file it is")
)

// readError is a failure to read settings, other than one to write the save.
type readError struct{ cause error }

func (e *readError) Error() string { return e.cause.Error() }
func (e *readError) Unwrap() error { return e.cause }

// openSettingsFile is replaced by tests that change the file at the last moment.
var openSettingsFile = safepath.OpenToRead

// newLinkedSettings reads the patterns of a module. secrets are those for files, with the values
// of their variables.
func newLinkedSettings(secrets, excludeGlobs []string, validation bool, left *[]leftOut) *linkedSettings {
	return &linkedSettings{patterns: secrets, secrets: readSecretPatterns(secrets), excludes: excludeGlobs, off: validation, left: left}
}

// captures adds a file or folder that the module captures.
func (l *linkedSettings) captures(source string, include []string) {
	info, err := os.Lstat(source)
	if l.off || err != nil {
		return
	}
	one := capturedPlace{source: filepath.Clean(source), folder: info.IsDir(), include: include}
	if one.folder {
		one.place, err = safepath.PlaceOf(source)
	} else if one.place, err = safepath.PlaceOf(filepath.Dir(source)); err == nil {
		one.place = filepath.Join(one.place, filepath.Base(source))
	}
	if err == nil {
		l.entries = append(l.entries, one)
	}
}

func (l *linkedSettings) withheldFiles() *withheldFiles {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.withheld == nil {
		l.withheld = findWithheldFiles(l.patterns, l.entries)
	}
	return l.withheld
}

// unsearched is the failure to look through all that the secrets can name.
func (l *linkedSettings) unsearched() error {
	if l.off || len(l.secrets) == 0 {
		return nil
	}
	return l.withheldFiles().unsearched
}

// linkNames gives path and each name that a link at its end leads to, one after the other.
func linkNames(path string) []string {
	names := []string{path}
	for next := path; len(names) <= 255; {
		text, err := os.Readlink(next)
		if err != nil {
			break
		}
		if !filepath.IsAbs(text) {
			// Not Join: the system goes up from where a folder really lies.
			text = filepath.Dir(next) + string(filepath.Separator) + text
		}
		next = text
		names = append(names, next)
	}
	return names
}

// secretName reports whether one of the names is withheld, as written or where it lies.
func (l *linkedSettings) secretName(names []string) bool {
	for _, name := range names {
		if l.secrets.match(name) || l.secrets.match(filepath.Clean(name)) {
			return true
		}
		if folder, err := safepath.PlaceOf(filepath.Dir(name)); err == nil && l.withheldFiles().holdPlace(filepath.Join(folder, filepath.Base(name))) {
			return true
		}
	}
	return false
}

// secret reports whether path leads over a link to a name that the module withholds. It opens
// nothing, so it serves to tell a withheld name from a lost one; open decides over a file.
func (l *linkedSettings) secret(path string) bool {
	if l.off || len(l.secrets) == 0 {
		return false
	}
	if l.secretName(linkNames(path)) {
		return true
	}
	place, err := safepath.PlaceOf(path)
	return err == nil && l.withheldFiles().holdPlace(place)
}

// verdict is what a save does with a file.
type verdict int

const (
	takeFile verdict = iota
	withholdFile
	leaveFile // by its place, as the module says
	omitKeptFile
	noteKeptFile // the same for its name in the captured folder, which omitFile then notes
	goneFile     // a temporary file of a program that runs
)

// open opens the captured file at path and judges it. Only with takeFile there is an open file,
// and the save has to copy that one: path can name another file by then. root is the captured
// folder that path lies in, or empty when the module names the file itself.
func (l *linkedSettings) open(root, path string, include []string) (*os.File, verdict, error) {
	if l.off {
		file, err := openSettingsFile(path)
		return file, takeFile, err
	}
	for try := 0; ; try++ {
		file, judged, err := l.openOnce(root, path, include)
		// The file moved, or a link took its place. That is over soon, or no good sign.
		if moved := errors.Is(err, safepath.ErrNoIdentity) || errors.Is(err, syscall.ELOOP); !moved {
			return file, judged, err
		}
		if try == 4 {
			return nil, leaveFile, errUnknownFile
		}
	}
}

func (l *linkedSettings) openOnce(root, path string, include []string) (_ *os.File, judged verdict, err error) {
	names := linkNames(path)
	if len(l.secrets) > 0 && l.secretName(names[1:]) {
		return nil, withholdFile, nil
	}
	last := path
	if runtime.GOOS != "windows" {
		last = names[len(names)-1] // each name before it is judged, and a link there now fails
	}
	file, err := openSettingsFile(last)
	if errors.Is(err, syscall.ENXIO) {
		return nil, leaveFile, errConnection // so a socket answers
	} else if err != nil {
		return nil, leaveFile, err
	}
	defer func() {
		if judged != takeFile || err != nil {
			_ = file.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, leaveFile, err
	}
	// A file that a cloud program holds back has an irregular mode, and stays a file.
	if info.IsDir() {
		return nil, leaveFile, errLinkedFolder
	} else if info.Mode()&noFile != 0 {
		return nil, leaveFile, errConnection
	}
	place, err := safepath.RealPath(file)
	if err != nil {
		return nil, leaveFile, safepath.ErrNoIdentity
	}
	if held, err := l.holds(file, place); err != nil {
		return nil, leaveFile, err
	} else if held {
		return nil, withholdFile, nil
	}
	if l.excluded(root, path, place, include) || isOversizedInstaller(place, info.Size()) {
		return nil, leaveFile, nil
	}
	if l.keptOnly.omitAlias(root, path, place) {
		return nil, omitKeptFile, nil
	}
	return file, takeFile, nil
}

// holds reports whether the module withholds the open file, which lies at place.
func (l *linkedSettings) holds(file *os.File, place string) (bool, error) {
	if l.off || len(l.secrets) == 0 {
		return false, nil
	}
	id, names, err := safepath.Identity(file)
	if err != nil {
		return false, safepath.ErrNoIdentity
	}
	return l.withheldFiles().hold(place, id, names)
}

// placeOf gives the place of a captured folder, or its name when that is not to be had.
func (l *linkedSettings) placeOf(source string) string {
	l.lock.Lock()
	defer l.lock.Unlock()
	folder, known := l.folders[source]
	if !known {
		var err error
		if folder, err = safepath.PlaceOf(source); err != nil {
			folder = source
		}
		if l.folders == nil {
			l.folders = map[string]string{}
		}
		l.folders[source] = folder
	}
	return folder
}

// excluded reports whether path leads to a place from which the module saves nothing. Where the
// module captures that place itself, that entry decides.
func (l *linkedSettings) excluded(root, path, place string, include []string) bool {
	source := root
	if root == "" {
		source = filepath.Dir(path)
	}
	folder := l.placeOf(source)
	if rest, below := belowPlace(source, path); below && strings.EqualFold(catalogPath(folder)+rest, catalogPath(place)) {
		return false // no link on the way
	}
	entries := l.entries
	if root != "" {
		entries = append(slices.Clone(entries), capturedPlace{source: root, place: folder, folder: true, include: include})
	}
	captured := false
	for _, entry := range entries {
		rest, below := belowPlace(entry.place, place)
		if !below || !entry.folder && rest != "" {
			continue
		}
		captured = true
		if rest = strings.TrimPrefix(rest, "/"); entry.folder {
			if !excludedBelow(entry.source, rest, l.excludes) && !isBloatDirSegment(rest) && ConfigPathIncluded(rest, entry.include) {
				return false
			}
		} else if !matchesExcludeGlobs(filepath.Base(place), l.excludes) {
			return false
		}
	}
	if captured {
		return true
	}
	if rest, below := belowPlace(folder, place); below && excludedBelow(source, strings.TrimPrefix(rest, "/"), l.excludes) {
		return true
	}
	return matchesExcludeGlobs(filepath.Base(place), l.excludes) || InRepositoryDir(place) && !InRepositoryDir(path)
}

// belowPlace gives the names from folder to path, each after a slash, when path is folder or
// lies below it. Letter case counts as in the secrets matcher.
func belowPlace(folder, path string) (rest string, below bool) {
	folder, path = strings.TrimRight(catalogPath(folder), "/"), catalogPath(path)
	if len(path) < len(folder) || !strings.EqualFold(path[:len(folder)], folder) {
		return "", false
	}
	rest = path[len(folder):]
	return rest, rest == "" || rest[0] == '/'
}

// linkedFolder reports whether the captured folder is itself a link.
func (l *linkedSettings) linkedFolder(folder string) bool {
	info, err := os.Lstat(folder)
	return !l.off && err == nil && !info.IsDir()
}

// noFile are the kinds of names that hold no settings. To open a pipe can wait without an end.
const noFile = os.ModeSocket | os.ModeNamedPipe | os.ModeDevice | os.ModeCharDevice

// isConnection reports whether path is, or leads to, a socket, a pipe or a device. It only
// looks.
func isConnection(path string) bool {
	for _, look := range []func(string) (os.FileInfo, error){os.Lstat, os.Stat} {
		if info, err := look(path); err == nil && info.Mode()&noFile != 0 {
			return true
		}
	}
	return false
}

// unfollowed reports whether path below root is no file and leads to none, and names it as left
// out. Other than a link to a folder, one that the module does not take is not worth a word.
func (l *linkedSettings) unfollowed(root, path string, include []string) bool {
	info, err := os.Stat(path)
	switch {
	case isConnection(path):
		err = errConnection
	case err != nil:
	case info.IsDir():
		err = errLinkedFolder
	default:
		return false
	}
	relPath, _ := filepath.Rel(root, path)
	if errors.Is(err, errConnection) {
		if place, lost := safepath.PlaceOf(path); lost == nil && l.excluded(root, path, place, include) {
			return true
		}
	}
	if errors.Is(err, errLinkedFolder) || ConfigPathIncluded(relPath, include) {
		l.leave(belowName(root, relPath), whyNot(path, err))
	}
	return true
}

// belowName names what lies at relPath below the captured folder root.
func belowName(root, relPath string) string {
	return filepath.ToSlash(filepath.Join(filepath.Base(root), relPath))
}

// whyNot gives the words for a file or folder at path that a save cannot take because of err.
func whyNot(path string, err error) string {
	var unsearched *unsearchedError
	switch {
	case errors.As(err, &unsearched):
		return fmt.Sprintf(whyUnsearched, unsearched.link)
	case errors.Is(err, errLinkedFolder):
		return whyLinkedFolder
	case errors.Is(err, errConnection):
		return whyConnection
	case errors.Is(err, errUnknownFile):
		return whyUnknownFile
	case isLostLink(path, err):
		return whyLostLink
	}
	return whyUnreadable
}

// isLostLink reports whether err comes from a link at path that leads to nothing, or in a
// circle.
func isLostLink(path string, err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return false
	}
	info, lost := os.Lstat(path)
	if lost != nil || !isLinkOrReparse(info) {
		return false
	}
	_, lost = os.Stat(path)
	return lost != nil
}

func (l *linkedSettings) leave(name, why string) { l.leaveAt(l.words(), name, why) }

// words is the number of names that the save leaves out so far.
func (l *linkedSettings) words() int {
	if l.left == nil {
		return 0
	}
	return len(*l.left)
}

// leaveAt puts a name that the save leaves out at the place in the list where the walk met it.
func (l *linkedSettings) leaveAt(at int, name, why string) {
	if l.left != nil {
		*l.left = slices.Insert(*l.left, at, leftOut{name: name, why: why})
	}
}

// leftOutWarnings tells the person which names the save does not hold, and why.
func leftOutWarnings(mod *modules.Module, left []leftOut) []string {
	app := strings.TrimSpace(mod.DisplayName)
	if app == "" {
		app = legacyModuleDirName(mod.ID)
	}
	var warnings []string
	for _, one := range left {
		if one.why == whySavedWithout {
			warnings = append(warnings, fmt.Sprintf("The save holds %s of %s, without %s.", one.name, app, one.without))
			continue
		}
		warnings = append(warnings, fmt.Sprintf("The save does not hold %s of %s, because %s", one.name, app, one.why))
	}
	return warnings
}

// removeTooLarge takes the files out of workRoot that no restore could merge into a settings file, since it
// reads such a file as a whole. entries are the restore entries that would read one of them.
func removeTooLarge(mod *modules.Module, shortID, workRoot string, collected []string, left *[]leftOut) (stay []string, entries map[int]struct{}, err error) {
	entries, removed := map[int]struct{}{}, map[string]bool{}
	for index, restore := range mod.Restore {
		limit := configdoc.SavedLines
		switch restore.Type {
		case "merge-json":
			limit = configdoc.SavedJSON
		case "merge-ini", "append":
		default:
			continue
		}
		name := PortableSource(rewriteSourcePath(restore.Source, shortID))
		if !removed[name] {
			if !slices.Contains(collected, name) {
				continue
			}
			file := filepath.Join(workRoot, filepath.FromSlash(name))
			if _, _, err := limit.Read(file); configdoc.TooLargeText(err) == "" {
				continue
			}
			if err := os.Remove(file); err != nil {
				return nil, nil, err
			}
			removed[name] = true
			*left = append(*left, leftOut{name: restore.Target, why: whyTooLarge})
		}
		entries[index] = struct{}{}
	}
	return slices.DeleteFunc(collected, func(name string) bool { return removed[name] }), entries, nil
}

// leftOutReason gives the code for what a module's settings lost, or "" when nothing is missing.
func leftOutReason(left []leftOut) string {
	reason := ""
	for _, one := range left {
		switch {
		case one.why == whyUnreadable:
			return CaptureReasonNotReadable
		case one.why == whyTooLarge:
			if reason != CaptureReasonUnsafeLocation {
				reason = CaptureReasonTooLarge
			}
		case one.why != whyPrivateLink && one.why != whyPossibleLogin && one.why != whySavedWithout:
			reason = CaptureReasonUnsafeLocation
		case reason == "":
			reason = CaptureReasonWithheld
		}
	}
	return reason
}
