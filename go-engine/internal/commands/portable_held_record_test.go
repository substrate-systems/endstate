// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

const (
	editorRef = "org.example.Editor"
	viewerRef = "org.example.Viewer"
	// movedAway is the consequence of the way out that always works.
	movedAway = "After the move, Endstate can no longer undo the changes that this folder records."
)

// withViewer adds an app without preferences to the manifest.
func (h *interruptedPreferences) withViewer(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(h.manifest)
	if err != nil {
		t.Fatal(err)
	}
	h.manifest = writeTempManifest(t, strings.Replace(string(data), `"apps":[`, `"apps":[{"id":"viewer","driver":"flatpak","refs":{"linux":"`+viewerRef+`"}},`, 1))
}

func (h interruptedPreferences) wantApps(t *testing.T, step string, want ...string) {
	t.Helper()
	var got []string
	for ref, there := range h.flatpak.installed {
		if there {
			got = append(got, ref)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%s: the apps are %v, want %v", step, got, want)
	}
}

// record is the folder of the only restore in the history.
func (h interruptedPreferences) record(t *testing.T) string {
	t.Helper()
	records, err := filepath.Glob(filepath.Join(h.stateDir, "config-restore", "v1", "transactions", strings.Repeat("?", 32)))
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %q, %v", records, err)
	}
	return records[0]
}

// damage makes a file of the record unreadable and returns the way to put it back.
func (h interruptedPreferences) damage(t *testing.T, pattern string) (putBack func()) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(h.record(t), filepath.FromSlash(pattern)))
	if err != nil || len(files) != 1 {
		t.Fatalf("%s = %q, %v", pattern, files, err)
	}
	backup, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	write := func(content []byte) {
		if err := os.WriteFile(files[0], content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write([]byte("{"))
	return func() { write(backup) }
}

func held(warnings []CommandWarning) []CommandWarning {
	return slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.Code != settingHeld })
}

// Only what a restore record holds is left out. An interrupted restore of another file,
// the record of a finished restore and a file that is no record hold no preference and
// no package, whatever is wrong with them: the apply is complete, the run closes, and an
// older generation can be the target of the next rollback.
func TestARestoreRecordOfOtherFilesStopsNoPreference(t *testing.T) {
	for how, arrange := range map[string]func(t *testing.T, h interruptedPreferences) (file, content string){
		"edited file":             nil,
		"read-only folder":        nil,
		"damaged record":          nil,
		"damaged finished record": nil,
		"stray file":              nil,
		"damaged descriptor": func(t *testing.T, h interruptedPreferences) (string, string) {
			target, content := h.holdFile(t, "edited file")
			h.damage(t, "transaction.json")
			return target, content
		},
		"damaged descriptor of a finished restore": func(t *testing.T, h interruptedPreferences) (string, string) {
			target, content := h.holdFile(t, "damaged finished record")
			h.damage(t, "transaction.json")
			return target, content
		},
	} {
		t.Run(how, func(t *testing.T) {
			if how == "read-only folder" && runtime.GOOS == "windows" {
				t.Skip("the mode of a Windows folder does not stop a write")
			}
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				const firstRef = "org.example.First"
				h.flatpak.installedAt = map[string]time.Time{}
				for i, ref := range []string{firstRef, viewerRef} {
					start := time.Date(2025, 1, 1, 12, 0, i, 0, time.UTC)
					h.flatpak.installed[ref] = true
					h.flatpak.installedAt[ref] = start
					if err := provision.Write(&provision.Generation{Backend: "flatpak", RunID: "apply-" + start.Format("20060102-150405"), Timestamp: start.Format(time.RFC3339), AddedRefs: []string{ref}}); err != nil {
						t.Fatal(err)
					}
				}
				run := h.apply(t, false).StateRunID
				var other, content string
				if arrange == nil {
					other, content = h.holdFile(t, how)
				} else {
					other, content = arrange(t, h)
				}
				want := func(step, wrap, ruler string) {
					t.Helper()
					h.wantFile(t, h.wrap, wrap)
					h.wantFile(t, h.ruler, ruler)
					if how == "stray file" {
						return // the restore itself can be undone
					}
					h.wantFile(t, other, content)
				}

				before := treeSnapshot(t, h.repoRoot)
				preview, envErr := h.undo(run, true)
				if envErr != nil || len(held(preview.Warnings)) != 0 || !slices.Equal(preview.RemovedRefs, []string{editorRef}) {
					t.Fatalf("preview of the rollback = %+v, %+v", preview, envErr)
				}
				if changed := treeDifference(before, treeSnapshot(t, h.repoRoot)); len(changed) != 0 {
					t.Errorf("the preview changed %v", changed)
				}
				undone, envErr := h.undo(run, false)
				if envErr != nil || undone.Partial || len(held(undone.Warnings)) != 0 {
					t.Fatalf("rollback = %+v, %+v", undone, envErr)
				}
				want("rollback", wrapUnwritten, rulerBefore)
				h.wantApps(t, "rollback", firstRef, viewerRef)
				if _, envErr := RunRollback(RollbackFlags{To: "1", Confirm: true}); envErr != nil {
					t.Errorf("rollback --to 1: %+v", envErr)
				}
				h.wantApps(t, "rollback --to 1", firstRef)
				for _, dryRun := range []bool{true, false} {
					result, outcome := h.apply(t, dryRun), map[bool]string{true: "preview", false: "complete"}[dryRun]
					if result.Outcome != outcome || len(held(result.Warnings)) != 0 {
						t.Errorf("apply, dry run %t: outcome %s, warnings %+v", dryRun, result.Outcome, result.Warnings)
					}
				}
				want("apply", wrapWritten, rulerWritten)
			})
		})
	}
}

