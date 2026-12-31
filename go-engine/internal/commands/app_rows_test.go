// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// askedHost counts the queries to the distribution's packages.
type askedHost struct {
	fakeHostPackages
	asked *int
}

func (h askedHost) Installed(m distro.Manager, names []string) (map[string]string, error) {
	*h.asked++
	return h.fakeHostPackages.Installed(m, names)
}

// silentHost gives no answer about any package.
type silentHost struct{ fakeHostPackages }

func (silentHost) Installed(distro.Manager, []string) (map[string]string, error) {
	return nil, errors.New("no answer")
}

// writeSuggestionCatalogue has one app with a suggestion for each way to install.
func writeSuggestionCatalogue(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	writeRepoFile(t, root, "modules/apps/viewer-module/module.jsonc", `{"id":"apps.viewer-module","displayName":"Viewer Module","sensitivity":"none",
  "matches":{"winget":["Example.ViewerModule"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"exact","install":{"driver":"flatpak","ref":"org.example.Module"},"equivalents":{"apt":["viewer-module-bin"]}}}}`)
	suggestion := func(id, more string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"platform":"linux","from":["winget:Example.Photo","winget:Example.Album"],"note":"Fixture.",%s}`, id, id, more)
	}
	writeRepoFile(t, root, "catalog/native-packages.json", fmt.Sprintf(`{"version":1,"architectures":{"apt":{%[1]q:"amd64"}},"variants":[]}`, runtime.GOARCH))
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"leftBehind":[],"alternatives":[`+strings.Join([]string{
		suggestion("viewer-one", `"install":{"driver":"flatpak","ref":"org.example.One"},"equivalents":{"apt":["viewer-one-bin"],"dnf":["viewer-one-rpm"]}`),
		suggestion("viewer-two", `"install":{"driver":"flatpak","ref":"org.example.Two"},"equivalents":{"apt":["viewer-two-bin"]}`),
		suggestion("viewer-nix", `"install":{"ref":"viewer-nix"}`),
		suggestion("viewer-native", `"install":{"driver":"packagekit","ref":"viewer-native-bin"}`),
		suggestion("viewer-module", `"moduleId":"apps.viewer-module"`),
	}, ",")+`]}`)
	t.Setenv("ENDSTATE_ROOT", root)
}

