// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Why a file, a folder or a part of one does not come along.
const (
	ReasonCloudOnly     = "cloud_only"             // its content is only in the cloud
	ReasonLink          = "link"                   // a link or a junction, which is not followed
	ReasonOtherVolume   = "other_volume"           // another disk that is mounted below the folder
	ReasonNotReadable   = "not_readable"           // the system does not let the engine read it
	ReasonNoFile        = "not_a_file"             // a socket, a device and the like
	ReasonSystemFile    = "system_file"            // made by the system for itself, such as desktop.ini
	ReasonUnfinished    = "endstate_temporary"     // left by a run of Endstate
	ReasonInUse         = "in_use"                 // held by another program
	ReasonChanged       = "changed_while_copying"  // changed during two attempts, or since its copy
	ReasonGone          = "gone"                   // deleted before its turn
	ReasonTooLarge      = "too_large_for_disk"     // above the limit of the file system
	ReasonNameTooLong   = "name_too_long"          // the disk cannot hold it
	ReasonNotReached    = "not_reached"            // the run stopped before it
	ReasonCheckFailed   = "check_failed"           // the content is not the one of the original
	ReasonUnsafe        = "refused"                // an entry with a path that leads out of its folder
	ReasonThroughLink   = "through_link"           // the way to it on the new computer is a link
	ReasonNotCompared   = "not_compared"           // a file of that name is there, but only in the cloud
	ReasonMissing       = "missing_on_disk"        // in the list, but not on the disk
	ReasonTooManyNames  = "too_many_same_names"    // no free name was found
	ReasonStartsItself  = "starts_by_itself"       // a program would run it without a click
	ReasonNoSafeName    = "destination_unsafe"     // the volume cannot give a name without the risk to replace a file
	ReasonDestination   = "destination_not_usable" // the folder on the new computer cannot be used
	ReasonOtherProblem  = "other_problem"
	ReasonPlaceMissing  = "place_missing" // a chosen place that is not there
	ReasonPlaceNotAsked = "not_selected"  // a usual place inside of a chosen folder, which nobody chose
)

// knownReason keeps a word from the disk only when it is one of the engine.
func knownReason(value string) string {
	switch value {
	case ReasonCloudOnly, ReasonNotReadable, ReasonInUse, ReasonChanged, ReasonGone, ReasonTooLarge, ReasonNameTooLong, ReasonNoFile, ReasonLink:
		return value
	}
	return ReasonOtherProblem
}

// sourceRoot is one folder that a run takes along.
type sourceRoot struct {
	place  string // its ID
	folder string // the start of its paths, such as "Documents" or "Other folders/Photos"
	path   string // the real folder, with its own link followed
	shown  string // the path that the person knows
}

var (
	ErrUnknownPlace = errors.New("there is no such place")
	ErrBadFolder    = errors.New("this folder cannot be added")
)

// defaultPlaces are all but Downloads.
func defaultPlaces() []string {
	return slices.DeleteFunc(PlaceIDs(), func(id string) bool { return id == "downloads" })
}

