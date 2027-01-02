// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// ran leaves what a run leaves that installed the app, and gives the folder of the app.
func (b *linkBox) ran(run, id string) string {
	b.t.Helper()
	place := b.install(id, sumOf(id))
	b.record.Installations[len(b.record.Installations)-1].Run = run
	b.save()
	if err := recordLink(run, id); err != nil {
		b.t.Fatal(err)
	}
	return place
}

func (b *linkBox) rollback(flags RollbackFlags) (*RollbackResult, *envelope.Error) {
	b.t.Helper()
	raw, err := RunRollback(flags)
	result, _ := raw.(*RollbackResult)
	if result == nil {
		result = &RollbackResult{}
	}
	return result, err
}

// said gives each app from a link with its status and reason.
func (r *RollbackResult) said() (apps []string) {
	for _, app := range r.Links {
		apps = append(apps, strings.TrimSpace(app.ID+" "+app.Status+" "+app.Reason))
	}
	return apps
}

func there(t *testing.T, want bool, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if _, err := os.Stat(folder); (err == nil) != want {
			t.Errorf("%s is there: %v, want %v", folder, err == nil, want)
		}
	}
}

// A run that brought only an app from a link has no package. A rollback that does not see it would take
// the packages of the run before.
func TestARollbackTakesTheAppsOfTheNewestRunOnly(t *testing.T) {
	b := newLinkBox(t, "windows")
	seedDriverGeneration(t, "winget", "run-0", "Example.Before")
	first, second, other := b.ran("run-1", "first"), b.ran("run-2", "second"), b.ran("run-2", "other")
	packages := &fakeUninstaller{}
	withDriverOnly(packages, func() {
		if _, err := b.rollback(RollbackFlags{}); err == nil || !strings.Contains(err.Message, "--confirm") {
			t.Errorf("without a confirmation: %+v", err)
		}
		before := b.content()
		preview, err := b.rollback(RollbackFlags{DryRun: true})
		if err != nil || !slices.Equal(preview.said(), []string{"other planned", "second planned"}) || !preview.DryRun || preview.Backend != "link" || preview.NewGeneration != 0 {
			t.Fatalf("the preview: %+v, %v", preview, err)
		}
		if !maps.Equal(before, b.content()) {
			t.Error("a preview changed something")
		}
		live, err := b.rollback(RollbackFlags{Confirm: true})
		if err != nil || !slices.Equal(live.said(), []string{"other removed", "second removed"}) || live.Backend != "link" || live.Partial || live.TargetGeneration != 2 || live.NewGeneration != 5 {
			t.Fatalf("the undo: %+v, %v", live, err)
		}
		if len(live.RemovedRefs)+len(live.FailedRefs)+len(packages.calls) != 0 {
			t.Errorf("an app from a link was named or handled as a package: %+v, %q", live, packages.calls)
		}
		there(t, false, second, other)
		there(t, true, first, live.Links[0].Folder, live.Links[1].Folder)
		if next, err := b.rollback(RollbackFlags{RunID: "run-1", Confirm: true}); err != nil || !slices.Equal(next.said(), []string{"first removed"}) {
			t.Errorf("the run before: %+v, %v", next, err)
		}
		if next, err := b.rollback(RollbackFlags{Confirm: true}); err != nil || !slices.Equal(next.RemovedRefs, []string{"Example.Before"}) || len(next.Links) != 0 {
			t.Errorf("the packages of the first run: %+v, %v", next, err)
		}
		if _, err := b.rollback(RollbackFlags{Confirm: true}); err == nil || err.Code != envelope.ErrGenerationNotFound {
			t.Errorf("nothing is left, but the undo says %+v", err)
		}
	})
}

