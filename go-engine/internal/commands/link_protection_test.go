// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// The engine trusts the folder and the record later: a setting that a setup writes there could
// turn a checked program into another one.
func TestNoSettingOfASetupReachesTheAppsFromLinks(t *testing.T) {
	b := newLinkBox(t, "windows")
	place := b.install("there", sumOf("there"))
	menu := b.menu
	b.record.Installations[0].Entry = applinks.Entry{Path: filepath.Join(menu, "The there.lnk"), State: applinks.EntryMade}
	b.save()
	arrives := applinks.Place(b.links, "The tool", sumOf("tool"))
	fetchLinkFn = func(*manifest.Download) (*os.File, error) { return os.CreateTemp(t.TempDir(), "") }
	unpackLinkFn = func(app manifest.App, _ *os.File, _ string) (string, error) {
		return b.install(app.ID, app.Download.SHA256), nil
	}
	b.write("payload/library.dll", "another program")

	targets := map[string]bool{ // stays out or not
		filepath.Join(arrives, "library"): true, place: true, filepath.Join(place, "settings.dll"): true, b.links: true, filepath.Dir(b.links): true,
		filepath.Join(menu, "The there.lnk"): true, filepath.Join(menu, "The there.lnk", "x"): true, menu: true,
		applinks.RecordPath(state.StateDir()): true, state.StateDir(): true,
		filepath.Join(filepath.Dir(b.links), "Other"): false, filepath.Join(menu, "Other"): false, b.links + " of mine": false,
	}
	for target, out := range targets {
		plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
		applyUnifiedConcreteConfigRestoreCollisions(&plan, []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{
			Actions: []configrestore.Action{{Kind: configrestore.ActionCopy, Target: target}}}}}, configRestoreInputs{}, configRestoreExecutionOptions{}, nil, nil)
		if reason := plan.Sets[0].Resolution.Reason; out != (reason != nil && *reason == planner.ReasonLinkedAppProtected) {
			t.Errorf("a config set onto %s: %v, want it out %v", target, reason, out)
		}
		if !slices.Contains([]string{filepath.Join(arrives, "library"), filepath.Dir(b.links), filepath.Join(filepath.Dir(b.links), "Other")}, target) {
			continue // a whole run takes the same check
		}
		entry, _ := json.Marshal(target)
		setup := b.write("setup.jsonc", `{"version": 1, "apps": [`+linkRow("tool")+`], "restore": [{"type": "copy", "source": "./payload", "target": `+string(entry)+`}]}`)
		if err := os.RemoveAll(arrives); err != nil {
			t.Fatal(err)
		}
		b.record.Installations = b.record.Installations[:1]
		b.save()
		result := b.apply(ApplyFlags{Manifest: setup, EnableRestore: true, Links: b.approve("tool")})
		if row := result.rows()["tool"]; row.Status != "installed" {
			t.Errorf("%s: the app is %+v", target, row)
		}
		if _, err := os.Stat(filepath.Join(target, "library.dll")); out != (err != nil) {
			t.Errorf("a restore onto %s: %v, want it out %v", target, err, out)
		}
		if out && (result.ConfigResultFields == nil || result.RestoreItems[0].Reason != "linked_app_protected" || !strings.Contains(fmt.Sprint(result.Warnings), "linked_app_protected")) {
			t.Errorf("a restore onto %s gives no reason: %+v, %+v", target, result.ConfigResultFields, result.Warnings)
		}
	}
	if err := os.WriteFile(applinks.RecordPath(state.StateDir()), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(linkedAppPlaces(), menu) {
		t.Error("without a readable record any entry can be one of these apps")
	}
}