func TestASuggestionThatIsHereSaysSo(t *testing.T) {
	writeSuggestionCatalogue(t)
	placeOnHostOS(t, "linux")
	emptyHome(t)
	keepSeams(t)
	newRealizerFn = func() (realizer.Realizer, error) { return &freshNix{}, nil }
	newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }
	file := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"photo","refs":{"windows":"Example.Photo"}},{"id":"album","refs":{"windows":"Example.Album"}}]}`)
	apt := func(names ...string) fakeHostPackages {
		host := fakeHostPackages{manager: distro.APT, installed: map[string]bool{}}
		for _, name := range names {
			host.installed[name] = true
		}
		return host
	}
	for label, c := range map[string]struct {
		host    hostPackages
		flatpak driver.Driver
		nix     realizer.Realizer
		want    []string
	}{
		"nothing":                         {host: apt("viewer-one-rpm", "viewer-nix")},
		"a distribution package":          {host: apt("viewer-two-bin"), want: []string{"viewer-two"}},
		"a Flatpak":                       {host: apt(), flatpak: &fakeBrewDriver{installed: map[string]bool{"org.example.One": true}}, want: []string{"viewer-one"}},
		"a Nix package":                   {host: apt(), nix: &freshNix{realized: []string{"viewer-nix"}}, want: []string{"viewer-nix"}},
		"a native package":                {host: apt("viewer-native-bin"), want: []string{"viewer-native"}},
		"a package that its module names": {host: apt("viewer-module-bin"), want: []string{"viewer-module"}},
		"the distribution does not say":   {host: silentHost{apt("viewer-two-bin")}},
		"Flatpak does not say":            {host: apt(), flatpak: silentFlatpak{&fakeBrewDriver{installed: map[string]bool{"org.example.One": true}}}},
		"no Flatpak and no Nix here":      {host: apt("viewer-one-bin"), nix: &brokenNix{}, want: []string{"viewer-one"}},
		"another program of that name":    {host: apt(), nix: &freshNix{realized: []string{"viewer-native-bin"}}},
		"a distribution without names":    {host: fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"viewer-native-bin": true}}},
	} {
		t.Run(label, func(t *testing.T) {
			asked := 0
			manager := distro.APT
			if fake, ok := c.host.(fakeHostPackages); ok {
				manager = fake.manager
			}
			hostReleaseFn = func() (distro.Release, error) {
				return distro.Release{ID: "fixture-os", Version: "1", Manager: manager}, nil
			}
			newHostPackagesFn = func() hostPackages {
				if fake, ok := c.host.(fakeHostPackages); ok {
					return askedHost{fake, &asked}
				}
				return c.host
			}
			flatpak := &fakeBrewDriver{}
			newFlatpakDriverFn = func() (driver.Driver, error) {
				if c.flatpak != nil {
					return c.flatpak, nil
				}
				return flatpak, nil
			}
			nix := &freshNix{}
			newRealizerFn = func() (realizer.Realizer, error) {
				if c.nix != nil {
					return c.nix, nil
				}
				return nix, nil
			}
			raw, err := RunPlan(PlanFlags{Manifest: file})
			if err != nil {
				t.Fatalf("plan: %+v", err)
			}
			for _, a := range raw.(*PlanResult).Actions {
				var here []string
				for _, s := range a.Mapping.Suggestions {
					if s.Installed {
						here = append(here, s.ID)
					}
					if s.Equivalents != nil {
						t.Errorf("%s: the answer lists the distribution packages of %s", a.ID, s.ID)
					}
				}
				if !slices.Equal(here, c.want) || a.PlannedAction != "skip" || a.Mapping.Alternative != "" || len(a.Mapping.Suggestions) != 5 {
					t.Errorf("%s: here %v, want %v; %+v", a.ID, here, c.want, a)
				}
			}
			if asked > 1 || flatpak.detectCalls > 1 || nix.asked > 1 {
				t.Errorf("queries for ten suggestions: distribution %d, Flatpak %d, Nix %d", asked, flatpak.detectCalls, nix.asked)
			}
		})
	}
	t.Run("another computer", func(t *testing.T) {
		noQueries(t)
		raw, err := RunPlan(PlanFlags{Manifest: file, Target: "linux"})
		if err != nil {
			t.Fatalf("plan: %+v", err)
		}
		for _, a := range raw.(*PlanResult).Actions {
			if slices.ContainsFunc(a.Mapping.Suggestions, func(s modules.Suggestion) bool { return s.Installed }) {
				t.Errorf("%+v", a)
			}
		}
	})
}

// A suggestion that is here as a distribution package gets no second copy.
func TestChoosingASuggestionThatIsHereInstallsNothing(t *testing.T) {
	writeSuggestionCatalogue(t)
	file := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"photo","refs":{"windows":"Example.Photo"}}]}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Example.Photo":{"alternative":"viewer-two"}}}`)
	onFreshLinux(t, func() {
		flatpak := &fakeBrewDriver{installed: map[string]bool{}}
		newFlatpakDriverFn = func() (driver.Driver, error) { return flatpak, nil }
		newHostPackagesFn = func() hostPackages {
			return fakeHostPackages{manager: distro.APT, installed: map[string]bool{"viewer-two-bin": true}}
		}
		for name, run := range onlyCommands {
			emptyHome(t)
			rows, err := run(file, choices, "")
			if err != nil || len(rows) != 1 {
				t.Fatalf("%s: %+v %+v", name, rows, err)
			}
			if there := rows[0].Driver == "apt"; there == (name == "plan --target") {
				t.Errorf("%s: %+v", name, rows[0])
			}
		}
		if len(flatpak.installCalls) != 0 {
			t.Errorf("installed a second copy: %v", flatpak.installCalls)
		}
	})
}

