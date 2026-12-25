// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// writeOutcomeCatalogue builds an invented catalogue with one app per way of
// explaining what a person gets. An empty facts leaves the facts file out.
func writeOutcomeCatalogue(t *testing.T, facts string) string {
	t.Helper()
	root := t.TempDir()
	module := func(id, winget, platforms string) {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":"Module %[1]s","sensitivity":"none",
  "matches":{"winget":[%[2]s]},"verify":[],"restore":[],"capture":{"files":[]},"platforms":{%[3]s}}`, id, winget, platforms))
	}
	module("fixture-exact", `"Example.Exact"`, `"linux":{"class":"exact","install":{"ref":"hello"}}`)
	module("fixture-lossy", `"Example.Lossy"`, `"linux":{"class":"lossy","note":"Loses the skins.","install":{"ref":"jq"}}`)
	module("fixture-native", `"Example.Native"`, `"linux":{"class":"exact","install":{"driver":"packagekit","ref":"fixture-native"}}`)
	module("fixture-paint", `"Example.Paint"`, `"linux":{"class":"unsupported","note":"Not installed. It has no Linux version."}`)
	module("fixture-twice", `"Example.TwiceOne","Example.TwiceTwo"`, `"linux":{"class":"exact","install":{"ref":"twice"}}`)
	writeRepoFile(t, root, "catalog/native-packages.json", fmt.Sprintf(`{"version":1,"architectures":{"dnf":{%[1]q:"x86_64"},"pacman":{%[1]q:"x86_64"}},"variants":[]}`, runtime.GOARCH))
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"alternatives":[
  {"id":"fixture-sketch","name":"Fixture Sketch","platform":"linux","from":["winget:Example.Sketch","winget:Example.Photo","winget:Example.Paint","winget:Example.TwiceTwo"],"install":{"ref":"sketch"},"note":"Draws only."},
  {"id":"fixture-photo","name":"Fixture Photo","platform":"linux","from":["winget:Example.Photo"],"install":{"ref":"photo"},"note":"The same program."}],
  "leftBehind":[{"platform":"linux","from":["winget:Example.Note"],"note":"Not installed. Install it yourself."}]}`)
	if facts != "" {
		writeRepoFile(t, root, "catalog/app-facts.json", facts)
	}
	t.Setenv("ENDSTATE_ROOT", root)
	return root
}

// statedFacts states something about apps that nothing installs, and marks one
// suggestion as the same app.
const statedFacts = `{"version":1,"apps":[
  {"from":["winget:Example.Viewer"],"name":"Example Viewer","what":"Image viewer","on":{"linux":{"outcome":"elsewhere","do":"Download it from the maker's site.",
    "sources":{"outcome":"https://viewer.example/linux","do":"https://viewer.example/linux"}}}},
  {"from":["winget:Example.Part"],"name":"Example Part","what":"Windows part","on":{"linux":{"outcome":"not_needed","sources":{"outcome":"https://part.example"}}}},
  {"from":["winget:Example.None"],"name":"Example None","on":{"linux":{"outcome":"no_match","sources":{"outcome":"https://none.example"}}}},
  {"moduleId":"apps.fixture-paint","what":"Paint program","on":{"linux":{"outcome":"elsewhere","do":"Use it in a browser.","need":"An account.",
    "sources":{"outcome":"https://paint.example","do":"https://paint.example","need":"https://paint.example"}}}},
  {"from":["winget:Example.Photo"],"name":"Example Photo","what":"Photo album","on":{"linux":{"do":"Export your albums.","sources":{"do":"https://photo.example"}}}},
  {"moduleId":"apps.fixture-lossy","what":"Music player","on":{"linux":{"lose":"The skins.","sources":{"lose":"https://player.example"}}}},
  {"moduleId":"apps.fixture-exact","what":"Text editor","on":{"linux":{"outcome":"not_needed","do":"Do nothing.","sources":{"outcome":"https://editor.example","do":"https://editor.example"}}}}],
 "suggestions":[
  {"platform":"darwin","id":"fixture-sketch","what":"Mac program"},
  {"platform":"linux","id":"fixture-photo","sameApp":true,"sources":{"sameApp":"https://photo.example"}},
  {"platform":"linux","id":"fixture-sketch","what":"Drawing program","lose":"Your layers.","need":"A tablet.","sources":{"lose":"https://sketch.example","need":"https://sketch.example"}},
  {"platform":"linux","id":"fixture-sketch","from":["winget:Example.Photo"],"what":"Drawing program","lose":"Your albums.","sources":{"lose":"https://sketch.example/albums"}}]}`

