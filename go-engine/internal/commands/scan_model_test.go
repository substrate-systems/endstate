// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// modelApp is an app as it really is on a computer of the model.
type modelApp struct {
	source  string // of the four sources of Windows
	version string
	key     int // its uninstall entries have another key with each number
	entries int
	record  bool // Chocolatey knows its entry
	maker   int  // its publisher has another name with each number
}

// modelComputer is a Windows computer whose apps the test knows.
type modelComputer struct {
	apps    map[int]modelApp
	copies  map[int]modelApp // a second copy of some apps, from another source
	failed  map[string]bool  // sources that do not answer
	part    bool             // and those of Winget give a part of their apps, as Winget does without internet
	older   bool             // Winget does not say which uninstall entries a package has
	noNames bool             // and then it gives no names either
	blind   bool             // Chocolatey does not either
	odd     bool             // some names have a number that is not the version, and some publishers change
	empty   map[string]bool  // sources that answer without any app
	damaged map[int]bool     // apps that their source cannot read
}

const modelApps = 10

func modelName(i int) string { return "Prog" + string(rune('A'+i)) }

// oddName is the name of an app like Java 8 Update 381 or Python 3.12.1, of which the version is another number.
func oddName(i int, version string) string {
	number := map[string]string{"1.9": "381", "1.10": "391", "2.0": "401", "3.0": "411"}[version]
	switch {
	case i%5 == 3:
		return strings.TrimSpace(modelName(i) + " 8 Update " + number)
	case i%5 == 4 && number != "":
		return modelName(i) + " 8." + number
	}
	return ""
}

