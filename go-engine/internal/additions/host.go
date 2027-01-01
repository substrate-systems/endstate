// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Host is the computer whose additions are read or changed.
type Host struct {
	GOOS   string
	Home   string
	Getenv func(name string) string
	// Environ gives every variable as NAME=value. Without it nobody knows whether one names another index.
	Environ func() []string
	// Root stands before each fixed folder, such as /usr/local. It is empty on a real computer.
	Root string
	// State is the folder of the engine's own state. Without it, no place is kept.
	State string
	// Run starts a program. It is nil on a real computer.
	Run Runner
}

// ThisHost is this computer. state is the folder of the engine's own state.
func ThisHost(state string) Host {
	home, _ := os.UserHomeDir()
	return Host{GOOS: runtime.GOOS, Home: home, Getenv: os.Getenv, Environ: os.Environ, State: state}
}

func (h Host) windows() bool { return h.GOOS == "windows" }

// env gives the folder that a variable names, or "". A relative folder would depend on where a
// program was started, and one on another computer can keep a run waiting.
func (h Host) env(name string) string { return onThisComputer(h.Getenv(name)) }

func onThisComputer(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !filepath.IsAbs(value) || safepath.NetworkShare(value) != "" {
		return ""
	}
	return filepath.Clean(value)
}

// below joins a folder that can be unknown with names. An unknown one stays "".
func below(folder string, names ...string) string {
	if folder == "" {
		return ""
	}
	return filepath.Join(append([]string{folder}, names...)...)
}

func (h Host) home(names ...string) string { return below(h.Home, names...) }

// fixed is a folder of the system, such as /usr/local.
func (h Host) fixed(place string) string { return h.Root + filepath.FromSlash(place) }

// pathFolders are the folders of the search path.
func (h Host) pathFolders() (folders []string) {
	for _, folder := range filepath.SplitList(h.Getenv("PATH")) {
		if folder = onThisComputer(strings.Trim(folder, `"`)); folder != "" && len(folders) < maxPathFolders {
			folders = append(folders, folder)
		}
	}
	return folders
}

const maxPathFolders = 300

// unique drops empty places and repeated ones and keeps the order.
func (h Host) unique(places ...string) (kept []string) {
	for _, place := range places {
		if place != "" && !slices.ContainsFunc(kept, func(other string) bool { return h.samePlace(other, place) }) {
			kept = append(kept, place)
		}
	}
	return kept
}

func (h Host) samePlace(a, b string) bool {
	return a == b || h.windows() && strings.EqualFold(a, b)
}

// errTooMuch says that a list is longer than a reader takes.
var errTooMuch = errors.New("the list is too long")

// errNotAFile says that the place of a list has something else than an ordinary file.
var errNotAFile = errors.New("it is no ordinary file")

// readIn reads a file below root and never more than limit. os.Root follows no link that leaves the folder.
func readIn(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotAFile
	}
	if info.Size() > limit {
		return nil, errTooMuch
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errTooMuch
	}
	return data, err
}

// readFile is readIn for one file that a tool names by its whole place.
func readFile(place string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(place))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readIn(root, filepath.Base(place), limit)
}

// listIn gives the entries of a folder below root, or errTooMuch when it has more than MaxEntries.
func listIn(root *os.Root, name string) ([]fs.DirEntry, error) {
	folder, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	entries, err := folder.ReadDir(MaxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > MaxEntries {
		return nil, errTooMuch
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// hasEntries says that a folder is there and holds something.
func hasEntries(place string) bool {
	if place == "" {
		return false
	}
	folder, err := os.Open(place)
	if err != nil {
		return false
	}
	defer folder.Close()
	names, _ := folder.Readdirnames(1)
	return len(names) > 0
}

func isFile(place string) bool {
	info, err := os.Stat(place)
	return err == nil && info.Mode().IsRegular()
}

func isFolder(place string) bool {
	info, err := os.Stat(place)
	return err == nil && info.IsDir()
}

// inNixStore says that Nix made what is at place, so that it is a package and no addition.
func inNixStore(place string) bool {
	real, err := filepath.EvalSymlinks(place)
	return err == nil && strings.HasPrefix(path.Clean(filepath.ToSlash(real)), "/nix/store/")
}