// fixtureApp is an app from Windows without a saved name.
func fixtureApp(name string) string {
	return fmt.Sprintf(`{"id":%q,"refs":{"windows":"Example.%s"}}`, strings.ToLower(name), name)
}

func outcomePlan(t *testing.T, target, choices string, apps ...string) *PlanResult {
	t.Helper()
	flags := PlanFlags{Target: target, Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+strings.Join(apps, ",")+`]}`)}
	if choices != "" {
		flags.Choices = writeTempManifest(t, fmt.Sprintf(`{"version":1,"target":%q,"apps":{%s}}`, target, choices))
	}
	return runTargetPlan(t, flags)
}

func outcomeOf(t *testing.T, r *PlanResult, id string) string {
	t.Helper()
	m := r.row(id).Mapping
	if m == nil {
		t.Fatalf("%s has no mapping: %+v", id, r.row(id))
	}
	return m.Outcome
}

func TestOutcomeSevenAppsSevenOutcomes(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	r := outcomePlan(t, "linux", "", fixtureApp("Exact"), fixtureApp("Lossy"), fixtureApp("Sketch"), fixtureApp("Viewer"),
		fixtureApp("Part"), fixtureApp("None"), fixtureApp("Unknown"), `{"id":"nameless","displayName":"Example Nameless"}`)
	for id, want := range map[string]string{"exact": "same_app", "lossy": "partial", "sketch": "stand_in", "viewer": "elsewhere",
		"part": "not_needed", "none": "no_match", "unknown": "unknown", "nameless": "unknown"} {
		if got := outcomeOf(t, r, id); got != want {
			t.Errorf("%s: outcome %q, want %q", id, got, want)
		}
	}
	if m := r.row("nameless").Mapping; m.Class != "unsupported" || m.Reason != "no_package_identity" {
		t.Errorf("the app without a package name: %+v", m)
	}
	accepted := outcomePlan(t, "linux", `"winget:Example.Lossy":{"allowLossy":true}`, fixtureApp("Lossy"))
	if a := accepted.row("lossy"); a.PlannedAction != "install" || a.Mapping.Outcome != "partial" || a.Mapping.Facts == nil || a.Mapping.Facts.Lose != "The skins." {
		t.Errorf("the accepted app: %+v %+v", a, a.Mapping)
	}
}

func TestOutcomeOfASuggestionThatIsTheSameApp(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	r := outcomePlan(t, "linux", "", fixtureApp("Photo"))
	if got := outcomeOf(t, r, "photo"); got != "same_app" {
		t.Errorf("before a choice: %q", got)
	}
	if want := (modules.Facts{What: "Photo album", Do: "Export your albums."}); r.row("photo").Mapping.Facts == nil || *r.row("photo").Mapping.Facts != want {
		t.Errorf("before a choice: facts %+v", r.row("photo").Mapping.Facts)
	}
	var same []string
	for _, s := range r.row("photo").Mapping.Suggestions {
		if s.SameApp {
			same = append(same, s.ID)
		}
	}
	if len(r.row("photo").Mapping.Suggestions) != 2 || !slices.Equal(same, []string{"fixture-photo"}) {
		t.Errorf("sameApp on %v of %+v", same, r.row("photo").Mapping.Suggestions)
	}
	for id, want := range map[string]string{"fixture-sketch": "stand_in", "fixture-photo": "same_app"} {
		chosen := outcomePlan(t, "linux", `"winget:Example.Photo":{"alternative":"`+id+`"}`, fixtureApp("Photo"))
		a := chosen.row("photo")
		if a.PlannedAction != "install" || a.Mapping.Outcome != want {
			t.Errorf("%s chosen: %+v %+v", id, a, a.Mapping)
		}
		if a.Mapping.Facts == nil || *a.Mapping.Facts != (modules.Facts{What: "Photo album"}) {
			t.Errorf("%s chosen: the row still tells what to do with the old app: %+v", id, a.Mapping.Facts)
		}
	}
}

