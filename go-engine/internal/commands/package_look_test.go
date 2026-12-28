// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/winget"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable/tabletest"
)

// questionsDriver has an answer for each app and writes down each question.
type questionsDriver struct {
	driver.Driver
	answers   map[string]driver.DetectResult
	questions [][]string
	failBatch int // so many of the first questions about several apps fail
}

func (*questionsDriver) Name() string { return "winget" }

func (d *questionsDriver) DetectBatchSource(refs []string, _ string) (map[string]driver.DetectResult, error) {
	d.questions = append(d.questions, slices.Clone(refs))
	if len(d.questions) <= d.failBatch {
		return nil, errors.New("no answer")
	}
	found := map[string]driver.DetectResult{}
	for _, ref := range refs {
		found[ref] = d.answers[ref]
	}
	return found, nil
}

func questionsLane(d *questionsDriver, refs ...string) (packageDriverLane, configRestoreDetectionRequest) {
	lane := packageDriverLane{name: "winget", source: "winget", key: "winget\x00winget", drv: d}
	request := configRestoreDetectionRequest{Modules: map[string]*modules.Module{}}
	for _, ref := range refs {
		app := manifest.App{ID: ref, Refs: map[string]string{hostOSFn(): ref}}
		lane.apps = append(lane.apps, &routedDriverApp{app: app, ref: ref, driverName: "winget", source: "winget", drv: d})
		request.Modules["apps."+ref] = &modules.Module{ID: "apps." + ref, Matches: modules.MatchCriteria{Winget: []string{ref}}}
	}
	return lane, request
}

func TestSettingsOfManyAppsNeedOneQuestion(t *testing.T) {
	installed := func(version string) driver.DetectResult {
		return driver.DetectResult{Installed: true, Version: version}
	}
	for _, tt := range []struct {
		name      string
		answers   map[string]driver.DetectResult
		failBatch int
		look      bool // the plan asked before
		questions int
		failed    []string
	}{
		{"each app has an answer", map[string]driver.DetectResult{"A.A": installed("1"), "B.B": installed("2")}, 0, false, 1, nil},
		{"the plan has the answers", map[string]driver.DetectResult{"A.A": installed("1"), "B.B": installed("2")}, 0, true, 1, nil},
		{"one app has an error", map[string]driver.DetectResult{"A.A": installed("1"), "B.B": {Err: errors.New("no answer")}}, 0, false, 1, []string{"apps.B.B"}},
		{"an error is asked again", map[string]driver.DetectResult{"A.A": installed("1"), "B.B": {Err: errors.New("no answer")}}, 0, true, 2, []string{"apps.B.B"}},
		{"without one answer each module asks", map[string]driver.DetectResult{"A.A": installed("1"), "B.B": installed("2")}, 1, false, 4, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := &questionsDriver{answers: tt.answers, failBatch: tt.failBatch}
			lane, request := questionsLane(d, "A.A", "B.B", "C.C")
			if tt.look {
				lanes := []packageDriverLane{lane}
				packageLooks{}.join(lanes)
				lane = lanes[0]
				detectPackageDriverLanes(lanes)
			}
			got, err := newDriverLaneConfigRestoreEvidenceSource([]packageDriverLane{lane}).Snapshot(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if len(d.questions) != tt.questions {
				t.Errorf("asked %v", d.questions)
			}
			var failed []string
			for id := range got.FailedModules {
				failed = append(failed, id)
			}
			if !slices.Equal(failed, tt.failed) {
				t.Errorf("failed %v, want %v", failed, tt.failed)
			}
			// What each module gets is what it got when it asked alone.
			for id, module := range request.Modules {
				alone := &questionsDriver{answers: tt.answers}
				lane.drv, lane.look = alone, nil
				want, err := newDriverLaneConfigRestoreEvidenceSource([]packageDriverLane{lane}).
					Snapshot(context.Background(), configRestoreDetectionRequest{Modules: map[string]*modules.Module{id: module}})
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got.PackagesByModule[id], want.PackagesByModule[id]) {
					t.Errorf("%s has %+v, alone %+v", id, got.PackagesByModule[id], want.PackagesByModule[id])
				}
			}
		})
	}
}

func TestAPreviewAsksOnceAndAnApplyLooksAgainAfterItsInstalls(t *testing.T) {
	for _, tt := range []struct {
		name  string
		flags ApplyFlags
		asked int
	}{
		{"preview", ApplyFlags{DryRun: true, EnableRestore: true}, 1},
		{"preview of every row", ApplyFlags{DryRun: true, ShowLeftOut: true}, 1},
		{"apply", ApplyFlags{EnableRestore: true}, 3}, // the plan, the settings after the installs, the check
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifestPath, _, module := chocolateyPostInstallGenerationFixture(t)
			module.Matches.Winget = nil
			chocolatey := &laneTestDriver{name: "chocolatey", installed: map[string]bool{}, versions: map[string]string{}}
			catalog := map[string]*modules.Module{module.ID: module}
			oldConfig, oldModules, oldRoot := loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn
			t.Cleanup(func() {
				loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn = oldConfig, oldModules, oldRoot
			})
			root := t.TempDir()
			loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
				return catalog, nil, nil
			}
			loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
			resolveRepoRootFn = func() string { return root }

			tt.flags.Manifest = manifestPath
			withNamedDriverLanes(t, map[string]driver.Driver{"chocolatey": chocolatey}, nil, func() {
				if _, err := RunApply(tt.flags); err != nil {
					t.Fatalf("RunApply: %+v", err)
				}
			})
			if chocolatey.batchCalls != tt.asked {
				t.Errorf("asked %d times, want %d", chocolatey.batchCalls, tt.asked)
			}
		})
	}
}