// Nothing says what an interrupted restore holds when its record cannot be read, so each
// preference waits, and with it only the app that owns it. The message names the folder
// of the record, and each of its two ways out lets the same command finish.
func TestEveryPreferenceWaitsForARecordWithoutItsTargets(t *testing.T) {
	for _, undo := range []bool{false, true} {
		for _, wayOut := range []string{"put it back from a backup", "move that folder to another place"} {
			t.Run(map[bool]string{false: "apply, ", true: "rollback, "}[undo]+wayOut, func(t *testing.T) {
				withInterruptedPreferences(t, func(h interruptedPreferences) {
					h.withViewer(t)
					run, wrap, ruler := "", wrapUnwritten, rulerBefore
					if undo {
						run, wrap, ruler = h.apply(t, false).StateRunID, wrapWritten, rulerWritten
					}
					other, _ := h.holdFile(t, "edited file")
					putBack := h.damage(t, "journal/intent.json")
					record := h.record(t)
					says := func(step, message string, wants ...string) {
						t.Helper()
						for _, want := range append(wants, "wrap, ruler of Example Editor", record+", so it does not know what an interrupted restore wrote",
							"put it back from a backup", "move that folder to another place. "+movedAway) {
							if !strings.Contains(message, want) {
								t.Errorf("%s: the message does not say %q: %s", step, want, message)
							}
						}
					}
					waits := func(step string, settings []portable.Result, warnings []CommandWarning) {
						t.Helper()
						for _, r := range settings {
							if r.Status != "skipped" || r.Reason != settingHeld {
								t.Errorf("%s: %+v", step, r)
							}
						}
						if left := held(warnings); len(settings) != 2 || len(left) != 1 {
							t.Fatalf("%s: preferences %+v, warnings %+v", step, settings, warnings)
						} else {
							says(step, left[0].Message)
						}
						h.wantFile(t, h.wrap, wrap)
						h.wantFile(t, h.ruler, ruler)
						h.wantFile(t, other, "edited by the person")
					}
					if undo {
						preview, envErr := h.undo(run, true)
						if envErr != nil || !slices.Equal(preview.RemovedRefs, []string{viewerRef}) {
							t.Fatalf("preview = %+v, %+v", preview, envErr)
						}
						waits("preview", preview.Settings, preview.Warnings)
						result, envErr := h.undo(run, false)
						if envErr == nil || envErr.Code != envelope.ErrRollbackFailed || result == nil || !result.Partial {
							t.Fatalf("rollback = %+v, %+v", result, envErr)
						}
						waits("rollback", result.Settings, result.Warnings)
						says("rollback", envErr.Message, "Until then, Endstate does not remove "+editorRef+".")
						h.wantApps(t, "rollback", editorRef)
					} else {
						for _, dryRun := range []bool{true, false} {
							result := h.apply(t, dryRun)
							if result.Outcome != "partial" {
								t.Errorf("dry run %t: outcome %s", dryRun, result.Outcome)
							}
							waits("apply", result.Settings, result.Warnings)
						}
						h.wantApps(t, "apply", editorRef, viewerRef)
					}

					if strings.HasPrefix(wayOut, "put") {
						putBack()
					} else if err := os.Rename(record, filepath.Join(t.TempDir(), "kept")); err != nil {
						t.Fatal(err)
					}
					if undo {
						if again, envErr := h.undo(run, false); envErr != nil || len(again.Settings) != 2 {
							t.Fatalf("second rollback = %+v, %+v", again, envErr)
						}
						h.wantFile(t, h.wrap, wrapUnwritten)
						h.wantFile(t, h.ruler, rulerBefore)
						h.wantApps(t, "second rollback")
						return
					}
					if again := h.apply(t, false); again.Outcome != "complete" {
						t.Fatalf("second apply = %+v", again)
					}
					h.wantFile(t, h.wrap, wrapWritten)
					h.wantFile(t, h.ruler, rulerWritten)
				})
			})
		}
	}
}