func TestModuleSuggestionUsesInstalledDistributionPackage(t *testing.T) {
	writeSuggestionCatalogue(t)
	writeRepoFile(t, resolveRepoRootFn(), "modules/apps/viewer-module/module.jsonc", `{"id":"apps.viewer-module","displayName":"Viewer Module","sensitivity":"none",
		"matches":{"winget":["Example.ViewerModule"]},
		"platforms":{"linux":{"class":"exact","install":{"ref":"viewer"},"equivalents":{"apt":["viewer-cli","viewer-ui"]}}}}`)
	newComputer(t, "linux")
	newHostPackagesFn = func() hostPackages {
		return fakeHostPackages{manager: distro.APT, installed: map[string]bool{"viewer-ui": true}}
	}
	flags := PlanFlags{Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+fixtureApp("Photo")+`]}`)}
	offer := runTargetPlan(t, flags).row("photo")
	if offer.Mapping == nil || !slices.ContainsFunc(offer.Mapping.Suggestions, func(s modules.Suggestion) bool {
		return s.ID == "viewer-module" && s.Installed
	}) {
		t.Error("viewer-module was not marked installed")
	}
	flags.Choices = writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Example.Photo":{"alternative":"viewer-module"}}}`)
	if got := runTargetPlan(t, flags).row("photo"); got.Driver != "apt" || got.CurrentStatus != "present" {
		t.Errorf("expected the installed apt copy, got %+v", got)
	}
}

func TestSkipChosenSuggestionByDistributionPackage(t *testing.T) {
	writeSuggestionCatalogue(t)
	for _, id := range []string{"viewer-one", "viewer-module"} {
		choices := fmt.Sprintf(`"winget:Example.Photo":{"alternative":%q},"apt:%s-bin":{"skip":true}`, id, id)
		got := outcomePlan(t, "linux", choices, fixtureApp("Photo")).row("photo")
		if got.Reason != modules.ReasonExcluded || got.PlannedAction != "skip" {
			t.Errorf("%s: expected exclusion, got %+v", id, got)
		}
	}
}

// Two versions of one app are one row's worth of work only where they are one package.
func TestTwoVersionsOfOneApp(t *testing.T) {
	root := t.TempDir()
	version := func(id, platforms string) {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":"Module %[1]s","sensitivity":"none",
  "matches":{"winget":["Example.%[1]s"]},"verify":[],"restore":[],"capture":{"files":[]},"platforms":{%[2]s}}`, id, platforms))
	}
	version("tool-1", `"linux":{"class":"exact","install":{"ref":"tool_1"}},"darwin":{"class":"exact","install":{"ref":"tool"}}`)
	version("tool-2", `"linux":{"class":"exact","install":{"ref":"tool_2"}},"darwin":{"class":"exact","install":{"ref":"tool"}}`)
	for _, id := range []string{"old-1", "old-2"} {
		version(id, `"linux":{"class":"unsupported","note":"Fixture."}`)
	}
	t.Setenv("ENDSTATE_ROOT", root)
	plan := func(target, apps string) *PlanResult {
		return runTargetPlan(t, PlanFlags{Target: target, Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"windows","apps":[`+apps+`]}`)})
	}
	both := `{"id":"one","refs":{"windows":"Example.tool-1"}},{"id":"two","refs":{"windows":"Example.tool-2"}}`
	if r := plan("linux", both); r.row("one").PlannedAction != "install" || r.row("two").PlannedAction != "install" {
		t.Errorf("a package for each: %+v", r.Actions)
	}
	r := plan("darwin", both)
	two := r.row("two")
	if r.row("one").PlannedAction != "install" || two.Reason != modules.ReasonDuplicatePackage || two.Mapping.CarriedBy != "one" || two.Mapping.Note != "same package as one" {
		t.Errorf("one package for both: %+v", r.Actions)
	}
	r = plan("linux", `{"id":"one","refs":{"windows":"Example.old-1"}},{"id":"two","refs":{"windows":"Example.old-2"}}`)
	for _, id := range []string{"one", "two"} {
		if r.row(id).Reason != "unsupported_on_linux" {
			t.Errorf("no package: %+v", r.row(id))
		}
	}
	if message := (&hostPlacement{goos: "linux"}).skipMessage(modules.AppResolution{Reason: modules.ReasonDuplicatePackage}); message != "Shares one package with another app" {
		t.Errorf("message %q", message)
	}
}

