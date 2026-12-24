// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// modelEntry is an app of a save as the file has it.
type modelEntry struct {
	manifest.App
	raw string
}

func (e modelEntry) number() int {
	texts := ScanApp{Ref: e.ID, Name: e.DisplayName, Saved: &SavedApp{Ref: e.Refs["windows"]}}
	if e.Fingerprint != nil {
		texts.Saved.ID = e.Fingerprint.Key
	}
	return modelNumber(texts)
}

func (e modelEntry) manager() string { return installPlace(savedAppOf(e.App).capturedApp).source }

func modelEntries(t *testing.T, path string) (entries []modelEntry) {
	t.Helper()
	var file struct{ Apps []json.RawMessage }
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &file); err != nil {
		t.Fatal(err)
	}
	for _, raw := range file.Apps {
		entry := modelEntry{raw: string(raw)}
		if err := json.Unmarshal(raw, &entry.App); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	return entries
}

// capturing runs a capture into a new file, and gives the answer too.
func capturing(t *testing.T, flags CaptureFlags) (path string, answer *CaptureResult, err *envelope.Error) {
	t.Helper()
	flags.Out = filepath.Join(t.TempDir(), "saved.jsonc")
	withFakeGenerations(nil, nil, func() {
		var raw any
		if raw, err = RunCapture(flags); err == nil {
			answer = raw.(*CaptureResult)
			path = answer.OutputPath
		}
	})
	return path, answer, err
}

// modelCatalog has a module with one settings file for each of the first apps. Some modules know their
// app by a package, some only by its name. The returned function writes the files.
func modelCatalog(t *testing.T) (map[string]*modules.Module, func(text string)) {
	home, catalog := t.TempDir(), map[string]*modules.Module{}
	for i, matches := range []modules.MatchCriteria{
		{Winget: []string{"V." + modelName(0)}},
		{UninstallDisplayName: []string{"^" + modelName(1)}},
		{Winget: []string{"V." + modelName(2)}, UninstallDisplayName: []string{"^" + modelName(2)}},
		{Chocolatey: []string{strings.ToLower(modelName(3))}},
		{UninstallDisplayName: []string{"^" + modelName(4)}},
	} {
		short := strings.ToLower(modelName(i))
		file := filepath.Join(home, short)
		catalog["apps."+short] = &modules.Module{ID: "apps." + short, DisplayName: modelName(i), Matches: matches,
			Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: file, Dest: "apps/" + short + "/settings"}}},
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/" + short + "/settings", Target: file}}}
	}
	return catalog, func(text string) {
		for id := range catalog {
			putFile(t, filepath.Join(home, strings.TrimPrefix(id, "apps.")), id+" "+text)
		}
	}
}

// modelFiles gives the settings file of each app in the save, with the restore entry that reads it.
func modelFiles(t *testing.T, path string) map[int]string {
	t.Helper()
	saved := map[int]string{}
	extracted, err := bundle.ExtractBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(extracted))
	file, err := manifest.LoadManifest(extracted)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range file.Restore {
		content, err := os.ReadFile(filepath.Join(filepath.Dir(extracted), entry.Source))
		if err != nil {
			t.Fatal(err)
		}
		saved[modelNumber(ScanApp{Ref: entry.FromModule})] += fmt.Sprintf("%+v %s", entry, content)
	}
	return saved
}

