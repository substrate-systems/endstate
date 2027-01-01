// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// CopyInUse is the one copy of an app whose settings a save takes.
type CopyInUse struct {
	App manifest.App
	// Beside is another installed copy with settings files of its own, which stay behind.
	Beside *manifest.App
	// Files is how many settings files of the module the copy has.
	Files int
}

// ChooseCopy gives the copy of m's app whose settings a save on Linux takes, among apps, the match views
// of what is installed. It is the one answer for the preferences and for the whole files of the app: the
// copy with more of the files that the module reads, and the Flatpak before another one that has as
// many. A file that the copy cannot read, or has yet to take over from an older one, counts for nothing.
// It has no answer without a copy whose files Endstate knows.
func ChooseCopy(home string, m *modules.Module, apps []manifest.App) (use CopyInUse, ok bool) {
	var chosen map[string]bool
	var others []manifest.App
	var theirs []map[string]bool
	for _, app := range apps {
		if !app.Installed || !Packaged(m, app, modules.PlatformLinux) {
			continue
		}
		files, known := settingsFiles(home, m, app)
		if !known {
			continue
		}
		if !ok || len(files) > use.Files || len(files) == use.Files && isFlatpak(app) && !isFlatpak(use.App) {
			if ok {
				others, theirs = append(others, use.App), append(theirs, chosen)
			}
			use, chosen, ok = CopyInUse{App: app, Files: len(files)}, files, true
			continue
		}
		others, theirs = append(others, app), append(theirs, files)
	}
	for i, files := range theirs {
		for file := range files {
			if !chosen[file] {
				use.Beside = &others[i]
			}
		}
	}
	return use, ok
}

// settingsFiles gives the files with settings of m that app, a copy of its app, has on this computer:
// those of its preferences, and those that a save on Linux takes whole.
func settingsFiles(home string, m *modules.Module, app manifest.App) (files map[string]bool, known bool) {
	files = map[string]bool{}
	add := func(file string) {
		if base, name, err := locate(home, file); err == nil && present(home, file) {
			files[filepath.Join(base, filepath.FromSlash(name))] = true
		}
	}
	if form := m.SavedOn(modules.PlatformLinux); form != nil {
		for _, file := range form.Capture.Files {
			at, ok := FilePlace(m, app, modules.PlatformLinux, file.Source)
			if !ok {
				return nil, false
			}
			add(strings.TrimPrefix(at, "~/"))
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
		if waits, err := p.waits(home); err == nil && !waits && p.readBy(versionOf(app)) {
			add(p.target.File)
		}
	}
	return files, known
}