// sourceRoots gives the folders for the selected places and the added ones. names are the
// names that earlier runs gave to added folders, so that a folder never takes the place of
// another one with the same name.
func (c *Computer) sourceRoots(selected, added []string, names map[string]string) ([]sourceRoot, error) {
	for _, id := range selected {
		if !slices.Contains(PlaceIDs(), id) {
			return nil, fmt.Errorf("%w: %q", ErrUnknownPlace, id)
		}
	}
	var roots []sourceRoot
	for _, place := range c.Places {
		path := resolvedPath(place.Path)
		if slices.Contains(selected, place.ID) && !slices.ContainsFunc(roots, func(r sourceRoot) bool { return r.path == path }) {
			roots = append(roots, sourceRoot{place: place.ID, folder: place.Folder, path: path, shown: place.Path})
		}
	}
	if len(added) > 200 {
		return nil, fmt.Errorf("%w: more than 200 folders", ErrBadFolder)
	}
	taken := map[string]bool{}
	byPath := map[string]string{}
	for name, from := range names {
		taken[sameNameKey(name)] = true
		byPath[from] = name
	}
	for _, folder := range added {
		if !filepath.IsAbs(folder) {
			return nil, fmt.Errorf("%w: %q is no full path", ErrBadFolder, folder)
		}
		folder = filepath.Clean(folder)
		path, err := filepath.EvalSymlinks(folder)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrBadFolder, err)
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%w: %q is no folder", ErrBadFolder, folder)
		}
		// The home folder and the system disk hold programs and settings, not only documents.
		if within(path, resolvedPath(c.Home)) || within(path, c.SystemFolder) {
			return nil, fmt.Errorf("%w: %q holds the whole home folder or the system", ErrBadFolder, folder)
		}
		if slices.ContainsFunc(roots, func(r sourceRoot) bool { return r.path == path }) {
			continue // it is there already
		}
		if at := slices.IndexFunc(c.Places, func(p Place) bool { return resolvedPath(p.Path) == path }); at >= 0 {
			// The person asked for this place in another way. It must not get lost.
			roots = append(roots, sourceRoot{place: c.Places[at].ID, folder: c.Places[at].Folder, path: path, shown: c.Places[at].Path})
			continue
		}
		if slices.ContainsFunc(roots, func(r sourceRoot) bool { return within(r.path, path) }) {
			continue // it comes along with another one
		}
		name, known := byPath[folder]
		if !known {
			base := safeName(filepath.Base(folder))
			if vol := filepath.VolumeName(folder); vol != "" && filepath.Clean(vol+`\`) == folder {
				base = safeName(strings.TrimSuffix(vol, ":"))
			}
			name = base
			for n := 2; taken[sameNameKey(name)]; n++ {
				name = withSuffix(base, fmt.Sprintf(" %d", n))
			}
			taken[sameNameKey(name)], byPath[folder] = true, name
		}
		roots = append(roots, sourceRoot{place: addedID, folder: addedFolder + "/" + name, path: path, shown: folder})
	}
	return roots, nil
}

// found is what a walk tells about one file or folder. Reason is empty for a file that comes
// along.
type found struct {
	root    *sourceRoot
	path    string // the full path on this computer
	way     string // the path in the list
	info    os.FileInfo
	reason  string
	library bool // a photo library of the Photos app begins here
}

// walker goes through folders and holds no more than the way down to where it is.
type walker struct {
	computer *Computer
	ctx      context.Context
	stop     map[string]bool // folders that belong to another root, or to the disk of the copy
	unasked  map[string]bool // usual places that nobody chose; the walk names them
	each     func(found) error
}

func (w *walker) walk(root *sourceRoot) error {
	info, err := os.Lstat(root.path)
	if err != nil || !info.IsDir() {
		reason := ReasonNotReadable
		if placeAway(root.path) {
			reason = ReasonPlaceMissing
		}
		return w.each(found{root: root, path: root.path, way: root.folder, info: info, reason: reason})
	}
	return w.folder(root, root.path, root.folder, volumeOfInfo(root.path, info), 0)
}

func (w *walker) folder(root *sourceRoot, path, way, volume string, depth int) error {
	var failed error // of the visitor, and not of the folder
	err := eachEntry(path, func(entry os.DirEntry) error {
		failed = w.entry(root, filepath.Join(path, entry.Name()), way+"/"+entry.Name(), entry, volume, depth)
		return failed
	})
	if failed != nil {
		return failed
	}
	if err != nil {
		return w.each(found{root: root, path: path, way: way, reason: ReasonNotReadable})
	}
	return nil
}

func (w *walker) entry(root *sourceRoot, path, way string, entry os.DirEntry, volume string, depth int) error {
	if w.ctx.Err() != nil {
		return w.ctx.Err()
	}
	if w.stop[path] {
		return nil
	}
	f := found{root: root, path: path, way: way}
	if w.unasked[path] {
		f.reason = ReasonPlaceNotAsked
		return w.each(f)
	}
	info, err := entry.Info()
	switch {
	case os.IsNotExist(err):
		return nil // deleted while the folder was read
	case err != nil:
		f.reason = ReasonNotReadable
		return w.each(f)
	}
	f.info = info
	switch {
	case ownName(entry.Name()):
		f.reason = ReasonUnfinished
	case safepath.LeadsElsewhere(path, info):
		f.reason = ReasonLink
	case info.IsDir():
		if own := volumeOfInfo(path, info); own != volume {
			f.reason = ReasonOtherVolume
			break
		}
		if depth >= maxPathDepth-3 || len(way) > maxPathBytes-1024 {
			f.reason = ReasonNotReadable
			break
		}
		if w.computer.System == "darwin" && strings.EqualFold(filepath.Ext(path), ".photoslibrary") {
			f.library = true
			if err := w.each(f); err != nil {
				return err
			}
		}
		return w.folder(root, path, way, volume, depth+1)
	case w.computer.isCloudOnly(path, info):
		f.reason = ReasonCloudOnly
	default:
		if err := safepath.CheckPersonFile(path, info); err != nil {
			f.reason = ReasonNoFile
		} else if systemFile(entry.Name()) {
			f.reason = ReasonSystemFile
		}
	}
	return w.each(f)
}

func (c *Computer) isCloudOnly(path string, info os.FileInfo) bool {
	return safepath.CloudOnly(info) || c.cloudy != nil && c.cloudy(path, info)
}

// walkRoots walks all roots. A place inside another one is walked once, as itself, and only
// named when it is not selected. skip is the folder that a run writes into.
func (c *Computer) walkRoots(ctx context.Context, roots []sourceRoot, skip string, each func(found) error) error {
	stop := map[string]bool{}
	if skip != "" {
		stop[skip] = true
	}
	for _, root := range roots {
		stop[root.path] = true
	}
	unasked := map[string]bool{}
	for _, place := range c.Places {
		if path := resolvedPath(place.Path); !stop[path] {
			unasked[path] = true
		}
	}
	w := walker{computer: c, ctx: ctx, stop: stop, unasked: unasked, each: each}
	for i := range roots {
		if err := w.walk(&roots[i]); err != nil {
			return err
		}
	}
	return nil
}

// sourceProblem gives the reason for an error of reading a file of the person.
func sourceProblem(err error) string {
	switch {
	case os.IsNotExist(err):
		return ReasonGone
	case errors.Is(err, safepath.ErrCloudOnly):
		return ReasonCloudOnly
	case errors.Is(err, safepath.ErrSourceChanged):
		return ReasonChanged
	case errors.Is(err, safepath.ErrLinkUnsupported):
		return ReasonLink
	case errors.Is(err, safepath.ErrNoFile):
		return ReasonNoFile
	case usedByAnother(err):
		return ReasonInUse
	}
	return ReasonNotReadable
}

// readSource is CopyPersonFile with a second attempt for a file that changed.
func (c *Computer) readSource(ctx context.Context, path string, reset func() (io.Writer, error), progress func(int64)) (safepath.PersonFile, error) {
	var lastErr error
	for range 2 {
		if info, err := os.Lstat(path); err != nil {
			return safepath.PersonFile{}, err
		} else if c.isCloudOnly(path, info) {
			return safepath.PersonFile{}, safepath.ErrCloudOnly
		}
		writer, err := reset()
		if err != nil {
			return safepath.PersonFile{}, &safepath.WriteError{Err: err}
		}
		file, err := safepath.CopyPersonFile(ctx, path, writer, progress)
		if err == nil || !errors.Is(err, safepath.ErrSourceChanged) {
			return file, err
		}
		lastErr = err
	}
	return safepath.PersonFile{}, lastErr
}
