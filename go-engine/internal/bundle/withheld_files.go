// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// withheldFiles are the files on this computer that the secrets of one module name. They stay
// out of a save under every name: a file is known by its identity, and by its place.
type withheldFiles struct {
	secrets  secretPatterns
	captured []capturedPlace
	lock     sync.Mutex // of ids, later and unknown, which hold changes after the search
	ids      map[safepath.FileID]bool
	// later are withheld files whose identity costs an open file. Only a file with a second
	// name can be one of them.
	later   []string
	unknown bool // the identity of one of them cannot be read
	// second are other names of a place, by that place in small letters: names over links that
	// lead there.
	second map[string][]string
	// unsearched is set when a link leads to more names than a save looks through.
	unsearched error
	shares     map[string]bool // on which captured settings lie, so a save reads them anyway

	// These serve only the search.
	reader  nameReader
	looked  map[string]bool // folders, each with what the patterns make of its name
	kept    map[string]bool // the same for the places in second
	links   []searchFolder
	behind  int // names read behind links
	until   time.Time
	folders map[string][]string
}

// searchFolder is a folder to look through: one of its names, where it lies, what the patterns
// make of the name, and the link that led there, if one did.
type searchFolder struct {
	name, place string
	read        nameRead
	link        string
}

// These bound what one module makes a save read behind links to folders: some links lead to a
// whole disk. A folder of settings that a person keeps elsewhere has a small part of so many
// names. What a save does not look through it cannot judge, so it then takes nothing for which
// that matters. Tests make them smaller.
var (
	maxNamesBehindLinks = 300_000
	maxTimeBehindLinks  = 30 * time.Second
)

// unsearchedError says that a link leads to more than a save looks through.
type unsearchedError struct{ link string }

func (e *unsearchedError) Error() string {
	return fmt.Sprintf("the link %q leads to more files than a save looks through", e.link)
}

// findWithheldFiles looks once for all files that patterns name, over each chain of links to
// folders: for a pattern without a root in the captured folders and beside the captured files,
// for one with "**" below the folder before it, and else only at the places that the pattern
// names. A folder that cannot be read says nothing.
func findWithheldFiles(patterns []string, captured []capturedPlace) *withheldFiles {
	w := &withheldFiles{secrets: readSecretPatterns(patterns), captured: captured, ids: map[safepath.FileID]bool{},
		second: map[string][]string{}, looked: map[string]bool{}, kept: map[string]bool{}, folders: map[string][]string{},
		shares: map[string]bool{}}
	for _, one := range captured {
		w.shares[shareOf(one.place)] = true
	}
	w.reader = w.secrets.reader()
	var rooted []string
	deep := false // a pattern can match a name at any depth
	for _, pattern := range patterns {
		written := filepath.Clean(filepath.FromSlash(catalogPath(pattern)))
		if filepath.IsAbs(written) {
			rooted = append(rooted, written)
		}
		deep = deep || !filepath.IsAbs(written) || strings.Contains(written, "**")
	}
	for _, one := range captured {
		w.remember(one.source, one.place)
		if !deep {
			continue
		}
		if one.folder {
			w.search(one.source)
			continue
		}
		folder := filepath.Dir(one.source)
		for _, name := range w.names(folder) {
			if name = filepath.Join(folder, name); w.secrets.match(name) {
				w.add(name)
			}
		}
	}
	for _, pattern := range rooted {
		w.expand(pattern)
	}
	w.until = time.Now().Add(maxTimeBehindLinks)
	for len(w.links) > 0 && w.unsearched == nil {
		next := w.links[0]
		w.links = w.links[1:]
		w.look(next)
	}
	w.links, w.looked, w.kept, w.folders = nil, nil, nil, nil
	return w
}

// expand finds what a pattern with a root names, one name after the other.
func (w *withheldFiles) expand(pattern string) {
	root := filepath.VolumeName(pattern) + string(filepath.Separator)
	found := []string{root}
	for _, name := range strings.Split(strings.TrimPrefix(pattern, root), string(filepath.Separator)) {
		if strings.Contains(name, "**") {
			for _, folder := range found {
				w.search(folder)
			}
			return
		}
		var next []string
		places := map[string]bool{}
		for _, folder := range found {
			place, look := w.enter(folder)
			if !look || places[place] {
				continue // the rest of the pattern finds the same there
			}
			places[place] = true
			for _, one := range w.named(folder, name) {
				next = append(next, filepath.Join(folder, one))
			}
		}
		found = next
	}
	for _, name := range found {
		w.add(name)
	}
}