// What a person did with the app in the meantime counts more than the run that brought it, and the run must
// not stand in the way of the one before it for ever.
func TestARollbackLeavesWhatIsNotFromItsRunAndClosesTheRun(t *testing.T) {
	for name, do := range map[string]func(b *linkBox, place string) (want string){
		"removed": func(b *linkBox, _ string) string {
			_, err := b.run("remove", "2")
			fine(b.t, err)
			return "tool absent link_removed"
		},
		"forgotten": func(b *linkBox, place string) string {
			b.fine(os.RemoveAll(place))
			_, err := b.run("forget", "2")
			fine(b.t, err)
			return "tool absent link_forgotten"
		},
		"deleted by hand": func(b *linkBox, place string) string {
			b.fine(os.RemoveAll(place))
			return "tool absent link_folder_gone"
		},
		"removed and installed again": func(b *linkBox, _ string) string {
			_, err := b.run("remove", "2")
			fine(b.t, err)
			b.load()
			b.install("tool", sumOf("tool")) // by hand, in no run
			return "tool absent link_removed"
		},
		"changed settings": func(b *linkBox, place string) string {
			b.fine(os.WriteFile(filepath.Join(place, "Tool.ini"), []byte("mine"), 0o600))
			return "tool kept link_files_changed"
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newLinkBox(t, "windows")
			older := b.ran("run-1", "older")
			place := b.ran("run-2", "tool")
			want := do(b, place)
			before := b.folders()
			result, err := b.rollback(RollbackFlags{Confirm: true})
			if err != nil || !slices.Equal(result.said(), []string{want}) || result.Partial || result.NewGeneration == 0 {
				t.Fatalf("the undo: %+v, %v", result, err)
			}
			if after := b.folders(); !maps.Equal(before, after) {
				t.Errorf("the files are %v, before %v", after, before)
			}
			if text := result.Links[0].Message; strings.HasPrefix(want, "tool kept") && (!strings.Contains(text, applinks.Shown(place)) || !strings.Contains(text, "endstate links remove 2")) {
				t.Errorf("a person reads %q", text)
			}
			if next, err := b.rollback(RollbackFlags{Confirm: true}); err != nil || !slices.Equal(next.said(), []string{"older removed"}) {
				t.Errorf("the run before: %+v, %v", next, err)
			}
			there(t, false, older)
		})
	}
}

