// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// kind is a program that can stand beside others whose names start the same.
type kind int

const (
	aPackage    kind = iota // the package of the module
	aName                   // all of the name that the module expects
	anotherOne              // the same in another version and architecture
	aLongerName             // the name with one more word
	aLongName               // the name with more words
	noMaker                 // all of the name, and nobody who made it
	otherMaker              // all of the name, from somebody else
	newMaker                // the same, with the key of aName: its maker has a new name
	fromAStore              // all of the name, with the key of a store
	kinds
)

func (k kind) String() string {
	return [...]string{"package", "name", "other version", "longer name", "long name", "no maker", "other maker", "new maker", "store"}[k]
}

// lineup is a set of kinds.
type lineup int

func (p lineup) has(any ...kind) bool {
	return slices.ContainsFunc(any, func(k kind) bool { return p&(1<<k) != 0 })
}

func (p lineup) String() string {
	var names []string
	for k := range kinds {
		if p.has(k) {
			names = append(names, k.String())
		}
	}
	return "{" + strings.Join(names, ", ") + "}"
}

// all are the lineups that a computer can have: one entry has one key.
func all() (list []lineup) {
	for p := range lineup(1 << kinds) {
		if !p.has(aName) || !p.has(newMaker) {
			list = append(list, p)
		}
	}
	return list
}

// entries are the programs of p in the uninstall list. The keys sort as the kinds do, or the other way round.
func (p lineup) entries(reverse bool) (list []arp.Entry) {
	for k, entry := range map[kind]arp.Entry{
		aName:       {DisplayName: "Example Tuner 4.6", DisplayVersion: "4.6", Publisher: "Example Ltd."},
		anotherOne:  {DisplayName: "Example Tuner 4.7 (x64)", DisplayVersion: "4.7", Publisher: "Example"},
		aLongerName: {DisplayName: "Example Tuner Pro 4.8", DisplayVersion: "4.8", Publisher: "Example"},
		aLongName:   {DisplayName: "Example Tuner Beta Tools 4.9", DisplayVersion: "4.9", Publisher: "Example"},
		noMaker:     {DisplayName: "Example Tuner 5.0", DisplayVersion: "5.0"},
		otherMaker:  {DisplayName: "Example Tuner 5.1", DisplayVersion: "5.1", Publisher: "Somebody"},
		newMaker:    {DisplayName: "Example Tuner 5.2", DisplayVersion: "5.2", Publisher: "Renamed"},
		fromAStore:  {DisplayName: "Example Tuner", DisplayVersion: "5.3", Publisher: "Example"},
	} {
		of := k
		if k == newMaker {
			of = aName
		}
		if entry.Key = fmt.Sprintf("K%d-tuner", of); reverse {
			entry.Key = fmt.Sprintf("R%d-tuner", kinds-of)
		}
		if k == fromAStore {
			entry.Key = map[bool]string{false: "Steam App 7", true: "0123456789abcdef0123456789abcdef"}[reverse]
		}
		if p.has(k) {
			list = append(list, entry)
		}
	}
	return list
}

const itsName lineup = 1<<aName | 1<<anotherOne | 1<<noMaker

// again says which programs of a computer are the owner that a save has. The save knows the maker and the key of row.
func again(owner lineup, row lineup, sameKeys bool) lineup {
	switch {
	case owner.has(newMaker, otherMaker):
		owner |= itsName // the catalogue knows their maker
	case owner.has(aName) && row.has(aName) && sameKeys:
		owner |= 1 << newMaker
	}
	return owner
}

// ownerIn is the rule in words of its own: the package of the module, else a program with all of the name, else the
// one with the fewest more words, and last one from an unknown maker, by the name of that maker. A store has none.
func ownerIn(p lineup) (owner lineup) {
	for _, same := range []lineup{1 << aPackage, itsName, 1 << aLongerName, 1 << aLongName, 1 << newMaker, 1 << otherMaker} {
		if p&same != 0 {
			return same
		}
	}
	return 0
}

// rows says which of p a save has as an app of its own.
func (p lineup) rows() lineup { return p &^ (1 << noMaker) }