// named lists the names in folder that pattern names, in any letter case.
func (w *withheldFiles) named(folder, pattern string) (found []string) {
	names := []string(nil)
	text, literal := literalText(pattern)
	if !literal || runtime.GOOS != "windows" {
		names = w.names(folder)
	}
	if literal && names == nil {
		// Windows finds the name in any letter case. Elsewhere the folder cannot be listed.
		if _, err := os.Lstat(filepath.Join(folder, text)); err == nil {
			found = append(found, text)
		}
		return found
	}
	for _, name := range names {
		if matched, _ := path.Match(strings.ToLower(pattern), strings.ToLower(name)); matched {
			found = append(found, name)
		}
	}
	return found
}

func (w *withheldFiles) names(folder string) []string {
	names, read := w.folders[folder]
	if !read {
		entries, _ := os.ReadDir(folder)
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		w.folders[folder] = names
	}
	return names
}

// enter gives the place of a folder that a pattern leads to, and whether to look there.
func (w *withheldFiles) enter(folder string) (place string, look bool) {
	place, err := safepath.PlaceOf(folder)
	if err != nil {
		w.rememberLost(folder, folder)
		return "", false
	}
	if w.secrets.match(folder) && w.leadsUp(folder, place, w.secrets.match(filepath.Dir(folder))) {
		return "", false
	}
	w.remember(folder, place)
	return place, !w.awayFrom(folder, place)
}

// awayFrom reports whether to look at place, where name leads, would contact another computer
// that the captured settings do not lie on.
func (w *withheldFiles) awayFrom(name, place string) bool {
	return toShare(name, place) && !w.shares[shareOf(place)]
}

func toShare(name, place string) bool { return shareOf(place) != "" && shareOf(name) == "" }

// shareOf gives the network share that a place on Windows lies on, or "". Tests replace it.
var shareOf = func(place string) string {
	if runtime.GOOS != "windows" || !safepath.LiesOnShare(place) {
		return ""
	}
	return safepath.NetworkShare(place)
}

// search adds what the secrets name below folder. A folder that a link takes to a share has the
// limit of what lies behind links.
func (w *withheldFiles) search(folder string) {
	place, look := w.enter(folder)
	one := searchFolder{name: folder, place: place, read: w.reader.start(folder)}
	switch {
	case !look:
	case toShare(folder, place):
		one.link = filepath.Base(folder)
		w.links = append(w.links, one)
	default:
		w.look(one)
	}
}

// look adds what the secrets name in a folder and below it. Links to folders wait until all that
// lies there without one is known.
func (w *withheldFiles) look(in searchFolder) {
	for folders := []searchFolder{in}; len(folders) > 0; {
		in = folders[len(folders)-1]
		folders = folders[:len(folders)-1]
		if key := in.place + "\x00" + in.read.key(); w.looked[key] {
			continue
		} else {
			w.looked[key] = true
		}
		entries, _ := os.ReadDir(in.place)
		if in.link != "" {
			if w.behind += len(entries); w.behind > maxNamesBehindLinks || time.Now().After(w.until) {
				w.unsearched = &unsearchedError{in.link}
				return
			}
		}
		for _, entry := range entries {
			one := searchFolder{name: filepath.Join(in.name, entry.Name()), place: filepath.Join(in.place, entry.Name()),
				read: w.reader.next(in.read, entry.Name()), link: in.link}
			switch {
			case entry.IsDir():
				folders = append(folders, one)
			case !entry.Type().IsRegular():
				w.follow(one, in.read.withheld)
			case one.read.withheld:
				w.addFile(one.place, entry)
			}
		}
	}
}

