// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"math/rand"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// aCopy is one installed copy of a program.
type aCopy struct {
	from      string // winget, msstore, chocolatey, listed, nix, flatpak, brew, dnf
	ref, name string
}

// aProgram is an app module with every way in which the shipped one knows its program.
// Of those without a package for macOS, two of three get an invented one.
type aProgram struct {
	id, name string
	listed   []string
	named    map[string][]string // package refs by system and manager: "linux flatpak"
}

func shippedPrograms(t *testing.T) (programs []aProgram) {
	t.Helper()
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	windows := modules.FilterCatalogForPlatform(catalog, "windows")
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		m := catalog[id]
		if !strings.HasPrefix(id, "apps.") {
			continue
		}
		p := aProgram{id: strings.TrimPrefix(id, "apps."), name: m.DisplayName, named: map[string][]string{}}
		if w := windows[id]; w != nil {
			p.listed, p.named["windows winget"], p.named["windows chocolatey"] = w.Matches.UninstallDisplayName, w.Matches.Winget, w.Matches.Chocolatey
		}
		for _, goos := range []string{"linux", "darwin"} {
			v := m.PlatformFor(goos)
			if v == nil {
				continue
			}
			if v.Install != nil {
				p.named[goos+" "+cmp.Or(v.Install.Driver, "nix")] = []string{v.Install.Ref}
			}
			if names := v.Equivalents["dnf"]; len(names) != 0 {
				p.named[goos+" dnf"] = names
			}
		}
		// The invented name follows the Linux package, so two modules with one package share it,
		// and a new module changes the name of no other.
		same := p.id
		if refs := p.named["linux nix"]; len(refs) != 0 {
			same = refs[0]
		}
		if from := []string{"nix", "brew", ""}[crc32.ChecksumIEEE([]byte(same))%3]; from != "" && p.named["darwin nix"] == nil && p.named["darwin brew"] == nil {
			p.named["darwin "+from] = []string{map[string]string{"nix": "", "brew": "cask:"}[from] + "org." + same}
		}
		programs = append(programs, p)
	}
	return programs
}

func (s savedSetup) says(code, module string) bool {
	return slices.ContainsFunc(s.Warnings, func(w CommandWarning) bool { return w.Code == code && w.ModuleID == module })
}

// computerWith has goos and a catalogue of programs. Each has a file and a preference of
// its own there, and the module of every second one finds them also without its app. The
// returned functions install copies, capture the computer, and plan a setup elsewhere.
func computerWith(t *testing.T, goos string, programs []aProgram) (func([]aCopy), func(CaptureFlags) (savedSetup, *envelope.Error)) {
	t.Helper()
	return computerWithCatalogue(t, goos, programs, false)
}