// Of the rows that lead to one package, the first that installs has it, else the
// first that waits, and the others name it.
func TestAPackageThatWaitsForConsentHasOneRow(t *testing.T) {
	writeRowsCatalogue(t)
	const one, two = `{"id":"one","refs":{"windows":"Example.Delta"}}`, `{"id":"two","refs":{"windows":"Example.Delta"}}`
	// The IDs are those of the module, which the package from the list gets too.
	const delta = `{"id":"delta","refs":{"windows":"Example.Delta"}}`
	const free = `{"id":"free-one","refs":{"windows":"Example.Free"}},{"id":"free-two","refs":{"windows":"Example.Free"}}`
	consent := func(id string) string { return `"` + id + `":{"allowLossy":true}` }
	wait, share := modules.ReasonNeedsConsent, modules.ReasonDuplicatePackage+" of "
	onFreshLinux(t, func() {
		for label, c := range map[string]struct{ apps, list, choices, want string }{
			"both wait":                       {one + "," + two, ``, ``, "one: " + wait + "; two: " + share + "one"},
			"three of them":                   {two + "," + one + "," + delta, ``, ``, "two: " + wait + "; one: " + share + "two; delta: " + share + "two"},
			"consent for both":                {one + "," + two, ``, consent("winget:Example.Delta"), "one: install; two: " + share + "one"},
			"an app that has the package":     {one + `,{"id":"direct","refs":{"linux":"delta"}}`, ``, ``, "direct: install; one: " + share + "direct"},
			"unfree":                          {free, ``, ``, "free-one: " + modules.ReasonNeedsUnfree + "; free-two: " + share + "free-one"},
			"the list has it too":             {one, `"delta"`, ``, "one: " + wait},
			"the list has it under this ID":   {delta, `"delta"`, ``, "delta: " + wait},
			"consent through the list":        {one, `"delta"`, consent("apt:delta"), "delta: install; one: " + share + "delta"},
			"consent through the list, as it": {delta, `"delta"`, consent("apt:delta"), "delta: install"},
		} {
			file := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+c.apps+`],"sourceInventory":{"apt":[`+c.list+`]}}`)
			choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{`+c.choices+`}}`)
			raw, err := RunPlan(PlanFlags{Manifest: file, Choices: choices})
			if err != nil {
				t.Fatalf("%s: %+v", label, err)
			}
			var got []string
			for _, a := range raw.(*PlanResult).Actions {
				said := a.PlannedAction
				if a.Reason != "" {
					said = a.Reason
				}
				if a.Mapping != nil && a.Mapping.CarriedBy != "" {
					said += " of " + a.Mapping.CarriedBy
				}
				if (a.Mapping != nil && a.Mapping.CarriedBy != "") != (a.Reason == modules.ReasonDuplicatePackage) || a.Reason == modules.ReasonDuplicatePackage && (a.Mapping.Outcome != "" || a.Mapping.Class != modules.ClassUnsupported) {
					t.Errorf("%s: %+v %+v", label, a, a.Mapping)
				}
				got = append(got, a.ID+": "+said)
			}
			if _, err := RunPlan(PlanFlags{Manifest: file, Choices: choices, Only: "delta"}); (err == nil) != strings.Contains("; "+c.want, "; delta: ") {
				t.Errorf("%s: --only delta, which is a row only in %q: %+v", label, c.want, err)
			}
			if strings.Join(got, "; ") != c.want {
				t.Errorf("%s:\n got %s\nwant %s", label, strings.Join(got, "; "), c.want)
			}
		}
	})
}

// Consent belongs to a package identity, so the second version can have it alone.
func TestConsentForTheSecondVersionAlone(t *testing.T) {
	root := t.TempDir()
	writeRepoFile(t, root, "modules/apps/tool/module.jsonc", `{"id":"apps.tool","displayName":"Tool","sensitivity":"none",
  "matches":{"winget":["Example.Tool1","Example.Tool2"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"lossy","note":"Loses the skins.","install":{"ref":"tool"}}}}`)
	t.Setenv("ENDSTATE_ROOT", root)
	file := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"one","refs":{"windows":"Example.Tool1"}},{"id":"two","refs":{"windows":"Example.Tool2"}}]}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Example.Tool2":{"allowLossy":true}}}`)
	r := runTargetPlan(t, PlanFlags{Target: "linux", Manifest: file})
	if one, two := r.row("one"), r.row("two"); one.Reason != modules.ReasonNeedsConsent || two.Reason != modules.ReasonDuplicatePackage || two.Mapping.CarriedBy != "one" {
		t.Errorf("both wait: %+v", r.Actions)
	}
	r = runTargetPlan(t, PlanFlags{Target: "linux", Manifest: file, Choices: choices})
	if one, two := r.row("one"), r.row("two"); two.PlannedAction != "install" || one.Reason != modules.ReasonDuplicatePackage || one.Mapping.CarriedBy != "two" {
		t.Errorf("consent for the second: %+v", r.Actions)
	}
}

