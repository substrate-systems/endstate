// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// checkFacts is the check of catalog/app-facts.json: it names each entry that a
// person must not read, with the reason. A plan itself only drops an entry that
// it cannot read.
func checkFacts(root string, catalog map[string]*Module) (problems []string) {
	at := ""
	bad := func(format string, args ...any) { problems = append(problems, at+": "+fmt.Sprintf(format, args...)) }
	shipped, err := readFacts(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil {
		return []string{err.Error()}
	}
	named := slices.Collect(maps.Values(NamedPackages(root)))
	program := func(id string) {
		if catalog[id] == nil && !slices.Contains(named, id) {
			bad("%s is no module, and not the package that names an app here", id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(shipped.NoPublisher)) {
		at = "noPublisher[" + id + "]"
		program(id)
		if !strings.HasPrefix(shipped.NoPublisher[id], "https://") {
			bad("no https page shows that the installer writes no publisher")
		}
	}
	for _, id := range slices.Sorted(maps.Keys(shipped.Publishers)) {
		at = "publishers[" + id + "]"
		keys, err := parsePublishers(shipped.Publishers[id])
		if err != nil {
			bad("%v", err)
		}
		program(id)
		if slices.Sort(keys); len(slices.Compact(keys)) != len(keys) {
			bad("a publisher is there twice")
		}
	}
	prefs := map[string]Preferences{}
	for _, goos := range PlatformOSes() {
		if prefs[goos], err = LoadPreferences(root, goos, "", catalog); err != nil {
			return []string{err.Error()}
		}
	}

	seen := map[string]bool{}
	once := func(key string) {
		if seen[key] {
			bad("a second entry for %s", key)
		}
		seen[key] = true
	}
	text := func(name, value string, limit int) {
		if utf8.RuneCountInString(value) > limit {
			bad("%s has more than %d characters", name, limit)
		}
		if strings.TrimSpace(value) != value || strings.ContainsAny(value, "*_`<>[]{}|\\") || strings.Contains(value, "://") || strings.ContainsFunc(value, unicode.IsControl) {
			bad("%s is formatted text", name)
		}
	}
	claimed := func(c factsClaims, more map[string]bool) {
		for name, value := range map[string]string{"lose": c.Lose, "need": c.Need, "do": c.Do, "risk": c.Risk} {
			text(name, value, 80)
			more[name] = value != ""
		}
		for name, stated := range more {
			page, err := url.Parse(c.Sources[name])
			if stated && (err != nil || page.Scheme != "https" || page.Host == "") {
				bad("%s names no https page", name)
			}
		}
		for name := range c.Sources {
			if !more[name] {
				bad("a source for %q, which the entry does not claim", name)
			}
		}
	}

	owners := indexInstallClaims(catalog)
	explained := map[string]bool{} // the names of the catalogue that an entry of the facts or a module has
	shown := map[string]bool{}     // a system and an identity for which a page shows the outcome
	for i, raw := range shipped.Apps {
		at = fmt.Sprintf("apps[%d]", i)
		entry, err := parseAppFacts(raw)
		if err != nil {
			bad("%v", err)
			continue
		}
		identities := entry.From
		if entry.ModuleID != "" {
			identities = catalog[entry.ModuleID].KnownAs()
			once(entry.ModuleID)
		}
		if entry.Listed != nil && len(entry.Listed.Names) > 0 && entry.Listed.Publisher == "" {
			bad("a name in listed needs the publisher, because another program can have it")
		}
		switch {
		case entry.ModuleID != "" && catalog[entry.ModuleID] == nil:
			bad("no module %s", entry.ModuleID)
		case (entry.ModuleID == "") == (entry.Name == ""):
			bad("an app has a name here, or a module that names it")
		}
		for _, identity := range entry.From {
			explained[identity] = true
			once(identity)
			if mods := owners[identity]; len(mods) > 0 {
				bad("%s belongs to %s: use moduleId", identity, mods[0].ID)
			}
		}
		text("name", entry.Name, 60)
		text("what", entry.What, 24)
		for _, goos := range slices.Sorted(maps.Keys(entry.On)) {
			facts := entry.On[goos]
			claimed(facts.factsClaims, map[string]bool{"outcome": facts.Outcome != ""})
			if facts.Outcome == "" {
				continue
			}
			rows := 0
			for _, identity := range identities {
				shown[goos+" "+identity] = true
				if row, here := probe(catalog, prefs[goos], goos, identity); row != nil {
					rows++
					if got := row.Mapping().Outcome; got != facts.Outcome {
						bad("on %s it states %s, but the plan says %q for %s", goos, facts.Outcome, got, identity)
					}
				} else if !here {
					bad("on %s the plan has no row for %s", goos, identity)
				}
			}
			if rows == 0 {
				bad("on %s no plan shows the statement", goos)
			}
		}
	}

	for goos, p := range prefs {
		at = "alternatives.json on " + goos
		for _, identity := range slices.Sorted(maps.Keys(p.Alternatives)) {
			if strings.HasPrefix(identity, CatalogPrefix) && !explained[identity] && owners[identity] == nil {
				bad("nothing finds %s in a save", identity)
			}
		}
		for _, identity := range slices.Sorted(maps.Keys(p.LeftBehind)) {
			if strings.HasPrefix(identity, CatalogPrefix) && !explained[identity] && owners[identity] == nil {
				bad("nothing finds %s in a save", identity)
			}
		}
	}

	var index struct {
		Version      int
		Alternatives []Alternative
		LeftBehind   []LeftBehind
	}
	if err := readData(filepath.Join(root, "catalog", "alternatives.json"), &index); err != nil && !os.IsNotExist(err) {
		return []string{err.Error()}
	}
	for _, l := range index.LeftBehind {
		at = fmt.Sprintf("leftBehind %v", l.From)
		if page, err := url.Parse(l.Source); l.Source != "" && (err != nil || page.Scheme != "https" || page.Host == "") {
			bad("source names no https page")
		}
		for _, identity := range l.From {
			if l.Source == "" && strings.HasPrefix(identity, CatalogPrefix) && !shown[l.Platform+" "+identity] {
				bad("no page shows what the note says about %s", identity)
			}
		}
	}

	for i, raw := range shipped.Suggestions {
		at = fmt.Sprintf("suggestions[%d]", i)
		entry, err := parseSuggestionFacts(raw)
		if err != nil {
			bad("%v", err)
			continue
		}
		var serves []string
		for source, options := range prefs[entry.Platform].Alternatives {
			if slices.ContainsFunc(options, func(a Alternative) bool { return a.ID == entry.ID }) {
				serves = append(serves, source)
			}
		}
		if len(serves) == 0 {
			bad("no suggestion %s on %s", entry.ID, entry.Platform)
		}
		for _, source := range entry.From {
			if !slices.Contains(serves, source) {
				bad("%s does not stand in for %s", entry.ID, source)
			}
			once(entry.Platform + " " + entry.ID + " for " + source)
		}
		if len(entry.From) == 0 {
			once(entry.Platform + " " + entry.ID)
		}
		text("what", entry.What, 24)
		claimed(entry.factsClaims, map[string]bool{"sameApp": entry.SameApp})
	}
	return problems
}

// probe gives the row that a plan on goos has for a package of another system,
// or nil. here says that the package is one of goos itself, which needs no row.
func probe(catalog map[string]*Module, prefs Preferences, goos, identity string) (row *AppResolution, here bool) {
	manager, name, _ := strings.Cut(identity, ":")
	var apps []manifest.App
	var inventory map[string][]string
	switch {
	case distro.IsManager(manager):
		inventory = map[string][]string{manager: {name}}
	case manager == "winget" || manager == "chocolatey":
		apps, here = []manifest.App{{ID: "probe", Driver: manager, Refs: map[string]string{PlatformWindows: name}}}, goos == PlatformWindows
	case identity == CatalogPrefix+name:
		apps, here = []manifest.App{{ID: "probe", OwnPackage: identity}}, goos == PlatformWindows
	default:
		driver, ref, _ := strings.Cut(name, ":")
		apps, here = []manifest.App{{ID: "probe", Driver: driver, Refs: map[string]string{manager: ref}}}, goos == manager
	}
	if here {
		return nil, true
	}
	got := ResolveWithPreferences(catalog, apps, inventory, goos, prefs)
	if rows := append(got.Skipped, got.Mapped...); len(rows) > 0 {
		return &rows[0], false
	}
	return nil, false
}

func TestTheShippedFactsPassTheCheck(t *testing.T) {
	root := productionRepoRoot()
	catalog, err := GetCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range checkFacts(root, catalog) {
		t.Error(problem)
	}
}

// A package of Debian or Ubuntu starts its service when it is installed, and one of
// Fedora does not. So a text that tells a person to start a service says for which
// systems, unless only Fedora has the package.
func TestATextThatStartsAServiceSaysWhere(t *testing.T) {
	root := productionRepoRoot()
	catalog, err := GetCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(root, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	texts, onlyFedora := map[string]string{}, "moby-engine"
	for id, m := range catalog {
		if p := m.PlatformFor(PlatformLinux); p != nil {
			texts[id] = p.Note
		}
	}
	for _, options := range prefs.Alternatives {
		for _, option := range options {
			texts["the note of "+option.ID] = option.Note
		}
	}
	for key, entry := range prefs.facts.suggestions {
		texts["the step of "+key[0]+key[1]] = entry.Do
	}
	checked := 0
	for from, text := range texts {
		if !strings.Contains(text, "systemctl enable") || strings.Contains(from, onlyFedora) {
			continue
		}
		if checked++; !strings.Contains(text, "on Debian and Ubuntu") && !strings.Contains(text, "On Debian and Ubuntu") {
			t.Errorf("%s does not say that the package starts the service itself on Debian and Ubuntu: %s", from, text)
		}
	}
	if checked == 0 {
		t.Error("no text starts a service")
	}
}

var (
	leavesOut  = regexp.MustCompile(`(?i)\b(outside|except|not|without)\b[^.]*\bFlatpak`)
	outOfReach = regexp.MustCompile(`(?i)\bFlatpak[^.]*\bcannot\b[^.]*\bby (itself|themselves)\b`)
	useInstead = regexp.MustCompile(`\buse ([^.,]+) instead\b`)
)

// textFault says where the note or the step of a counterpart does not agree with the
// catalogue. A note names a package source only when the row installs from it, and as
// the only one when no other copy can stand for the row. A Flatpak reaches a program outside
// it by itself neither from Nix nor from the distribution, so a step for the start command
// of a game leaves Flatpaks out and the note says why. A step that sends a person to
// another program names one that the same app is offered.
func textFault(option Alternative, do string, offered []Alternative) string {
	if option.Install == nil {
		return ""
	}
	note, driver, only := strings.ToLower(option.Note), option.Install.Driver, len(option.Equivalents) == 0
	switch {
	case strings.Contains(note, "comes from nix") && (driver != "" || !only),
		strings.Contains(note, "this flatpak") && (driver != "flatpak" || !only),
		strings.Contains(note, "as a flatpak") && driver != "flatpak",
		strings.Contains(note, "the distribution's own") && driver != NativeDriver:
		return "the note names a package source that is not the one of every copy"
	case driver != "flatpak" && strings.Contains(do, "start command") && !leavesOut.MatchString(do):
		return "the step does not leave Flatpaks out"
	case driver != "flatpak" && strings.Contains(do, "start command") && !outOfReach.MatchString(option.Note):
		return "the note does not say that a Flatpak cannot reach it by itself"
	}
	if other := useInstead.FindStringSubmatch(do); other != nil && !slices.ContainsFunc(offered, func(o Alternative) bool {
		return o.ID != option.ID && strings.HasPrefix(o.Name, other[1])
	}) {
		return "the step sends a person to a program that the app is not offered"
	}
	return ""
}

func TestTheTextsOfACounterpartAgreeWithTheCatalogue(t *testing.T) {
	root := productionRepoRoot()
	catalog, err := GetCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(root, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	for source, options := range prefs.Alternatives {
		for _, option := range options {
			entry, own := prefs.facts.suggestions[[2]string{option.ID, source}]
			if !own {
				entry = prefs.facts.suggestions[[2]string{option.ID, ""}]
			}
			if fault := textFault(option, entry.Do, options); fault != "" {
				t.Errorf("%s for %s: %s: %q, %q", option.ID, source, fault, option.Note, entry.Do)
			}
		}
	}

	const step, reach = "Outside Flatpaks, add tool to a game's start command.", " A launcher that is a Flatpak cannot reach it by itself."
	nix, system, flatpak := &PlatformInstall{Ref: "tool"}, &PlatformInstall{Driver: NativeDriver, Ref: "tool"}, &PlatformInstall{Driver: "flatpak", Ref: "org.example.Tool"}
	packages := map[string][]string{"dnf": {"tool"}}
	other := []Alternative{{ID: "other", Name: "Other Launcher"}}
	for name, tc := range map[string]struct {
		option  Alternative
		do      string
		offered []Alternative
		faulty  bool
	}{
		"from Nix":                       {Alternative{Install: nix, Note: "It comes from Nix." + reach}, step, nil, false},
		"from the distribution":          {Alternative{Install: system, Equivalents: packages, Note: reach}, step, nil, false},
		"the limit in other words":       {Alternative{Install: nix, Note: "Launchers that are Flatpaks cannot reach it by themselves."}, "Add tool to a game's start command, except in a Flatpak.", nil, false},
		"a Flatpak or a package":         {Alternative{Install: flatpak, Equivalents: packages, Note: "As a Flatpak, it sees no folder."}, "", nil, false},
		"another program that is there":  {Alternative{Install: flatpak}, "If it is old, use Other instead.", other, false},
		"a step for each game":           {Alternative{Install: nix, Note: reach}, "Add tool to the start command of each game.", nil, true},
		"a step also for Flatpaks":       {Alternative{Install: nix, Note: reach}, "Add tool to the start command of each game, also in a Flatpak.", nil, true},
		"a note without the limit":       {Alternative{Install: nix, Note: "It comes from Nix."}, step, nil, true},
		"Nix, but from the distribution": {Alternative{Install: system, Note: "It comes from Nix." + reach}, step, nil, true},
		"Nix, but a package also counts": {Alternative{Install: nix, Equivalents: packages, Note: "It comes from Nix." + reach}, step, nil, true},
		"this Flatpak, but from Nix":     {Alternative{Install: nix, Note: "This Flatpak sees no folder."}, "", nil, true},
		"another program that is gone":   {Alternative{Install: flatpak}, "If it is old, use Other instead.", nil, true},
	} {
		if fault := textFault(tc.option, tc.do, tc.offered); (fault != "") != tc.faulty {
			t.Errorf("%s: fault = %q, want one: %v", name, fault, tc.faulty)
		}
	}
}

// A row that installs something says what the person gets. The test asks for every
// package that the catalogue knows, on every system, before and after each choice.
func TestEveryInstallingRowOfTheCatalogueSaysWhatItGives(t *testing.T) {
	root := productionRepoRoot()
	catalog, err := GetCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range PlatformOSes() {
		prefs, err := LoadPreferences(root, goos, "", catalog)
		if err != nil {
			t.Fatal(err)
		}
		known := map[string]bool{}
		for identity := range indexInstallClaims(catalog) {
			known[identity] = true
		}
		for identity := range prefs.Alternatives {
			known[identity] = true
		}
		for _, entry := range prefs.packages.Entries() {
			for source, names := range entry.Aliases {
				for _, manager := range distro.Managers() {
					if manager.AliasSource() == source {
						for _, name := range names {
							known[InventoryIdentity(string(manager), name)] = true
						}
					}
				}
			}
		}
		installing := map[string]int{}
		for _, identity := range slices.Sorted(maps.Keys(known)) {
			choices := []Choice{{}, {AllowLossy: true, AllowUnfree: true}}
			for _, option := range prefs.Alternatives[identity] {
				choices = append(choices, Choice{Alternative: option.ID})
			}
			for _, choice := range choices {
				prefs.Choices = map[string]Choice{identity: choice}
				row, _ := probe(catalog, prefs, goos, identity)
				if row == nil || row.Reason != "" && row.Reason != ReasonNeedsConsent && row.Reason != ReasonNeedsUnfree {
					continue
				}
				got := row.Mapping()
				installing[got.Outcome]++
				if got.Class != ClassExact && got.Class != ClassLossy || !slices.Contains([]string{OutcomeSameApp, OutcomePartial, OutcomeStandIn}, got.Outcome) {
					t.Errorf("%s on %s with %+v installs %s, but the row says class %q and outcome %q", identity, goos, choice, row.Ref, got.Class, got.Outcome)
				}
			}
		}
		// No module names a package for macOS yet. The first one that does is checked above.
		if installing[OutcomeSameApp] == 0 && goos != PlatformDarwin {
			t.Errorf("no row installs an app on %s: %v", goos, installing)
		}
	}
}

func TestTheFactsCheckNamesEveryFaultyEntry(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, "catalog"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "catalog", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("alternatives.json", `{"version":1,"alternatives":[
  {"id":"sketch","name":"Sketch","platform":"linux","from":["winget:Example.Paint","winget:Example.Photo"],"install":{"ref":"sketch"},"note":"Draws only."}],
  "leftBehind":[{"platform":"linux","from":["apt:explained"],"note":"Not installed."}]}`)
	catalog := map[string]*Module{
		"apps.editor": {ID: "apps.editor", DisplayName: "Editor", Matches: MatchCriteria{Winget: []string{"Example.Editor"}},
			Platforms: map[string]PlatformVariant{PlatformLinux: {Class: ClassExact, Install: &PlatformInstall{Ref: "editor"}}}},
		"apps.cutter": {ID: "apps.cutter", DisplayName: "Cutter", Matches: MatchCriteria{UninstallDisplayName: []string{"^Cutter"}}},
		"apps.suite": {ID: "apps.suite", DisplayName: "Suite", Matches: MatchCriteria{Winget: []string{"Example.Suite"}},
			Platforms: map[string]PlatformVariant{PlatformLinux: {Class: ClassUnsupported, Note: "No Linux version."}}},
	}
	app := func(body string) string { return `{"name":"Example","from":["winget:Example.Good"],` + body + `}` }
	on := func(body string) string { return `"on":{"linux":{` + body + `}}` }
	stated := func(outcome string) string {
		return on(`"outcome":"` + outcome + `","sources":{"outcome":"https://maker.example"}`)
	}
	long := strings.Repeat("a", 81)
	for name, c := range map[string]struct{ entry, says string }{
		"a long what":                          {app(`"what":"` + long[:25] + `"`), "what has more than 24"},
		"a long name":                          {`{"from":["winget:Example.Good"],"name":"` + long[:61] + `"}`, "name has more than 60"},
		"a long text":                          {app(on(`"lose":"` + long + `","sources":{"lose":"https://maker.example"}`)), "lose has more than 80"},
		"bold text":                            {app(on(`"do":"Get **it**.","sources":{"do":"https://maker.example"}`)), "do is formatted"},
		"a link in a text":                     {app(on(`"do":"Get it at https://maker.example","sources":{"do":"https://maker.example"}`)), "do is formatted"},
		"two lines":                            {app(`"what":"Two\nlines"`), "what is formatted"},
		"a claim without a source":             {app(on(`"risk":"It is old."`)), "risk names no https page"},
		"a source that is not https":           {app(on(`"need":"An account.","sources":{"need":"http://maker.example"}`)), "need names no https page"},
		"a statement without a source":         {app(on(`"outcome":"no_match"`)), "outcome names no https page"},
		"a source without a claim":             {app(on(`"sources":{"lose":"https://maker.example"}`)), `a source for "lose"`},
		"an unknown key":                       {app(`"colour":"red"`), "colour"},
		"an outcome that nobody can state":     {app(stated("same_app")), "same_app"},
		"no name":                              {`{"from":["winget:Example.Good"],"what":"Example"}`, "an app has a name here"},
		"a module that is not there":           {`{"moduleId":"apps.other","what":"Example"}`, "no module apps.other"},
		"a name beside a module":               {`{"moduleId":"apps.suite","name":"Example"}`, "an app has a name here"},
		"a package that a module claims":       {`{"from":["winget:Example.Suite"],"name":"Example"}`, "use moduleId"},
		"a statement for an app that installs": {`{"moduleId":"apps.editor",` + stated("elsewhere") + `}`, `the plan says "same_app"`},
		"not needed beside a suggestion":       {`{"from":["winget:Example.Paint"],"name":"Example",` + stated("not_needed") + `}`, `the plan says "stand_in"`},
		"no match beside a suggestion":         {`{"from":["winget:Example.Paint"],"name":"Example",` + stated("no_match") + `}`, `the plan says "stand_in"`},
		"a program that nothing lists":         {`{"from":["catalog:tool"],"name":"Example"}`, "say in listed"},
		"a list entry of a package":            {app(`"listed":{"names":["Example"],"publisher":"Example"}`), "listed is for one name of the catalogue"},
		"a list entry without a name":          {`{"from":["catalog:tool"],"name":"Example","listed":{"publisher":"Example"}}`, "no name and no key"},
		"a listed name without a publisher":    {`{"from":["catalog:tool"],"name":"Example","listed":{"names":["Example"]}}`, "needs the publisher"},
		"a pattern that is none":               {`{"from":["catalog:tool"],"name":"Example","listed":{"key":"("}}`, "missing closing"},
		"names beside a module":                {`{"moduleId":"apps.suite","listed":{"names":["Suite"],"publisher":"Example"}}`, "a module names its app itself"},
		"the name of a module's app":           {`{"from":["catalog:cutter"],"name":"Example","listed":{"names":["Cutter"],"publisher":"Example"}}`, "use moduleId"},
		"a distribution package without a row": {`{"from":["apt:unexplained"],"name":"Example",` + stated("not_needed") + `}`, "no row for apt:unexplained"},
	} {
		t.Run(name, func(t *testing.T) {
			write("app-facts.json", `{"version":1,"apps":[
  {"from":["winget:Example.Viewer"],"name":"Example Viewer","what":"Image viewer",`+on(`"outcome":"elsewhere","do":"Download it from the maker's site.","sources":{"outcome":"https://viewer.example","do":"https://viewer.example"}`)+`},
  `+c.entry+`]}`)
			if got := checkFacts(root, catalog); len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), c.says) || slices.ContainsFunc(got, func(p string) bool { return !strings.HasPrefix(p, "apps[1]: ") }) {
				t.Errorf("the check says %q, want %q", got, c.says)
			}
		})
	}
	// One file with every kind of fault: each faulty entry is named, the good ones are not.
	sketch := func(body string) string { return `{"platform":"linux","id":"sketch",` + body + `}` }
	write("app-facts.json", `{"version":1,"apps":[
  {"from":["apt:explained"],"name":"Explained",`+stated("not_needed")+`},
  `+app(`"what":"`+long+`"`)+`,`+app(`"what":"Twice"`)+`,
  {"moduleId":"apps.suite","what":"Office program",`+stated("no_match")+`},
  {"moduleId":"apps.suite","what":"Twice"},
  {"from":["winget:Example.Named"],"name":"Example Named"}],
 "publishers":{"apps.suite":["Example Inc."],"apps.editor":["Example Inc.","EXAMPLE, Ltd"],"apps.cutter":[],"apps.other":["Example"],"winget:Example.Named":["Example"],"winget:Example.Other":["Example"]},
 "noPublisher":{"apps.suite":"https://suite.example/setup.nsi","apps.other":"https://other.example","apps.editor":"I looked"},
 "suggestions":[
  `+sketch(`"what":"Drawing program"`)+`,`+sketch(`"what":"Twice"`)+`,
  `+sketch(`"from":["winget:Example.Photo"],"sameApp":true,"sources":{"sameApp":"https://sketch.example"}`)+`,
  `+sketch(`"from":["winget:Example.Photo"]`)+`,`+sketch(`"from":["winget:Example.Other"]`)+`,
  {"platform":"windows","id":"sketch"},`+sketch(`"from":["winget:Example.Paint"],"sameApp":true`)+`]}`)
	var named []string
	for _, problem := range checkFacts(root, catalog) {
		entry, _, _ := strings.Cut(problem, ":")
		if !slices.Contains(named, entry) {
			named = append(named, entry)
		}
	}
	if want := []string{"noPublisher[apps.editor]", "noPublisher[apps.other]", "publishers[apps.cutter]", "publishers[apps.editor]", "publishers[apps.other]", "publishers[winget", "apps[1]", "apps[2]", "apps[4]", "suggestions[1]", "suggestions[3]", "suggestions[4]", "suggestions[5]", "suggestions[6]"}; !slices.Equal(named, want) {
		t.Errorf("the check names %v, want %v: %q", named, want, checkFacts(root, catalog))
	}
	// A sentence about a name of the catalogue needs a page, here or at the outcome.
	write("app-facts.json", `{"version":1,"apps":[]}`)
	write("alternatives.json", `{"version":1,"leftBehind":[
  {"platform":"linux","from":["catalog:cutter"],"note":"Stays on Windows."},
  {"platform":"windows","from":["catalog:cutter"],"note":"Not installed.","source":"http://maker.example"},
  {"platform":"darwin","from":["catalog:cutter"],"note":"Not installed.","source":"https://maker.example"}]}`)
	if got, want := checkFacts(root, catalog), []string{"leftBehind [catalog:cutter]: no page shows what the note says about catalog:cutter", "leftBehind [catalog:cutter]: source names no https page"}; !slices.Equal(got, want) {
		t.Errorf("the check says %q, want %q", got, want)
	}
	write("app-facts.json", `{"version":1,"apps":[{"moduleId":"apps.cutter",`+stated("no_match")+`}]}`)
	if got := checkFacts(root, catalog); len(got) != 1 {
		t.Errorf("the page of the outcome is enough: %q", got)
	}
}

// The catalogue knows a program that no package names by its uninstall entry. The whole name and the whole key
// count, and an entry of another publisher is another program.
func TestAProgramIsFoundByItsUninstallEntry(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "catalog", "app-facts.json"), []byte(`{"version":1,"apps":[
  {"from":["winget:Example.Viewer"],"name":"Example Viewer"},
  {"from":["catalog:disk-tool"],"name":"Disk Tool","listed":{"names":["Disk Tool","Disk Tool (Pro|Home)"],"publisher":"Example (Inc\\.|Ltd)"}},
  {"from":["catalog:old-tool"],"name":"Old Tool","listed":{"names":["Old Tool"],"publisher":"(Example Inc\\.)?"}},
  {"from":["catalog:damaged"],"name":"Damaged","listed":{"key":"("}},
  {"from":["catalog:store-game"],"name":"Game","listed":{"key":"Store [0-9]+"}},
  {"moduleId":"apps.cutter","listed":{"publisher":"Example.*"}}],
 "publishers":{"apps.cutter":["Example Inc."],"apps.editor":"Example","apps.suite":[],"apps.viewer":["Inc."]},
 "noPublisher":{"apps.cutter":"https://cutter.example","apps.plain":"https://plain.example"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	programs := ListedPrograms(root)
	var ids []string
	for _, program := range programs {
		ids = append(ids, program.ID)
	}
	if want := []string{"catalog:disk-tool", "catalog:old-tool", "catalog:store-game"}; !slices.Equal(ids, want) {
		t.Fatalf("%v, want %v", ids, want)
	}
	for _, c := range []struct {
		key, publisher, name string
		is                   string
	}{
		{"{A}", "Example Inc.", "disk tool", "catalog:disk-tool"},
		{"{A}", " Example Ltd ", "Disk Tool Pro", "catalog:disk-tool"},
		{"{A}", "", "Disk Tool", "catalog:disk-tool"},
		{"Steam App 12", "Example Inc.", "Disk Tool", ""},
		{"{A}", "Other Example Inc.", "Disk Tool", ""},
		{"{A}", "Example Inc.", "Disk Tool Manual", ""},
		{"{A}", "", "Old Tool", "catalog:old-tool"},
		{"{A}", "Other", "Old Tool", ""},
		{"Store 12", "Anybody", "Disk Tool", "catalog:store-game"},
		{"Store 12 Helper", "Anybody", "Helper", ""},
	} {
		for _, program := range programs {
			if got := program.Is(c.key, c.publisher, c.name); got != (program.ID == c.is) {
				t.Errorf("%+v is %s: %v", c, program.ID, got)
			}
		}
	}
	if got := fmt.Sprint(Publishers(root)); got != "map[apps.cutter:[example ] apps.plain:[] apps.viewer:[inc]]" { // without what nobody can read
		t.Errorf("the publishers are %s", got)
	}
}
