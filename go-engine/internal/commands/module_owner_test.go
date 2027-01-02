// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// aSuffix makes another package of the same program: a channel, a language or an edition.
type aSuffix struct{ ref, name string }

var suffixes = []aSuffix{{".PreRelease", " 26.8.0.1"}, {".de", " (de)"}, {".Enterprise", " Enterprise"}}

// useWholeCatalogue makes every command read the catalogue of this repository.
func useWholeCatalogue(t *testing.T) map[string]*modules.Module {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := modules.GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	root, load, place := resolveRepoRootFn, loadModuleCatalogFn, loadPlacementCatalogFn
	t.Cleanup(func() { resolveRepoRootFn, loadModuleCatalogFn, loadPlacementCatalogFn = root, load, place })
	resolveRepoRootFn = func() string { return repo }
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.FilterCatalogForPlatform(catalog, captureGOOSFn()), nil
	}
	return catalog
}

// ownPackages are the packages that a module names on goos.
func ownPackages(m *modules.Module, goos string) (apps []manifest.App) {
	add := func(driver, ref string) {
		apps = append(apps, manifest.App{ID: "app-of-the-file", DisplayName: m.DisplayName, Driver: driver, Refs: map[string]string{goos: ref}})
	}
	if goos == modules.PlatformWindows {
		for _, ref := range m.Matches.Winget {
			add("", ref)
		}
		for _, ref := range m.Matches.Chocolatey {
			add("chocolatey", ref)
		}
		return apps
	}
	if p := m.PlatformFor(goos); p != nil && p.Install != nil && p.Install.Driver != modules.NativeDriver {
		add(p.Install.Driver, p.Install.Ref)
	}
	return apps
}

// The settings of an app arrive with this app and with no other. That is so for each
// package of the catalogue and for a package of the same program that it does not name.
func TestTheSettingsOfEachAppArriveWithIt(t *testing.T) {
	for _, goos := range playedSystems() {
		t.Run(goos, func(t *testing.T) {
			newComputer(t, goos)
			was := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = was })
			captureGOOSFn = func() string { return goos }
			catalog := useWholeCatalogue(t)
			dir, count, arrived := t.TempDir(), 0, 0
			for _, id := range slices.Sorted(maps.Keys(catalog)) {
				if !strings.HasPrefix(id, "apps.") {
					continue
				}
				for _, app := range ownPackages(catalog[id], goos) {
					// A Mac plays each app with files of its own: they are few, and one of four can miss them all.
					p := catalog[id].PlatformFor(goos)
					own := goos == modules.PlatformDarwin && p != nil && len(p.Restore) > 0
					if count++; !played(count, 4) && !own {
						continue
					}
					suffix := suffixes[count%len(suffixes)]
					variant := app
					variant.Refs, variant.DisplayName = map[string]string{goos: app.Refs[goos] + suffix.ref}, app.DisplayName+suffix.name
					path := filepath.Join(dir, "saved.json")
					arrived += settingsArriveWithTheirApp(t, path, goos, id, app, count%10 == 0, true)
					settingsArriveWithTheirApp(t, path, goos, id, variant, false, false)
				}
			}
			if count < 20 || arrived == 0 {
				t.Errorf("%d packages for %s, and settings that arrive for %d", count, goos, arrived)
			}
		})
	}
}