// Tests that leave the module files alone can reuse the validated catalogue.
func computerWithCatalogue(t *testing.T, goos string, programs []aProgram, fixed bool) (func([]aCopy), func(CaptureFlags) (savedSetup, *envelope.Error)) {
	t.Helper()
	keepCaptureSeams(t)
	load := loadModuleCatalogFn
	t.Cleanup(func() { loadModuleCatalogFn = load })
	root, home := t.TempDir(), emptyHome(t)
	t.Setenv("ENDSTATE_ROOT", root)
	text := func(v any) string { data, _ := json.Marshal(v); return string(data) }
	for i, p := range programs {
		platform := func(matches, install string) string {
			if i%2 == 0 {
				matches += `"pathExists":["${home}/.` + p.id + `/settings.json"],`
			}
			return fmt.Sprintf(`{%[2]s"realization":"endstate-restore","matches":{%[1]s},
  "capture":{"files":[{"source":"${home}/.%[3]s/settings.json","dest":"apps/%[3]s/settings.json"}]},
  "restore":[{"type":"copy","source":"./payload/apps/%[3]s/settings.json","target":"${home}/.%[3]s/settings.json"}]}`, strings.TrimSuffix(matches, ","), install, p.id)
		}
		install := func(goos string) (body string) {
			for _, from := range []string{"nix", "flatpak", "brew", "packagekit"} {
				if refs := p.named[goos+" "+from]; len(refs) != 0 {
					body = fmt.Sprintf(`"class":"exact","install":{"driver":%q,"ref":%q},`, strings.TrimPrefix(from, "nix"), refs[0])
				}
			}
			if names := p.named[goos+" dnf"]; body != "" && len(names) != 0 {
				body += `"equivalents":{"dnf":` + text(names) + `},`
			}
			return body
		}
		winget := ""
		for key, list := range map[string][]string{"winget": p.named["windows winget"], "chocolatey": p.named["windows chocolatey"], "uninstallDisplayName": p.listed} {
			if len(list) != 0 {
				winget += fmt.Sprintf(`%q:%s,`, key, text(list))
			}
		}
		head := `"moduleSchemaVersion":3,"platforms":{"windows":%[2]s,"linux":%[3]s,"darwin":%[4]s},`
		if goos == "windows" && i%2 == 1 && len(p.named["windows winget"])+len(p.named["windows chocolatey"]) != 0 {
			_, body, _ := strings.Cut(strings.ReplaceAll(platform(winget, ""), "${home}", "~"), `"realization":"endstate-restore",`)
			head = strings.TrimSuffix(body, "}") + "," // an older module: the package alone finds its files
		}
		writeRepoFile(t, root, "modules/apps/"+p.id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":%[5]s,"sensitivity":"low",`+head+`
  "portableSettings":{"tabs":{"type":"boolean","targets":{
    "windows":{"format":"jsonc","file":"AppData/Roaming/%[1]s/s.json","key":"tabs"},
    "linux":{"format":"jsonc","file":".config/%[1]s/s.json","key":"tabs"},
    "darwin":{"format":"jsonc","file":"Library/Application Support/%[1]s/s.json","key":"tabs"}}}}}`,
			p.id, platform(winget, ""), platform("", install("linux")), platform("", install("darwin")), text(p.name)))
		folder := map[string]string{"windows": "AppData/Roaming/", "linux": ".config/", "darwin": "Library/Application Support/"}[goos]
		putHome(t, home, map[string]string{"." + p.id + "/settings.json": `{"file":"of ` + p.id + `"}`, folder + p.id + "/s.json": `{"tabs":true}`})
	}
	catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("the derived catalogue is not valid: %v %+v", err, diagnostics[:min(len(diagnostics), 2)])
	}
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return goos }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	if fixed {
		place := loadPlacementCatalogFn
		t.Cleanup(func() { loadPlacementCatalogFn = place })
		loadCaptureModuleCatalogFn = func(dir string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
			if dir != root {
				return modules.GetCatalogWithDiagnostics(dir)
			}
			return catalog, diagnostics, nil
		}
		loadPlacementCatalogFn = func(dir string) (map[string]*modules.Module, error) {
			if dir != root {
				return place(dir)
			}
			return catalog, nil
		}
		loadModuleCatalogFn = func(dir string) (map[string]*modules.Module, error) {
			if dir != root {
				return load(dir)
			}
			// A save can be applied on a different system from the one that captured it.
			return modules.FilterCatalogForPlatform(catalog, captureGOOSFn()), nil
		}
	}
	desktopSettingsBackend = nil
	desktopShellInstalledFn = func(string) bool { return false }
	return func(copies []aCopy) { install(goos, copies) }, func(flags CaptureFlags) (savedSetup, *envelope.Error) {
		if goos == "windows" {
			flags.Drivers = []string{"winget", "chocolatey"}
		}
		return captureTo(t, flags)
	}
}

// install puts exactly these copies on a computer with goos.
func install(goos string, copies []aCopy) {
	listed := []arp.Entry{}
	byManager := map[string][]driver.InstalledPackage{}
	var nix, packages []string
	for _, c := range copies {
		switch c.from {
		case "listed":
			listed = append(listed, arp.Entry{Key: c.ref, DisplayName: c.name, Publisher: "Example"})
		case "nix":
			nix = append(nix, c.ref)
		case "dnf":
			packages = append(packages, c.ref)
		case "msstore":
			byManager["winget"] = append(byManager["winget"], driver.InstalledPackage{Ref: c.ref, DisplayName: c.name, Source: packagesource.MSStore, InventoryRelationshipKnown: true})
		default:
			pkg := driver.InstalledPackage{Ref: c.ref, DisplayName: c.name, InventoryRelationshipKnown: true}
			if c.from == "chocolatey" { // its record names its entry, so an entry of the same name is another app
				pkg.InventoryLocalIdentifiers = []string{c.ref}
				listed = append(listed, arp.Entry{Key: "Package-" + c.ref, LocalIdentifier: c.ref, DisplayName: c.name, Publisher: "Example"})
			}
			byManager[c.from] = append(byManager[c.from], pkg)
		}
	}
	readARPInventoryFn = func() []arp.Entry { return listed }
	resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
		return fakeInstalledEnumerator{packages: byManager[name]}, nil
	}
	newRealizerFn = func() (realizer.Realizer, error) {
		if goos == "windows" {
			return nil, ErrNoRealizer
		}
		return &fakeRealizer{currentSet: nixSet(nix...)}, nil
	}
	installed := map[string]bool{}
	for _, name := range packages {
		installed[name] = true
	}
	newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: distro.DNF, installed: installed} }
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		found := discovery.Result{SchemaVersion: discovery.SchemaVersion, NativeInventory: map[string][]string{"dnf": slices.Clone(packages)},
			Sources: []discovery.SourceStatus{{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceSucceeded}}}
		for _, id := range nix {
			found.Resolved = append(found.Resolved, discovery.ResolvedIntent{ID: id, Installable: id})
		}
		return found, nil
	}
	enumerator := func(name string) func() (driver.Driver, error) {
		return func() (driver.Driver, error) {
			if goos == "windows" {
				return nil, errors.New("no " + name + " here")
			}
			return &fakeBrewEnumerator{apps: byManager[name]}, nil
		}
	}
	newFlatpakDriverFn, newBrewDriverFn = enumerator("flatpak"), enumerator("brew")
}

// copiesOf are the copies of p that a computer with goos can have: a package that the
// module names, another edition of it, and the same program from somewhere else.
func (p aProgram) copiesOf(goos string, i int) (copies []aCopy) {
	add := func(from, other string) {
		if refs := p.named[goos+" "+from]; len(refs) != 0 {
			copies = append(copies, aCopy{from, refs[0], p.name})
		} else if other != "" {
			copies = append(copies, aCopy{from, other, p.name})
		}
	}
	switch goos {
	case "windows":
		add("winget", "")
		if refs := p.named["windows winget"]; len(refs) != 0 {
			copies = append(copies, aCopy{"winget", refs[0] + ".Beta", "Abc"})
		}
		add("chocolatey", p.id)
		copies = append(copies, aCopy{"listed", fmt.Sprintf("{Key-%d}", i), p.name}, aCopy{"msstore", fmt.Sprintf("9N%010d", i), p.name})
	case "linux":
		add("nix", p.id)
		add("flatpak", fmt.Sprintf("org.example.App%d", i))
		add("dnf", p.id)
	case "darwin":
		add("nix", p.id)
		add("brew", "cask:"+p.id)
	}
	return copies
}

// owned are the programs whose settings are those of c: of the package, else of the name.
// named are those that name exactly this package.
func (c aCopy) owned(goos string, programs []aProgram) (owned, named []string) {
	from := goos + " " + c.from
	if c.from == "msstore" {
		from = "windows winget"
	}
	for ref := c.ref; ref != "" && len(owned) == 0; ref = ref[:max(strings.LastIndex(ref, "."), 0)] {
		for _, p := range programs {
			if slices.ContainsFunc(p.named[from], func(own string) bool { return strings.EqualFold(own, ref) }) {
				owned = append(owned, p.id)
			}
		}
		if ref == c.ref {
			named = owned
		}
	}
	if len(owned) != 0 {
		return owned, named
	}
	name := c.name
	if c.from == "nix" || c.from == "dnf" { // these have no other name
		name = c.ref
	}
	plain := func(s string) string {
		return strings.ToLower(strings.Join(strings.FieldsFunc(s, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '+' && r != '#'
		}), ""))
	}
	for _, p := range programs {
		if plain(name) == plain(p.id) || plain(name) == plain(p.name) || c.from == "chocolatey" && plain(c.ref) == plain(p.id) ||
			slices.ContainsFunc(p.listed, func(pattern string) bool { found, _ := regexp.MatchString(pattern, name); return found }) {
			owned = append(owned, p.id)
		}
	}
	return owned, nil
}

// idIn is the ID that c has in the setup all, or in a plan of it. named are the modules
// that name its package.
func (c aCopy) idIn(all savedSetup, named []string) string {
	switch {
	case c.from == "nix" || c.from == "brew":
		return all.IDs[strings.TrimPrefix(c.from, "nix")+" "+c.ref]
	case c.from != "dnf":
		return all.IDs[c.ref]
	case len(named) != 0:
		return named[0]
	}
	return "dnf:" + c.ref
}

// A save without some apps is the save of the whole computer without these apps, and
// without the settings of which they were the only owners. Nothing else differs, and a
// restore on any system brings the same as before for the rest. A preference goes with
// its app to the next owner that can get it back: one with a package that the module names
// or, on Windows, a channel of that package or a program with all of a name of the app. Everything
// that is different from this is in a warning, and nothing else is.
func TestAnExclusionTakesTheAppsAndWhatOnlyTheyOwn(t *testing.T) {
	programs := shippedPrograms(t)
	for _, goos := range playedSystems() {
		t.Run(goos, func(t *testing.T) {
			put, capture := computerWithCatalogue(t, goos, programs, true)
			random := rand.New(rand.NewSource(7))
			var installed, first, second []aCopy
			seen := map[string]bool{}
			for i, p := range programs {
				if i%12 == 0 {
					continue // only its folder is there
				}
				copies := p.copiesOf(goos, i)
				random.Shuffle(len(copies), func(a, b int) { copies[a], copies[b] = copies[b], copies[a] })
				var two []aCopy
				for _, c := range copies {
					if key := strings.ToLower(c.from + c.ref); len(two) < 2 && !seen[key] {
						seen[key], two = true, append(two, c)
					}
				}
				if installed = append(installed, two...); len(two) == 2 {
					first, second = append(first, two[0]), append(second, two[1])
				}
			}
			put(installed)
			all, err := capture(CaptureFlags{})
			if err != nil {
				t.Fatalf("capture: %+v", err)
			}
			owners, named := map[string][]aCopy{}, map[string][]aCopy{}
			ids := map[aCopy]string{}
			for _, c := range installed {
				owned, exact := c.owned(goos, programs)
				if len(owned) == 0 {
					t.Fatalf("no program for %+v", c)
				}
				for _, id := range owned {
					owners[id] = append(owners[id], c)
				}
				for _, id := range exact {
					named[id] = append(named[id], c)
				}
				for _, p := range programs {
					if goos != "windows" || len(exact) != 0 {
						break
					}
					channel := c.from == "winget" && slices.Contains(owned, p.id)
					if channel || slices.ContainsFunc(p.listed, func(pattern string) bool {
						found := regexp.MustCompile(pattern).FindString(c.name)
						return found == c.name || found != "" && c.name == p.name
					}) {
						named[p.id] = append(named[p.id], c)
					}
				}
				if ids[c] = c.idIn(all, exact); ids[c] == "" {
					t.Fatalf("the save has no %+v", c)
				}
			}
			owned := map[string][]string{} // by app ID
			for _, c := range installed {
				own, _ := c.owned(goos, programs)
				for _, id := range own {
					all := slices.ContainsFunc(programs, func(p aProgram) bool { return p.id == id && p.name == c.name })
					if c.from == "listed" && !all && len(named[id]) > 0 && !slices.Contains(named[id], c) {
						continue // it only starts as the name of the app, which is here too
					}
					owned[ids[c]] = append(owned[ids[c]], "apps."+id)
				}
			}
			all.saysOwners(t, "all", owned)
			exact := map[string]string{} // by app ID, of an app that is here once
			for _, row := range all.Answer.AppsIncluded {
				if exact[row.ManifestID] = row.ExcludeID; slices.ContainsFunc(installed, func(c aCopy) bool { return c.from == "dnf" && ids[c] == row.ManifestID }) {
					delete(exact, row.ManifestID)
				}
			}
			if len(all.Files) < len(programs)/2 || len(all.Preferences) < 40 || len(first) < 300 {
				t.Fatalf("too little is saved: %d files, %d preferences, %d pairs", len(all.Files), len(all.Preferences), len(first))
			}
			half := func(from []aCopy) []aCopy {
				return slices.DeleteFunc(slices.Clone(from), func(aCopy) bool { return random.Intn(2) == 0 })
			}
			for round, leaves := range [][]aCopy{first, second, half(installed), installed[:1]} {
				var exclude []string
				out := map[string]bool{} // by app ID
				for _, c := range leaves {
					out[ids[c]] = true
				}
				gone := map[string]bool{} // by module
				for i, p := range programs {
					if i%12 == 0 && len(owners[p.id]) == 0 && random.Intn(2) == 0 {
						exclude, gone[p.id] = append(exclude, "apps."+p.id), true
					}
				}
				for _, id := range slices.Sorted(maps.Keys(out)) {
					if exact[id] != "" && round%2 == 1 { // both forms name this one app
						id = exact[id]
					}
					exclude = append(exclude, id)
				}
				left := func(c aCopy) bool { return out[ids[c]] }
				var kept, lost []string // the modules that need a word
				want := savedSetup{Additive: true, Inventory: map[string][]string{}}
				for _, p := range programs {
					if own := owners[p.id]; len(own) != 0 && !slices.ContainsFunc(own, func(c aCopy) bool { return !left(c) }) {
						gone[p.id] = true
					}
				}
				for _, id := range all.Apps {
					if !out[id] {
						want.Apps = append(want.Apps, id)
					}
				}
				for _, id := range all.Files {
					if !gone[id] {
						want.Files = append(want.Files, id)
					}
				}
				stays := map[string]bool{} // the modules of the preferences
				for _, row := range all.Preferences {
					app, key, _ := strings.Cut(row, ": ")
					id := strings.TrimSuffix(strings.TrimPrefix(key, "apps."), "/tabs")
					if gone[id] {
						continue
					}
					if out[app] {
						i := slices.IndexFunc(named[id], func(c aCopy) bool { return !left(c) })
						if i < 0 {
							lost = append(lost, "apps."+id)
							continue
						}
						app = ids[named[id][i]]
					}
					stays[id] = true
					want.Preferences = append(want.Preferences, app+": "+key)
				}
				for _, p := range programs {
					if slices.ContainsFunc(owners[p.id], left) && !gone[p.id] && (stays[p.id] || slices.Contains(want.Files, p.id)) {
						kept = append(kept, "apps."+p.id)
					}
				}
				for _, c := range installed {
					if c.from == "dnf" && !left(c) {
						want.Inventory["dnf"] = append(want.Inventory["dnf"], c.ref)
					}
				}
				what := fmt.Sprintf("round %d", round)
				got, err := capture(CaptureFlags{Exclude: strings.Join(exclude, ",")})
				if err != nil {
					t.Fatalf("%s: %+v", what, err)
				}
				for _, s := range []*savedSetup{&got, &want} {
					slices.Sort(s.Preferences)
					if len(s.Inventory) == 0 {
						s.Inventory = nil
					}
				}
				differs := func(kind string, got, want []string) {
					var more, less []string
					for _, row := range got {
						if !slices.Contains(want, row) {
							more = append(more, row)
						}
					}
					for _, row := range want {
						if !slices.Contains(got, row) {
							less = append(less, row)
						}
					}
					if !slices.Equal(got, want) {
						t.Errorf("%s: %d %s that should have left: %q; %d that should have stayed: %q", what, len(more), kind, more[:min(len(more), 8)], len(less), less[:min(len(less), 8)])
					}
				}
				got.saysOwners(t, what, owned)
				said := []string{}
				for _, m := range got.Answer.LeftOutModules {
					said = append(said, strings.TrimPrefix(m.ID, "apps."))
				}
				differs("modules that left", said, slices.Sorted(maps.Keys(gone)))
				differs("apps", got.Apps, want.Apps)
				differs("files", got.Files, want.Files)
				differs("preferences", got.Preferences, want.Preferences)
				differs("packages", got.Inventory["dnf"], want.Inventory["dnf"])
				if !got.Additive {
					t.Errorf("%s: a shorter list could remove apps elsewhere", what)
				}
				var keptSaid, lostSaid, other []string
				for _, w := range got.Warnings {
					switch w.Code {
					case "excluded_settings_kept":
						keptSaid = append(keptSaid, w.ModuleID)
					case "excluded_preferences_left_out":
						lostSaid = append(lostSaid, w.ModuleID)
					default:
						other = append(other, w.Code+" "+w.ModuleID)
					}
				}
				slices.Sort(lost)
				differs("warnings about settings", keptSaid, kept)
				differs("warnings about preferences", lostSaid, lost)
				before := []string{}
				for _, w := range all.Warnings {
					before = append(before, w.Code+" "+w.ModuleID)
				}
				if other = slices.DeleteFunc(other, func(row string) bool { return slices.Contains(before, row) }); len(other) != 0 {
					t.Errorf("%s: other warnings that the whole save has not: %q", what, other[:min(len(other), 8)])
				}
				if round == 0 && !t.Failed() {
					held := map[string]bool{} // the entries of the uninstall list whose app leaves as another copy
					for _, c := range installed {
						if c.from == "listed" && slices.ContainsFunc(installed, func(other aCopy) bool { return left(other) && other.name == c.name }) {
							held[ids[c]] = true
						}
					}
					t.Run("elsewhere", func(t *testing.T) { sameElsewhere(t, all, got, gone, out, held) })
				}
			}
		})
	}
}

// sameElsewhere checks on each system that the smaller setup brings what all brings,
// without the modules in gone and the apps in out.
func sameElsewhere(t *testing.T, all, got savedSetup, gone, out, held map[string]bool) {
	t.Helper()
	noQueries(t)
	for _, target := range []string{"windows", "linux", "darwin"} {
		heirs := map[string]string{} // by the app that leaves with the package of two copies: the copy that gets it then
		rows := func(s savedSetup) (apps, preferences, owners map[string]string) {
			apps, preferences, owners = map[string]string{}, map[string]string{}, map[string]string{}
			plan := runTargetPlan(t, PlanFlags{Manifest: s.Path, Target: target})
			for _, a := range plan.Actions {
				apps[a.ID] = strings.Join([]string{a.Driver, a.Ref, a.PlannedAction}, " ")
				if s.Path == all.Path && a.Mapping != nil && out[a.Mapping.CarriedBy] && !out[a.ID] && !held[a.ID] && heirs[a.Mapping.CarriedBy] == "" {
					heirs[a.Mapping.CarriedBy] = a.ID
				}
			}
			for _, r := range plan.Settings {
				preferences[r.ModuleID], owners[r.ModuleID] = r.Status+" "+r.Reason, r.AppID
			}
			return apps, preferences, owners
		}
		allApps, allPreferences, before := rows(all)
		apps, preferences, owners := rows(got)
		for module, want := range allPreferences {
			skipped := strings.HasSuffix(apps[owners[module]], " skip")
			if captureGOOSFn() == "windows" && skipped != strings.HasSuffix(allApps[before[module]], " skip") { // it goes where its new app goes
				want = map[bool]string{true: "skipped setting_owner_unavailable", false: "drift "}[skipped]
			}
			if now, there := preferences[module]; there && now != want {
				t.Errorf("on %s, the preference of %s is %q, want %q", target, module, now, want)
			} else if gone[strings.TrimPrefix(module, "apps.")] && there {
				t.Errorf("on %s, a preference of %s arrives", target, module)
			}
		}
		for id, want := range allApps {
			now, there := apps[id]
			if held[id] && target != "windows" {
				want = "catalog  skip"
			}
			for carrier, heir := range heirs {
				if heir == id {
					want = allApps[carrier]
				}
			}
			leaves := out[id] || gone[id] && !slices.Contains(all.Apps, id) // an offer leaves with the settings it is for
			if leaves && there {
				t.Errorf("on %s, %s arrives", target, id)
			} else if !leaves && now != want {
				t.Errorf("on %s, %s is %q, want %q", target, id, now, want)
			}
		}
	}
}

// The copies that a person has beside each other, and names that only look alike.
func TestOneOfTwoCopiesLeaves(t *testing.T) {
	programs := shippedPrograms(t)
	for _, test := range []struct {
		goos, module string
		copies       [2]aCopy
	}{
		{"windows", "notepad-plus-plus", [2]aCopy{{"winget", "Notepad++.Notepad++", "Notepad++ (64-bit x64)"}, {"chocolatey", "notepadplusplus", "notepadplusplus"}}},
		{"windows", "vscode", [2]aCopy{{"winget", "Microsoft.VisualStudioCode", "Microsoft Visual Studio Code"}, {"chocolatey", "vscode", "vscode"}}},
		{"linux", "obs-studio", [2]aCopy{{"dnf", "obs-studio", ""}, {"flatpak", "com.obsproject.Studio", "OBS Studio"}}},
	} {
		if !slices.Contains(playedSystems(), test.goos) {
			continue
		}
		t.Run(test.module, func(t *testing.T) {
			module := test.module
			put, capture := computerWith(t, test.goos, programs)
			beside := []aCopy{{"winget", "Example.Game", "Example Game"}, {"msstore", "9MSMDVGGXMPL", "Windows Notepad"}, {"msstore", "9PCFS5B6XMPL", "Paint"}, {"msstore", "9NBLGGHXMPLE", "9NBLGGHXMPLE"}}
			if test.goos == "linux" {
				beside = []aCopy{{"flatpak", "org.example.Game", "Example Game"}}
			}
			put(append(test.copies[:], beside...))
			all, err := capture(CaptureFlags{})
			if err != nil || !slices.Contains(all.Files, test.module) {
				t.Fatalf("the save has no settings of %s: %+v %q", test.module, err, all.Files)
			}
			ids := []string{test.copies[0].idIn(all, []string{test.module}), test.copies[1].idIn(all, []string{test.module})}
			var others []string
			for _, c := range beside {
				others = append(others, c.idIn(all, nil))
			}
			for _, test := range []struct {
				exclude     []string
				saved, says bool
			}{
				{ids[:1], true, true},
				{ids[1:], true, true},
				{ids, false, false},
				{others, true, false}, // Windows Notepad is not Notepad++
				{[]string{ids[0], "apps." + test.module}, false, false},
			} {
				exclude := strings.Join(test.exclude, ",")
				got, err := capture(CaptureFlags{Exclude: exclude})
				if err != nil {
					t.Fatalf("--exclude %s: %+v", exclude, err)
				}
				if here := slices.Contains(got.Files, module); here != test.saved {
					t.Errorf("--exclude %s: the settings are saved = %v", exclude, here)
				}
				said := slices.DeleteFunc(got.Warnings, func(w CommandWarning) bool { return !strings.HasPrefix(w.Code, "excluded_") })
				if got.says("excluded_settings_kept", "apps."+module) != test.says || !test.says && len(said) != 0 {
					t.Errorf("--exclude %s: warnings %+v", exclude, said)
				}
			}
		})
	}
}