func TestOutcomeElsewhereBesideASuggestion(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	r := outcomePlan(t, "linux", "", fixtureApp("Paint"))
	m := r.row("paint").Mapping
	if len(r.Actions) != 1 || m.Outcome != "elsewhere" || len(m.Suggestions) != 1 || m.Suggestions[0].ID != "fixture-sketch" {
		t.Fatalf("before a choice: %+v %+v", r.Actions, m)
	}
	if want := (modules.Facts{What: "Paint program", Need: "An account.", Do: "Use it in a browser."}); m.Facts == nil || *m.Facts != want {
		t.Errorf("facts %+v, want %+v", m.Facts, want)
	}
	m = outcomePlan(t, "linux", `"winget:Example.Paint":{"alternative":"fixture-sketch"}`, fixtureApp("Paint")).row("paint").Mapping
	if want := (modules.Facts{What: "Paint program"}); m.Outcome != "stand_in" || m.Facts == nil || *m.Facts != want {
		t.Errorf("after the choice: outcome %q, facts %+v", m.Outcome, m.Facts)
	}
}

func TestOutcomeAnInstallWinsOverAStatement(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	a := outcomePlan(t, "linux", "", fixtureApp("Exact")).row("exact")
	if a.PlannedAction != "install" || a.Mapping.Outcome != "same_app" {
		t.Errorf("%+v %+v", a, a.Mapping)
	}
	if want := (modules.Facts{What: "Text editor"}); a.Mapping.Facts == nil || *a.Mapping.Facts != want {
		t.Errorf("the texts of the statement stay beside the install: %+v", a.Mapping.Facts)
	}
}

func TestOutcomeOnEveryTargetSystem(t *testing.T) {
	fromLinux, fromWindows := `{"id":"viewer","refs":{"linux":"example-viewer"}}`, fixtureApp("Viewer")
	for goos, app := range map[string]string{"windows": fromLinux, "linux": fromWindows, "darwin": fromWindows} {
		statement := func(systems ...string) string {
			var on []string
			for _, s := range systems {
				on = append(on, fmt.Sprintf(`%q:{"outcome":"elsewhere","sources":{"outcome":"https://viewer.example"}}`, s))
			}
			return `{"version":1,"apps":[{"from":["winget:Example.Viewer","linux::example-viewer"],"name":"Example Viewer","on":{` + strings.Join(on, ",") + `}}]}`
		}
		writeOutcomeCatalogue(t, statement("windows", "linux", "darwin"))
		if got := outcomeOf(t, outcomePlan(t, goos, "", app), "viewer"); got != "elsewhere" {
			t.Errorf("%s: %q", goos, got)
		}
		writeOutcomeCatalogue(t, statement("windows", "linux"))
		if got := outcomeOf(t, outcomePlan(t, "darwin", "", app), "viewer"); got != "unknown" {
			t.Errorf("without a statement for macOS: %q", got)
		}
	}
}

