// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// shippedFile is a file that a shipped module brings to Linux.
type shippedFile struct {
	module, inSave, text string
	below                string // its path in the folder that the module declares
	crossing             modules.Crossing
}

// shippedFiles gives one file for each place on Linux that the catalogue names in an across entry.
func shippedFiles(t *testing.T) (catalog map[string]*modules.Module, files []shippedFile) {
	t.Helper()
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		seen, app := map[string]bool{}, strings.TrimPrefix(id, "apps.")
		for _, crossing := range catalog[id].Crossings(modules.PlatformLinux) {
			if seen[crossing.Place] {
				continue // a second place on Windows
			}
			seen[crossing.Place] = true
			file := shippedFile{module: id, crossing: crossing, inSave: bundle.PortableSource(bundle.SavedSource(crossing.Restore.Source, "configs/"+app))}
			if name := path.Base(file.inSave); !strings.Contains(name, ".") {
				file.below = "/" + fileIn(app, name+"/")
			}
			file.text = "saved " + file.inSave
			files = append(files, file)
		}
	}
	if len(files) < 190 {
		t.Fatalf("only %d files", len(files))
	}
	return catalog, files
}

// saveWithFiles writes a save of the system from with files, in the form that a save there has.
func saveWithFiles(t *testing.T, from string, files []shippedFile) string {
	t.Helper()
	var entries []manifest.RestoreEntry
	saved := map[string]string{}
	for _, file := range files {
		entry := file.crossing.On(from)
		target := entry.Target
		if from == modules.PlatformLinux {
			target = modules.TargetPlace(target)
		}
		entries = append(entries, manifest.RestoreEntry{Type: entry.Type, Source: "./" + file.inSave, Target: target, Backup: entry.Backup, Optional: entry.Optional, Exclude: entry.Exclude, FromModule: file.module})
		saved[file.inSave+file.below] = file.text
	}
	restore, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	save := writeTempManifest(t, `{"version":1,"name":"shipped","captureOs":"`+from+`","apps":[],"restore":`+string(restore)+`}`)
	putHome(t, filepath.Dir(save), saved)
	return save
}

var ofFlatpak = regexp.MustCompile(`^~/\.var/app/[^/]+/`)

// placeIn gives the place of file below the home folder of linuxHost, in the Flatpak of its app or
// outside of it.
func (file shippedFile) placeIn(flatpak bool) string {
	place := file.crossing.Place
	if !flatpak && ofFlatpak.MatchString(place) {
		place = ofFlatpak.ReplaceAllString(place, "")
		if rest, found := strings.CutPrefix(place, "config/"); found {
			place = "${xdg.config}/" + rest
		} else if rest, found := strings.CutPrefix(place, "data/"); found {
			place = "${xdg.data}/" + rest
		}
	}
	return strings.NewReplacer("${xdg.config}/", "settings/", "${xdg.data}/", ".local/share/", "~/", "").Replace(place) + file.below
}