// A damaged record that still names its targets holds those and no others.
func TestADamagedRecordHoldsTheTargetsThatItNames(t *testing.T) {
	for _, damaged := range []string{"transaction.json", "snapshots/*/prior"} {
		for _, wayOut := range []string{"backup", "move"} {
			t.Run(strings.ReplaceAll(damaged, "/", " ")+", "+wayOut, func(t *testing.T) {
				withInterruptedPreferences(t, func(h interruptedPreferences) {
					h.restoreRun(t, "apply-interrupted", []configrestore.Action{
						{Kind: configrestore.ActionCopy, Strategy: "copy", Source: h.file(t, "held.json", wrapHeld), Target: h.wrap, SourceMode: 0o600, SnapshotRequired: true},
					})
					h.interrupt(t)
					putBack := h.damage(t, damaged)
					for _, dryRun := range []bool{true, false} {
						result := h.apply(t, dryRun)
						wantHeld(t, "apply", result, map[bool]string{true: "planned", false: "applied"}[dryRun], h.record(t))
						if text := held(result.Warnings)[0].Message; !strings.Contains(text, movedAway) || strings.Contains(text, "does not know") {
							t.Errorf("dry run %t: %s", dryRun, text)
						}
					}
					h.wantFile(t, h.wrap, wrapHeld)
					h.wantFile(t, h.ruler, rulerWritten)

					want := wrapWritten
					if wayOut == "backup" {
						putBack()
					} else if err := os.Rename(h.record(t), filepath.Join(t.TempDir(), "kept")); err != nil {
						t.Fatal(err)
					} else {
						want = "{\"wrap\": true, \"theme\": 1}\n"
					}
					if again := h.apply(t, false); again.Outcome != "complete" {
						t.Fatalf("second apply = %+v, %+v", again.Settings, again.Warnings)
					}
					h.wantFile(t, h.wrap, want)
				})
			})
		}
	}
}

// A step that ends the wait is in every message about a held preference, also when
// Endstate knows no cure for the cause. revert --skip-pending is none: it goes past the
// interrupted restore, which goes on holding the preference.
func TestTheAdviceForAHeldPreferenceEndsTheWait(t *testing.T) {
	refused := desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key")
	move := func(t *testing.T, h interruptedPreferences) {
		if err := os.Rename(h.record(t), filepath.Join(t.TempDir(), "kept")); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		plan   *desktopsettings.Error
		advice string
		follow func(t *testing.T, h interruptedPreferences)
		wrap   string // after the second apply
	}{
		"the desktop allows it": {
			plan: refused.Fix("ask the administrator to remove the lock").Or("run the command without a desktop session"), advice: theLock,
			follow: func(_ *testing.T, h interruptedPreferences) { h.desktop.allow() }, wrap: wrapWritten,
		},
		"no step is known": {
			plan:   desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "the store gives no reason"),
			advice: "To go on without this undo, move ",
			follow: move, wrap: "{\"wrap\": true, \"theme\": 1}\n",
		},
		"the step does not help": {
			plan:   refused.Fix("ask the administrator to remove the lock").Or("run the command without a desktop session"),
			advice: "To go on without this undo, move ", follow: move, wrap: "{\"wrap\": true, \"theme\": 1}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				h.hold(t, h.wrap, wrapHeld)
				h.desktop.plan = tc.plan
				result := h.apply(t, false)
				wantHeld(t, "apply", result, "applied", tc.advice)
				if text := held(result.Warnings)[0].Message; strings.Contains(text, "--skip-pending") {
					t.Errorf("the advice does not end the wait: %s", text)
				}
				h.wantFile(t, h.wrap, wrapHeld)
				tc.follow(t, h)
				if again := h.apply(t, false); again.Outcome != "complete" {
					t.Fatalf("second apply = %+v, %+v", again.Settings, again.Warnings)
				}
				h.wantFile(t, h.wrap, tc.wrap)
			})
		})
	}
}