func TestOutcomeIsAbsentWhereSomethingElseExplainsTheRow(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	for name, c := range map[string]struct{ target, choices, app, reason string }{
		"a note only":      {"linux", "", fixtureApp("Note"), "unsupported_on_linux"},
		"left out":         {"linux", `"winget:Example.Viewer":{"skip":true}`, fixtureApp("Viewer"), "excluded_by_profile"},
		"unlisted choice":  {"linux", `"winget:Example.Photo":{"alternative":"other"}`, fixtureApp("Photo"), "alternative_not_available"},
		"two choices":      {"linux", `"winget:Example.Viewer":{"skip":true},"darwin:brew:viewer":{"allowLossy":true}`, `{"id":"viewer","refs":{"windows":"Example.Viewer","darwin":"viewer"},"driver":"brew"}`, "conflicting_choices"},
		"several packages": {"windows", "", `{"id":"twice","refs":{"linux":"twice"}}`, "ambiguous_install"},
		"the same package": {"linux", "", `{"id":"first","refs":{"windows":"Example.TwiceOne"}},{"id":"twiceone","refs":{"windows":"Example.TwiceTwo"}}`, "duplicate_package"},
	} {
		t.Run(name, func(t *testing.T) {
			r := outcomePlan(t, c.target, c.choices, c.app)
			a := r.Actions[len(r.Actions)-1]
			if a.Reason != c.reason {
				t.Fatalf("reason %q, want %q: %+v", a.Reason, c.reason, r.Actions)
			}
			if a.Mapping != nil && a.Mapping.Outcome != "" {
				t.Errorf("outcome %q", a.Mapping.Outcome)
			}
			if name == "a note only" && (a.Mapping == nil || a.Mapping.Note != "Not installed. Install it yourself.") {
				t.Errorf("mapping %+v", a.Mapping)
			}
		})
	}
	// The catalogue loader drops modules that disagree, so this row needs a hand-made catalogue.
	claim := func(id, ref string) *modules.Module {
		return &modules.Module{ID: id, Matches: modules.MatchCriteria{Winget: []string{"Example.Claimed"}},
			Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: ref}}}}
	}
	got := modules.ResolveAppsForHost(map[string]*modules.Module{"apps.a": claim("apps.a", "a"), "apps.b": claim("apps.b", "b")},
		[]manifest.App{{ID: "claimed", Refs: map[string]string{"windows": "Example.Claimed"}}}, nil, "linux").Skipped[0]
	if got.Reason != "conflicting_install_claim" || got.Mapping().Outcome != "" {
		t.Errorf("%+v", got)
	}
}

func TestOutcomeOfANativePackage(t *testing.T) {
	writeOutcomeCatalogue(t, statedFacts)
	newComputer(t, "linux")
	answer := func(status packagekit.Status, err error) func(context.Context, []packagekit.Request) ([]packagekit.Resolution, error) {
		return func(_ context.Context, asked []packagekit.Request) (out []packagekit.Resolution, _ error) {
			for _, r := range asked {
				out = append(out, packagekit.Resolution{Request: r, Status: status})
			}
			return out, err
		}
	}
	for reason, c := range map[string]struct {
		manager distro.Manager
		status  packagekit.Status
		err     error
		want    string
	}{
		"native_metadata_missing":     {manager: distro.Zypper},
		"native_unknown":              {manager: distro.Pacman, err: errors.New("no answer")},
		"native_missing":              {manager: distro.Pacman, status: packagekit.Missing},
		"native_ambiguous":            {manager: distro.DNF, status: packagekit.Ambiguous},
		"native_approval_unavailable": {manager: distro.Pacman, status: packagekit.Available},
		"native_preview_required":     {manager: distro.DNF, status: packagekit.Available, want: "same_app"},
	} {
		t.Run(reason, func(t *testing.T) {
			hostReleaseFn = func() (distro.Release, error) {
				return distro.Release{ID: "fixture-os", Version: "1", Manager: c.manager}, nil
			}
			packagekitResolveFn = answer(c.status, c.err)
			a := outcomePlan(t, "", "", fixtureApp("Native")).row("native")
			if a.Reason != reason || a.Mapping.Outcome != c.want {
				t.Errorf("reason %q, outcome %q, want %q", a.Reason, a.Mapping.Outcome, c.want)
			}
		})
	}
}