// A file goes on Linux the same way whatever system its save is from: to the copy of its app that is
// here, while that app is closed and was started where that matters. restore looks at no app, so it
// writes none of them and names each app.
func TestEveryShippedFileHasOneWayOnLinux(t *testing.T) {
	catalog, files := shippedFiles(t)
	var apps []string
	packages, started := map[string]bool{}, map[string]string{}
	older, running := map[string]string{}, []string{}
	waits := map[string]bool{"apps.libreoffice": true}
	for _, id := range slices.Compact(mapped(files, func(file shippedFile) string { return file.module })) {
		apps = append(apps, strings.TrimPrefix(id, "apps."))
		m := catalog[id]
		if names := m.Platforms[modules.PlatformLinux].Equivalents["dnf"]; len(names) > 0 {
			packages[names[0]] = true
		}
		running = append(running, m.ProcessNames(modules.PlatformLinux)...)
		for place, file := range m.PortableSettingsOlderFiles {
			if !slices.ContainsFunc(slices.Collect(maps.Values(m.PortableSettings)), func(def modules.PortableSettingDef) bool {
				own, _ := m.OlderSettings(def.Targets[modules.PlatformLinux].File)
				return own == place
			}) {
				continue
			}
			text := "older"
			if file.Key != "" {
				text = "[" + file.Section + "]\n" + file.Key + "=1\n"
			}
			older[file.File], waits[id] = text, true
		}
	}
	const officeOptions = "libreoffice/4/user/" + optionsOfLibreOffice
	started[".var/app/org.libreoffice.LibreOffice/config/"+officeOptions] = optionsAfterFirstStart
	started["settings/"+officeOptions] = optionsAfterFirstStart
	if len(waits) < 2 {
		t.Fatalf("only %v have to start first", waits)
	}
	all := func(t *testing.T) string { return linuxWith(t, catalog, apps...) }

	for name, state := range map[string]struct {
		use    func(t *testing.T) string
		before map[string]string
		// comes says for a module why its files do not come, and whether its copy is the Flatpak.
		comes func(m *modules.Module) (reason planner.ResolutionReason, flatpak bool)
	}{
		"no app is there": {func(t *testing.T) string { return linuxWith(t, catalog) }, started,
			func(*modules.Module) (planner.ResolutionReason, bool) { return planner.ReasonTargetNotDetected, false }},
		"each app is there as its module installs it": {all, started,
			func(*modules.Module) (planner.ResolutionReason, bool) { return "", true }},
		"each app is there as a package": {func(t *testing.T) string { return linuxHost{catalog: catalog, installed: packages}.use(t) }, started,
			func(m *modules.Module) (planner.ResolutionReason, bool) {
				if len(m.Platforms[modules.PlatformLinux].Equivalents[string(distro.DNF)]) == 0 {
					return planner.ReasonTargetNotDetected, false
				}
				return "", false
			}},
		"each app runs": {func(t *testing.T) string {
			home := all(t)
			settingProcesses = processes(running...)
			return home
		}, started, func(m *modules.Module) (planner.ResolutionReason, bool) {
			if m.PortableSettingsRequireAppClosed {
				return planner.ReasonAppRunning, true
			}
			return "", true
		}},
		"no app was started": {all, older, func(m *modules.Module) (planner.ResolutionReason, bool) {
			if waits[m.ID] {
				return planner.ReasonFirstStartNeeded, true
			}
			return "", true
		}},
	} {
		for _, from := range []string{modules.PlatformWindows, modules.PlatformLinux} {
			t.Run(name+"/from "+from, func(t *testing.T) {
				home := state.use(t)
				save := saveWithFiles(t, from, files)
				putHome(t, home, state.before)
				before := readTree(t, home)

				raw, e := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true})
				if e != nil {
					t.Fatalf("restore: %+v", e)
				}
				if after := readTree(t, home); !maps.Equal(before, after) {
					t.Errorf("restore wrote %v", slices.Sorted(maps.Keys(after)))
				}
				var said string
				for _, w := range raw.(*RestoreData).Warnings {
					if w.Code == WarningConfigNotCarried && strings.Contains(w.Message, "apply finds the app") {
						said = w.Message
					}
				}
				for _, app := range apps {
					if !strings.Contains(said, catalog["apps."+app].DisplayName) {
						t.Errorf("restore does not say that it leaves %s to apply: %q", app, said)
					}
				}

				raw, e = RunApply(ApplyFlags{Manifest: save, EnableRestore: true})
				if e != nil {
					t.Fatalf("apply: %+v", e)
				}
				applied := raw.(*ApplyResult)
				want := maps.Clone(before)
				for _, file := range files {
					reason, flatpak := state.comes(catalog[file.module])
					if reason == "" {
						want[file.placeIn(flatpak)] = file.text
					}
					if got := resolutionOf(applied, file.module); reason != "" && got != string(reason) || reason == "" && got != "restored" {
						t.Errorf("%s: %q, want %q", file.module, got, reason)
					}
				}
				got := readTree(t, home)
				for place, text := range want {
					if got[place] != text {
						t.Errorf("%s has %q, want %q", place, got[place], text)
					}
					delete(got, place)
				}
				if len(got) != 0 {
					t.Errorf("more files: %v", slices.Sorted(maps.Keys(got)))
				}
				if len(applied.Staying) != 0 {
					t.Errorf("stays %+v", applied.Staying)
				}
				if maps.Equal(want, before) {
					return
				}
				if _, e := RunRevert(RevertFlags{}); e != nil {
					t.Fatalf("revert: %+v", e)
				}
				if after := readTree(t, home); !maps.Equal(before, after) {
					t.Errorf("the undo left %v", slices.Sorted(maps.Keys(after)))
				}
			})
		}
	}
}

func mapped[T, U any](all []T, each func(T) U) (out []U) {
	for _, one := range all {
		out = append(out, each(one))
	}
	return out
}
