// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The expected paths are independent of the catalogue used by the engine.
func TestShippedWindowsCaptureOnLinux(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	catalog, _, err := modules.GetCatalogWithDiagnostics(root)
	if err != nil {
		t.Fatal(err)
	}
	alternatives, err := os.ReadFile(filepath.Join(root, "catalog", "alternatives.json"))
	if err != nil {
		t.Fatal(err)
	}
	type crossingFiles struct {
		source map[string]string
		target map[string]string
	}
	files := map[string]crossingFiles{}
	for _, row := range shippedCrossings {
		f := files[row.app]
		if f.source == nil {
			f = crossingFiles{map[string]string{}, map[string]string{}}
		}
		names := strings.Fields(row.names)
		if !strings.HasSuffix(row.windows, `\`) {
			names = []string{row.names}
		}
		for _, name := range names {
			source, target := row.windows, row.linux
			base := strings.TrimSuffix(name, "/")
			if strings.HasSuffix(source, `\`) {
				source += base
			}
			if strings.HasSuffix(target, "/") {
				target += base
			}
			if strings.HasSuffix(name, "/") || strings.HasPrefix(name, "documents-") {
				child := fileIn(row.app, name)
				source += `\` + child
				target += "/" + child
			}
			body := "invented preference " + name + "\n"
			f.source[source], f.target[target] = body, body
		}
		files[row.app] = f
	}
	for id, mod := range catalog {
		if len(mod.CrossingsBetween(modules.PlatformWindows, modules.PlatformLinux)) > 0 && files[strings.TrimPrefix(id, "apps.")].source == nil {
			t.Errorf("%s has no fixture for its Linux destinations", id)
		}
	}
	apps := slices.Sorted(maps.Keys(files))
	run := func(t *testing.T, apps []string) {
		t.Helper()
		home := linuxWithPackages(t, catalog, distro.Release{ID: "fedora", Manager: distro.DNF}, apps...)
		writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "catalog/alternatives.json", string(alternatives))
		var installedRef string
		if len(apps) > 1 {
			backend, err := newFlatpakDriverFn()
			if err != nil {
				t.Fatal(err)
			}
			for _, app := range apps {
				linux := catalog["apps."+app].Platforms[modules.PlatformLinux]
				if linux.Install.Driver == "flatpak" && linux.Class == "exact" {
					installedRef = linux.Install.Ref
					delete(backend.(*fakeBrewDriver).installed, installedRef)
					break
				}
			}
			if installedRef == "" {
				t.Fatal("the catalogue has no exact Flatpak crossing")
			}
		}
		source, want := map[string]string{}, map[string]string{}
		for _, app := range apps {
			maps.Copy(source, files[app].source)
			maps.Copy(want, files[app].target)
		}
		file, choices := shippedWindowsSave(t, catalog, apps, source)
		before := map[string]string{}
		for i, name := range slices.Sorted(maps.Keys(want)) {
			if i%2 == 0 {
				before[name] = "earlier\r\n"
			}
		}
		if slices.Contains(apps, "libreoffice") { // its files wait for the first start of the app
			options := ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/" + optionsOfLibreOffice
			before[options], want[options] = optionsAfterFirstStart, optionsAfterFirstStart
		}
		putHome(t, home, before)
		apply := func() *ApplyResult {
			t.Helper()
			raw, err := RunApply(ApplyFlags{Manifest: file, Choices: choices, EnableRestore: true})
			if err != nil {
				t.Fatalf("apply: %+v", err)
			}
			result := raw.(*ApplyResult)
			if sum := result.Summary; sum.Total != len(result.Actions) || sum.Total != sum.Success+sum.Skipped+sum.Failed {
				t.Errorf("summary %+v for %d actions", sum, len(result.Actions))
			}
			return result
		}
		applied := apply()
		if got := readTree(t, home); !maps.Equal(got, want) {
			for _, name := range slices.Sorted(maps.Keys(want)) {
				if got[name] != want[name] {
					t.Errorf("%s = %q, want %q", name, got[name], want[name])
				}
			}
			for name := range got {
				if _, ok := want[name]; !ok {
					t.Errorf("unexpected file %s", name)
				}
			}
		}
		if t.Failed() {
			t.FailNow()
		}
		for _, item := range applied.RestoreItems {
			if item.Status != "restored" {
				t.Errorf("first apply: %+v", item)
			}
		}
		// Check writes independently of the reported status.
		old := time.Unix(100, 0)
		for name := range want {
			if err := os.Chtimes(filepath.Join(home, name), old, old); err != nil {
				t.Fatal(err)
			}
		}
		again := apply()
		for _, item := range again.RestoreItems {
			if item.Status == "restored" || item.BackupCreated {
				t.Errorf("second apply: %+v", item)
			}
		}
		for name := range want {
			info, err := os.Stat(filepath.Join(home, name))
			if err != nil || !info.ModTime().Equal(old) {
				t.Errorf("second apply touched %s: %v, %v", name, info, err)
			}
		}
		if installedRef != "" {
			if applied.StateRunID == "" {
				t.Fatal("the package install created no rollback run")
			}
			raw, err := RunRollback(RollbackFlags{RunID: applied.StateRunID, Confirm: true, EnableRestore: true})
			if err != nil {
				t.Fatalf("rollback: %+v", err)
			}
			if removed := raw.(*RollbackResult).RemovedRefs; !slices.Equal(removed, []string{installedRef}) {
				t.Errorf("rollback removed %v, want %s", removed, installedRef)
			}
			if got := readTree(t, home); !maps.Equal(got, want) {
				t.Error("package rollback changed restored files")
			}
		}
		edited := slices.Sorted(maps.Keys(want))[0]
		const newer = "newer local preference\x00\r\n"
		putFile(t, filepath.Join(home, edited), newer)
		raw, err := RunRevert(RevertFlags{})
		if err != nil {
			t.Fatalf("revert: %+v", err)
		}
		reverted := raw.(*RevertData)
		if reverted.RevertCount != len(reverted.Results) || reverted.BackupLocation == nil {
			t.Fatalf("revert count %d, rows %d, backup %v", reverted.RevertCount, len(reverted.Results), reverted.BackupLocation)
		}
		found := false
		for _, data := range readTree(t, *reverted.BackupLocation) {
			found = found || data == newer
		}
		if !found {
			t.Error("revert did not back up the newer file")
		}
		if after := readTree(t, home); !maps.Equal(after, before) {
			t.Errorf("revert left %v, want %v", after, before)
		}
	}
	for _, app := range apps {
		t.Run(app, func(t *testing.T) { run(t, []string{app}) })
	}
	t.Run("together", func(t *testing.T) { run(t, apps) })
	t.Run("write refusal", testCrossingAnswersForMixedApply)
}

func shippedWindowsSave(t *testing.T, catalog map[string]*modules.Module, apps []string, source map[string]string) (string, string) {
	t.Helper()
	windows := t.TempDir()
	pathOnDisk := func(name string) string {
		return filepath.Join(windows, filepath.FromSlash(strings.ReplaceAll(name, `\`, "/")))
	}
	for name, content := range source {
		putHome(t, windows, map[string]string{filepath.ToSlash(strings.ReplaceAll(name, `\`, "/")): content})
	}
	mf := manifest.Manifest{Version: 1, Name: "Windows save", CaptureOS: "windows", Apps: []manifest.App{}}
	var candidates []*modules.Module
	choices := struct {
		Version int                        `json:"version"`
		Target  string                     `json:"target"`
		Apps    map[string]map[string]bool `json:"apps"`
	}{1, "linux", map[string]map[string]bool{}}
	for _, app := range apps {
		mod := *catalog["apps."+app]
		capture := *mod.Capture
		capture.Files = slices.Clone(capture.Files)
		for i := range capture.Files {
			// Only the capture-side path lookup is simulated. The saved restore
			// entries keep their Windows paths and the writer chooses their layout.
			capture.Files[i].Source = pathOnDisk(capture.Files[i].Source)
		}
		mod.Capture = &capture
		candidates = append(candidates, &mod)
		ref := mod.Matches.Winget[0]
		mf.Apps = append(mf.Apps, manifest.App{ID: app, Refs: map[string]string{"windows": ref}})
		choices.Apps["winget:"+ref] = map[string]bool{"allowLossy": true}
		if linux := mod.Platforms[modules.PlatformLinux]; linux.Install.RequiresUnfree {
			choices.Apps["winget:"+ref]["allowUnfree"] = true
		}
	}
	encode := func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	save := filepath.Join(t.TempDir(), "capture.endstate")
	_, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: writeTempManifest(t, encode(mf)), OutputPath: save, OS: "windows",
		Modules: candidates, OmitMachineName: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := bundle.ExtractBundle(save)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(file)) })
	return file, writeTempManifest(t, encode(choices))
}

// The package outcome and the result of each configuration write are independent.
func testCrossingAnswersForMixedApply(t *testing.T) {
	home := linuxHost{catalog: inventedCatalog(t), flatpak: true, nix: true}.use(t)
	const (
		registry     = `{"type":"registry-set","key":"HKCU\\Software\\Fixture","valueName":"Mode","valueType":"REG_SZ","data":"invented"}`
		viewerConfig = "folder=Z:/Invented/Tools\r\n"
	)
	file := saveFromWindows(t, paintApp, strings.Join([]string{savedKeys, savedBrushes, savedViewer, registry}, ","), "", "")
	putHome(t, filepath.Dir(file), map[string]string{
		"configs/paint/keys.ini": "[View]\r\nfolder=Z:\\Invented\\Tools\r\n",
		"configs/viewer/config":  viewerConfig,
	})
	if err := os.Rename(filepath.Join(filepath.Dir(file), "configs/paint/brushes/round.brush"), filepath.Join(filepath.Dir(file), "configs/paint/brushes/Round.Brush")); err != nil {
		t.Fatal(err)
	}
	// A real write refusal, rather than a failure injected into the reporter.
	keysDir := filepath.Join(home, filepath.Dir(paintKeys))
	if err := os.MkdirAll(keysDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(keysDir, 0o700) })
	if err := os.Chmod(keysDir, 0o500); err != nil {
		t.Fatal(err)
	}
	if f, err := os.CreateTemp(keysDir, "probe"); err == nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		t.Skip("the test process can write to a read-only folder")
	} else if !os.IsPermission(err) {
		t.Fatal(err)
	}
	raw, err := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
	if err != nil {
		t.Fatalf("apply: %+v", err)
	}
	got := raw.(*ApplyResult)
	var keysFailed bool
	for _, item := range got.RestoreItems {
		if item.Target == filepath.Join(home, paintKeys) {
			keysFailed = item.Status == "failed" && strings.Contains(strings.ToLower(item.Error), "permission denied")
		}
	}
	if !keysFailed || got.Outcome != "partial" {
		t.Fatalf("the refusal was not reported: %+v, %s", got.RestoreItems, got.Outcome)
	}
	if have := readTree(t, home); !maps.Equal(have, map[string]string{
		paintData + "brushes/Round.Brush": "round",
		"settings/viewer/config":          viewerConfig,
	}) {
		t.Errorf("independent files: %v", have)
	}
	if sum := got.ConfigResolutionSummary; sum.Total != len(got.ConfigResolutions) || sum.Failed != 1 {
		t.Errorf("config summary %+v and rows %+v", sum, got.ConfigResolutions)
	}
	if len(got.Staying) != 1 || got.Staying[0].Path != `HKCU\Software\Fixture\Mode` || got.Staying[0].Reason != manifest.StaysNoPlace {
		t.Errorf("registry result: %+v", got.Staying)
	}
	var warnings []CommandWarning
	for _, warning := range got.Warnings {
		if warning.Code == WarningNamesOtherSystem {
			warnings = append(warnings, warning)
		}
	}
	if len(warnings) != 1 || warnings[0].Path != "configs/viewer/config" || warnings[0].Files != 1 || warnings[0].Line != 1 || strings.Contains(warnings[0].Message, "Invented") {
		t.Errorf("warnings about Windows paths: %+v", warnings)
	}
}