func (b *linkBox) fine(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func fine(t *testing.T, err *envelope.Error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// folders is what the folder of these apps holds.
func (b *linkBox) folders() map[string]string {
	found := b.content()
	maps.DeleteFunc(found, func(path, _ string) bool { return !strings.HasPrefix(path, b.links) })
	return found
}

// A person closes the program and tries again. A run that was closed by the first try would leave the app.
func TestARunWhoseAppRunsStaysOpen(t *testing.T) {
	b := newLinkBox(t, "windows")
	place, quiet := b.ran("run-1", "tool"), b.ran("run-1", "quiet")
	b.running(filepath.Join(place, "Tool.exe"))
	result, err := b.rollback(RollbackFlags{Confirm: true})
	if err != nil || !slices.Equal(result.said(), []string{"quiet removed", "tool failed app_running"}) || !result.Partial {
		t.Fatalf("the undo: %+v, %v", result, err)
	}
	there(t, false, quiet)
	result, err = b.rollback(RollbackFlags{Confirm: true})
	if err == nil || err.Code != envelope.ErrRollbackFailed || !strings.Contains(err.Message, `"tool"`) || !slices.Equal(result.said(), []string{"tool failed app_running"}) || result.NewGeneration != 0 {
		t.Fatalf("the only app cannot go: %+v, %+v", result, err)
	}
	there(t, true, place)
	b.running()
	if result, err = b.rollback(RollbackFlags{Confirm: true}); err != nil || !slices.Equal(result.said(), []string{"tool removed"}) || result.Partial {
		t.Fatalf("after the program closed: %+v, %v", result, err)
	}
	there(t, false, place)
}

// An undo leaves the packages of Winget and Chocolatey, because their uninstallers can delete anything. The
// folder of an app from a link goes aside, and the undo names both.
func TestARollbackTakesTheAppsFromLinksAndLeavesThePackages(t *testing.T) {
	for _, source := range []string{"winget", "chocolatey"} {
		b := newLinkBox(t, "windows")
		seedDriverGeneration(t, source, "run-1", "Example.Package")
		place := b.ran("run-1", "tool")
		apps := &fakeUninstaller{}
		withDriverOnly(apps, func() {
			preview, err := b.rollback(RollbackFlags{DryRun: true})
			if err != nil || preview.Backend != "mixed" || len(preview.RemovedRefs) != 0 || len(warningsOf(preview.Warnings, warningAppLeft)) != 1 || !slices.Equal(preview.said(), []string{"tool planned"}) {
				t.Errorf("%s: the preview: %+v, %v", source, preview, err)
			}
			b.running(filepath.Join(place, "Tool.exe"))
			if open, err := b.rollback(RollbackFlags{Confirm: true}); err == nil || err.Code != envelope.ErrRollbackFailed || !slices.Equal(open.said(), []string{"tool failed app_running"}) {
				t.Errorf("%s: the app runs: %+v, %+v", source, open, err)
			}
			there(t, true, place)
			b.running()
			live, err := b.rollback(RollbackFlags{Confirm: true})
			if err != nil || live.Backend != "mixed" || live.Partial || len(live.RemovedRefs) != 0 || len(warningsOf(live.Warnings, warningAppLeft)) != 1 || !slices.Equal(live.said(), []string{"tool removed"}) || live.TargetGeneration != 0 || live.NewGeneration != 3 {
				t.Errorf("%s: the undo: %+v, %v", source, live, err)
			}
			if _, err := b.rollback(RollbackFlags{Confirm: true}); err == nil || err.Code != envelope.ErrGenerationNotFound {
				t.Errorf("%s: the run is still open: %+v", source, err)
			}
		})
		there(t, false, place)
		if len(apps.calls) != 0 {
			t.Errorf("%s: the undo started the uninstaller of %v", source, apps.calls)
		}
	}
}

// A package that cannot go ends the undo before the apps from links.
func TestARollbackTakesPackagesFirst(t *testing.T) {
	b := newLinkBox(t, "windows")
	seedDriverGeneration(t, "brew", "run-1", "example")
	place := b.ran("run-1", "tool")
	stays := &fakeUninstaller{results: map[string]*driver.UninstallResult{"example": {Status: driver.StatusFailed}}}
	withDriverOnly(nil, func() {
		withRollbackDrivers(t, nil, map[string]driver.Driver{"brew": stays}, func() {
			if result, err := b.rollback(RollbackFlags{Confirm: true}); err == nil || err.Code != envelope.ErrRollbackFailed || len(result.Links) != 0 {
				t.Errorf("no package went: %+v, %+v", result, err)
			}
		})
		there(t, true, place)
		withRollbackDrivers(t, nil, map[string]driver.Driver{"brew": &fakeUninstaller{}}, func() {
			if live, err := b.rollback(RollbackFlags{Confirm: true}); err != nil || !slices.Equal(live.RemovedRefs, []string{"example"}) || !slices.Equal(live.said(), []string{"tool removed"}) {
				t.Errorf("the undo: %+v, %v", live, err)
			}
		})
	})
	there(t, false, place)
}

// Going back to a generation closes each run whose packages stay. An app that could not go is still undone later.
func TestAnAppThatRanIsUndoneAfterItsRunWasClosed(t *testing.T) {
	b := newLinkBox(t, "windows")
	seedDriverGeneration(t, "winget", "run-1", "Example.First")
	seedDriverGeneration(t, "winget", "run-2", "Example.Second")
	place, quiet := b.ran("run-2", "tool"), b.ran("run-2", "quiet")
	b.running(filepath.Join(place, "Tool.exe"))
	withDriverOnly(&fakeUninstaller{}, func() {
		result, err := b.rollback(RollbackFlags{To: "1", Confirm: true})
		if err != nil || !result.Partial || !slices.Equal(result.said(), []string{"quiet removed", "tool failed app_running"}) {
			t.Fatalf("back to the generation: %+v, %v", result, err)
		}
		there(t, false, quiet)
		b.running()
		result, err = b.rollback(RollbackFlags{RunID: "run-2", Confirm: true})
		if err != nil || !slices.Equal(result.said(), []string{"tool removed"}) || len(result.Warnings) != 0 {
			t.Fatalf("after the program closed: %+v, %v", result, err)
		}
		there(t, false, place)
		if preview, err := b.rollback(RollbackFlags{DryRun: true}); err != nil || len(preview.Links) != 0 || len(warningsOf(preview.Warnings, warningAppLeft)) != 1 {
			t.Errorf("the run before: %+v, %v", preview, err)
		}
	})
}

// The choice of a generation can go through the middle of a run.
func TestARollbackToAGenerationTakesTheAppsAfterIt(t *testing.T) {
	b := newLinkBox(t, "windows")
	first, second, third := b.ran("run-1", "first"), b.ran("run-1", "second"), b.ran("run-2", "third")
	changed := b.ran("run-3", "changed")
	b.fine(os.WriteFile(filepath.Join(changed, "Tool.ini"), []byte("mine"), 0o600))
	result, err := b.rollback(RollbackFlags{To: "1", Confirm: true})
	if err != nil || !slices.Equal(result.said(), []string{"changed kept link_files_changed", "third removed", "second removed"}) || result.TargetGeneration != 1 {
		t.Fatalf("the undo: %+v, %v", result, err)
	}
	there(t, false, second, third)
	there(t, true, first, changed)
	if result, err = b.rollback(RollbackFlags{RunID: "run-1", Confirm: true}); err != nil || !slices.Equal(result.said(), []string{"first removed"}) {
		t.Errorf("the rest of the run: %+v, %v", result, err)
	}
}

// A stop between the history and the folder leaves a run whose app is not there yet.
func TestARollbackFinishesFirstWhatAStopLeft(t *testing.T) {
	b := newLinkBox(t, "windows")
	folder := b.stopped("half")
	b.record.Installations[0].Run = "run-1"
	b.save()
	b.fine(recordLink("run-1", "half"))
	before := b.content()
	if preview, err := b.rollback(RollbackFlags{DryRun: true}); err != nil || !slices.Equal(preview.said(), []string{"half planned link_unfinished"}) || !maps.Equal(before, b.content()) {
		t.Errorf("the preview: %+v, %v", preview, err)
	}
	result, err := b.rollback(RollbackFlags{Confirm: true})
	if err != nil || !slices.Equal(result.said(), []string{"half absent link_not_finished"}) || len(warningsOf(result.Warnings, "linked_app_unfinished")) != 1 {
		t.Errorf("the undo: %+v, %v", result, err)
	}
	there(t, false, folder)
}

// The person sees after an apply how to take it back. Only the history knows whether that works.
func TestAnApplyWithAnAppFromALinkNamesItsUndo(t *testing.T) {
	b := newLinkBox(t, "windows")
	fetchLinkFn = func(*manifest.Download) (*os.File, error) { return os.CreateTemp(t.TempDir(), "") }
	recorded := true
	unpackLinkFn = func(app manifest.App, _ *os.File, run string) (string, error) {
		if recorded {
			return "Its folder is " + b.ran(run, app.ID) + ".", nil
		}
		return "Its folder is " + b.install(app.ID, app.Download.SHA256) + ".", nil
	}
	result := b.apply(ApplyFlags{Manifest: b.setup(linkRow("tool")), Links: b.approve("tool")})
	if text := Text(result, false); !strings.Contains(text, "endstate rollback --run-id "+result.StateRunID) {
		t.Errorf("the text of apply does not name the undo:\n%s", text)
	}
	if undone, err := b.rollback(RollbackFlags{RunID: result.StateRunID, EnableRestore: true, Confirm: true}); err != nil || !slices.Equal(undone.said(), []string{"tool removed"}) {
		t.Errorf("the undo: %+v, %v", undone, err)
	}
	b.load()
	recorded = false
	result = b.apply(ApplyFlags{Manifest: b.setup(linkRow("other")), Links: b.approve("other")})
	if text := Text(result, false); strings.Contains(text, "endstate rollback") {
		t.Errorf("a run without history names an undo:\n%s", text)
	}
}

// revert takes back settings. An app that goes with them would surprise.
func TestARevertTouchesNoAppFromALink(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.ran("run-1", "tool")
	before := b.folders()
	_, _ = RunRevert(RevertFlags{})
	if !maps.Equal(before, b.folders()) {
		t.Error("the app changed")
	}
	if result, err := b.rollback(RollbackFlags{DryRun: true}); err != nil || !slices.Equal(result.said(), []string{"tool planned"}) {
		t.Errorf("the run after a revert: %+v, %v", result, err)
	}
}

// The preferences and the apps of a run go back together, or the run stays open.
func TestTheAppsFromLinksGoWithThePreferencesOfTheirRun(t *testing.T) {
	for name, edited := range map[string]bool{"as the run left them": false, "changed by the person": true} {
		t.Run(name, func(t *testing.T) {
			withAppliedEditorRun(t, func(path, run string, flatpak *fakeBrewDriver) {
				b := linkBoxHere(t)
				place := b.ran(run, "tool")
				b.running(filepath.Join(place, "Tool.exe"))
				if edited {
					b.fine(os.WriteFile(path, []byte(`{"wrap": "soft", "ruler": true}`), 0o600))
				}
				flags := RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}
				result, err := b.rollback(flags)
				if edited {
					if err != nil || len(result.Links) != 0 || len(warningsOf(result.Warnings, "packages_kept")) != 1 || !flatpak.installed["org.example.Editor"] {
						t.Fatalf("the undo: %+v, %v", result, err)
					}
					there(t, true, place)
					return
				}
				if err == nil || !strings.Contains(err.Message, `"tool"`) || !result.Partial {
					t.Fatalf("the app runs: %+v, %+v", result, err)
				}
				b.running()
				if result, err = b.rollback(flags); err != nil || !slices.Equal(result.said(), []string{"tool removed"}) {
					t.Fatalf("after the program closed: %+v, %v", result, err)
				}
				there(t, false, place)
				if _, err := b.rollback(flags); err == nil {
					t.Error("the run is still open")
				}
			})
		})
	}
}

// linkBoxHere is a box on the computer that the test already has.
func linkBoxHere(t *testing.T) *linkBox {
	t.Helper()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	list, path, menu := processListFn, processPathFn, startMenuFn
	t.Cleanup(func() { processListFn, processPathFn, startMenuFn = list, path, menu })
	b := &linkBox{t: t, root: os.Getenv("ENDSTATE_ROOT"), links: linkRoot(), menu: t.TempDir(), record: applinks.Record{Version: 1}}
	startMenuFn = func() (string, string) { return b.menu, "" }
	return b
}
