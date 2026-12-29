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
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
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

const (
	itsName lineup = 1<<aName | 1<<anotherOne | 1<<noMaker
	itself         = 1<<aPackage | itsName | 1<<newMaker | 1<<otherMaker
)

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

// closeness says how surely the owner p is the app itself.
func (p lineup) closeness() int {
	switch {
	case p&(1<<aPackage|itsName) != 0:
		return 2
	case p&itself != 0:
		return 1
	}
	return 0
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

// ownerInSave is the row that has the settings in a save of p. An app without a row can only take that of another copy.
func ownerInSave(p lineup) lineup {
	if owner := ownerIn(p); p.rows()&owner != 0 {
		return owner
	}
	return ownerIn(p.rows() & itself)
}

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

// tunerOf gives the kinds that a row of a save can be.
func tunerOf(app manifest.App) lineup {
	switch name := app.DisplayName; {
	case app.Refs["windows"] == "Vendor.Tuner":
		return 1 << aPackage
	case app.Refs["windows"] != "":
		return 0
	case !strings.HasPrefix(name, "Example Tuner"):
		return 0
	case strings.Contains(name, "Pro"):
		return 1 << aLongerName
	case strings.Contains(name, "Tools"):
		return 1 << aLongName
	case app.Fingerprint.Publisher == "Somebody":
		return 1 << otherMaker
	case app.Fingerprint.Publisher == "Renamed":
		return 1 << newMaker
	case strings.HasSuffix(name, "Tuner"):
		return 1 << fromAStore
	}
	return itsName
}

// tunersIn says what a save has of the module: the word in its file, the switch, the kind of the row that has it, and
// the kinds of all rows.
func tunersIn(t *testing.T, saved savedSetup) (word, tabs string, owner, rows lineup) {
	t.Helper()
	mf, failed := loadManifest(saved.Path)
	if failed != nil {
		t.Fatal(failed)
	}
	for _, app := range mf.Apps {
		rows |= tunerOf(app)
	}
	for _, s := range mf.Settings {
		if s.ModuleID != "apps.tuner" {
			continue
		}
		tabs = string(s.Value)
		for _, app := range mf.Apps {
			if app.ID == s.AppID {
				owner = tunerOf(app)
			}
		}
	}
	for _, text := range saved.Texts {
		if _, rest, found := strings.Cut(text, `{"file":"of `); found && !strings.HasPrefix(rest, "other") {
			word = strings.TrimSuffix(strings.TrimSpace(rest), `"}`)
		}
	}
	return word, tabs, owner, rows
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
	if gotWord, gotTabs, got, _ := tunersIn(t, saved); gotWord != word || gotTabs != tabs || got != owner {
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
			what, owner := fmt.Sprintf("a save of %v (reverse %v)", p, reverse), ownerInSave(p)
			put(p, reverse)
			saved := save(CaptureFlags{})
			if owner != 0 {
				isTunersIn(t, what, saved, "old", "true", owner)
				continue
			}
			isTunersIn(t, what, saved, "", "", 0)
			if want := p&^(1<<fromAStore) != 0; told(saved.Warnings, portable.ReasonNoIdentity, "were not read") != want {
				t.Errorf("%s says that it lacks the preferences: %v, want %v: %v", what, !want, want, saved.Warnings)
			}
		}
	}
}