func TestFactsOfASuggestionBelongToAPairOfApps(t *testing.T) {
	apps := []string{fixtureApp("Sketch"), fixtureApp("Photo")}
	writeOutcomeCatalogue(t, "")
	plain := outcomePlan(t, "linux", "", apps...)
	writeOutcomeCatalogue(t, statedFacts)
	r := outcomePlan(t, "linux", "", apps...)
	sketch := func(r *PlanResult, id string) modules.Suggestion {
		for _, s := range r.row(id).Mapping.Suggestions {
			if s.ID == "fixture-sketch" {
				return s
			}
		}
		t.Fatalf("%s has no such suggestion: %+v", id, r.row(id).Mapping)
		return modules.Suggestion{}
	}
	for id, want := range map[string]modules.Facts{
		"sketch": {What: "Drawing program", Lose: "Your layers.", Need: "A tablet."},
		"photo":  {What: "Drawing program", Lose: "Your albums."},
	} {
		if s := sketch(r, id); s.Facts == nil || *s.Facts != want {
			t.Errorf("%s: facts %+v, want %+v", id, s.Facts, want)
		}
		if got, want := sketch(r, id).Note, sketch(plain, id).Note; got != want || got != "Draws only." {
			t.Errorf("%s: note %q, without facts %q", id, got, want)
		}
		if got, want := r.row(id).Mapping.Note, plain.row(id).Mapping.Note; got != want {
			t.Errorf("%s: the note of the row changed from %q to %q", id, want, got)
		}
	}
}

func TestDamagedFactsNeverStopAPlan(t *testing.T) {
	apps := []string{fixtureApp("Exact"), fixtureApp("Lossy"), fixtureApp("Viewer"), fixtureApp("Note"), fixtureApp("Photo")}
	// comparable drops what the facts file adds.
	comparable := func(r *PlanResult) string {
		for i := range r.Actions {
			r.Actions[i].DisplayName = ""
			if m := r.Actions[i].Mapping; m != nil {
				m.Outcome, m.Facts = "", nil
				for j := range m.Suggestions {
					m.Suggestions[j].Facts, m.Suggestions[j].SameApp = nil, false
				}
			}
		}
		r.Warnings = nil
		r.Manifest = PlanManifestRef{}
		out, _ := json.Marshal(r)
		return string(out)
	}
	warned := func(r *PlanResult) (message string) {
		for _, w := range r.Warnings {
			if w.Code == WarningAppFactsUnreadable {
				message += w.Message
			}
		}
		return message
	}

	writeOutcomeCatalogue(t, `{"version":1,"apps":[
  {"from":["winget:Example.Note"],"name":"Example Note","what":"Note program","on":{"linux":{"outcome":"elswhere","do":"Read this.","sources":{"outcome":"https://note.example","do":"https://note.example"}}}},
  {"from":["winget:Example.Viewer"],"name":"Example Viewer","what":"Image viewer","on":{"linux":{"outcome":"elsewhere","sources":{"outcome":"https://viewer.example"}}}},
  {"from":["winget:Example.Photo"],"name":7},
  {"from":["winget:Example.Photo"],"name":"Example Photo","colour":"red"},
  {"from":["winget:Example.Photo"],"name":"Example Photo","on":{"beos":{}}},
  {"name":"Example Photo"},{"from":["Example.Photo"],"name":"Example Photo"},{"from":["winget:Example.Photo"],"moduleId":"apps.fixture-exact"}],
  "suggestions":[{"platform":"linux","id":"fixture-photo","sameApp":"yes"},{"platform":"beos","id":"fixture-photo"},{"platform":"linux"},{"platform":"linux","id":"fixture-photo","from":["photo"]}]}`)
	r := outcomePlan(t, "linux", "", apps...)
	if m := r.row("viewer").Mapping; m.Outcome != "elsewhere" || m.Facts == nil || m.Facts.What != "Image viewer" {
		t.Errorf("the good entry: %+v", m)
	}
	if m := r.row("note").Mapping; m.Note != "Not installed. Install it yourself." || m.Outcome != "" || m.Facts != nil {
		t.Errorf("the damaged entry: %+v", m)
	}
	message := warned(r)
	for _, want := range []string{"apps[0]", "elswhere", "apps[2]", "apps[3]", "colour", "apps[4]", "beos", "apps[5]", "apps[6]", "apps[7]", "suggestions[0]", "suggestions[1]", "suggestions[2]", "suggestions[3]"} {
		if !strings.Contains(message, want) {
			t.Errorf("the warning does not name %s: %q", want, message)
		}
	}
	if strings.Contains(message, "apps[1]") {
		t.Errorf("the warning names the good entry: %q", message)
	}

	writeOutcomeCatalogue(t, "")
	none := outcomePlan(t, "linux", "", apps...)
	if got := warned(none); got != "" {
		t.Errorf("without the file: %q", got)
	}
	want := comparable(none)
	if got := comparable(r); got != want {
		t.Errorf("damaged entries change the plan:\n%s\nwithout the file\n%s", got, want)
	}
	for _, content := range []string{"not JSON", `{"version":2,"apps":[]}`, `{"version":1,"apps":7}`, `{"version":1,"more":[]}`} {
		writeOutcomeCatalogue(t, content)
		r := outcomePlan(t, "linux", "", apps...)
		if warned(r) == "" {
			t.Errorf("%s: no warning", content)
		}
		if got := comparable(r); got != want {
			t.Errorf("%s changes the plan:\n%s\nwithout the file\n%s", content, got, want)
		}
	}
}