const (
	tunersFile  = `{"file":"of %s"}`
	tunersPrefs = `{"tabs":%v}`
)

// lookalikes is a Windows computer for which put gives the programs. The module knows who makes its app.
func lookalikes(t *testing.T) (put func(lineup, bool), save func(CaptureFlags) savedSetup) {
	t.Helper()
	install, capture := computerWith(t, "windows", []aProgram{{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
		{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"}, named: map[string][]string{"windows winget": {"Vendor.Tuner"}}}})
	root := resolveRepoRootFn()
	writeRepoFile(t, root, "catalog/app-facts.json", `{"version":1,"publishers":{"apps.tuner":["Example"]},"apps":[],"suggestions":[]}`)
	catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("the catalogue is not valid: %v %v", err, diagnostics)
	}
	placement := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = placement })
	loadCaptureModuleCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return catalog, nil, nil
	}
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.FilterCatalogForPlatform(catalog, captureGOOSFn()), nil
	}
	put = func(p lineup, reverse bool) {
		copies := []aCopy{{"winget", "Vendor.Other", "Other"}}
		if p.has(aPackage) {
			copies = append(copies, aCopy{"winget", "Vendor.Tuner", "Example Tuner"})
		}
		install(copies)
		readARPInventoryFn = func() []arp.Entry { return p.entries(reverse) }
	}
	return put, func(flags CaptureFlags) savedSetup {
		t.Helper()
		saved, failed := capture(flags)
		if failed != nil {
			t.Fatalf("%+v", failed)
		}
		return saved
	}
}

// settingsNow writes the settings of the module as the word and the switch of a run.
func settingsNow(t *testing.T, word string, tabs bool) {
	t.Helper()
	putHome(t, os.Getenv("HOME"), map[string]string{tunerFile: fmt.Sprintf(tunersFile, word), tunerPrefs: fmt.Sprintf(tunersPrefs, tabs)})
}

// tunersIn says what a save has of the module: the word in its file, the switch, and the kind of the row that has it.
func tunersIn(t *testing.T, saved savedSetup) (word, tabs string, owner lineup) {
	t.Helper()
	mf, failed := loadManifest(saved.Path)
	if failed != nil {
		t.Fatal(failed)
	}
	for _, s := range mf.Settings {
		if s.ModuleID != "apps.tuner" {
			continue
		}
		tabs = string(s.Value)
		for _, app := range mf.Apps {
			switch name := app.DisplayName; {
			case app.ID != s.AppID:
			case app.Refs["windows"] == "Vendor.Tuner":
				owner = 1 << aPackage
			case strings.Contains(name, "Pro"):
				owner = 1 << aLongerName
			case strings.Contains(name, "Tools"):
				owner = 1 << aLongName
			case app.Fingerprint.Publisher == "Somebody":
				owner = 1 << otherMaker
			case app.Fingerprint.Publisher == "Renamed":
				owner = 1 << newMaker
			case strings.HasSuffix(name, "Tuner"):
				owner = 1 << fromAStore
			default:
				owner = itsName
			}
		}
	}
	for _, text := range saved.Texts {
		if _, rest, found := strings.Cut(text, `{"file":"of `); found && !strings.HasPrefix(rest, "other") {
			word = strings.TrimSuffix(strings.TrimSpace(rest), `"}`)
		}
	}
	return word, tabs, owner
}

// told says that a run said something of the module.
func told(warnings []CommandWarning, code, words string) bool {
	return slices.ContainsFunc(warnings, func(w CommandWarning) bool {
		return w.ModuleID == "apps.tuner" && (code == "" || w.Code == code) && strings.Contains(w.Message, words)
	})
}

// isTunersIn checks what a save has of the module.
func isTunersIn(t *testing.T, what string, saved savedSetup, word, tabs string, owner lineup) {
	t.Helper()
	if gotWord, gotTabs, got := tunersIn(t, saved); gotWord != word || gotTabs != tabs || got != owner {
		t.Errorf("%s has the file %q and the preference %q of %v, want %q and %q of %v", what, gotWord, gotTabs, got, word, tabs, owner)
	}
}

