// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package formertargets

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Whoever changes the targets of a module makes both files again, so that a save of a
// released version still comes back. This needs no tags.
func TestTheFormerTargetsFitTheModulesOfToday(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	recorded, err := ReadRecorded(root)
	if err != nil {
		t.Fatal(err)
	}
	former, err := modules.ReadFormerTargets(filepath.Join(root, FormerFile))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := modules.GetCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := LatestRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	if recorded, former, err = Derive(recorded, former, catalog, latest); err != nil {
		t.Fatal(err)
	}
	for name, want := range Files(recorded, former) {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			t.Errorf("%s does not fit the modules of today. Run: %s", filepath.ToSlash(name), Command)
		}
	}
}

func module(id string, targets ...string) *modules.Module {
	m := &modules.Module{ID: id}
	for _, target := range targets {
		m.Restore = append(m.Restore, modules.RestoreDef{Type: "copy", Target: target})
	}
	return m
}

func catalogOf(all ...*modules.Module) map[string]*modules.Module {
	catalog := map[string]*modules.Module{}
	for _, m := range all {
		catalog[m.ID] = m
	}
	return catalog
}

// A target that a module loses, or that another one takes over, becomes a former one with
// the release that had it. The next run changes nothing, and a target that comes back is
// no former one any more.
func TestDeriveKeepsWhatAModuleLoses(t *testing.T) {
	derive := func(recorded Recorded, former modules.FormerTargets, latest string, catalog map[string]*modules.Module) (Recorded, modules.FormerTargets) {
		t.Helper()
		recorded, former, err := Derive(recorded, former, catalog, latest)
		if err != nil {
			t.Fatal(err)
		}
		return recorded, former
	}
	before := catalogOf(module("apps.a", `%APPDATA%\A`, `%APPDATA%\A2`), module("apps.b", `%APPDATA%\B`))
	after := catalogOf(module("apps.a", `%appdata%/a\new.ini`), module("apps.b", `%APPDATA%\B`, "${windows.appdata}/A2"))
	recorded, former := derive(Recorded{Releases: []string{"1.0.0"}}, modules.FormerTargets{}, "1.0.0", before)
	if len(former.Modules) != 0 {
		t.Fatalf("former targets = %v, want none", former.Modules)
	}
	recorded, former = derive(recorded, former, "1.0.0", after)
	want := []modules.FormerTarget{
		{On: []string{"windows"}, Type: "copy", Target: `%APPDATA%\A`, Last: "1.0.0"},
		{On: []string{"windows"}, Type: "copy", Target: `%APPDATA%\A2`, Last: "1.0.0", Now: "apps.b"},
	}
	if got := former.Modules["apps.a"]; len(former.Modules) != 1 || !slices.EqualFunc(got, want, func(a, b modules.FormerTarget) bool { return slices.Equal(a.On, b.On) && equal(a, b) }) {
		t.Fatalf("former targets = %+v, want %+v", former.Modules, want)
	}
	files := Files(recorded, former)
	recorded, former = derive(recorded, former, "2.0.0", after)
	for name, content := range Files(recorded, former) {
		if !bytes.Equal(content, files[name]) {
			t.Errorf("a second run changes %s", name)
		}
	}
	if _, former = derive(recorded, former, "2.0.0", before); slices.ContainsFunc(former.Modules["apps.a"], func(f modules.FormerTarget) bool { return f.Last == "1.0.0" }) {
		t.Errorf("former targets = %+v, want no target that is back", former.Modules)
	}
}

func TestDeriveRefusesAPlaceOfManyAppsAndAnIdleException(t *testing.T) {
	recorded, _, err := Derive(Recorded{}, modules.FormerTargets{}, catalogOf(module("apps.a", "~/.config")), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = Derive(recorded, modules.FormerTargets{}, catalogOf(module("apps.a")), "1.0.0"); err == nil || !strings.Contains(err.Error(), "many apps share") {
		t.Errorf("error = %v, want one for a place of many apps", err)
	}
	idle := modules.FormerTargets{Exceptions: []modules.FormerException{{Module: "apps.a", Target: "~/.a"}}}
	if _, _, err = Derive(Recorded{}, idle, catalogOf(module("apps.a", "~/.a")), "1.0.0"); err == nil {
		t.Error("an exception for a target that the module still has is no error")
	}
}

// An exception can name a registry key below a target that the module still has, when the capture
// leaves the key out too. Any other key of that target is an idle exception.
func TestDeriveTakesAnExceptionForAWithheldKey(t *testing.T) {
	const target = `HKCU\Software\Example\App`
	mod := module("apps.a")
	mod.Restore = []modules.RestoreDef{{Type: "registry-import", Source: "./payload/apps/a/a.reg", Target: target}}
	mod.Secrets = &modules.SecretsDef{RegistryKeys: []string{target + `\Known`, `HKCU\Software\Example\Beside`}}
	for key, taken := range map[string]bool{
		target + `\Known`: true, `hkcu\software\example\APP\known`: true, target + `\Known\Below`: true,
		target + `\Sessions`: false, target: false, `HKCU\Software\Example\Beside`: false,
	} {
		former := modules.FormerTargets{Exceptions: []modules.FormerException{{Module: "apps.a", Target: key, Reason: "It is a list."}}}
		if _, _, err := Derive(Recorded{}, former, catalogOf(mod), "1.0.0"); (err == nil) != taken {
			t.Errorf("%s: error = %v, want it taken: %v", key, err, taken)
		}
	}
}

// A save on Linux has the files that a module names a place for there. A place that changes
// later stays the module's own, so an older save keeps its owner.
func TestDeriveKeepsAPlaceOfASaveOnLinux(t *testing.T) {
	with := func(place string) map[string]*modules.Module {
		m := module("apps.a", `%APPDATA%\A\keys.ini`)
		m.Restore[0].Source = "./payload/apps/a/keys.ini"
		m.Capture = &modules.CaptureDef{Files: []modules.CaptureFile{{Source: `%APPDATA%\A\keys.ini`, Dest: "apps/a/keys.ini", Across: map[string]string{"linux": place}}}}
		return catalogOf(m)
	}
	recorded, former, err := Derive(Recorded{Releases: []string{"1.0.0"}}, modules.FormerTargets{}, with("${xdg.config}/a/keys.ini"), "1.0.0")
	if err != nil || len(former.Modules) != 0 {
		t.Fatalf("former targets = %v, %v", former.Modules, err)
	}
	_, former, err = Derive(recorded, former, with("${xdg.config}/a/new/keys.ini"), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := former.Modules["apps.a"]; len(got) != 1 || got[0].Target != "~/.config/a/keys.ini" || !slices.Equal(got[0].On, []string{"linux"}) || got[0].Last != "1.0.0" {
		t.Errorf("former targets = %+v", got)
	}
}