func TestAnAppWithoutAModuleTakesTheNameOfItsFacts(t *testing.T) {
	writeOutcomeCatalogue(t, `{"version":1,"apps":[{"from":["winget:Example.Note"],"name":"Example Note"},{"moduleId":"apps.fixture-paint","what":"Paint program"}]}`)
	r := outcomePlan(t, "linux", "", fixtureApp("Note"), fixtureApp("Paint"), fixtureApp("Unknown"),
		`{"id":"saved","displayName":"Saved Name","refs":{"windows":"Example.Note"}}`)
	for id, want := range map[string]string{"note": "Example Note", "paint": "Module fixture-paint", "unknown": "Example.Unknown", "saved": "Saved Name"} {
		if got := r.row(id).DisplayName; got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	excluded := outcomePlan(t, "linux", `"winget:Example.Note":{"skip":true}`, fixtureApp("Note"))
	if got := excluded.row("note").DisplayName; got != "Example Note" {
		t.Errorf("left out: %q", got)
	}
}

func TestFactsOfADistributionPackage(t *testing.T) {
	root := writeOutcomeCatalogue(t, `{"version":1,"apps":[
  {"from":["apt:example-daemon"],"name":"Example Daemon","what":"Background service","on":{"linux":{"outcome":"not_needed","sources":{"outcome":"https://daemon.example"}}}},
  {"from":["apt:example-pager"],"name":"Example Pager","what":"Text viewer"},
  {"from":["apt:example-tool"],"name":"Example Tool, stated","what":"Search tool"},
  {"moduleId":"apps.fixture-closed","what":"Chat program"}],
  "suggestions":[{"platform":"linux","id":"fixture-pager","what":"Small viewer"}]}`)
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"alternatives":[
  {"id":"fixture-pager","name":"Fixture Pager","platform":"linux","from":["apt:example-pager"],"install":{"ref":"pager"},"note":"Drops the search index."}],
  "leftBehind":[{"platform":"linux","from":["apt:example-daemon"],"note":"Not installed. Start it yourself."}]}`)
	writeRepoFile(t, root, "catalog/packages/example-tool.jsonc", `{"schemaVersion":1,"id":"example-tool","displayName":"Example Tool","nix":{"attribute":"hello"},"aliases":{"debian":["example-tool"]}}`)
	writeRepoFile(t, root, "modules/apps/fixture-closed/module.jsonc", `{"id":"apps.fixture-closed","displayName":"Fixture Closed","sensitivity":"none","matches":{"winget":["Example.Closed"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"exact","install":{"ref":"closed","requiresUnfree":true},"equivalents":{"apt":["example-closed"]}}}}`)
	flags := PlanFlags{Target: "linux", Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[],"sourceInventory":{"apt":["example-daemon","example-pager","example-tool","example-closed","example-other"]}}`)}
	type seen struct{ name, reason, outcome, what string }
	rows := func(r *PlanResult) map[string]seen {
		out := map[string]seen{}
		for _, a := range r.Actions {
			s := seen{name: a.DisplayName, reason: a.Reason, outcome: a.Mapping.Outcome}
			if a.Mapping.Facts != nil {
				s.what = a.Mapping.Facts.What
			}
			out[a.Mapping.SourceID] = s
		}
		return out
	}
	want := map[string]seen{
		"apt:example-daemon": {"Example Daemon", "unsupported_on_linux", "not_needed", "Background service"},
		"apt:example-pager":  {"Example Pager", "unsupported_on_linux", "stand_in", "Text viewer"},
		"apt:example-tool":   {"Example Tool", "", "same_app", "Search tool"},
		"apt:example-closed": {"Fixture Closed", "unfree_consent_required", "same_app", "Chat program"},
	}
	if got := rows(runTargetPlan(t, flags)); !maps.Equal(got, want) {
		t.Errorf("rows %+v\nwant %+v", got, want)
	}
	flags.Choices = writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:example-daemon":{"skip":true},"apt:example-pager":{"alternative":"fixture-pager"},
  "apt:example-tool":{"alternative":"other"},"apt:example-closed":{"allowUnfree":true}}}`)
	want = map[string]seen{
		"apt:example-daemon": {"Example Daemon", "excluded_by_profile", "", "Background service"},
		"apt:example-pager":  {"Fixture Pager", "", "stand_in", "Text viewer"},
		"apt:example-tool":   {"Example Tool, stated", "alternative_not_available", "", "Search tool"},
		"apt:example-closed": {"Fixture Closed", "", "same_app", "Chat program"},
	}
	if got := rows(runTargetPlan(t, flags)); !maps.Equal(got, want) {
		t.Errorf("after the choices: rows %+v\nwant %+v", got, want)
	}
}

// An empty facts file adds nothing but the outcome.
func TestAnEmptyFactsFileChangesNoPlan(t *testing.T) {
	apps := []string{fixtureApp("Exact"), fixtureApp("Lossy"), fixtureApp("Viewer"), fixtureApp("Note"), fixtureApp("Photo"), `{"id":"nameless"}`}
	var plans []string
	for _, facts := range []string{"", `{"version":1,"apps":[],"suggestions":[]}`} {
		writeOutcomeCatalogue(t, facts)
		r := outcomePlan(t, "linux", "", apps...)
		r.Manifest = PlanManifestRef{}
		plan, _ := json.Marshal(r)
		plans = append(plans, string(plan))
	}
	if plans[0] != plans[1] {
		t.Errorf("without the file\n%s\nwith an empty one\n%s", plans[0], plans[1])
	}
	if strings.Contains(plans[0], `"facts"`) || strings.Contains(plans[0], "sources") {
		t.Errorf("facts from nowhere: %s", plans[0])
	}
}

// Mullvad Browser and npm arrive whole, so nobody has to accept a loss.
func TestShippedAppsThatArriveWhole(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", root)
	const browser = `{"id":"browser","refs":{"windows":"MullvadVPN.MullvadBrowser"}}`
	for _, choices := range []string{"", `"winget:MullvadVPN.MullvadBrowser":{"allowLossy":true}`} {
		a := outcomePlan(t, "linux", choices, browser).row("browser")
		if a.PlannedAction != "install" || a.Mapping.Class != "exact" || a.Mapping.Outcome != "same_app" || a.Mapping.Note == "" {
			t.Errorf("choices %q: %+v %+v", choices, a, a.Mapping)
		}
	}
	r := runTargetPlan(t, PlanFlags{Target: "linux", Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[],"sourceInventory":{"apt":["npm","nodejs"]}}`)})
	if len(r.Actions) != 1 || r.Actions[0].ID != "nodejs" || r.Actions[0].PlannedAction != "install" || r.Actions[0].Mapping.ModuleID != "apps.nodejs" {
		t.Errorf("npm and Node.js: %+v", r.Actions)
	}
}