func TestANamelessLinuxPackageOnWindows(t *testing.T) {
	root := t.TempDir()
	writeRepoFile(t, root, "modules/apps/other/module.jsonc", `{"id":"apps.other","displayName":"Other","sensitivity":"none","matches":{"winget":["Example.Other"]},"verify":[],"restore":[],"capture":{"files":[]}}`)
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"alternatives":[],"leftBehind":[{"platform":"windows","from":["apt:sound-daemon"],"note":"Not installed. Windows plays sound itself."}]}`)
	writeRepoFile(t, root, "catalog/app-facts.json", `{"version":1,"apps":[{"from":["apt:sound-daemon"],"name":"Sound Daemon"}],"suggestions":[]}`)
	t.Setenv("ENDSTATE_ROOT", root)
	r := runTargetPlan(t, PlanFlags{Target: "windows", Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[],"sourceInventory":{"apt":["sound-daemon"]}}`)})
	a := r.row("apt:sound-daemon")
	if a.Reason != "unsupported_on_windows" || a.DisplayName != "Sound Daemon" || a.Mapping == nil || a.Mapping.Note != "Not installed. Windows plays sound itself." || a.Mapping.SourceID != "apt:sound-daemon" {
		t.Errorf("%+v %+v", a, a.Mapping)
	}
	if len(r.Unmapped) != 0 || len(r.Warnings) != 0 {
		t.Errorf("unmapped %v, warnings %+v", r.Unmapped, r.Warnings)
	}
}

// The catalogue refuses names that nothing would ask for.
func TestEquivalentsOfASuggestionAreChecked(t *testing.T) {
	for label, more := range map[string]string{
		"an unknown package manager": `"install":{"ref":"one"},"equivalents":{"rpm":["one"]}`,
		"beside a module":            `"moduleId":"apps.viewer-module","equivalents":{"apt":["one"]}`,
	} {
		writeSuggestionCatalogue(t)
		root := os.Getenv("ENDSTATE_ROOT")
		if err := os.WriteFile(filepath.Join(root, "catalog", "alternatives.json"), []byte(`{"version":1,"alternatives":[{"id":"one","name":"One","platform":"linux","from":["winget:Example.Photo"],"note":"Fixture.",`+more+`}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := modules.LoadPreferences(root, "linux", "", hostCatalog(nil, root)); err == nil {
			t.Errorf("%s: accepted", label)
		}
	}
}

func TestShippedSuggestionsNameTheirDistributionPackages(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	prefs, err := modules.LoadPreferences(root, "linux", "", hostCatalog(nil, root))
	if err != nil {
		t.Fatal(err)
	}
	for id, source := range map[string]string{"kate": "winget:Notepad++.Notepad++", "konsole": "winget:Microsoft.WindowsTerminal", "gwenview": "winget:IrfanSkiljan.IrfanView", "filelight": "winget:JAMSoftware.TreeSize.Free"} {
		for _, option := range prefs.Alternatives[source] {
			for _, manager := range distro.Managers() {
				if option.ID == id && !slices.Contains(option.Equivalents[string(manager)], id) {
					t.Errorf("%s with %s: %v", id, manager, option.Equivalents)
				}
			}
		}
	}
}

// brokenNix is a computer without a working Nix.
type brokenNix struct{ freshNix }

func (*brokenNix) Current() (realizer.Set, error) { return realizer.Set{}, errors.New("no Nix") }
func (*brokenNix) Plan([]realizer.Installable) (realizer.Diff, error) {
	return realizer.Diff{}, errors.New("no Nix")
}
