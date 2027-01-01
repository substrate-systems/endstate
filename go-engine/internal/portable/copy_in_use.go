// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// maxSettingsFiles is how many settings files at one place of a copy are counted. More of them say nothing
// new about which copy a person uses.
const maxSettingsFiles = 5000

// CopyInUse is the one copy of an app whose settings a save takes.
type CopyInUse struct {
	App manifest.App
	// Beside is another installed copy, whose settings are not in the save.
	Beside *manifest.App
	// Alone is set when Beside has no settings file.
	Alone bool
	// Files is how many settings files of the module the copy has.
	Files int
}

// ChooseCopy gives the copy of m's app whose settings a save on Linux takes, among apps, the match views
// of what is installed. It is the one answer for the preferences and for the whole files of the app. Each
// copy has the files of its first start, and the one in use has more. So the copy with more settings files
// goes first, then the one whose newest file is newer, then the Flatpak. A file that the copy cannot read,
// or has yet to take over from an older one, counts for nothing. It has no answer without a copy whose
// files Endstate knows.
func ChooseCopy(home string, m *modules.Module, apps []manifest.App) (use CopyInUse, ok bool) {
	var copies []manifest.App
	var theirs []foundFiles
	best := 0
	for _, app := range apps {
		if !app.Installed || !Packaged(m, app, modules.PlatformLinux) {
			continue
		}
		files, known := settingsFiles(home, m, app)
		if !known {
			continue
		}
		copies, theirs = append(copies, app), append(theirs, files)
		switch order := cmp.Or(cmp.Compare(len(files), len(theirs[best])), files.newest().Compare(theirs[best].newest())); {
		case order > 0, order == 0 && isFlatpak(app) && !isFlatpak(copies[best]):
			best = len(copies) - 1
		}
	}
	if len(copies) == 0 {
		return use, false
	}
	use = CopyInUse{App: copies[best], Files: len(theirs[best])}
	for i := range copies {
		if i == best || use.Files == 0 {
			continue
		}
		own := len(theirs[i].without(theirs[best])) > 0
		// One with the same files, through a link, has the same settings.
		if own || len(theirs[i]) == 0 && use.Beside == nil {
			use.Beside, use.Alone = &copies[i], !own
		}
	}
	return use, true
}