// settingsArriveWithTheirApp checks a file with app and the settings of module beside an
// app that has nothing to do with them, and with alone also without that app. It gives 1
// when apply restores them on this system at all. Without each, it leaves out the runs
// that name one app: they ask for the owner in the same way as the run that names none.
func settingsArriveWithTheirApp(t *testing.T, path, goos, module string, app manifest.App, alone, each bool) (arrive int) {
	t.Helper()
	apply := func(only string) *ApplyResult {
		// The released desktop app names the modules of all rows.
		run, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, Only: only, RestoreFilter: module})
		if err != nil {
			t.Fatalf("%s %q: apply --only %q: %+v", app.Refs[goos], app.DisplayName, only, err)
		}
		return run.(*ApplyResult)
	}
	const other = "desktop-of-nobody"
	beside := manifest.App{ID: other, DisplayName: "Zzyzx", Refs: map[string]string{goos: "Zzyzx.Zzyzx"}}
	files := [][]manifest.App{{app, beside}}
	if alone {
		files = append(files, []manifest.App{app})
	}
	for _, apps := range files {
		raw, err := json.Marshal(map[string]any{"version": 1, "name": "fixture", "captureOs": goos, "apps": apps, "configModules": []string{module},
			"restore": []map[string]string{{"type": "copy", "source": "./configs/x/s.json", "target": "~/.s.json", "fromModule": module}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		what := fmt.Sprintf("%s %q (%s)", app.Refs[goos], app.DisplayName, module)
		all := runTargetPlan(t, PlanFlags{Manifest: path, Target: goos})
		if len(all.Modules) != 1 || !slices.Contains(all.Modules[0].AppIDs, app.ID) || slices.Contains(all.Modules[0].AppIDs, other) {
			t.Errorf("%s: plan says %+v", what, all.Modules)
		}
		// A file from Linux without a list of its own can lack settings that no save from there has.
		if slices.ContainsFunc(all.Warnings, func(w CommandWarning) bool {
			return goos != modules.PlatformLinux || w.Code != WarningSettingsFilesInPart
		}) {
			t.Errorf("%s: plan warns with %+v", what, all.Warnings)
		}
		if !each {
			continue
		}
		arrive = len(apply("").RestoreModulesAvailable)
		for _, a := range apps {
			want, wantRestored, says := 0, 0, []CommandWarning(nil)
			if a.ID == app.ID {
				want, wantRestored, says = 1, arrive, all.Warnings
			}
			plan := runTargetPlan(t, PlanFlags{Manifest: path, Target: goos, Only: a.ID})
			if len(plan.Modules) != want || len(plan.Warnings)+len(says) != 0 && !reflect.DeepEqual(plan.Warnings, says) {
				t.Errorf("%s: plan --only %s brings %+v and says %+v, want %+v", what, a.ID, plan.Modules, plan.Warnings, says)
			}
			if got := apply(a.ID); len(got.RestoreModulesAvailable) != wantRestored || slices.ContainsFunc(got.Warnings, leavesSettingsOut) {
				t.Errorf("%s: apply --only %s brings %+v and says %+v", what, a.ID, got.RestoreModulesAvailable, got.Warnings)
			}
		}
	}
	return arrive
}

func leavesSettingsOut(w CommandWarning) bool { return w.Code == WarningOnlySettingsLeftOut }

// The files that a run writes are those of the named apps, also when the package is a
// channel that the catalogue does not name, or when only the name of the app is known.
// No warning denies the owner.
func TestAVariantOfAnAppKeepsItsSettings(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	const file = `{"version":1,"name":"fixture","captureOs":"windows","apps":[
  {"id":"office-pre","displayName":"Example apps.one 26.8.0.1","refs":{"windows":"Example.One.PreRelease"}},
  {"id":"mail","displayName":"Example apps.folder","refs":{"windows":"Example.Folder.de"}},
  {"id":"tool","displayName":"Zzyzx","refs":{"windows":"Zzyzx.Zzyzx"}}],
  "configModules":["apps.one","apps.folder"],"restore":[
  {"type":"copy","source":"./configs/one/s.json","target":"~/.one.json","fromModule":"apps.one"},
  {"type":"copy","source":"./configs/folder/s.json","target":"~/.folder.json","fromModule":"apps.folder"}]}`
	const all = "apps.one,apps.folder"
	for _, c := range []struct {
		only, filter string
		want         []string
	}{
		{"", "", []string{"folder", "one"}},
		{"office-pre", "", []string{"one"}},
		{"office-pre", all, []string{"one"}},
		{"mail", "", []string{"folder"}},
		{"mail", all, []string{"folder"}},
		{"tool", "", nil},
		{"tool", all, nil},
		{"tool,office-pre", "apps.folder", nil},
		{"tool,apps.one", all, []string{"one"}},
	} {
		path := writeTempManifest(t, file)
		putHome(t, filepath.Dir(path), map[string]string{"configs/one/s.json": "{}", "configs/folder/s.json": "{}"})
		home := t.TempDir()
		setHome(t, home)
		raw, err := RunApply(ApplyFlags{Manifest: path, Only: c.only, RestoreFilter: c.filter, EnableRestore: true})
		if err != nil {
			t.Fatalf("--only %q --restore-filter %q: %+v", c.only, c.filter, err)
		}
		var got []string
		for _, name := range []string{"folder", "one"} {
			if _, err := os.Stat(filepath.Join(home, "."+name+".json")); err == nil {
				got = append(got, name)
			}
		}
		if out := leftOut(t, raw.(*ApplyResult).Warnings); !slices.Equal(got, c.want) || len(out) != 0 {
			t.Errorf("--only %q --restore-filter %q wrote %v and says that %v have no app, want %v", c.only, c.filter, got, out, c.want)
		}
	}
}
