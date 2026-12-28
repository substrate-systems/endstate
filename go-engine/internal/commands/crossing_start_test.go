// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// The files of another system wait while the app still has to take over the settings file of
// its older version, because the app does that only while its new folder has none.
func TestFilesFromAnotherSystemWaitForAnOlderFile(t *testing.T) {
	const older = ".local/share/paint-1/keys.ini"
	catalog := inventedCatalog(t, `"secrets": {`, `"portableSettingsOlderFiles": { "`+paintKeys+`": { "file": "`+older+`" } }, "secrets": {`)
	const flatpak, personal = paintData + "brushes/round.brush", ".local/share/paint/brushes/round.brush"
	rpm := map[string]bool{"paint": true}
	for name, state := range map[string]struct {
		linuxHost
		there []string // files on this computer
		waits bool
		place string // of the brush that comes, now or after the start
		makes string // the settings file that the app makes at its start
	}{
		"nothing of an older version":        {linuxHost: linuxHost{flatpak: true}, place: flatpak},
		"the Flatpak did not start yet":      {linuxHost: linuxHost{flatpak: true}, there: []string{older}, waits: true, place: flatpak, makes: paintKeys},
		"the Flatpak has its own file":       {linuxHost: linuxHost{flatpak: true}, there: []string{older, paintKeys}, place: flatpak},
		"a package did not start yet":        {linuxHost: linuxHost{installed: rpm}, there: []string{older, paintKeys}, waits: true, place: personal, makes: paintElsewhere},
		"a package has its own file":         {linuxHost: linuxHost{installed: rpm}, there: []string{older, paintElsewhere}, place: personal},
		"the app comes only in this run now": {there: []string{older}, waits: true, place: flatpak, makes: paintKeys},
	} {
		t.Run(name, func(t *testing.T) {
			state.catalog = catalog
			home := state.use(t)
			for _, file := range state.there {
				putHome(t, home, map[string]string{file: "[View]\nsmooth=false\n"})
			}
			file := saveFromWindows(t, paintApp, savedBrushes, "", "")
			came := func() bool {
				data, _ := os.ReadFile(filepath.Join(home, state.place))
				return string(data) == "round"
			}

			raw, e := RunPlan(PlanFlags{Manifest: file})
			if e != nil {
				t.Fatalf("plan: %+v", e)
			}
			said := false
			for _, w := range raw.(*PlanResult).Warnings {
				said = said || w.Code == string(planner.ReasonFirstStartNeeded) && w.ModuleID == "apps.paint" && strings.HasPrefix(w.Message, "Paint has to be started once")
			}
			if said != state.waits {
				t.Errorf("plan names the start: %t", said)
			}
			for _, dryRun := range []bool{true, false} {
				raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true, DryRun: dryRun})
				if e != nil {
					t.Fatalf("dry run %t: %+v", dryRun, e)
				}
				row := raw.(*ApplyResult).ConfigResolutions[0]
				waits := row.Reason != nil && *row.Reason == planner.ReasonFirstStartNeeded
				if waits != state.waits || came() != (!dryRun && !state.waits) {
					t.Errorf("dry run %t: waits %t, came %t", dryRun, waits, came())
				}
				if waits && (row.Remediation == nil || !strings.HasPrefix(*row.Remediation, "Start Paint once and close it. Then apply again.") ||
					!strings.Contains(row.Message, "older version")) {
					t.Errorf("the row says %v, %v", row.Message, row.Remediation)
				}
			}
			if !state.waits {
				return
			}
			putHome(t, home, map[string]string{state.makes: "[View]\nsmooth=false\n"})
			if _, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true}); e != nil || !came() {
				t.Errorf("after the start: %+v, came %t", e, came())
			}
			if _, e := RunRevert(RevertFlags{}); e != nil || came() {
				t.Errorf("revert: %+v, still there %t", e, came())
			}
		})
	}
}

// The Flatpak of DBeaver copies the folder of an older version only while its own one is not
// there. So the scripts and options of a save come at once on a computer without the older
// folder, and with one, whatever is in it and under both of its names, after the next start.
func TestFilesForDBeaverWaitForItsOlderFolder(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const own = ".var/app/io.dbeaver.DBeaverCommunity/data/DBeaverData/"
	const started = own + "workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.eclipse.core.resources.prefs"
	for name, tc := range map[string]struct {
		there string
		waits bool
	}{
		"no older version":        {".local/share/other/one", false},
		"its preference file":     {".local/share/DBeaverData/workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.jkiss.dbeaver.core.prefs", true},
		"only its connections":    {".local/share/DBeaverData/workspace6/General/.dbeaver/data-sources.json", true},
		"the name before 6.1.3":   {".local/share/.DBeaverData/workspace6/General/.dbeaver/data-sources.json", true},
		"the app has started now": {started, false},
	} {
		t.Run(name, func(t *testing.T) {
			home := linuxWith(t, catalog, "dbeaver")
			putHome(t, home, map[string]string{tc.there: "older"})
			file := writeTempManifest(t, `{"version":1,"name":"dbeaver","captureOs":"windows",
				"apps":[{"id":"dbeaver","refs":{"windows":"DBeaver.DBeaver.Community"}}],
				"settings":[{"appId":"dbeaver","moduleId":"apps.dbeaver","sourceOs":"windows","id":"results.maxRows","value":500}],
				"restore":[
				{"type":"copy","source":"./configs/dbeaver/Scripts","target":"%APPDATA%\\DBeaverData\\workspace6\\General\\Scripts","backup":true,"optional":true,"fromModule":"apps.dbeaver"},
				{"type":"copy","source":"./configs/dbeaver/global-settings.ini","target":"%APPDATA%\\DBeaverData\\settings\\global-settings.ini","backup":true,"optional":true,"fromModule":"apps.dbeaver"}]}`)
			putHome(t, filepath.Dir(file), map[string]string{"configs/dbeaver/Scripts/one.sql": "select 1", "configs/dbeaver/global-settings.ini": "nl=de"})
			apply := func() *ApplyResult {
				raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
				if e != nil {
					t.Fatalf("apply: %+v", e)
				}
				return raw.(*ApplyResult)
			}
			came := func() bool {
				got := readTree(t, home)
				scripts, language := got[own+"workspace6/General/Scripts/one.sql"], got[own+"settings/global-settings.ini"]
				prefs := got[own+"workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.jkiss.dbeaver.core.prefs"]
				if n := len(scripts) + len(language) + len(prefs); n != 0 && (scripts != "select 1" || language != "nl=de" || !strings.Contains(prefs, "=500")) {
					t.Errorf("only a part came: %v", got)
				}
				return scripts != ""
			}

			first := apply()
			row := first.ConfigResolutions[0]
			waits := row.Reason != nil && *row.Reason == planner.ReasonFirstStartNeeded
			if waits != tc.waits || came() == tc.waits || len(first.Settings) != 1 || (first.Settings[0].Reason == "app_migration_pending") != tc.waits {
				t.Fatalf("waits %t, files %v, settings %+v", waits, readTree(t, home), first.Settings)
			}
			if !tc.waits {
				return
			}
			putHome(t, home, map[string]string{started: "version=1"})
			if apply(); !came() {
				t.Errorf("after the start the files have not come: %v", readTree(t, home))
			}
		})
	}
}