// The answer of Chocolatey says that it is here, so a preview looks for it only without one. What Winget
// said meanwhile stays.
func TestAPreviewLooksForChocolateyOnlyWithoutItsAnswer(t *testing.T) {
	path := writeLaneManifest(t, `{"id":"a","refs":{"windows":"Winget.A"}},{"id":"b","driver":"chocolatey","refs":{"windows":"choco-b"}}`)
	for name, tc := range map[string]struct {
		flags  ApplyFlags
		failed error
		looked int
		status string
	}{
		"it answers":            {flags: ApplyFlags{DryRun: true}, status: driver.StatusPresent},
		"it does not":           {flags: ApplyFlags{DryRun: true}, failed: errors.New("no answer"), looked: 1, status: driver.StatusSkipped},
		"an apply looks for it": {looked: 1, status: driver.StatusSkipped},
	} {
		t.Run(name, func(t *testing.T) {
			winget := &laneTestDriver{name: "winget", installed: map[string]bool{"Winget.A": true}}
			chocolatey := &laneTestDriver{name: "chocolatey", installed: map[string]bool{"choco-b": true}, batchErr: tc.failed}
			looked, ensure := 0, bootstrapBackendsFn
			t.Cleanup(func() { bootstrapBackendsFn = ensure })
			bootstrapBackendsFn = func([]bootstrap.Backend, bool, Consent, *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
				looked++
				return map[bootstrap.Backend]bool{bootstrap.BackendChocolatey: false}, nil
			}
			tc.flags.Manifest = path
			withNamedDriverLanes(t, map[string]driver.Driver{"winget": winget, "chocolatey": chocolatey}, nil, func() {
				raw, err := RunApply(tc.flags)
				if err != nil {
					t.Fatal(err)
				}
				if got := raw.(*ApplyResult).Actions[1].Status; got != tc.status {
					t.Errorf("the app of Chocolatey is %q, want %q", got, tc.status)
				}
			})
			if looked != tc.looked || tc.flags.DryRun && winget.batchCalls != 1 {
				t.Errorf("looked %d times for Chocolatey, want %d; asked Winget %d times", looked, tc.looked, winget.batchCalls)
			}
		})
	}
}

// One question about each missing app would make the first look on a new computer take minutes. The list has
// the line of a program with a cut in its name, which is no ID.
func TestMissingAppsNeedNoQuestionOfTheirOwn(t *testing.T) {
	list := snapshot.ExecCommand
	t.Cleanup(func() { snapshot.ExecCommand = list })
	table := tabletest.Table(tabletest.English, []string{"Notes", "Example.Notes", "1.0", "", ""}) + "Example Library 2015 … Files\r\n"
	for _, missing := range []int{1, 60} {
		apps := []string{`{"id":"notes","refs":{"windows":"Example.Notes"}}`}
		for i := range missing {
			apps = append(apps, fmt.Sprintf(`{"id":"app-%d","refs":{"windows":"Example.App%d"}}`, i, i))
		}
		path := writeLaneManifest(t, strings.Join(apps, ","))
		for name, look := range map[string]func() (any, *envelope.Error){
			"plan":    func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path}) },
			"preview": func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path, DryRun: true}) },
			"preview of every row": func() (any, *envelope.Error) {
				return RunApply(ApplyFlags{Manifest: path, DryRun: true, ShowLeftOut: true, Only: NoIDs, RestoreFilter: NoIDs})
			},
		} {
			lists, alone := 0, 0
			snapshot.ExecCommand = func(context.Context, string, ...string) ([]byte, error) { lists++; return []byte(table), nil }
			lane := &winget.WingetDriver{ExecCommand: func(string, ...string) *exec.Cmd { alone++; return exec.Command("false") }}
			withNamedDriverLanes(t, map[string]driver.Driver{"winget": lane}, nil, func() {
				raw, err := look()
				if err != nil {
					t.Fatal(err)
				}
				if lists != 1 || alone != 0 {
					t.Errorf("%s with %d missing apps: %d lists and %d questions about one app", name, missing, lists, alone)
				}
				if result, ok := raw.(*ApplyResult); ok && result.Actions[0].Status != driver.StatusPresent {
					t.Errorf("%s: %+v", name, result.Actions[0])
				}
			})
		}
	}
}