// few are the lineups that are small enough for a run of the whole command with each other one.
func few(most int) (list []lineup) {
	for _, p := range all() {
		if bits.OnesCount(uint(p)) <= most {
			list = append(list, p)
		}
	}
	return list
}

// fewSaves gives a save of each small lineup, without and with the other order of the keys.
func fewSaves(t *testing.T, put func(lineup, bool), save func(CaptureFlags) savedSetup) map[lineup]map[bool]string {
	t.Helper()
	settingsNow(t, "old", true)
	folder, was := t.TempDir(), map[lineup]map[bool]string{}
	for _, p := range few(2) {
		was[p] = map[bool]string{}
		for _, reverse := range []bool{false, true} {
			put(p, reverse)
			was[p][reverse] = save(CaptureFlags{Out: filepath.Join(folder, fmt.Sprintf("%d%v.endstate", p, reverse))}).Path
		}
	}
	return was
}

// Of several programs that fit one module, the same one has its files and its preferences in every save, whatever the
// keys of the uninstall list are.
func TestOneProgramOwnsTheSettingsInASave(t *testing.T) {
	put, save := lookalikes(t)
	settingsNow(t, "old", true)
	for _, p := range all() {
		for _, reverse := range []bool{false, true} {
			what, owner := fmt.Sprintf("a save of %v (reverse %v)", p, reverse), ownerIn(p)
			put(p, reverse)
			saved := save(CaptureFlags{})
			if p.rows()&owner != 0 {
				isTunersIn(t, what, saved, "old", "true", owner)
				continue
			}
			isTunersIn(t, what, saved, "", "", 0)
			if p != 0 && !told(saved.Warnings, portable.ReasonNoIdentity, "were not read") {
				t.Errorf("%s does not say that it lacks the preferences: %v", what, saved.Warnings)
			}
		}
	}
}

// An update takes the settings of the program that has them in the save, or leaves them as they are.
func TestAnUpdateReadsOnlyTheOwnerInTheSave(t *testing.T) {
	put, save := lookalikes(t)
	was := fewSaves(t, put, save)
	settingsNow(t, "new", false)
	check := func(before, now lineup, reversed, reverse bool) {
		put(now, reverse)
		what := fmt.Sprintf("an update of %v to %v (reverse %v to %v)", before, now, reversed, reverse)
		saved := save(CaptureFlags{Update: true, Manifest: was[before][reversed]})
		owner := ownerIn(before)
		held := before.rows()&owner != 0
		if !held { // the save has nothing of the module
			owner = ownerIn(before.rows() | now)
		}
		// A saved program with the name of the owner, which is no longer here.
		gone := before & (1<<otherMaker | 1<<newMaker | 1<<fromAStore) &^ now
		here := now.rows() & owner
		if !held && gone.has(newMaker) && reversed == reverse && now.has(aName) && owner.has(aName) { // it has the same key
			gone, owner = gone&^(1<<newMaker), 1<<newMaker
		}
		if before.rows()&owner != 0 {
			here = now.rows() & again(owner, before, reversed == reverse)
		}
		switch here := here != 0; {
		case here && !held && gone != 0 && !owner.has(aLongerName, aLongName): // the update asks before it adds the program
			isTunersIn(t, what, saved, "", "", 0)
			if !saved.says("uncertain_match", "") || !told(saved.Warnings, "", "not read") {
				t.Errorf("%s does not say that it lacks the settings: %v", what, saved.Warnings)
			}
		case here:
			isTunersIn(t, what, saved, "new", "false", owner)
		case held:
			isTunersIn(t, what, saved, "old", "true", owner)
			if !told(saved.Warnings, "", "The transfer keeps the value from the earlier capture.") {
				t.Errorf("%s does not say that it keeps the preference: %v", what, saved.Warnings)
			}
		default:
			isTunersIn(t, what, saved, "", "", 0)
		}
	}
	for i, before := range few(2) {
		for j, now := range few(2) {
			reverse := (i+j)%2 != 0
			check(before, now, reverse, reverse)
			if bits.OnesCount(uint(before)) < 2 {
				check(before, now, !reverse, !reverse)
			}
			if bits.OnesCount(uint(now)) < 2 { // installed again, with other keys
				check(before, now, !reverse, reverse)
			}
		}
	}
}