func (m modelComputer) use() {
	app := func(ref, name, version string, keys ...string) driver.InstalledPackage {
		p := driver.InstalledPackage{Ref: ref, DisplayName: name, Version: version, InventoryRelationshipKnown: true}
		for _, key := range keys {
			p.InventoryLocalIdentifiers = append(p.InventoryLocalIdentifiers, `ARP\Machine\X64\`+key)
		}
		return p
	}
	entry := func(key, name, version string, maker int) arp.Entry {
		return arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + key, Key: key, DisplayName: name, DisplayVersion: version, Publisher: []string{"Example Software", "Example Software Ltd"}[maker%2]}
	}
	// Each source has one more app, because an empty list is a failure.
	closedUninstallKeys = nil
	listed := []arp.Entry{entry("base", "Base Thing", "1", 0)}
	packages := map[string][]driver.InstalledPackage{"winget": {app("Base.Winget", "Base", "1")}, "msstore": {app("9NBLGGH49999", "Base Store", "1")}, "chocolatey": {app("chocolatey", "chocolatey", "1")}}
	add := func(i int, a modelApp) {
		// Many names have the version in them, and some the architecture.
		name := modelName(i)
		if a.version != "Unknown" && i%3 > 0 {
			name += " " + a.version
		}
		if odd := oddName(i, a.version); m.odd && odd != "" {
			name = odd
		}
		if i%3 == 2 {
			name += " (x64)"
		}
		var keys []string
		for n := range a.entries {
			keys = append(keys, fmt.Sprintf("K%d-%d-%d", i, a.key, n))
			if m.damaged[i] && a.source != "chocolatey" {
				closedUninstallKeys = append(closedUninstallKeys, keys[n])
				continue
			}
			listed = append(listed, entry(keys[n], []string{name, modelName(i) + " Helper"}[n], a.version, a.maker))
		}
		switch a.source {
		case "winget":
			packages[a.source] = append(packages[a.source], app("V."+modelName(i), name, a.version, keys...))
		case "msstore":
			packages[a.source] = append(packages[a.source], app(fmt.Sprintf("9NBLGGH4%04d", i), modelName(i), a.version))
		case "chocolatey":
			if !a.record {
				keys = nil
			}
			packages[a.source] = append(packages[a.source], app(strings.ToLower(modelName(i)), strings.ToLower(modelName(i)), a.version, keys...))
			if last := len(packages[a.source]) - 1; m.damaged[i] {
				packages[a.source][last] = driver.InstalledPackage{Ref: packages[a.source][last].Ref, Unreadable: true}
			}
		}
	}
	for i := range modelApps {
		for _, copies := range []map[int]modelApp{m.apps, m.copies} {
			if a, there := copies[i]; there {
				add(i, a)
			}
		}
	}
	answer := func(source string) ([]driver.InstalledPackage, error) {
		switch {
		case m.failed[source] && !m.part:
			return nil, errors.New("exit status 1")
		case m.empty[source]:
			return nil, nil
		}
		found := slices.Clone(packages[source])
		if m.failed[source] {
			found = found[:(len(found)+1)/2]
		}
		for i := range found {
			if m.older && m.noNames && source != "chocolatey" {
				found[i].DisplayName = ""
			}
			if m.older && source != "chocolatey" || m.blind && source == "chocolatey" {
				found[i].InventoryLocalIdentifiers, found[i].InventoryRelationshipKnown = nil, false
			}
		}
		if m.failed[source] {
			return found, driver.ErrUpdatesUnreachable
		}
		return found, nil
	}
	uninstallListErrorFn = func() error { return nil }
	if m.failed["uninstall_list"] { // Windows does not open all of it
		listed = listed[:(len(listed)+1)/2]
		uninstallListErrorFn = func() error { return errors.New("access is denied") }
	}
	useWindows(answer, listed)
}

// useWindows makes the engine see these packages and this uninstall list. Winget gives them in three
// answers, as it does on a computer: the list, the names and the details. An answer that would say
// nothing of any package is a failure.
func useWindows(answer func(source string) ([]driver.InstalledPackage, error), listed []arp.Entry) {
	wingetExportSourceFn = func(_ snapshot.Reader, source string) (list []snapshot.SnapshotApp, err error) {
		if source == "" {
			return exportOfBoth(answer)
		}
		packages, err := answer(source)
		for _, p := range packages {
			list = append(list, snapshot.SnapshotApp{ID: p.Ref, Version: p.Version})
		}
		return list, err
	}
	takeSnapshotSourceFn = func(_ snapshot.Reader, source string) (list []snapshot.SnapshotApp, err error) {
		packages, _ := answer(source)
		for _, p := range packages {
			if p.DisplayName != "" {
				list = append(list, snapshot.SnapshotApp{ID: p.Ref, Name: p.DisplayName, Version: p.Version})
			}
		}
		if len(list) == 0 {
			err = errors.New("exit status 1")
		}
		return list, err
	}
	wingetDetailsSourceFn = func(_ snapshot.Reader, source string) (map[string]snapshot.SnapshotApp, error) {
		packages, _ := answer(source)
		details := map[string]snapshot.SnapshotApp{}
		for _, p := range packages {
			if p.InventoryRelationshipKnown {
				details[strings.ToLower(p.Ref)] = snapshot.SnapshotApp{ID: p.Ref, Name: p.DisplayName, InventoryLocalIdentifiers: p.InventoryLocalIdentifiers, InventoryRelationshipKnown: true}
			}
		}
		if len(details) == 0 {
			return nil, errors.New("exit status 1")
		}
		return details, nil
	}
	enumerateWingetSourceFn = enumerateWingetSource
	resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
		if name == "winget" {
			return sourceWingetCaptureEnumerator{}, nil
		}
		found, err := answer(name)
		return fakeInstalledEnumerator{packages: found, err: err}, nil
	}
	readARPInventoryFn = func() []arp.Entry { return slices.Clone(listed) }
}

// exportOfBoth is the list of Winget without a source. An app that both sources have is in one of them only.
func exportOfBoth(answer func(source string) ([]driver.InstalledPackage, error)) (list []snapshot.SnapshotApp, err error) {
	seen := map[int]bool{}
	first := []string{"winget", "msstore"}
	if packages, _ := answer("winget"); len(packages)%2 == 0 {
		slices.Reverse(first)
	}
	for _, source := range first {
		packages, failed := answer(source)
		err = errors.Join(err, failed)
		for _, p := range packages {
			// Winget knows an app also when its list has no name for it.
			if i := modelNumber(ScanApp{Ref: p.Ref}); i >= 0 {
				if seen[i] {
					continue
				}
				seen[i] = true
			}
			list = append(list, snapshot.SnapshotApp{ID: p.Ref, Version: p.Version, Source: source})
		}
	}
	return list, err
}

// damage makes one app one that its source cannot read, on some computers.
func (m *modelComputer) damage(r *rand.Rand) {
	if i := r.IntN(modelApps); r.IntN(4) == 0 && (m.apps[i].source == "chocolatey" || m.apps[i].entries > 0) {
		m.damaged = map[int]bool{i: true}
	}
}

func randomModelApp(r *rand.Rand) modelApp {
	a := modelApp{source: []string{"winget", "winget", "msstore", "chocolatey", "uninstall_list", "uninstall_list"}[r.IntN(6)],
		version: []string{"1.9", "1.10", "2.0", "Unknown", "r3"}[r.IntN(5)], key: r.IntN(50)}
	switch a.source {
	case "winget":
		a.entries = r.IntN(3)
	case "chocolatey":
		a.entries, a.record = r.IntN(2), r.IntN(3) > 0
	case "uninstall_list":
		a.entries = 1
	}
	return a
}

// randomApp is an app that this computer can have as number i. No manager but Winget knows a name like Java 8 Update 381.
func (m modelComputer) randomApp(r *rand.Rand, i int) modelApp {
	a := randomModelApp(r)
	for m.odd && i%5 == 3 && a.source != "winget" && a.source != "uninstall_list" {
		a = randomModelApp(r)
	}
	return a
}

// after is the computer some time later.
func (m modelComputer) after(r *rand.Rand) modelComputer {
	later := modelComputer{apps: map[int]modelApp{}, odd: m.odd}
	rate := []int{0, 3, 6}[r.IntN(3)]
	for i := range modelApps {
		a, there := m.apps[i]
		if r.IntN(10) < rate {
			switch r.IntN(6) {
			case 0:
				there = false
			case 1: // from another source, or installed again
				a, there = m.randomApp(r, i), true
			case 2: // an update with a new key
				a.version, a.key = "3.0", a.key+1
				if m.odd && i%5 == 2 {
					a.maker++
				}
			default:
				a.version = []string{"1.9", "1.10", "3.0"}[r.IntN(3)]
			}
		}
		if there {
			later.apps[i] = a
		}
	}
	later.copies = maps.Clone(m.copies)
	return later
}

// copyApps gives some apps a second copy from another source, takes one away, or brings it up to date. One
// source has one app under one name.
func (m *modelComputer) copyApps(r *rand.Rand) {
	copies := map[int]modelApp{}
	for i := range modelApps {
		a, there := m.copies[i]
		switch r.IntN(8) {
		case 0:
			a, there = m.randomApp(r, i), true
			a.key += 100
		case 1:
			there = false
		case 2:
			a.version, a.key = "3.0", a.key+1
		}
		if there && a.source != m.apps[i].source && a.key%100 != m.apps[i].key {
			copies[i] = a
		}
	}
	m.copies = copies
}

// modelNumber says which app a row is of, or -1 for the base of the model.
func modelNumber(row ScanApp) int {
	texts := []string{row.Ref, row.Name}
	if row.Saved != nil {
		texts = append(texts, row.Saved.ID, row.Saved.Ref)
	}
	for _, text := range texts {
		text = strings.ToUpper(text)
		var i, key, n int
		if found, _ := fmt.Sscanf(text, "K%d-%d-%d", &i, &key, &n); found == 3 {
			return i
		}
		if found, _ := fmt.Sscanf(text, "9NBLGGH4%04d", &i); found == 1 && i < modelApps {
			return i
		}
		if at := strings.Index(text, "PROG"); at >= 0 && len(text) > at+4 {
			return int(text[at+4] - 'A')
		}
	}
	return -1
}

// The test knows what is on both computers, and the engine sees only the lists. Whatever happens
// between two readings, "gone", "new", "moved" and "same" are said only of an app that is so. What
// the engine could not know has a true reason. And when every source answered both times, an app
// that is gone or new is said to be.
func TestEveryAnswerOfAComparisonIsTrue(t *testing.T) {
	recordWindows(t, nil)
	seeds := uint64(1200)
	if testing.Short() {
		seeds = 200
	}
	said := map[string]int{}
	var warnings []CommandWarning // of the last save
	save := func(flags CaptureFlags) (path string, ids []string) {
		path, answer, err := capturing(t, flags)
		if err != nil {
			t.Fatalf("capture: %+v", err)
		}
		for _, app := range answer.AppsIncluded {
			ids = append(ids, app.ManifestID)
		}
		warnings = answer.Warnings
		return path, ids
	}
	emptyCatalog(func() {
		for seed := range seeds {
			r := rand.New(rand.NewPCG(seed, 7))
			before := modelComputer{apps: map[int]modelApp{}, odd: r.IntN(2) == 0}
			for i := range modelApps {
				if r.IntN(4) > 0 {
					before.apps[i] = before.randomApp(r, i)
				}
			}
			mode := []string{"all", "all", "exclude", "only", "no store apps", "chocolatey", "winget", "update"}[r.IntN(8)]
			before.older, before.blind = r.IntN(6) == 0, r.IntN(6) == 0
			flags, out := CaptureFlags{Pin: r.IntN(3) == 0}, map[int]bool{}
			switch mode {
			case "exclude", "only":
				before.use()
				_, ids := save(CaptureFlags{})
				r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
				picked := ids[:min(len(ids), 1+r.IntN(3))]
				if mode == "exclude" {
					flags.Exclude = strings.Join(picked, ",")
				} else {
					flags.Only = strings.Join(picked, ",")
				}
				for _, id := range ids {
					if i := modelNumber(ScanApp{Ref: id}); slices.Contains(picked, id) == (mode == "exclude") {
						out[i] = true
					}
				}
			case "no store apps":
				flags.ExcludeStoreApps = true
				for i, a := range before.apps {
					out[i] = a.source == "msstore"
				}
			case "chocolatey", "winget":
				flags.Drivers = []string{mode}
			}
			if r.IntN(4) == 0 && (mode == "all" || mode == "no store apps") {
				before.failed = map[string]bool{[]string{"msstore", "chocolatey", "uninstall_list"}[r.IntN(3)]: true}
				before.part = r.IntN(2) == 0
			}
			if mode == "all" || mode == "no store apps" {
				before.damage(r)
			}
			before.use()
			flags.Pin = flags.Pin && mode != "update" // an update keeps the pin of an older version
			path, ids := save(flags)
			if mode == "update" {
				second := before.after(r)
				second.use()
				path, _ = save(CaptureFlags{Update: true, Manifest: path})
				for _, id := range ids { // an update takes nothing out of the save, and leaves what it is not sure of
					i := modelNumber(ScanApp{Ref: id})
					a, saved := before.apps[i]
					if !saved {
						continue
					}
					if _, there := second.apps[i]; !there || warned(warnings, i) {
						second.apps[i] = a
					}
				}
				before = second
			}

			now := before.after(r)
			now.older, now.blind = r.IntN(6) == 0, r.IntN(6) == 0
			now.part = r.IntN(2) == 0
			switch sources := []string{"winget", "msstore", "chocolatey", "uninstall_list"}; r.IntN(6) {
			case 0:
				now.failed = map[string]bool{sources[r.IntN(4)]: true}
			case 1:
				now.failed = map[string]bool{"winget": true, "msstore": true}
			case 2:
				now.empty = map[string]bool{sources[r.IntN(3)]: true}
				if now.empty["msstore"] { // the Store alone lists nothing only on a computer without its apps
					now.empty["winget"] = true
				}
			}
			now.damage(r)
			for i := range modelApps {
				was, wasThere := before.apps[i]
				if is, isThere := now.apps[i]; wasThere && isThere && (before.damaged[i] || now.damaged[i]) {
					was.version = is.version // an app that nobody can read has the name that it had
					now.apps[i] = was
				}
			}
			now.use()
			answer := scan(t, ScanFlags{Manifest: path})
			checkRows(t, answer.Apps, *answer.Changes)

			_, readAtSave, _ := savedRecord(t, path)
			complete := (mode == "all" || mode == "exclude" || mode == "only") && len(before.failed)+len(now.failed)+len(now.empty)+len(before.damaged)+len(now.damaged) == 0 && !before.older && !now.older && !before.blind && !now.blind
			rows := map[int][]string{}
			for _, row := range answer.Apps {
				if i := modelNumber(row); i >= 0 {
					rows[i] = append(rows[i], scanText(row))
				}
			}
			for _, row := range answer.Apps {
				i := modelNumber(row)
				if i < 0 {
					if row.Change != "same" && (row.Change != "left_out" || len(out) == 0) && row.Reason != reasonSourceFailed && mode != "only" {
						t.Errorf("seed %d %s: the base of the model: %s", seed, mode, scanText(row))
					}
					continue
				}
				said[row.Change+" "+row.Reason]++
				was, wasThere := before.apps[i]
				is, isThere := now.apps[i]
				readable := was.version != "Unknown" && is.version != "Unknown"
				wrong := ""
				// The whole uninstall list was read. Only a copy without an entry, from a source that gives
				// no answer, can be there all the same, now or at the save.
				hidden := is.entries == 0 && was.entries > 0 && (now.failed[is.source] || now.empty[is.source])
				hid := was.entries == 0 && is.entries > 0 && !slices.Contains(readAtSave, was.source)
				// A save without details can have the second entry of a package as an app of its own.
				helperGone := row.Source == "uninstall_list" && strings.HasSuffix(row.Ref, "-1") && is.entries < 2
				switch {
				case row.Change == "gone" && isThere && !hidden && !helperGone, row.Change == "new" && wasThere && !hid,
					row.Change == "same" && !(wasThere && isThere && was.version == is.version),
					row.Change == "moved" && !(wasThere && isThere && was.version != is.version && readable),
					row.Change == "left_out" && !out[i]:
					wrong = "not true"
				case row.Reason == reasonOtherSource && was.source == is.source && (was.source != "chocolatey" || was.record && is.record) && !(before.older && was.entries == 2):
					wrong = "its source is the same"
				case row.Reason == reasonOtherSource && !complete && (before.failed[is.source] || now.failed[was.source] || now.empty[was.source]):
					wrong = "nobody can know that"
				case row.Reason == reasonSourceFailed && complete:
					wrong = "every source answered"
				case row.Reason == reasonNoVersion && readable && !flags.Pin:
					wrong = "the versions are there"
				case complete && wasThere && !isThere && !out[i] && row.Change != "gone", complete && !wasThere && row.Change != "new":
					wrong = "the engine could know it"
				}
				if wrong != "" {
					t.Errorf("seed %d %s: %s, %s\n before %+v failed %v older %t blind %t\n now    %+v failed %v empty %v older %t blind %t\n rows   %q", seed, mode, scanText(row), wrong, was, before.failed, before.older, before.blind, is, now.failed, now.empty, now.older, now.blind, rows[i])
				}
			}
			for i := range now.apps {
				if len(rows[i]) == 0 && len(now.failed)+len(now.empty)+len(now.damaged) == 0 && !now.older && !now.blind {
					t.Errorf("seed %d %s: app %d has no row: %+v\n%q", seed, mode, i, now.apps[i], answer.rows())
				}
			}
			if t.Failed() {
				return
			}
		}
	})
	for _, want := range []string{"same ", "new ", "gone ", "moved ", "left_out ", "not_checked " + reasonSourceFailed, "not_checked " + reasonOtherSource, "not_checked " + reasonNoVersion, "not_checked " + reasonUncertain} {
		if said[want] == 0 {
			t.Errorf("the model never had %q: %v", want, said)
		}
	}
	t.Log(said)
}

// The two computers of the seeds 481 and 787: an app that Winget or only its uninstall entry named
// is now one of the Store, which has no entry. An empty Store list beside the apps of Winget is what a
// computer without Store apps gives, so the model has no Store that hides an app this way.
func TestAnAppThatWentToTheStore(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		for unanswered, was := range map[string]modelApp{ // what the scan says without Winget
			"": {source: "winget", version: "1.9", key: 19, entries: 1},
			// Its own source is the uninstall list, which was read and has it no more.
			"gone": {source: "uninstall_list", version: "3.0", key: 26, entries: 1},
		} {
			before := modelComputer{apps: map[int]modelApp{6: was}}
			before.use()
			path, _, err := capturing(t, CaptureFlags{})
			if err != nil {
				t.Fatal(err)
			}
			moved := map[int]modelApp{6: {source: "msstore", version: "2.0"}}
			for _, tc := range []struct {
				name string
				now  modelComputer
				want string
			}{
				{"the Store names it", modelComputer{apps: moved}, ""},
				{"it was removed, and the Store has no app", modelComputer{empty: map[string]bool{"msstore": true}}, "gone"},
				{"no source of Winget names an app", modelComputer{apps: moved, empty: map[string]bool{"msstore": true, "winget": true}}, unanswered},
				{"Winget fails", modelComputer{apps: moved, failed: map[string]bool{"msstore": true, "winget": true}}, unanswered},
			} {
				tc.now.use()
				got := ""
				for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
					if modelNumber(row) == 6 && row.Change == "gone" {
						got = "gone"
					}
				}
				if got != tc.want {
					t.Errorf("%s, %s: the scan says %q, want %q", was.source, tc.name, got, tc.want)
				}
			}
		}
	})
}