// An update reads the settings of the app itself, whatever is here of it, and those of a similar program as long as the
// save does not have the app itself.
func TestAnUpdateReadsTheOwnerOfNow(t *testing.T) {
	put, save := lookalikes(t)
	was := fewSaves(t, put, save)
	settingsNow(t, "new", false)
	check := func(before, now lineup, reversed, reverse bool) {
		put(now, reverse)
		what := fmt.Sprintf("an update of %v to %v (reverse %v to %v)", before, now, reversed, reverse)
		saved := save(CaptureFlags{Update: true, Manifest: was[before][reversed]})
		mine, had, owner := ownerIn(now), ownerIn(before.rows()), ownerInSave(before) // here, and in the save
		gotWord, gotTabs, got, rows := tunersIn(t, saved)
		again := false // the entry of the save, which is the app also when another one fits better
		if same := before & had & now; reversed == reverse && mine.closeness() < had.closeness() {
			if (before & had).has(aName) && now.has(newMaker) {
				same |= 1 << newMaker
			}
			if again = same != 0; again {
				mine = same
			}
		}
		word, tabs, says := "", "", ""
		if owner != 0 {
			word, tabs = "old", "true"
		}
		switch {
		case mine == 0:
			if owner != 0 {
				says = "The transfer keeps the value from the earlier capture."
			} else if now&^(1<<fromAStore) != 0 { // a game of a store is no app of the module
				says = "not read"
			}
			if had == 1<<aPackage {
				word = "new" // its files are still there, and the save names the package
			}
		case !again && mine.closeness() < had.closeness():
			says = "make a new save"
		case mine&itself != 0 && rows&itself == 0:
			says = "not read" // no row of the save can have the preference
			if mine == 1<<aPackage {
				word = "new"
			}
		default:
			word, tabs, owner = "new", "false", mine
			moved := told(saved.Warnings, "uncertain_match", "") || reversed != reverse && before&mine&itself != 0 // no row is surely it
			if moved || rows.has(aPackage) || rows&mine == 0 {
				owner = ownerIn(rows & itself) // a setup can install a package, and any row is better than none
			}
		}
		if gotWord != word || gotTabs != tabs || got != owner {
			t.Errorf("%s has the file %q and the preference %q of %v, want %q and %q of %v", what, gotWord, gotTabs, got, word, tabs, owner)
		}
		said := told(saved.Warnings, "setting_owner_unavailable", "") || told(saved.Warnings, portable.ReasonNoIdentity, "")
		if said != (says != "") || said && !told(saved.Warnings, "", says) {
			t.Errorf("%s says %v, want %q", what, saved.Warnings, says)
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
		{name, longer, longer, "old", "true", itsName, "make a new save"},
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

// The shipped modules of apps that have a neighbour with a similar name. With the app gone, a similar program leaves its
// settings in the save as they were, and on a computer with the neighbour alone they go nowhere. Another channel of the
// package is the app itself.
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
							copies = append(copies, aCopy{"winget", program[0], "Microsoft Visual Studio Code" + map[bool]string{true: " Insiders"}[program[0] == insiders]})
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
				wants, by, says := test.value, test.app[0], 1
				if owner, values := value(next); owner != by || !slices.Equal(values, []string{wants}) {
					t.Errorf("the update has %q of %q, want %q of %q", values, owner, wants, by)
				}
				if said := matching(next.Warnings, func(w CommandWarning) bool { return w.ModuleID == "apps."+test.module }); len(said) != says || says > 0 && !strings.Contains(said[0].Message, "make a new save") {
					t.Errorf("the update says %+v", said)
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
// a save takes them, an update goes on with them under any key, and a setup gives them back.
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
		// Another entry is the app with its maker, and can be another program with somebody else. Without one, all stays.
		for _, now := range []struct{ key, publisher, word string }{{key + "2", "Example Maker", "new"}, {key + "2", "Somebody", "old"}, {"", "", "old"}} {
			other, word := now.key, now.word
			if i > 0 && now.publisher == "Somebody" {
				word = "new" // the save has it from somebody that the catalogue does not know either
			}
			if saved := save(CaptureFlags{Update: true, Manifest: first.Path}, other, now.publisher, "new"); !has(saved, word) || saved.says("earlier_settings_not_found", "apps.msi-afterburner") {
				t.Errorf("with the key %q the update has %q and says %+v", other, saved.Entries, saved.Warnings)
			}
		}
	}
}

// A person can have installed the app in another way since the save. Whatever is the app itself on the day of an update
// gives its settings of that day. A program that is only similar never replaces what the save has of the app.
func TestAnUpdateReadsTheAppHoweverItCameHere(t *testing.T) {
	const kept, gone = "make a new save", "was not found"
	type program struct{ ref, source, name, key, maker string } // without a ref it is installed by hand
	hand := func(name, key, maker string) program { return program{name: name, key: key, maker: maker} }
	pkg := program{"Vendor.Tuner", "winget", "Example Tuner", "Tuner", "Example"}
	byHand := hand("Example Tuner 4.6", "Hand", "Example")
	store := program{"9NEXAMPLE", packagesource.MSStore, "Example Tuner", "", ""}
	channel := program{"Vendor.Tuner.Beta", "winget", "Example Tuner Beta", "Beta", "Example"}
	long := program{"Vendor.Tuner", "winget", "Example Tuner 4.0.6 (38c164933e) (x64)", "Long", "Example"}
	beta, pro := hand("Example Tuner Beta 5.0", "Beta", "Example"), hand("Example Tuner Pro", "Pro", "Example")
	for name, test := range map[string]struct {
		was, now   []program
		chocolatey bool   // the update asks Chocolatey alone
		blind      bool   // on the day of the update, Winget does not say which entries its packages have
		only       string // of the update
		read       bool
		row, says  string // the app that the save names for the settings, and the one warning
	}{
		"the package, and now nothing":                     {was: []program{pkg}, row: "Vendor.Tuner", says: gone},
		"by hand, and now nothing":                         {was: []program{byHand}, row: "Example Tuner 4.6", says: gone},
		"the package, and now by hand with its key":        {was: []program{pkg}, now: []program{hand("Example Tuner", "Tuner", "Example")}, read: true, row: "Vendor.Tuner"},
		"the package, and now by hand":                     {was: []program{pkg}, now: []program{byHand}, read: true, row: "Vendor.Tuner"},
		"the package, and now by hand from another maker":  {was: []program{pkg}, now: []program{hand("Example Tuner", "Hand", "Somebody")}, row: "Vendor.Tuner", says: kept},
		"the package, and now its entry with a new maker":  {was: []program{pkg}, now: []program{hand("Example Tuner", "Tuner", "Renamed")}, read: true, row: "Vendor.Tuner"},
		"a longer name, and now its entry and a beta":      {was: []program{long}, now: []program{hand(long.name, long.key, "Example"), beta}, read: true, row: "Vendor.Tuner"},
		"the package, and now from the Store":              {was: []program{pkg}, now: []program{store}, read: true, row: "Vendor.Tuner"},
		"the package, and now its channel":                 {was: []program{pkg}, now: []program{channel}, row: "Vendor.Tuner", says: kept},
		"the package and its channel, and now the channel": {was: []program{pkg, channel}, now: []program{channel}, row: "Vendor.Tuner", says: kept},
		"by hand, and now its channel from Winget":         {was: []program{byHand}, now: []program{channel}, row: "Example Tuner 4.6", says: kept},
		"a longer name, and now its entry alone":           {was: []program{long}, now: []program{hand(long.name, long.key, "Example")}, read: true, row: "Vendor.Tuner"},
		"the package, and now its edition by its name":     {was: []program{pkg}, now: []program{{"Vendor.Tuner.de", "winget", "Example Tuner (x64 de)", "German", "Example"}}, read: true, row: "Vendor.Tuner"},
		"the package, and Winget is not asked":             {was: []program{pkg}, now: []program{pkg}, chocolatey: true, read: true, row: "Vendor.Tuner"},
		"the channel, and nothing else":                    {was: []program{channel}, now: []program{channel}, read: true, row: "Vendor.Tuner.Beta"},
		"the Store, and nothing else":                      {was: []program{store}, now: []program{store}, read: true, row: "9NEXAMPLE"},
		"by hand, and now from the Store":                  {was: []program{byHand}, now: []program{store}, read: true},
		"by hand, and now by hand from another maker":      {was: []program{byHand}, now: []program{hand("Example Tuner", "New", "Somebody")}, row: "Example Tuner 4.6", says: kept},
		"by hand, and now without a maker":                 {was: []program{byHand}, now: []program{hand("Example Tuner 4.7", "Hand", "")}, read: true, row: "Example Tuner 4.6"},
		"by hand, and Winget does not know its entries":    {was: []program{byHand}, now: []program{byHand}, blind: true, read: true, row: "Example Tuner 4.6"},
		"a beta, and now the package beside it":            {was: []program{beta}, now: []program{beta, pkg}, read: true, row: "Vendor.Tuner"},
		"a beta, and now the app by hand beside it":        {was: []program{beta}, now: []program{beta, byHand}, read: true, row: "Example Tuner 4.6"},
		"a beta, and now only the package":                 {was: []program{beta}, now: []program{pkg}, read: true, row: "Vendor.Tuner"},
		"a beta, and now another similar program":          {was: []program{beta}, now: []program{pro}, read: true, row: "Example Tuner Pro"},
		"the package and a beta, and now the beta":         {was: []program{pkg, beta}, now: []program{beta}, row: "Vendor.Tuner", says: kept},
		"the app by hand and a beta, and now the beta":     {was: []program{byHand, beta}, now: []program{beta}, row: "Example Tuner 4.6", says: kept},
		"the app by hand, and now a similar program":       {was: []program{byHand}, now: []program{pro}, row: "Example Tuner 4.6", says: kept},
		"the app and a beta, and now the beta among blind": {was: []program{byHand, beta}, now: []program{beta}, blind: true, row: "Example Tuner 4.6", says: kept},
		"the package and its channel, only the channel":    {was: []program{pkg, channel}, now: []program{pkg, channel}, only: wingetIDToManifestID(channel.ref), row: "Vendor.Tuner", says: kept},
	} {
		for _, path := range []bool{false, true} { // whether the module also finds its files by their place
			t.Run(fmt.Sprintf("%s, path %v", name, path), func(t *testing.T) {
				programs := []aProgram{{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
					{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"}, named: map[string][]string{"windows winget": {"Vendor.Tuner"}}}}
				if path {
					slices.Reverse(programs)
				}
				put, _ := computerWith(t, "windows", programs)
				writeRepoFile(t, resolveRepoRootFn(), "catalog/app-facts.json", `{"version":1,"publishers":{"apps.tuner":["Example"]},"apps":[],"suggestions":[]}`)
				put(nil)
				drivers := []string{"winget", "chocolatey"} // no package of Chocolatey is here, so an update cannot be sure what is gone
				computer := func(blind bool, here []program) {
					packages := []driver.InstalledPackage{{Ref: "Vendor.Other", DisplayName: "Other", InventoryRelationshipKnown: !blind}}
					var listed []arp.Entry
					for _, p := range here {
						entry := arp.Entry{Key: p.key, LocalIdentifier: `ARP\User\X64\` + p.key, DisplayName: p.name, DisplayVersion: "4.6", Publisher: p.maker}
						if p.key != "" {
							listed = append(listed, entry)
						}
						if p.ref != "" {
							packages = append(packages, driver.InstalledPackage{Ref: p.ref, Source: p.source, DisplayName: p.name, InventoryRelationshipKnown: true, InventoryLocalIdentifiers: []string{entry.LocalIdentifier}})
						}
					}
					readARPInventoryFn = func() []arp.Entry { return listed }
					resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
						if name == "winget" {
							return fakeInstalledEnumerator{packages: packages}, nil
						}
						return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "unrelated", DisplayName: "Unrelated", InventoryRelationshipKnown: true}}[:len(drivers)%2]}, nil
					}
				}
				computer(false, test.was)
				settingsNow(t, "old", true)
				first, failed := captureTo(t, CaptureFlags{Drivers: drivers})
				if failed != nil {
					t.Fatalf("%+v", failed)
				}
				if test.chocolatey {
					drivers = drivers[1:]
				}
				computer(test.blind, test.now)
				settingsNow(t, "new", false)
				next, failed := captureTo(t, CaptureFlags{Update: true, Manifest: first.Path, Drivers: drivers, Only: test.only})
				if failed != nil {
					t.Fatalf("%+v", failed)
				}
				word, tabs := "old", "true"
				if test.read {
					word, tabs = "new", "false"
				} else if test.says == gone && (path || test.was[0] == pkg) { // the file is still there, and the module finds it
					word = "new"
				}
				mf, failed := loadManifest(next.Path)
				if failed != nil {
					t.Fatal(failed)
				}
				gotWord, gotTabs, _, _ := tunersIn(t, next)
				if gotWord != word || gotTabs != tabs {
					t.Errorf("the save has the file %q and the preference %q, want %q and %q", gotWord, gotTabs, word, tabs)
				}
				for _, app := range mf.Apps {
					if row := cmp.Or(app.Refs["windows"], app.DisplayName); slices.ContainsFunc(mf.Settings, func(s manifest.PortableSetting) bool { return s.ModuleID == "apps.tuner" && s.AppID == app.ID }) && test.row != "" && row != test.row {
						t.Errorf("the save names %q for the preference, want %q", row, test.row)
					}
				}
				var said []string
				for _, w := range next.Warnings {
					if w.ModuleID == "apps.tuner" {
						said = append(said, w.Message)
					}
				}
				if (len(said) == 1) != (test.says != "") || len(said) > 1 || len(said) == 1 && !strings.Contains(said[0], test.says) {
					t.Errorf("the update says %q, want one warning with %q or none", said, test.says)
				}

				// A new computer with the packages of the save gets both, and so does one with the package of the app when
				// the save has the app from elsewhere.
				there := map[string]string{}
				for _, app := range mf.Apps {
					if ref := app.Refs["windows"]; ref != "" && ref != "Vendor.Other" {
						there["winget:"+ref] = "4.6"
					}
				}
				if there["winget:Vendor.Tuner.Beta"] != "" && test.says != "" || len(there) == 0 { // the channel alone is not the app of the save
					there["winget:Vendor.Tuner"] = "4.6"
				}
				trip := restoreAll(t, targetComputer{goos: modules.PlatformWindows, packages: there}.use(t), next.Path)
				preferences, status := fmt.Sprintf(tunersPrefs, tabs), "applied"
				if test.row == pro.name { // it stands for no other program
					preferences, status = "", "skipped/setting_owner_unavailable"
				}
				if trip.after[tunerFile] != fmt.Sprintf(tunersFile, word) || trip.after[tunerPrefs] != preferences || trip.settings["apply apps.tuner tabs"] != status {
					t.Errorf("a setup gives the file %s and the preferences %s, which are %q", trip.after[tunerFile], trip.after[tunerPrefs], trip.settings["apply apps.tuner tabs"])
				}
			})
		}
	}
}

// An uninstall entry that can be no app of a save, because it has no maker or a key of a store, takes nothing away from
// a module that finds its files by their place.
func TestAModuleThatKnowsAPlaceKeepsItsFiles(t *testing.T) {
	const config = "AppData/Roaming/pypoetry/config.toml"
	for _, entry := range []arp.Entry{
		{Key: "Poetry", DisplayName: "Poetry 2.1", Publisher: "Example"},
		{Key: "Poetry", DisplayName: "Poetry 2.1"},
		{Key: "Steam App 7", DisplayName: "Poetry", Publisher: "Example"},
	} {
		put, save := computerWith(t, "windows", []aProgram{{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}}})
		shipped(t, "poetry")
		put([]aCopy{{"winget", "Vendor.Other", "Other"}})
		readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
		putHome(t, os.Getenv("HOME"), map[string]string{config: `{"file":"of poetry"}`})
		saved, failed := save(CaptureFlags{})
		if failed != nil {
			t.Fatalf("%+v", failed)
		}
		if !slices.Contains(saved.Files, "poetry") || slices.ContainsFunc(saved.Warnings, func(w CommandWarning) bool { return w.ModuleID == "apps.poetry" }) {
			t.Errorf("with the entry %+v the save has the files of %q and says %+v", entry, saved.Files, saved.Warnings)
		}
	}
}