// An update of chosen apps says what it did not read, and nothing else about the module.
func TestAnUpdateOfAChosenAppSpeaksOnlyOfThatApp(t *testing.T) {
	put, save := lookalikes(t)
	idOf := func(p lineup) string { return wingetIDToManifestID(p.entries(false)[0].Key) }
	const name, longer, store lineup = 1 << aName, 1 << aLongerName, 1 << fromAStore
	for _, test := range []struct {
		before, now, chosen lineup
		word, tabs          string
		owner               lineup
		says                string
	}{
		{name | longer, name | longer, longer, "old", "true", itsName, "The transfer keeps the value from the earlier capture."},
		{name | longer, name | longer, name, "new", "false", itsName, ""},
		{longer, longer, longer, "old", "true", longer, "The transfer keeps the value from the earlier capture."},
		{0, name | longer, longer, "", "", 0, "has no settings of"},
		{store, name, name, "new", "false", itsName, ""}, // the way that the hint of uncertain_match names
	} {
		settingsNow(t, "old", true)
		put(test.before, false)
		first := save(CaptureFlags{})
		settingsNow(t, "new", false)
		put(test.now, false)
		what := fmt.Sprintf("an update of %v to %v with only %v", test.before, test.now, test.chosen)
		saved := save(CaptureFlags{Update: true, Manifest: first.Path, Only: idOf(test.chosen)})
		isTunersIn(t, what, saved, test.word, test.tabs, test.owner)
		for _, w := range saved.Warnings {
			if w.ModuleID == "apps.tuner" && (test.says == "" || !strings.Contains(w.Message, test.says)) {
				t.Errorf("%s says %+v", what, w)
			}
		}
		if test.says != "" && !told(saved.Warnings, "", test.says) {
			t.Errorf("%s does not say %q: %+v", what, test.says, saved.Warnings)
		}
	}
}

// A setup gives the preferences to the program that had them, and to no other one with a similar name.
func TestASetupGivesSettingsToTheirOwner(t *testing.T) {
	put, save := lookalikes(t)
	was := fewSaves(t, put, save)
	for _, before := range few(2) {
		owner := before.rows() & ownerIn(before)
		if owner == 0 {
			continue // nothing to bring back
		}
		t.Run(before.String(), func(t *testing.T) {
			targetComputer{goos: modules.PlatformWindows}.use(t)
			t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
			row := owner
			if owner.has(anotherOne) { // the newest one has the settings
				row = 1 << anotherOne
			}
			for _, now := range few(3 - bits.OnesCount(uint(before))) {
				for i, reverse := range []bool{false, true} {
					want, tabs := "skipped/setting_owner_unavailable", "false"
					if now&again(ownerIn(before), row, i == 0) != 0 || now.has(aPackage) && !owner.has(aLongerName, aLongName) || owner.has(aPackage) {
						want, tabs = "applied", "true"
					}
					for _, folder := range []string{"HOME", "ENDSTATE_ROOT", "ENDSTATE_STATE_ROOT"} { // without what the setup before noted
						if err := os.RemoveAll(os.Getenv(folder)); err != nil {
							t.Fatal(err)
						}
					}
					settingsNow(t, "new", false)
					computer := targetComputer{goos: modules.PlatformWindows, listed: now.entries(reverse), packages: map[string]string{}}
					if now.has(aPackage) {
						computer.packages["winget:Vendor.Tuner"] = "4.6"
					}
					computer.is(t)
					raw, failed := RunApply(ApplyFlags{Manifest: was[before][false], EnableRestore: true})
					if failed != nil {
						t.Fatalf("%+v", failed)
					}
					var got string
					for _, s := range raw.(*ApplyResult).Settings {
						if s.ModuleID == "apps.tuner" {
							got = strings.TrimSuffix(s.Status+"/"+s.Reason, "/")
						}
					}
					is := func(path string) string {
						data, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), filepath.FromSlash(path)))
						return string(data)
					}
					if got != want || is(tunerPrefs) != fmt.Sprintf(tunersPrefs, tabs == "true") || is(tunerFile) != fmt.Sprintf(tunersFile, "old") {
						t.Errorf("on %v (reverse %v) the preference is %q with %s and the file is %s, want %q", now, reverse, got, is(tunerPrefs), is(tunerFile), want)
					}
				}
			}
		})
	}
}