func (w *withheldFiles) addFile(place string, entry fs.DirEntry) {
	info, err := entry.Info()
	if err == nil {
		if id, ok := safepath.IdentityIn(info); ok {
			w.ids[id] = true
			return
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		w.later = append(w.later, place)
	}
}

// add adds the file or folder that the withheld name leads to.
func (w *withheldFiles) add(name string) {
	w.follow(searchFolder{name: name, place: name, read: nameRead{withheld: true}}, false)
}

// follow looks where the name one leads, which can be a link. inside tells that a folder above it
// is withheld too.
func (w *withheldFiles) follow(one searchFolder, inside bool) {
	if w.secrets.match(one.name) {
		one.read = nameRead{withheld: true} // also by a pattern that the search does not read
	}
	place, err := safepath.PlaceOf(one.place)
	if err != nil {
		w.rememberLost(one.name, one.place)
		return
	}
	if w.awayFrom(one.name, place) {
		w.rememberRead(one, place)
		return
	}
	info, err := os.Stat(place)
	if err != nil {
		w.rememberRead(one, place)
		return
	}
	if !info.IsDir() {
		if !one.read.withheld {
			return // the place of a file decides, and the names of the folders that lead there
		}
		w.rememberRead(one, place)
		if id, err := safepath.IdentityOf(place); err == nil {
			w.ids[id] = true
		} else {
			w.later = append(w.later, place)
		}
		return
	}
	if one.read.withheld && w.leadsUp(one.place, place, inside) {
		return
	}
	w.rememberRead(one, place)
	if one.place == place {
		w.look(one)
		return
	}
	one.link, one.place = filepath.Base(one.name), place
	w.links = append(w.links, one)
}

// leadsUp reports whether name is a link to a folder in which captured settings lie, and
// whether it stands there itself or in a withheld folder. Such a link withholds nothing: with
// it, one link to the root of the disk would leave out everything.
func (w *withheldFiles) leadsUp(name, place string, inside bool) bool {
	above, err := safepath.PlaceOf(filepath.Dir(name))
	if err != nil {
		return false
	}
	own := filepath.Join(above, filepath.Base(name))
	if _, below := belowPlace(place, own); own == place || !below && !inside {
		return false
	}
	for _, captured := range w.captured {
		if _, below := belowPlace(place, captured.place); below {
			return true
		}
	}
	return false
}

// remember keeps name for the files that come to lie at place, or below it, after the search.
func (w *withheldFiles) remember(name, place string) {
	if key := placeKey(place); place != name && !slices.Contains(w.second[key], name) {
		w.second[key] = append(w.second[key], name)
	}
}

// rememberRead does the same for a name that the patterns have read. Of the names that they read
// alike it keeps one.
func (w *withheldFiles) rememberRead(one searchFolder, place string) {
	if key := place + "\x00" + one.read.key(); !w.kept[key] {
		w.kept[key] = true
		w.remember(one.name, place)
	}
}

// rememberLost keeps the place that the text of a link names although nothing is there now: a
// program can be about to put the file back.
func (w *withheldFiles) rememberLost(name, link string) {
	if place, _, err := safepath.FollowLinks("", link); err == nil {
		w.remember(name, place)
	}
}

func placeKey(place string) string {
	return strings.ToLower(strings.TrimRight(catalogPath(place), "/"))
}

// holdPlace reports whether the secrets name place, also over a link that leads there.
func (w *withheldFiles) holdPlace(place string) bool {
	if w.secrets.match(place) {
		return true
	}
	place = strings.TrimRight(catalogPath(place), "/")
	for end := len(place); end >= 0; end = strings.LastIndexByte(place[:end], '/') {
		for _, name := range w.second[placeKey(place[:end])] {
			if w.secrets.match(name + place[end:]) {
				return true
			}
		}
	}
	return false
}

// hold reports whether an open file with this place, identity and number of names is withheld.
// It fails when that cannot be known.
func (w *withheldFiles) hold(place string, id safepath.FileID, names uint64) (bool, error) {
	if w.holdPlace(place) {
		return true, nil
	}
	oneName := names < 2 && !safepath.LiesOnShare(place)
	w.lock.Lock()
	defer w.lock.Unlock()
	if w.ids[id] {
		return true, nil
	}
	if w.unsearched != nil {
		return false, w.unsearched
	}
	if oneName {
		return false, nil
	}
	for _, file := range w.later {
		if one, err := safepath.IdentityOf(file); err == nil {
			w.ids[one] = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			w.unknown = true
		}
	}
	w.later = nil
	if !w.ids[id] && w.unknown {
		return false, errUnknownFile
	}
	return w.ids[id], nil
}
