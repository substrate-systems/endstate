// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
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
	if testing.Short() || runtime.GOOS == "windows" { // the same computers on each system, and files are slow there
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
			if r.IntN(3) == 0 {
				here.copyApps(r)
			}
			paired := map[int]bool{} // it had two copies at some time
			for i := range here.copies {
				paired[i] = true
			}
			out := map[int]bool{} // the person left it out, whether it was here or not
			here.use()
			writeSettings("at first")
			path, answer, err := capturing(t, CaptureFlags{})
			if err != nil {
				t.Fatal(err)
			}
			if first := r.IntN(3); first > 0 {
				var picked []string
				choice := map[int]bool{} // both copies of an app get the same
				for _, app := range answer.AppsIncluded {
					i := modelNumber(ScanApp{Ref: app.ManifestID})
					pick, made := choice[i]
					if !made || i < 0 {
						pick = r.IntN(3) == 0
						choice[i] = pick
					}
					if pick {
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
				at := here
				at.older, at.blind, at.noNames = r.IntN(6) == 0, r.IntN(6) == 0, r.IntN(2) == 0
				at.use()
				if path, _, err = capturing(t, flags); err != nil {
					if !at.older && !at.blind {
						t.Fatal(err)
					}
					continue // nobody can find what the person named, or nothing is left
				}
			}

			var steps []string
			for step := range 3 {
				was, files := modelEntries(t, path), modelFiles(t, path)
				writeSettings(fmt.Sprint("at step ", step))
				before := here
				here = here.after(r)
				if len(here.copies) > 0 || r.IntN(6) == 0 {
					here.copyApps(r)
				}
				for i := range here.copies {
					paired[i] = true
				}
				healthy := here
				switch sources := []string{"winget", "msstore", "chocolatey", "uninstall_list"}; r.IntN(9) {
				case 0, 1:
					here.failed, here.part = map[string]bool{sources[r.IntN(4)]: true}, r.IntN(2) == 0
				case 2:
					here.empty = map[string]bool{[]string{"winget", "chocolatey"}[r.IntN(2)]: true} // a Store without apps is a true answer
				case 3:
					here.older, here.noNames = true, r.IntN(2) == 0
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
						if i := entry.number(); kind == "exclude" || i < 0 || here.has(i) {
							ids = append(ids, entry.ID)
						}
					}
					// Without details, the second entry of a package is a program of its own.
					ids = slices.DeleteFunc(ids, func(id string) bool { return strings.HasPrefix(id, "k") && strings.HasSuffix(id, "-1") })
					r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
					all := ids
					ids = slices.Clone(ids[:min(len(ids), 1+r.IntN(2))])
					for _, id := range slices.Clone(ids) { // both copies of an app
						for _, other := range all {
							if i := modelNumber(ScanApp{Ref: id}); i >= 0 && paired[i] && modelNumber(ScanApp{Ref: other}) == i && !slices.Contains(ids, other) {
								ids = append(ids, other)
							}
						}
					}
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
				steps = append(steps, fmt.Sprintf("%s only %q exclude %q pin %t failed %v part %t empty %v older %t without names %t blind %t copies %+v", kind, flags.Only, flags.Exclude, flags.Pin, here.failed, here.part, here.empty, here.older, here.noNames, here.blind, here.copies))
				fail := func(i int, format string, args ...any) {
					t.Helper()
					t.Errorf("seed %d step %d: %s\n app %s\n before %+v\n now    %+v\n was in the save %v\n was left out %+v\n steps\n  %s", seed, step, fmt.Sprintf(format, args...), modelName(max(i, 0)), before.apps[i], here.apps[i],
						rawOf(was, i), leftOutIn(t, path), strings.Join(steps, "\n  "))
				}
				next, saved, err := capturing(t, flags)
				silent := len(here.failed)+len(here.empty) > 0 || here.older || here.blind
				if err != nil {
					oneCopyGone := byOld && slices.ContainsFunc(slices.Collect(maps.Keys(named)), func(i int) bool { return paired[i] })
					noWinget := here.failed["winget"] || here.failed["uninstall_list"] || here.empty["winget"] || here.older || here.blind // so the uninstall list says nothing
					if kind == "only" && (byOld && silent || oneCopyGone) || kind != "plain" && noWinget && byEntry || kind == "exclude" && strings.HasPrefix(err.Message, "Nothing is left") ||
						byEntry && strings.Contains(err.Remediation, "cannot be named now") {
						here = healthy
						continue // nobody can find what the person named, or it was all
					}
					fail(-1, "the update failed: %+v", err)
					break
				}
				kinds[kind]++
				for i := range named {
					if out[i] = kind == "exclude"; !out[i] {
						delete(out, i)
					}
				}
				if kind != "only" {
					if lost := lostChoices(t, path, next); len(lost) > 0 {
						fail(-1, "the update lost of the choices of the person: %q, and has %+v", lost, leftOutIn(t, next))
					}
				}

				for i := range out {
					// The limit of the contract: it had no name when it was left out, and it comes from another
					// source now.
					fromElsewhere := func(entry manifest.LeftOutApp) bool {
						for _, app := range []modelApp{here.apps[i], here.copies[i]} {
							if app.source != "" && app.source != entry.Source {
								return true
							}
						}
						return false
					}
					// The same for an app of the save that comes from another source than the one just left out.
					if kind == "exclude" && named[i] && slices.ContainsFunc(matchingChoices(leftOutIn(t, next), i), func(entry manifest.LeftOutApp) bool {
						// Only its name is like the one of the save, so that one stays, and the warning says it.
						said := slices.ContainsFunc(saved.Warnings, func(w CommandWarning) bool {
							return w.Code == warningUncertainMatch && w.Source == entry.Source && w.Ref == entry.Ref && strings.Contains(w.Message, "stays in the save")
						})
						return slices.ContainsFunc(was, func(e modelEntry) bool {
							return e.number() == i && (said || entry.Name == "" && e.SeenSource != entry.Source)
						})
					}) {
						delete(out, i)
						paired[i] = true
						continue
					}
					choices := matchingChoices(leftOutIn(t, path), i)
					if len(choices) > 0 && !slices.ContainsFunc(choices, func(entry manifest.LeftOutApp) bool {
						return entry.Name != "" || !fromElsewhere(entry)
					}) {
						delete(out, i)
					}
				}

				for _, entry := range was { // the same limit for an app of the save, which then has it twice
					if i := entry.number(); i >= 0 && entry.DisplayName == "" && entry.SeenSource != here.apps[i].source {
						paired[i] = true
					}
				}

				is := modelEntries(t, next)
				// Two copies with two uninstall entries are two programs. The person left out one of them, and
				// the other one, from source, is new.
				beside := func(i int, source string) bool {
					if _, twice := here.copies[i]; !twice {
						return false
					}
					for _, pair := range [][2]modelApp{{here.apps[i], here.copies[i]}, {here.copies[i], here.apps[i]}} {
						left, other := pair[0], pair[1]
						has := func(app modelApp) bool {
							return slices.ContainsFunc(matchingChoices(leftOutIn(t, next), i), func(entry manifest.LeftOutApp) bool {
								return slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool {
									return strings.HasPrefix(cmp.Or(name.Key, name.Ref), fmt.Sprintf("K%d-%d-", i, app.key))
								})
							})
						}
						if other.source == source && left.entries > 0 && other.entries > 0 && left.key != other.key && has(left) && !has(other) {
							return true
						}
					}
					return false
				}
				for _, entry := range is {
					if i := entry.number(); i >= 0 && out[i] && beside(i, entry.SeenSource) {
						delete(out, i)
						kinds["beside"]++
					}
				}
				count := map[int]int{}
				for _, entry := range is {
					i := entry.number()
					if count[i]++; i >= 0 && count[i] > 1 && !paired[i] && len(rawOf(was, i)) < count[i] {
						fail(i, "it is in the save twice: %v", rawOf(is, i))
					}
					if i >= 0 && out[i] {
						fail(i, "it was left out and is in the save: %s", entry.raw)
					}
				}
				for i := range here.apps {
					if (kind == "plain" && !silent || kind == "only" && named[i]) && count[i] == 0 && !out[i] && !unnamed(next, i) && !warned(saved.Warnings, i) {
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
					kept := func(e modelEntry) bool {
						return e.number() == i && e.Version == entry.Version && e.manager() == entry.manager()
					}
					if !slices.ContainsFunc(is, kept) && !flags.Pin && !warned(saved.Warnings, i) {
						fail(i, "its pin changed in silence: %v", rawOf(is, i))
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
						if paired[i] { // the name does not say which copy the row is
							if (row.Change == "new" || row.Change == "moved" || row.Change == "same") && out[i] && !(row.Change == "new" && beside(i, row.Source)) {
								fail(i, "%s: the scan says %s", name, scanText(row))
							}
							continue
						}
						// It moved to a copy without an uninstall entry, from a source that gives no answer.
						hidden := app.entries == 0 && name == "as it was" && (here.failed[app.source] || here.empty[app.source])
						other := kind == "only" && !named[i] // nobody asked the update for it
						// The update could not read this app, so the save has its version of before.
						unread := silent && name == "every source answers" && slices.ContainsFunc(is, func(e modelEntry) bool {
							return e.number() == i && (e.SeenVersion != row.Version || e.Version != "" && e.Version != row.Version)
						})
						// Chocolatey does not say that the entry is its own. The person took in the entry alone.
						byName := func(row ScanApp) bool {
							return row.Source == "chocolatey" && !app.record && slices.ContainsFunc(is, func(e modelEntry) bool { return e.number() == i && e.SeenSource == "uninstall_list" })
						}
						switch {
						case warned(saved.Warnings, i):
							kinds["warned"]++
						case i < 0 && kind == "plain" && row.Change != "same" && row.Change != "left_out" && !silent,
							i >= 0 && row.Change == "gone" && isHere && !(hidden && row.Source != app.source),
							i >= 0 && row.Change == "new" && !(other && count[i] == 0 && !out[i] || kind == "exclude" && named[i]),
							i >= 0 && row.Change == "moved" && !other && !unread,
							i >= 0 && row.Change == "left_out" && !out[i] && !byName(row),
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

// has says that the computer has app i, from any source.
// Winget and Chocolatey can each have a package for one installation, with one uninstall entry for both.
// Whatever a source says at an update, a package that the person left out stays named and out of the save
// until --only names it, and a package of the save stays in it until --exclude does.
func TestTwoManagersOfOneInstallationKeepEveryChoice(t *testing.T) {
	const installations = 3
	seeds := uint64(120)
	if testing.Short() {
		seeds = 20
	}
	recordWindows(t, nil)
	emptyCatalog(func() {
		var all []string
		for i := range installations {
			entries := fmt.Sprintf("paint%d=Paint %c", i, 'A'+i)
			if i != 1 { // one of the Winget packages has only the entry that the other manager names too
				entries += fmt.Sprintf(",paint%dhelp=Paint %c Help", i, 'A'+i)
			}
			all = append(all,
				fmt.Sprintf("winget|Ex.Paint%c|Paint %c|1.0|%s", 'A'+i, 'A'+i, entries),
				fmt.Sprintf("chocolatey|paint%c|paint%c|1.0|paint%d=Paint %c", 'a'+i, 'a'+i, i, 'A'+i))
		}
		text := func(source, ref string) string { return source + ":" + ref }
		isPackage := func(name string) bool {
			return strings.HasPrefix(name, "winget:Ex.Paint") || strings.HasPrefix(name, "chocolatey:paint")
		}
		read := func(path string) (has, out []string) {
			save := readChoices(t, path)
			for _, app := range save.Apps {
				if at := installPlace(savedAppOf(app).capturedApp); isPackage(text(at.source, at.ref)) {
					has = append(has, text(at.source, at.ref))
				}
			}
			for _, entry := range save.LeftOut {
				for _, name := range entry.Names() {
					if at := text(name.Source, name.Ref); isPackage(at) {
						out = append(out, at)
					}
				}
			}
			return has, out
		}
		for seed := range seeds {
			r := rand.New(rand.NewPCG(seed, 11))
			windowsHas(append(slices.Clone(all), []string{"", "winget!", "blind|winget", "unnamed|winget", "chocolatey!"}[r.IntN(5)])...)
			path, _, err := capturing(t, CaptureFlags{})
			if err != nil {
				t.Fatalf("seed %d: %+v", seed, err)
			}
			var steps []string
			for step := range 5 {
				has, out := read(path)
				flags, named := CaptureFlags{Update: true, Manifest: path}, ""
				state := []string{"", "", "winget!", "blind|winget", "unnamed|winget", "chocolatey!", "blind|chocolatey", "uninstall_list!"}[r.IntN(8)]
				switch kind := r.IntN(4); {
				case kind == 0 && len(has) > 0:
					named = has[r.IntN(len(has))]
					for _, app := range readChoices(t, path).Apps { // its ID can be from before another manager named it
						if at := installPlace(savedAppOf(app).capturedApp); text(at.source, at.ref) == named {
							flags.Exclude = app.ID
						}
					}
				case kind == 1 && len(out) > 0:
					named = out[r.IntN(len(out))]
					flags.Only = named
				}
				windowsHas(append(slices.Clone(all), state)...)
				steps = append(steps, fmt.Sprintf("exclude %q only %q state %q", flags.Exclude, flags.Only, state))
				next, answer, err := capturing(t, flags)
				if err != nil {
					// The source of the app that --only names has to say whether the app is here.
					if source, _, _ := strings.Cut(named, ":"); flags.Only != "" && state == source+"!" {
						continue
					}
					t.Errorf("seed %d step %d: %+v\n%s", seed, step, err, strings.Join(steps, "\n"))
					break
				}
				hasNow, outNow := read(next)
				fail := func(what, name string) {
					t.Errorf("seed %d step %d: %s %s\n before %q, left out %q\n now %q, left out %q\n%s", seed, step, name, what, has, out, hasNow, outNow, strings.Join(steps, "\n"))
				}
				for _, name := range out {
					if flags.Only != "" && name == named {
						continue
					}
					_, ref, _ := strings.Cut(name, ":")
					joined := slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool { return w.Code == warningLeftOutJoined && w.Ref == ref })
					if !slices.Contains(outNow, name) && !joined {
						fail("is no longer named in leftOut", name)
					}
				}
				for _, name := range hasNow {
					if slices.Contains(out, name) && name != named && !slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool {
						return w.Code == warningLeftOutJoined && strings.HasSuffix(name, ":"+w.Ref)
					}) {
						fail("came in, and nobody named it", name)
					}
				}
				for _, name := range outNow {
					if slices.Contains(hasNow, name) {
						fail("is left out and in the save", name)
					}
				}
				for _, name := range has {
					if (flags.Exclude == "" || name != named) && !slices.Contains(hasNow, name) {
						fail("left the save", name)
					}
				}
				if flags.Exclude != "" && (slices.Contains(hasNow, named) || !slices.Contains(outNow, named)) {
					fail("was left out just now", named)
				}
				if flags.Only != "" && !slices.Contains(hasNow, named) {
					fail("was taken in just now", named)
				}
				path = next
			}
		}
	})
}

func (m modelComputer) has(i int) bool {
	_, one := m.apps[i]
	_, two := m.copies[i]
	return one || two
}

// matchingChoices gives the entries of leftOut with a name of app i.
func matchingChoices(entries []manifest.LeftOutApp, i int) (its []manifest.LeftOutApp) {
	for _, entry := range entries {
		for _, name := range entry.Names() {
			if modelNumber(ScanApp{Ref: name.Ref}) == i {
				its = append(its, name)
			}
		}
	}
	return its
}

func leftOutIn(t *testing.T, path string) []manifest.LeftOutApp {
	t.Helper()
	save, err := loadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	return save.LeftOut
}

// lostChoices gives every name that leftOut of the save was has, and leftOut of the save is has not. A
// name that the save itself holds is no loss.
func lostChoices(t *testing.T, was, is string) (lost []string) {
	t.Helper()
	names := func(path string, own bool) (names []string) {
		save, err := loadManifest(path)
		if err != nil {
			t.Fatal(err)
		}
		entries := save.LeftOut
		if own {
			for _, app := range save.Apps {
				entries = append(entries, leftOutEntry(savedAppOf(app).capturedApp))
			}
		}
		for _, entry := range entries {
			names = append(names, choiceNames(entry)...)
		}
		return names
	}
	now := names(is, true)
	return slices.DeleteFunc(names(was, false), func(name string) bool { return slices.Contains(now, name) })
}

// choiceNames are the names by which an entry of leftOut finds its app.
func choiceNames(entry manifest.LeftOutApp) (names []string) {
	names = append(names, entry.Source+" "+entry.Ref)
	if entry.Key != "" {
		names = append(names, "key "+entry.Key, "uninstall_list "+entry.Key)
	}
	if entry.Name != "" {
		names = append(names, "name "+arp.Known{Name: entry.Name, Version: entry.Version}.Title())
	}
	for _, also := range entry.Also {
		names = append(names, choiceNames(also)...)
	}
	return names
}

// unnamed says that the save names app i as one that it could not add.
func unnamed(path string, i int) bool {
	save, _ := loadManifest(path)
	return slices.ContainsFunc(save.UnreadApps, func(entry manifest.LeftOutApp) bool { return modelNumber(ScanApp{Ref: entry.Ref}) == i })
}

// warned says whether a warning names app i of the model.
func warned(warnings []CommandWarning, i int) bool {
	return slices.ContainsFunc(warnings, func(w CommandWarning) bool {
		// An app that follows its only look-alike is in the save as it is now.
		return i >= 0 && w.Code != "matched_by_likeness" && strings.Contains(strings.ToLower(w.Message), strings.ToLower(modelName(i)))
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