// The same on every computer, for the step of a setup that finds the app. Each saved program has a row of its own.
func TestASetupFindsTheSavedProgramInEveryLineup(t *testing.T) {
	lookalikes(t)
	catalog, err := loadPlacementCatalogFn("")
	if err != nil {
		t.Fatal(err)
	}
	for row := range kinds {
		if row == aPackage || row == noMaker {
			continue // a package manager looks for the one, and the other one has no row
		}
		entry := lineup(1 << row).entries(false)[0]
		app := manifest.App{ID: "saved", DisplayName: entry.DisplayName, Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher}}
		for _, now := range all() {
			for i, reverse := range []bool{false, true} {
				want := now&again(1<<row, 1<<row, i == 0) != 0 || now.has(aPackage) && row != aLongerName && row != aLongName
				if lineup(1<<row)&itsName != 0 {
					want = now&again(itsName, 1<<row, i == 0) != 0 || now.has(aPackage)
				} else if row == fromAStore {
					want = now.has(row) && i == 0 // the same game or web app, which has no settings of the module
				}
				computer := targetComputer{goos: modules.PlatformWindows, listed: now.entries(reverse), packages: map[string]string{}}
				if now.has(aPackage) {
					computer.packages["winget:Vendor.Tuner"] = "4.6"
				}
				computer.is(t)
				mf := &manifest.Manifest{Apps: []manifest.App{app}, Settings: []manifest.PortableSetting{{AppID: "saved", ModuleID: "apps.tuner", ID: "tabs", SourceOS: "windows"}}}
				p := &hostPlacement{skipped: []modules.AppResolution{{AppID: "saved", Name: app.DisplayName, Reason: modules.ReasonNoPackageIdentity}}}
				if p.takeHere(mf, catalog); (len(p.here) == 1) != want || len(mf.Here) != len(p.here) || len(p.skipped)+len(p.here) != 1 {
					t.Errorf("%v on %v (reverse %v): %+v is here and %+v is not, want it here: %v", row, now, reverse, p.here, p.skipped, want)
				}
			}
		}
	}
}