// Whatever happens on a computer between two saves, and whatever does not answer at the second one,
// an update keeps every app once and no left-out one. A scan right after it says nothing that is not
// so, except of an app that a warning named. With --only, every other app and its settings file stay
// byte for byte.
func TestAnUpdateKeepsEveryAppOnce(t *testing.T) {
	recordWindows(t, nil)
	seeds := uint64(1000)
	if testing.Short() {
		seeds = 150
	}
	kinds := map[string]int{}
	catalog, writeSettings := modelCatalog(t)
	withMockCatalog(catalog, nil, func() {
		for seed := range seeds {
			r := rand.New(rand.NewPCG(seed, 11))
			here := modelComputer{apps: map[int]modelApp{}, odd: r.IntN(2) == 0}
			for i := range modelApps {
				if r.IntN(4) > 0 {
					here.apps[i] = here.randomApp(r, i)
				}
			}
			out := map[int]bool{}   // the person left it out
			maybe := map[int]bool{} // the person took it out while it was not here
			here.use()
			writeSettings("at first")
			path, answer, err := capturing(t, CaptureFlags{})
			if err != nil {
				t.Fatal(err)
			}
			if first := r.IntN(3); first > 0 {
				var picked []string
				for _, app := range answer.AppsIncluded {
					i := modelNumber(ScanApp{Ref: app.ManifestID})
					if pick := r.IntN(3) == 0; pick {
						picked = append(picked, app.ManifestID)
						out[i] = first == 1
					} else {
						out[i] = first == 2
					}
				}
				flags := CaptureFlags{Exclude: strings.Join(picked, ","), Pin: r.IntN(4) == 0}
				if first == 2 {
					flags.Only, flags.Exclude = flags.Exclude, ""
				}
				if len(picked) == 0 {
					clear(out)
				}
				if path, _, err = capturing(t, flags); err != nil {
					t.Fatal(err)
				}
			}

			var steps []string
			for step := range 3 {
				was, files := modelEntries(t, path), modelFiles(t, path)
				writeSettings(fmt.Sprint("at step ", step))
				before := here
				here = here.after(r)
				healthy := here
				switch sources := []string{"winget", "msstore", "chocolatey", "uninstall_list"}; r.IntN(9) {
				case 0, 1:
					here.failed, here.part = map[string]bool{sources[r.IntN(4)]: true}, r.IntN(2) == 0
				case 2:
					here.empty = map[string]bool{[]string{"winget", "chocolatey"}[r.IntN(2)]: true} // a Store without apps is a true answer
				case 3:
					here.older = true
				case 4:
					here.blind = true
				}
				here.use()
				_, probe, err := capturing(t, CaptureFlags{})
				if err != nil {
					t.Fatalf("seed %d: %+v", seed, err)
				}

				flags := CaptureFlags{Update: true, Manifest: path, Pin: r.IntN(5) == 0}
				kind := []string{"plain", "plain", "plain", "only", "exclude"}[r.IntN(5)]
				named := map[int]bool{}
				byOld, byEntry := false, false // an ID of the save, and one of the uninstall list
				if kind != "plain" {
					var ids []string
					for _, app := range probe.AppsIncluded {
						ids = append(ids, app.ManifestID)
					}
					for _, entry := range was {
						if i := entry.number(); kind == "exclude" || i < 0 || here.apps[i] != (modelApp{}) {
							ids = append(ids, entry.ID)
						}
					}
					r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
					ids = ids[:min(len(ids), 1+r.IntN(2))]
					for _, id := range ids {
						named[modelNumber(ScanApp{Ref: id})] = true
						byEntry = byEntry || strings.HasPrefix(id, "k") || id == "base"
						byOld = byOld || slices.ContainsFunc(was, func(e modelEntry) bool { return e.ID == id })
					}
					if kind == "only" {
						flags.Only = strings.Join(ids, ",")
					} else {
						flags.Exclude = strings.Join(ids, ",")
					}
				}
				steps = append(steps, fmt.Sprintf("%s only %q exclude %q pin %t failed %v part %t empty %v older %t blind %t", kind, flags.Only, flags.Exclude, flags.Pin, here.failed, here.part, here.empty, here.older, here.blind))
				fail := func(i int, format string, args ...any) {
					t.Helper()
					t.Errorf("seed %d step %d: %s\n app %s\n before %+v\n now    %+v\n was in the save %v\n steps\n  %s", seed, step, fmt.Sprintf(format, args...), modelName(max(i, 0)), before.apps[i], here.apps[i],
						rawOf(was, i), strings.Join(steps, "\n  "))
				}
				next, saved, err := capturing(t, flags)
				silent := len(here.failed)+len(here.empty) > 0 || here.older || here.blind
				if err != nil {
					noWinget := here.failed["winget"] || here.failed["uninstall_list"] || here.empty["winget"] || here.older || here.blind // so the uninstall list says nothing
					if kind == "only" && byOld && silent || kind != "plain" && noWinget && byEntry || kind == "exclude" && strings.HasPrefix(err.Message, "Nothing is left") {
						here = healthy
						continue // nobody can find what the person named, or it was all
					}
					fail(-1, "the update failed: %+v", err)
					break
				}
				kinds[kind]++
				for i := range named {
					_, isHere := here.apps[i]
					delete(maybe, i)
					switch {
					case kind == "only":
						delete(out, i)
					case isHere || out[i]:
						out[i] = true
					default:
						maybe[i] = true
					}
				}

				is := modelEntries(t, next)
				count := map[int]int{}
				for _, entry := range is {
					i := entry.number()
					if count[i]++; i >= 0 && count[i] > 1 {
						fail(i, "it is in the save twice: %v", rawOf(is, i))
					}
					if i >= 0 && out[i] {
						fail(i, "it was left out and is in the save: %s", entry.raw)
					}
				}
				for i := range here.apps {
					if (kind == "plain" && !silent || kind == "only" && named[i]) && count[i] == 0 && !out[i] && !maybe[i] && !warned(saved.Warnings, i) {
						fail(i, "it is not in the save, and nothing says so")
					}
				}
				for _, entry := range was {
					i := entry.number()
					if kind == "only" && !named[i] && !slices.ContainsFunc(is, func(e modelEntry) bool { return e.raw == entry.raw }) {
						fail(i, "nobody named it, and the save has %v", rawOf(is, i))
					}
					if count[i] == 0 && !named[i] {
						fail(i, "it is no longer in the save")
					}
					if i < 0 || readVersion(entry.Version) == "" || count[i] == 0 {
						continue
					}
					if n := slices.IndexFunc(is, func(e modelEntry) bool { return e.number() == i }); (is[n].Version != entry.Version || is[n].manager() != entry.manager()) && !flags.Pin && !warned(saved.Warnings, i) {
						fail(i, "its pin changed in silence: %s", is[n].raw)
					}
				}

				if kind == "only" {
					filesNow := modelFiles(t, next)
					for i := range modelApps {
						if !named[i] && filesNow[i] != files[i] {
							fail(i, "nobody named it, and its settings are %q and were %q", filesNow[i], files[i])
						}
						if named[i] && files[i] != "" && filesNow[i] == "" {
							fail(i, "its settings left the save")
						}
						if !named[i] && files[i] != "" {
							kinds["kept files"]++
						}
					}
				}

				for name, computer := range map[string]modelComputer{"as it was": here, "every source answers": healthy} {
					computer.use()
					scanned := scan(t, ScanFlags{Manifest: next})
					checkRows(t, scanned.Apps, *scanned.Changes)
					for _, row := range scanned.Apps {
						i := modelNumber(row)
						app, isHere := here.apps[i]
						// It moved to a copy without an uninstall entry, from a source that gives no answer.
						hidden := app.entries == 0 && name == "as it was" && (here.failed[app.source] || here.empty[app.source])
						other := kind == "only" && !named[i] // nobody asked the update for it
						// The update could not read this app, so the save has its version of before.
						unread := silent && name == "every source answers" && slices.ContainsFunc(is, func(e modelEntry) bool {
							return e.number() == i && (e.SeenVersion != row.Version || e.Version != "" && e.Version != row.Version)
						})
						switch {
						case warned(saved.Warnings, i):
							kinds["warned"]++
						case i < 0 && kind == "plain" && row.Change != "same" && row.Change != "left_out" && !silent,
							i >= 0 && row.Change == "gone" && isHere && !(hidden && row.Source != app.source),
							i >= 0 && row.Change == "new" && !(other && count[i] == 0 && !out[i] || maybe[i] || kind == "exclude" && named[i]),
							i >= 0 && row.Change == "moved" && !other && !unread,
							i >= 0 && row.Change == "left_out" && !out[i] && !maybe[i],
							i >= 0 && row.Change == "same" && !isHere:
							fail(i, "%s: the scan says %s", name, scanText(row))
						}
					}
				}
				here, path = healthy, next
				if t.Failed() {
					return
				}
			}
		}
	})
	for _, want := range []string{"plain", "only", "exclude", "warned", "kept files"} {
		if kinds[want] == 0 {
			t.Errorf("the model never had %q: %v", want, kinds)
		}
	}
	t.Log(kinds)
}

// warned says whether a warning names app i of the model.
func warned(warnings []CommandWarning, i int) bool {
	return slices.ContainsFunc(warnings, func(w CommandWarning) bool {
		return i >= 0 && strings.Contains(strings.ToLower(w.Message), strings.ToLower(modelName(i)))
	})
}

func rawOf(entries []modelEntry, i int) (raw []string) {
	for _, entry := range entries {
		if entry.number() == i {
			raw = append(raw, strings.Join(strings.Fields(entry.raw), ""))
		}
	}
	return raw
}