// An edited file waits for nothing: its earlier content is in the history, so the preference goes
// into the file as the person left it.
func TestAnEditedFileOfAnInterruptedRestoreHoldsNoPreference(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.hold(t, h.wrap, wrapHeld)
		h.desktop.allow()
		putFile(t, h.wrap, "{\"wrap\": false, \"theme\": 2}\n")
		for _, dryRun := range []bool{true, false} {
			result, outcome := h.apply(t, dryRun), map[bool]string{true: "preview", false: "complete"}[dryRun]
			if result.Outcome != outcome || !strings.Contains(stoppedEarly(result.Warnings), h.wrap) {
				t.Fatalf("apply, dry run %t = %+v, %+v", dryRun, result.Settings, result.Warnings)
			}
		}
		h.wantFile(t, h.wrap, "{\"wrap\": true, \"theme\": 2}\n")
		if data := revertData(t, RevertFlags{}); data.RevertCount != 1 || data.BackupLocation == nil {
			t.Fatalf("revert = %+v", data)
		}
		h.wantFile(t, h.wrap, wrapUnwritten)
	})
}

// A rollback and an apply of preferences say which targets their recovery changed back,
// because their own result lists none of them. The preview says it too, for what it can
// know, and the outcome stays as it is.
func TestARecoveryBesidePreferencesNamesWhatItChangedBack(t *testing.T) {
	for _, undo := range []bool{false, true} {
		t.Run(map[bool]string{false: "apply", true: "rollback"}[undo], func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				run := ""
				if undo {
					run = h.apply(t, false).StateRunID
				}
				copied, target := h.copyAction(t, "settings.json")
				reached, untouched := h.copyAction(t, "not-reached.json")
				h.restoreRun(t, "apply-interrupted", []configrestore.Action{copied, reached, h.desktopAction(true)})
				h.interrupt(t)
				h.file(t, "not-reached.json", "before") // as if it had stopped before this one
				setting := h.desktopTarget.Identity()
				for _, dryRun := range []bool{true, false} {
					var warnings []CommandWarning
					if undo {
						result, envErr := h.undo(run, dryRun)
						if envErr != nil {
							t.Fatalf("dry run %t: %+v", dryRun, envErr)
						}
						warnings = result.Warnings
					} else {
						result := h.apply(t, dryRun)
						if want := map[bool]string{true: "preview", false: "complete"}[dryRun]; result.Outcome != want {
							t.Errorf("dry run %t: outcome %s, want %s", dryRun, result.Outcome, want)
						}
						warnings = result.Warnings
					}
					if len(warnings) != 1 || warnings[0].Code != "interrupted_restore_undone" {
						t.Fatalf("dry run %t: warnings %+v", dryRun, warnings)
					}
					text := warnings[0].Message
					if !strings.Contains(text, target) || !strings.Contains(text, setting) || strings.Contains(text, untouched) || dryRun != strings.Contains(text, "The preview shows them as they are now") {
						t.Errorf("dry run %t: %s", dryRun, text)
					}
					h.wantFile(t, target, map[bool]string{true: "after", false: "before"}[dryRun])
				}
				if h.shown() != "absent" {
					t.Errorf("the desktop setting is %s", h.shown())
				}
			})
		})
	}
}

// The warnings of a result do not reach a person who reads only the error, so a rollback
// that fails names in both the setting that its recovery kept.
func TestAFailedRollbackNamesTheKeptSettingBesideItsResult(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		run := h.apply(t, false).StateRunID
		h.restoreRun(t, "apply-interrupted", []configrestore.Action{h.desktopAction(true)})
		h.interrupt(t)
		shown := false
		h.desktop.values[h.desktopTarget.Identity()] = desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}
		h.flatpak.uninstallErr = errors.New("flatpak is missing")
		result, envErr := h.undo(run, false)
		if envErr == nil || result == nil || !result.Partial {
			t.Fatalf("rollback = %+v, %+v", result, envErr)
		}
		kept := h.desktopTarget.Identity() + " " + keptSettingReason
		if !strings.Contains(envErr.Message, kept) || !slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return strings.Contains(w.Message, kept) }) {
			t.Errorf("error %q, warnings %+v", envErr.Message, result.Warnings)
		}
	})
}