// SettingsOfOtherCopies gives those modules of wanted with settings files on this computer that no copy of
// apps reads. It looks at every place where a copy of their app can keep them, and not only for an app without
// a known copy: a known one can be there unused, beside one that apps does not have. A file that an app of apps
// reads does not count, whatever module of catalog names it: two modules can name one place.
func SettingsOfOtherCopies(home string, apps []manifest.App, catalog map[string]*modules.Module, wanted []*modules.Module) (ids []string) {
	found := map[string]foundFiles{}
	boxes := sandboxes(home)
	for _, m := range wanted {
		files := foundFiles{}
		for _, app := range everyCopy(m) {
			look := lookup{early: true}
			if !isFlatpak(app) {
				look.boxes = boxes
			}
			more, _ := look.files(home, m, app)
			maps.Copy(files, more)
		}
		if len(files) > 0 {
			found[m.ID] = files
		}
	}
	if len(found) == 0 {
		return nil
	}
	taken := foundFiles{}
	for _, m := range catalog {
		for _, app := range apps {
			if app.Installed && Packaged(m, app, modules.PlatformLinux) {
				files, _ := lookup{early: true}.files(home, m, app)
				maps.Copy(taken, files)
			}
		}
	}
	for id, files := range found {
		if len(files.without(taken)) > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// everyCopy gives an app for each kind of copy of m's app on Linux whose places are known: the one that
// the module installs, and for a Flatpak also a package.
func everyCopy(m *modules.Module) []manifest.App {
	p := m.PlatformFor(modules.PlatformLinux)
	if p == nil || p.Install == nil {
		return nil
	}
	app := manifest.App{Installed: true, Driver: p.Install.Driver, Refs: map[string]string{modules.PlatformLinux: p.Install.Ref}}
	if !isFlatpak(app) {
		return []manifest.App{app}
	}
	packaged := app
	packaged.Copy.Package = modules.PackageIdentity(modules.PlatformLinux, app.Driver, p.Install.Ref) // a name of the module
	return []manifest.App{app, packaged}
}

// foundFiles are settings files by their place on the disk, with the time of their last change.
type foundFiles map[string]time.Time

func (files foundFiles) newest() (at time.Time) {
	for _, changed := range files {
		if changed.After(at) {
			at = changed
		}
	}
	return at
}

// without gives the files that are not in others.
func (files foundFiles) without(others foundFiles) foundFiles {
	left := maps.Clone(files)
	maps.DeleteFunc(left, func(file string, _ time.Time) bool { _, both := others[file]; return both })
	return left
}

// add takes up the files at path: path itself, or each file in it that takes says yes to, by its path in
// the folder. A link counts as the file that it leads to. What cannot be read counts for nothing. The limit is
// for each path by itself, so that two looks at one folder always find the same files.
func (files foundFiles) add(path string, takes func(inside string, size int64) bool) {
	if _, err := os.Lstat(path); err != nil {
		return // as most places are not there
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return
	}
	seen, taken := 0, 0
	_ = filepath.WalkDir(root, func(at string, entry fs.DirEntry, err error) error {
		if seen++; seen > 4*maxSettingsFiles || taken >= maxSettingsFiles {
			return filepath.SkipAll
		}
		if err != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		inside, _ := filepath.Rel(root, at)
		if inside == "." {
			inside = ""
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if at, err = filepath.EvalSymlinks(at); err != nil {
				return nil
			}
		}
		if info, err := os.Stat(at); err == nil && info.Mode().IsRegular() && takes(filepath.ToSlash(inside), info.Size()) {
			files[at] = info.ModTime()
			taken++
		}
		return nil
	})
}

// settingsFiles gives the files with settings of m that app, a copy of its app, has on this computer:
// those of its preferences, and those that a save on Linux takes whole. A folder is the files in it that
// a save takes, and an empty one is nothing.
func settingsFiles(home string, m *modules.Module, app manifest.App) (files foundFiles, known bool) {
	return lookup{}.files(home, m, app)
}

// sandbox has the folders that stand for the person's own ones in an app that runs apart from the system.
type sandbox struct{ config, data, home string }

// inPlace is no sandbox: each file is at its own place.
var inPlace = sandbox{config: xdgConfig, data: xdgData}

// place gives the place of file, a path of placement, in the sandbox.
func (box sandbox) place(file string) string {
	if file == "" {
		return ""
	}
	if rest, found := strings.CutPrefix(file, xdgConfig); found {
		return box.config + rest
	}
	if rest, found := strings.CutPrefix(file, xdgData); found {
		return box.data + rest
	}
	return box.home + file
}

// sandboxes gives those of the Flatpaks and the snaps that have a folder in home. The folder is what counts,
// not the ID: nobody has a list of every Flatpak and snap of an app.
func sandboxes(home string) (all []sandbox) {
	for _, kind := range []struct{ folder, inside, config, data string }{
		{".var/app", "", "config/", "data/"},
		{"snap", "current", ".config/", ".local/share/"}, // a link to the folder of the revision in use
		{"snap", "common", ".config/", ".local/share/"},
		{".snap/data", "current", ".config/", ".local/share/"},
	} {
		apps, _ := os.ReadDir(filepath.Join(home, kind.folder))
		for _, app := range apps {
			at := path.Join(kind.folder, app.Name(), kind.inside)
			if revision, err := os.Readlink(filepath.Join(home, at)); err == nil && kind.inside != "" && filepath.IsLocal(revision) {
				at = path.Join(kind.folder, app.Name(), filepath.ToSlash(revision))
			}
			if info, err := os.Stat(filepath.Join(home, at)); err == nil && info.IsDir() {
				all = append(all, sandbox{config: at + "/" + kind.config, data: at + "/" + kind.data, home: at + "/"})
			}
		}
	}
	return all
}

// lookup says what of a copy counts beside the files that it reads itself.
type lookup struct {
	// early also counts a preference that the version of the copy does not read, or that waits in an older file.
	early bool
	boxes []sandbox // the same places in these count too
}

// files is settingsFiles for look.
func (look lookup) files(home string, m *modules.Module, app manifest.App) (files foundFiles, known bool) {
	files = foundFiles{}
	everywhere := append([]sandbox{inPlace}, look.boxes...)
	add := func(file string, takes func(inside string, size int64) bool) {
		if base, name, err := locate(home, file); err == nil {
			files.add(filepath.Join(base, filepath.FromSlash(name)), takes)
		}
	}
	if form := m.SavedOn(modules.PlatformLinux); form != nil {
		saved := bundle.FileOfASave(m, m.Crossings(modules.PlatformLinux), modules.PlatformLinux)
		for _, file := range form.Capture.Files {
			at, ok := FilePlace(m, app, modules.PlatformLinux, file.Source)
			if !ok {
				return nil, false
			}
			for _, box := range everywhere {
				add(box.place(strings.TrimPrefix(at, "~/")), func(inside string, size int64) bool {
					return saved(path.Join(file.Source, inside), size)
				})
			}
			known = true
		}
	}
	for _, def := range m.PortableSettings {
		target, here := def.Targets[modules.PlatformLinux]
		if !here || target.File == "" {
			continue
		}
		p, ok := place(m, app, modules.PlatformLinux, target)
		if !ok {
			return nil, false
		}
		known = true
		for _, box := range everywhere {
			at := p
			for _, file := range []*string{&at.target.File, &at.own, &at.older.File, &at.older.Former} {
				*file = box.place(*file)
			}
			waits, err := at.waits(home)
			counts := []string{at.target.File}
			switch {
			case look.early && (waits || err != nil):
				counts = append(counts, at.older.File, at.older.Former)
			case look.early:
			case err != nil || waits || !at.readBy(versionOf(app)):
				continue
			}
			for _, file := range counts {
				if file != "" {
					add(file, func(string, int64) bool { return true })
				}
			}
		}
	}
	return files, known
}