// The shipped modules of apps that have a neighbour with a similar name. With the app gone, the settings that it left
// behind are nobody's, and on a computer with the neighbour alone they go nowhere.
func TestAShippedModuleKnowsItsAppBesideANeighbour(t *testing.T) {
	const code, options = "AppData/Roaming/Code/User/settings.json", "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"
	backup := func(on bool) string {
		return strings.Replace(string(configdoc.NewXCU()), "</oor:items>", fmt.Sprintf(`<item oor:path="/org.openoffice.Office.Common/Save/Document"><prop oor:name="CreateBackup" oor:op="fuse"><value>%v</value></prop></item>`+"\n</oor:items>", on), 1)
	}
	const vscode, insiders = "Microsoft.VisualStudioCode", "Microsoft.VisualStudioCode.Insiders"
	for name, test := range map[string]struct {
		module, file string
		old, new     string   // the file
		value        string   // of old
		app          []string // its name and version, or its package
		neighbour    []string
	}{
		"code":                          {"vscode", code, `{"editor.tabSize":3}`, `{"editor.tabSize":5}`, "3", []string{"Microsoft Visual Studio Code", "1.99.0"}, []string{"Microsoft Visual Studio Code Insiders", "1.100.0"}},
		"code for one person":           {"vscode", code, `{"editor.tabSize":3}`, `{"editor.tabSize":5}`, "3", []string{"Microsoft Visual Studio Code (User)", "1.99.0"}, []string{"Microsoft Visual Studio Code Insiders (User)", "1.100.0"}},
		"code from winget":              {"vscode", code, `{"editor.tabSize":3}`, `{"editor.tabSize":5}`, "3", []string{vscode}, []string{"Microsoft Visual Studio Code Insiders", "1.100.0"}},
		"code and winget's insiders":    {"vscode", code, `{"editor.tabSize":3}`, `{"editor.tabSize":5}`, "3", []string{"Microsoft Visual Studio Code", "1.99.0"}, []string{insiders}},
		"code and insiders from winget": {"vscode", code, `{"editor.tabSize":3}`, `{"editor.tabSize":5}`, "3", []string{vscode}, []string{insiders}},
		"obs and its beta":              {"obs-studio", obsPrefs, obsHidden, obsShown, "false", []string{"OBS Studio", "32.0.1"}, []string{"OBS Studio Beta", "33.0.0"}},
		"obs and tools for it":          {"obs-studio", obsPrefs, obsHidden, obsShown, "false", []string{"OBS Studio", "32.0.1"}, []string{"OBS Studio Tools", "31.0"}},
		"an office and its help":        {"libreoffice", options, backup(true), backup(false), "true", []string{"LibreOffice 24.8.4.2", "24.8.4.2"}, []string{"LibreOffice 24.8 Help Pack (English (United States))", "24.8.4.2"}},
	} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, reverse %v", name, reverse), func(t *testing.T) {
				put, capture := computerWith(t, "windows", []aProgram{{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}}})
				shipped(t, test.module)
				entries := func(programs ...[]string) (listed []arp.Entry) {
					for _, program := range programs {
						if len(program) == 1 {
							continue
						}
						key := map[bool]string{false: "A", true: "C"}[reverse]
						if program[0] == test.neighbour[0] {
							key = "B"
						}
						listed = append(listed, arp.Entry{Key: key, DisplayName: program[0], DisplayVersion: program[1], Publisher: "Example"})
					}
					return listed
				}
				computer := func(programs ...[]string) {
					copies := []aCopy{{"winget", "Vendor.Other", "Other"}}
					for _, program := range programs {
						if len(program) == 1 {
							copies = append(copies, aCopy{"winget", program[0], "Microsoft Visual Studio Code"})
						}
					}
					put(copies)
					readARPInventoryFn = func() []arp.Entry { return entries(programs...) }
				}
				value := func(saved savedSetup) (owner string, values []string) {
					mf, failed := loadManifest(saved.Path)
					if failed != nil {
						t.Fatal(failed)
					}
					for _, s := range mf.Settings {
						for _, app := range mf.Apps {
							if s.ModuleID == "apps."+test.module && s.AppID == app.ID {
								owner, values = cmp.Or(app.Refs["windows"], app.DisplayName), append(values, string(s.Value))
							}
						}
					}
					return owner, values
				}
				home := os.Getenv("HOME")
				putHome(t, home, map[string]string{test.file: test.old})
				computer(test.app, test.neighbour)
				first, failed := capture(CaptureFlags{})
				if failed != nil {
					t.Fatalf("%+v", failed)
				}
				if owner, values := value(first); owner != test.app[0] || !slices.Equal(values, []string{test.value}) {
					t.Errorf("the save has %q of %q, want %q of %q; it says %v", values, owner, test.value, test.app[0], first.Warnings)
				}
				putHome(t, home, map[string]string{test.file: test.new})
				computer(test.neighbour)
				next, failed := capture(CaptureFlags{Update: true, Manifest: first.Path})
				if failed != nil {
					t.Fatalf("%+v", failed)
				}
				if owner, values := value(next); owner != test.app[0] || !slices.Equal(values, []string{test.value}) {
					t.Errorf("the update has %q of %q, want %q of %q", values, owner, test.value, test.app[0])
				}
				for _, both := range []bool{true, false} {
					there := [][]string{test.neighbour}
					if both {
						there = append(there, test.app)
					}
					target := targetComputer{goos: "windows", listed: entries(there...), files: map[string]string{test.file: test.new}, packages: map[string]string{}}
					for _, program := range there {
						if len(program) == 1 {
							target.packages["winget:"+program[0]] = "1.0"
						}
					}
					if len(test.app) == 1 && !both {
						continue // the setup installs the package
					}
					home := target.use(t)
					raw, failed := RunApply(ApplyFlags{Manifest: first.Path, EnableRestore: true})
					if failed != nil {
						t.Fatalf("%+v", failed)
					}
					for _, s := range raw.(*ApplyResult).Settings {
						if applied := s.Status != "skipped"; s.ModuleID == "apps."+test.module && applied != both {
							t.Errorf("with the app %v, the setup says %s %s", both, s.Status, s.Reason)
						}
					}
					// The preferences of the editor are in a file that a setup gives back also before the app is here.
					if changed := homeFiles(t, home)[test.file] != test.new; changed != both && test.module != "vscode" {
						t.Errorf("with the app %v, the setup changes the file: %v", both, changed)
					}
				}
			})
		}
	}
}