// Only the packages of an app with a held preference stay, and packages whose app the
// record does not name. A generation of the package profile is undone as a whole, so it
// stays when it holds one of them.
func TestPackagesOfAHeldPreferenceStay(t *testing.T) {
	item := func(id, ref string) provision.ProvItem {
		return provision.ProvItem{ID: id, Ref: ref, Status: "installed"}
	}
	flatpak := &provision.Generation{Backend: "flatpak", AddedRefs: []string{"a.Editor", "b.Viewer", "c.Unnamed"},
		Items: []provision.ProvItem{item("editor", "a.Editor"), item("viewer", "b.Viewer")}}
	brew := &provision.Generation{Backend: "brew", AddedRefs: []string{"viewer"}, Items: []provision.ProvItem{item("viewer", "viewer")}}
	winget := &provision.Generation{Backend: "winget", AddedRefs: []string{"Example.Editor", "Example.Viewer"},
		AddedPackages: []provision.PackageRecord{{Ref: "Example.Editor", Source: "winget"}, {Ref: "Example.Viewer", Source: "winget"}},
		Items:         []provision.ProvItem{item("editor", "Example.Editor"), item("viewer", "Example.Viewer")}}
	nix := func(refs ...string) *provision.Generation {
		g := &provision.Generation{Backend: "nix", Native: "4", AddedRefs: refs}
		for _, ref := range refs {
			g.Items = append(g.Items, item(strings.TrimPrefix(ref, "nixpkgs#"), ref))
		}
		return g
	}
	header := &provision.Generation{Backend: settingsBackend}
	for name, tc := range map[string]struct {
		selected    []*provision.Generation
		goes, stays []string
	}{
		"side lane":               {[]*provision.Generation{header, flatpak, brew}, []string{"b.Viewer", "viewer"}, []string{"a.Editor", "c.Unnamed"}},
		"driver with sources":     {[]*provision.Generation{header, winget}, []string{"Example.Viewer"}, []string{"Example.Editor"}},
		"profile without the app": {[]*provision.Generation{header, nix("nixpkgs#jq"), flatpak}, []string{"nixpkgs#jq", "b.Viewer"}, []string{"a.Editor", "c.Unnamed"}},
		"profile with the app":    {[]*provision.Generation{header, nix("nixpkgs#jq", "nixpkgs#editor"), brew}, []string{"viewer"}, []string{"nixpkgs#jq", "nixpkgs#editor"}},
		"nothing but the app":     {[]*provision.Generation{header, nix("nixpkgs#editor")}, nil, []string{"nixpkgs#editor"}},
	} {
		left, stays := packagesWithout(tc.selected, map[string]bool{"editor": true})
		var goes []string
		for _, g := range left {
			goes = append(goes, g.AddedRefs...)
			if len(g.AddedPackages) > 0 && len(g.AddedPackages) != len(g.AddedRefs) {
				t.Errorf("%s: %+v and %+v differ", name, g.AddedPackages, g.AddedRefs)
			}
		}
		if !slices.Equal(goes, tc.goes) || !slices.Equal(stays, tc.stays) || !slices.Contains(left, header) {
			t.Errorf("%s: goes %v, stays %v", name, goes, stays)
		}
	}
	if len(flatpak.AddedRefs) != 3 || len(winget.AddedPackages) != 2 {
		t.Error("the selection changed the history")
	}
}