// The files of an app stay safe with every publisher that its entry shows, also when the catalogue expects another one:
// a save takes them, an update goes on with them under the same key, and a setup gives them back.
func TestAPublisherNeverCostsAnAppItsFiles(t *testing.T) {
	const config, card, key = "Programs/MSI Afterburner/MSIAfterburner.cfg", "Programs/MSI Afterburner/Profiles/VEN_0000.cfg", "Afterburner"
	put, capture := computerWith(t, "windows", []aProgram{{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}}})
	put([]aCopy{{"winget", "Vendor.Other", "Other"}})
	shipped(t, "msi-afterburner")
	writeRepoFile(t, resolveRepoRootFn(), "catalog/app-facts.json", `{"version":1,"publishers":{"apps.msi-afterburner":["Example Maker"]},"apps":[],"suggestions":[]}`)
	home, publishers := os.Getenv("HOME"), []string{"Example Maker", "MSI", "MSI Co., LTD", "Micro-Star INT'L CO., LTD.", "Example Inc."}
	save := func(flags CaptureFlags, key, publisher, word string) savedSetup {
		t.Helper()
		putHome(t, home, map[string]string{config: "[Settings]\nWord=" + word, card: "card " + word})
		readARPInventoryFn = func() []arp.Entry {
			entries := []arp.Entry{{Key: "Other", DisplayName: "Something Else", Publisher: "Example"}, {Key: key, DisplayName: "MSI Afterburner 4.6.6", DisplayVersion: "4.6.6", Publisher: publisher}}
			return entries[:1+min(len(key), 1)]
		}
		saved, failed := capture(flags)
		if failed != nil {
			t.Fatalf("%s: %+v", publisher, failed)
		}
		return saved
	}
	has := func(saved savedSetup, word string) bool {
		t.Helper()
		extracted, err := bundle.ExtractBundle(saved.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(extracted))
		texts := slices.Collect(maps.Values(textsBelow(t, filepath.Dir(extracted))))
		return slices.Contains(texts, "[Settings]\nWord="+word) && slices.Contains(texts, "card "+word)
	}
	for i, publisher := range publishers {
		first := save(CaptureFlags{}, key, publisher, "old")
		if !has(first, "old") || len(first.Apps) != 3 {
			t.Fatalf("the save of an entry of %q has %q of %q", publisher, first.Entries, first.Apps)
		}
		next := publishers[(i+1)%len(publishers)]
		if saved := save(CaptureFlags{Update: true, Manifest: first.Path}, key, next, "new"); !has(saved, "new") {
			t.Errorf("the entry of %q is one of %q now, and the update has %q", publisher, next, saved.Entries)
		}
		for _, other := range []string{key + "2", ""} { // of another publisher, or no entry
			if saved := save(CaptureFlags{Update: true, Manifest: first.Path}, other, "Somebody", "new"); !has(saved, "old") || saved.says("earlier_settings_not_found", "apps.msi-afterburner") != (other != "") {
				t.Errorf("with the key %q the update has %q and says %+v", other, saved.Entries, saved.Warnings)
			}
		}
	}
}