// The preferences of two apps share no package: the rollback keeps the app of the held
// one and removes the other, and the undo that finishes removes the rest.
func TestARollbackKeepsOnlyTheAppOfAHeldPreference(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.manifest = writeTempManifest(t, `{"version":1,"name":"two","apps":[
			{"id":"editor","driver":"flatpak","refs":{"linux":"`+editorRef+`"}},{"id":"viewer","driver":"flatpak","refs":{"linux":"`+viewerRef+`"}}],
			"settings":[{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"wrap","value":true},
			{"appId":"viewer","moduleId":"apps.viewer","sourceOs":"linux","id":"zoom","value":true}]}`)
		zoom, editors := filepath.Join(h.home, ".config", "editor", "zoom.json"), loadPlacementCatalogFn
		loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
			catalog, err := editors(root)
			if err != nil {
				return nil, err
			}
			catalog["apps.viewer"] = &modules.Module{ID: "apps.viewer", DisplayName: "Example Viewer",
				Platforms:        map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Driver: "flatpak", Ref: viewerRef}}},
				PortableSettings: map[string]modules.PortableSettingDef{"zoom": {Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": {File: ".config/editor/zoom.json", Format: "jsonc", Key: "zoom"}}}}}
			return catalog, nil
		}
		putFile(t, zoom, "{\"zoom\": false}\n")
		run := h.apply(t, false).StateRunID
		h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
		preview, envErr := h.undo(run, true)
		if envErr != nil || !slices.Equal(preview.RemovedRefs, []string{viewerRef}) {
			t.Fatalf("preview = %+v, %+v", preview, envErr)
		}
		result, envErr := h.undo(run, false)
		if envErr == nil || result == nil || !strings.Contains(envErr.Message, "Until then, Endstate does not remove "+editorRef+".") {
			t.Fatalf("rollback = %+v, %+v", result, envErr)
		}
		h.wantFile(t, zoom, "{\"zoom\": false}\n")
		h.wantApps(t, "rollback", editorRef)
		h.desktop.allow()
		if _, envErr := h.undo(run, false); envErr != nil {
			t.Fatalf("second rollback: %+v", envErr)
		}
		h.wantFile(t, h.wrap, wrapUnwritten)
		h.wantApps(t, "second rollback")
	})
}

// An apply that also restores configuration undoes the interrupted restore before that,
// so its result names the targets once, in the preview and in the live run.
func TestAnApplyOfBothKindsNamesWhatItsRecoveryChangedBackOnce(t *testing.T) {
	withBothKinds(t, func(h bothKinds) {
		copied, target := h.copyAction(t, "settings.json")
		h.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
		h.interrupt(t)
		for _, dryRun := range []bool{true, false} {
			result, named := h.apply(t, dryRun), 0
			for _, warning := range result.Warnings {
				if warning.Code == "interrupted_restore_undone" && strings.Contains(warning.Message, target) {
					named++
				}
			}
			if named != 1 {
				t.Errorf("dry run %t: the target is named %d times: %+v", dryRun, named, result.Warnings)
			}
			h.wantFile(t, target, map[bool]string{true: "after", false: "before"}[dryRun])
		}
	})
}

// A restore history that cannot be opened can hold every preference, and holds nothing
// else. The preview and the live run each name a folder that a person can move away, and
// then the apply finishes.
func TestEveryPreferenceWaitsForAHistoryThatCannotBeOpened(t *testing.T) {
	for _, follow := range []bool{true, false} { // the advice of the preview, or of the live run
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.holdFile(t, "edited file")
			transactions := filepath.Dir(h.record(t))
			if err := os.RemoveAll(transactions); err != nil {
				t.Fatal(err)
			}
			putFile(t, transactions, "")
			advice := map[bool]string{}
			for _, dryRun := range []bool{true, false} {
				result := h.apply(t, dryRun)
				left := held(result.Warnings)
				if result.Outcome != "partial" || len(left) != 1 || !strings.Contains(left[0].Message, "wrap, ruler of Example Editor are not written. ") {
					t.Fatalf("dry run %t: outcome %s, warnings %+v", dryRun, result.Outcome, result.Warnings)
				}
				_, rest, _ := strings.Cut(left[0].Message, "cannot use its restore records in ")
				advice[dryRun], rest, _ = strings.Cut(rest, ", so it does not know what an interrupted restore wrote.")
				if !strings.Contains(rest, "move that folder to another place. After the move, Endstate can no longer undo any earlier restore.") {
					t.Errorf("dry run %t: %s", dryRun, left[0].Message)
				}
			}
			h.wantFile(t, h.wrap, wrapUnwritten)
			if err := os.Rename(advice[follow], filepath.Join(t.TempDir(), "kept")); err != nil {
				t.Fatal(err)
			}
			if again := h.apply(t, false); again.Outcome != "complete" {
				t.Fatalf("second apply = %+v", again)
			}
			h.wantFile(t, h.wrap, wrapWritten)
		})
	}
}
