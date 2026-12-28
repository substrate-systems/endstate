// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A withheld name can lead over any link to a folder that lies below a pattern with "**".
func TestCaptureSearchesBehindLinkedFolders(t *testing.T) {
	for name, test := range map[string]struct {
		links   map[string]string // the link below app, and where it leads from there
		hard    map[string]string // a second name below app, and the file below the base
		pattern string
	}{
		"a folder kept elsewhere":        {map[string]string{"store": "../far", "../far/login.json": "../app/mine.json"}, nil, "BASE/app/**/login.json"},
		"two links on the way":           {map[string]string{"one": "../far", "../far/two": "../farther", "../farther/login.json": "../app/mine.json"}, nil, "**/login.json"},
		"a folder in the settings":       {map[string]string{"keys": "plain"}, nil, "BASE/app/**/keys/mine.json"},
		"a folder that a wildcard names": {map[string]string{"keys.d": "plain"}, nil, "BASE/app/**/keys*/mine.json"},
		"a second name far away":         {map[string]string{"store": "../far"}, map[string]string{"mine.json": "far/login.json"}, "**/login.json"},
		"a circle":                       {map[string]string{"plain/up": "../../app", "keys": "plain"}, nil, "**/up/keys/up/keys/mine.json"},
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			app := filepath.Join(base, "app")
			writeSettings(t, base, "app/settings.json", "app/plain/other.json", "far/one", "farther/one", "far/login.json", "farther/login.json")
			mine := "mine.json"
			if strings.HasSuffix(test.pattern, "mine.json") {
				mine = "plain/mine.json"
			}
			if test.hard == nil {
				writeSettings(t, app, mine)
			}
			for link, target := range test.links {
				at := filepath.Join(app, filepath.FromSlash(link))
				_ = os.Remove(at)
				linkSettings(t, filepath.FromSlash(target), at)
			}
			for second, file := range test.hard {
				if err := os.Link(filepath.Join(base, filepath.FromSlash(file)), filepath.Join(app, second)); err != nil {
					t.Skipf("no second name here: %v", err)
				}
			}
			saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil,
				[]string{strings.ReplaceAll(test.pattern, "BASE", filepath.ToSlash(base))}))
			wantSettings(t, saved, "app/settings.json", "app/plain/other.json")
		})
	}
}

// slowNames lists each name below folder and what it leads to. It only follows links as the
// system does, and ends each circle of them after depth names.
func slowNames(folder string, depth int, enter func(name string) bool, found func(name string, info os.FileInfo)) {
	if depth == 0 {
		return
	}
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		name := filepath.Join(folder, entry.Name())
		info, err := os.Stat(name)
		if err != nil {
			continue
		}
		found(name, info)
		if info.IsDir() && enter(name) {
			slowNames(name, depth-1, enter, found)
		}
	}
}

// The search finds the same withheld files as a list of all names over all chains of links.
func TestWithheldFilesAgainstAListOfAllNames(t *testing.T) {
	names := []string{"qa", "qb", "xqa", "qk.j", "Qc"}
	patterns := []string{
		"**/qk.j", "**/qa/qb", "**/qa/**", "**/q*/qk.j", "**/qb/**/qa", "qk.*", "**/qa/qb/qc/qk.j", "**/xq?/q[ab]", "q*/qc", "**/qa/*/qk.j",
		"BASE/app/**/qk.j", "BASE/app/**/qb/qa", "BASE/far/**/qk.j", "BASE/app/q*/qa", "BASE/app/qa", "BASE/app/*/*/qk.j", "BASE/far/qa/qb", "BASE/**/qa/x*",
	}
	random := rand.New(rand.NewSource(1))
	withheldTotal, savedTotal := 0, 0
	for round := range 250 {
		base, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		app := filepath.Join(base, "app")
		folders := []string{app, filepath.Join(base, "far")}
		for _, folder := range folders {
			if err := os.Mkdir(folder, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		pick := func(from []string) string { return from[random.Intn(len(from))] }
		var files []string
		for range 4 {
			folder := filepath.Join(pick(folders), pick(names))
			if os.Mkdir(folder, 0o755) == nil {
				folders = append(folders, folder)
			}
		}
		for i := range 8 {
			file := filepath.Join(pick(folders), pick(names))
			if _, err := os.Lstat(file); err == nil {
				continue
			}
			if len(files) > 0 && random.Intn(4) == 0 {
				err = os.Link(pick(files), file)
			} else {
				err = os.WriteFile(file, []byte(fmt.Sprint(i)), 0o600)
			}
			if err != nil {
				t.Skipf("no second name here: %v", err)
			}
			files = append(files, file)
		}
		for i := range 5 {
			link := filepath.Join(pick(folders), pick(names))
			if _, err := os.Lstat(link); err == nil {
				continue
			}
			target := pick(folders)
			if i == 4 && len(files) > 0 {
				target = pick(files)
			}
			linkSettings(t, target, link)
		}
		var secrets []string
		for range 1 + random.Intn(2) {
			secrets = append(secrets, strings.ReplaceAll(pick(patterns), "BASE", filepath.ToSlash(base)))
		}

		withheld := map[safepath.FileID]string{}
		// A withheld link that leads up to the settings withholds nothing by itself.
		leadsUp := func(name string) bool {
			info, err := os.Lstat(name)
			if err != nil || info.IsDir() || !matchesSecrets(name, secrets) {
				return false
			}
			place, _ := filepath.EvalSymlinks(name)
			above, _ := filepath.EvalSymlinks(filepath.Dir(name))
			_, stands := belowPlace(place, above)
			_, holds := belowPlace(place, app)
			return holds && (stands || matchesSecrets(filepath.Dir(name), secrets))
		}
		// list withholds what secrets name below folder, over names of so many folders.
		list := func(folder string, depth int, secrets []string) {
			slowNames(folder, depth, func(name string) bool { return !leadsUp(name) }, func(name string, info os.FileInfo) {
				if !info.IsDir() && matchesSecrets(name, secrets) {
					id, _ := safepath.IdentityOf(name)
					withheld[id] = name
				}
			})
		}
		listAll := func(depth int) {
			for _, secret := range secrets {
				before, _, deep := strings.Cut(secret, "**")
				switch {
				case !filepath.IsAbs(secret):
					list(app, depth, secrets)
				case deep:
					list(app, depth, secrets)
					list(filepath.Clean(before), depth, secrets)
				default:
					list(base, depth, []string{secret})
				}
			}
		}
		listAll(6)

		w := findWithheldFiles(secrets, []capturedPlace{{source: app, place: app, folder: true}})
		if w.unsearched != nil {
			t.Fatal(w.unsearched)
		}
		for _, file := range files {
			id, err := safepath.IdentityOf(file)
			if err != nil {
				t.Fatal(err)
			}
			got, err := w.hold(file, id, 2)
			name, want := withheld[id]
			for depth := 9; got && !want && !matchesSecrets(file, secrets) && depth <= 15; depth += 3 {
				listAll(depth) // the shortest such name can be long
				name, want = withheld[id]
			}
			if want = want || matchesSecrets(file, secrets); err != nil || got != want {
				t.Fatalf("round %d, secrets %q: withheld %v, %v; want %v by the name %q for %s\n%s", round, secrets, got, err, want, name, file, listing(base))
			}
			if want {
				withheldTotal++
			} else {
				savedTotal++
			}
		}
	}
	if withheldTotal < 200 || savedTotal < 200 {
		t.Errorf("%d withheld and %d saved: the test says little", withheldTotal, savedTotal)
	}
}

func listing(base string) string {
	var lines []string
	_ = filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
		target, _ := os.Readlink(path)
		lines = append(lines, path+" "+info.Mode().String()+" "+target)
		return err
	})
	return strings.Join(lines, "\n")
}

// A program that saves by renaming can put the file behind a withheld link back at any moment.
func TestCaptureRemembersWhereALostWithheldLinkLeads(t *testing.T) {
	for i, pattern := range []string{"BASE/login.json", "BASE/log*.json", "BASE/**/login.json", "**/login.json", "BASE/keys/mine.json"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir()) // as the place of an open file has it
			if err != nil {
				t.Fatal(err)
			}
			app := filepath.Join(base, "app")
			writeSettings(t, base, "app/settings.json", "app/sub/other.json")
			at := base
			if strings.HasPrefix(pattern, "**") {
				at = app
			}
			mine := filepath.Join(app, "sub", "mine.json")
			linkSettings(t, mine, filepath.Join(at, "login.json"))
			linkSettings(t, filepath.Join(app, "sub"), filepath.Join(base, "keys"))
			w := findWithheldFiles([]string{strings.ReplaceAll(pattern, "BASE", filepath.ToSlash(base))}, []capturedPlace{{source: app, place: app, folder: true}})
			if !w.holdPlace(mine) || w.holdPlace(filepath.Join(app, "sub", "other.json")) {
				t.Errorf("places %v", w.second)
			}
		})
	}
}

// What a save does not look through it cannot judge, so it says that and takes nothing.
func TestCaptureStopsBehindALinkToVeryMuch(t *testing.T) {
	names, wait := maxNamesBehindLinks, maxTimeBehindLinks
	t.Cleanup(func() { maxNamesBehindLinks, maxTimeBehindLinks = names, wait })
	base := t.TempDir()
	app := filepath.Join(base, "app")
	writeSettings(t, base, "app/settings.json", "app/login.json", "app/theme.json", "far/1", "far/2", "far/3/4", "far/3/5")
	linkSettings(t, filepath.Join("..", "far"), filepath.Join(app, "disk"))
	capture := func(secret string, optional bool) (string, LegacyModuleCaptureResult) {
		mod := demoModule([]modules.CaptureFile{{Source: app, Dest: "app", Optional: optional}, {Source: filepath.Join(app, "login.json"), Dest: "login"}}, nil, []string{secret})
		staging := t.TempDir()
		legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, staging, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var saved []string
		_ = filepath.Walk(staging, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				saved = append(saved, info.Name())
			}
			return nil
		})
		return strings.Join(saved, " "), legacy.modules[0]
	}
	for name, limit := range map[string]func(){
		"names": func() { maxNamesBehindLinks, maxTimeBehindLinks = 4, wait },
		"time":  func() { maxNamesBehindLinks, maxTimeBehindLinks = names, -1 },
	} {
		limit()
		saved, got := capture("**/login.json", true)
		if saved != "" || got.SecretsExcluded != 1 || got.Reason != CaptureReasonUnsafeLocation || len(got.Warnings) != 1 ||
			!strings.Contains(got.Warnings[0], `does not hold app of Demo, because a link of these settings, "disk", leads to more files`) {
			t.Errorf("%s: the save has %q, %+v", name, saved, got)
		}
		if saved, got = capture("**/login.json", false); saved != "" || got.Status != LegacyCaptureStatusFailed || got.Reason != CaptureReasonUnsafeLocation {
			t.Errorf("%s: settings that the module needs: %q, %+v", name, saved, got)
		}
		// Without a pattern for any depth nothing asks what lies behind the link.
		if saved, _ = capture(filepath.Join(app, "login.json"), true); saved != "settings.json theme.json" {
			t.Errorf("%s: a whole path: %q", name, saved)
		}
	}
	maxNamesBehindLinks, maxTimeBehindLinks = 5, wait
	if saved, _ := capture("**/login.json", true); saved != "settings.json theme.json" {
		t.Errorf("under the limit the save has %q", saved)
	}
	maxNamesBehindLinks = 4
	plan := testConfigSetCapturePlan(app, &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "${instance.root}/theme.json", Dest: "theme.json"}}})
	plan.Module.Secrets = &modules.SecretsDef{Files: []string{"${instance.root}/**/login.json"}}
	if _, err := preflightConfigCopies(plan, nil); err == nil || !strings.Contains(err.Error(), "more files than a save looks through") {
		t.Errorf("a set of settings: %v", err)
	}
}

// Settings that lie on a network share are searched there. A link to another share is not.
func TestCaptureSearchesTheShareOfTheSettings(t *testing.T) {
	names, share := maxNamesBehindLinks, shareOf
	t.Cleanup(func() { maxNamesBehindLinks, shareOf = names, share })
	base := t.TempDir()
	server := t.TempDir()
	if place, err := filepath.EvalSymlinks(server); err != nil {
		t.Fatal(err)
	} else {
		server = place
	}
	shareOf = func(place string) string {
		rest, there := strings.CutPrefix(place, server+string(filepath.Separator))
		if !there {
			return ""
		}
		name, _, _ := strings.Cut(rest, string(filepath.Separator))
		return name
	}
	writeSettings(t, server, "one/app/settings.json", "one/app/plain/mine.json", "one/app/plain/theme.json", "two/other.json")
	linkSettings(t, filepath.Join(server, "one"), filepath.Join(base, "conf"))
	linkSettings(t, filepath.Join("plain", "mine.json"), filepath.Join(server, "one", "app", "login.json"))
	linkSettings(t, filepath.Join(server, "two"), filepath.Join(server, "one", "app", "far"))
	app := filepath.Join(base, "conf", "app")
	for _, secret := range []string{"**/login.json", filepath.Join(app, "**", "login.json"), filepath.Join(app, "log*.json")} {
		saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil, []string{secret}))
		wantSettings(t, saved, "app/settings.json", "app/plain/theme.json")
	}

	place := filepath.Join(server, "one", "app")
	captured := []capturedPlace{{source: app, place: place, folder: true}}
	w := findWithheldFiles([]string{"**/login.json"}, captured)
	if behind := 4 + 2; w.unsearched != nil || w.behind != behind {
		t.Errorf("%d names read on shares, want %d: %v", w.behind, behind, w.unsearched)
	}
	maxNamesBehindLinks = 5
	if w = findWithheldFiles([]string{"**/login.json"}, captured); w.unsearched == nil {
		t.Error("the search on a share has no limit")
	}
	maxNamesBehindLinks = names
	local := filepath.Join(base, "local")
	writeSettings(t, base, "local/settings.json")
	linkSettings(t, place, filepath.Join(local, "far"))
	if w = findWithheldFiles([]string{"**/login.json"}, []capturedPlace{{source: local, place: local, folder: true}}); w.behind != 0 {
		t.Errorf("%d names read on a share that holds none of the settings", w.behind)
	}
}

// The scenes of a person, in the folder beside the settings, cost a save of Maya nothing.
func TestMayaIsNotSearchedInItsProjects(t *testing.T) {
	names := maxNamesBehindLinks
	t.Cleanup(func() { maxNamesBehindLinks = names })
	maxNamesBehindLinks = 0
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	writeSettings(t, base, "Documents/maya/2026/prefs/userPrefs.mel", "Documents/maya/2026/ja_JP/prefs/userPrefs.mel", "disk/one.scene", "disk/two/three.scene")
	maya := filepath.Join(base, "Documents", "maya")
	linkSettings(t, filepath.Join(base, "disk"), filepath.Join(maya, "projects"))
	var patterns []string
	for _, pattern := range catalog["apps.maya"].Secrets.Files {
		patterns = append(patterns, strings.ReplaceAll(strings.Replace(pattern, "%USERPROFILE%", base, 1), `\`, string(filepath.Separator)))
	}
	place, err := safepath.PlaceOf(filepath.Join(maya, "2026", "prefs"))
	if err != nil {
		t.Fatal(err)
	}
	w := findWithheldFiles(patterns, []capturedPlace{{source: filepath.Join(maya, "2026", "prefs"), place: place, folder: true}})
	if w.unsearched != nil || w.behind != 0 {
		t.Errorf("%d names read behind the link: %v", w.behind, w.unsearched)
	}
	for _, name := range []string{"prefs", "ja_JP/prefs"} {
		id, err := safepath.IdentityOf(filepath.Join(maya, "2026", filepath.FromSlash(name), "userPrefs.mel"))
		if err != nil {
			t.Fatal(err)
		}
		if held, err := w.hold(filepath.Join(base, "another name"), id, 2); err != nil || !held {
			t.Errorf("the options in %s are not known as withheld: %v", name, err)
		}
	}
}

// A misspelt variable must not turn a secret into the name of another place.
func TestAnUnknownVariableStopsTheSettings(t *testing.T) {
	t.Setenv("HOME", "") // Windows reads the names of variables without regard to case
	t.Setenv("DEMO_SETTINGS", t.TempDir())
	for pattern, unknown := range map[string]string{
		"${xdg.nothing}/login.json": "${xdg.nothing}", "${Home}/a": "${Home}", "/a/${home}/b": "${home}", "${DEMO_SETINGS}/a": "${DEMO_SETINGS}",
		"${home}/a": "", "${windows.appdata}/a": "", "${xdg.config}/a": "", "${DEMO_SETTINGS}/a": "", "**/a": "",
	} {
		_, err := expandSecretPatterns([]string{pattern}, modules.ConfigInstance{})
		if (err != nil) != (unknown != "") || err != nil && !strings.Contains(err.Error(), "unknown variable "+unknown) {
			t.Errorf("%s: %v", pattern, err)
		}
	}
	base := t.TempDir()
	writeSettings(t, base, "app/settings.json", "app/login.json")
	mod := demoModule([]modules.CaptureFile{{Source: filepath.Join(base, "app"), Dest: "app"}}, nil, []string{"${xdg.nothing}/login.json"})
	staging := t.TempDir()
	legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, staging, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := legacy.modules[0]; got.Status != LegacyCaptureStatusFailed || got.Reason != CaptureReasonFailed || !strings.Contains(strings.Join(legacy.warnings, " "), "${xdg.nothing}") {
		t.Errorf("%+v, %q", got, legacy.warnings)
	}
	if held, _ := filepath.Glob(filepath.Join(staging, "configs", "*", "*", "*")); len(held) != 0 {
		t.Errorf("the save has %q", held)
	}
	plan := testConfigSetCapturePlan(filepath.Join(base, "app"), &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "${instance.root}/settings.json", Dest: "settings.json"}}})
	plan.Module.Secrets = &modules.SecretsDef{Files: []string{"${xdg.nothing}/login.json"}}
	if _, err := preflightConfigCopies(plan, nil); err == nil || !strings.Contains(err.Error(), "module "+plan.Module.ID+": the secret ${xdg.nothing}/login.json has the unknown variable") {
		t.Errorf("the error of a config set = %v", err)
	}
}

// The variables of the engine have their values in the secrets, and a value is literal text.
func TestSecretVariables(t *testing.T) {
	base := filepath.Join(t.TempDir(), "h[1]* $x") // no name of a person's folder has all of these
	if os.PathSeparator == '\\' {
		base = filepath.Join(filepath.Dir(base), "h[1] $x")
	}
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "conf"))
	t.Setenv("DEMO_SETTINGS", filepath.Join(base, "demo"))
	home := filepath.ToSlash(base)
	instance := modules.ConfigInstance{Root: filepath.Join(base, "inst"), ID: "one"}
	for _, test := range []struct{ pattern, inside, outside string }{
		{"${home}/a.json", home + "/a.json", "/a.json"},
		{"${home}/**/a.json", home + "/x/y/a.json", home + "/x/y/b.json"},
		{"~/a*/b", home + "/a1/b/c", home + "/c1/b"},
		{"~/a", home + "/a/b", strings.Replace(home, "h[1]", "h1", 1) + "/a/b"},
		{"${instance.root}/k*", home + "/inst/key", home + "/inst/a"},
		{"${instance.root}/${instance.id}/**/k", home + "/inst/one/x/k", home + "/other/one/k"},
	} {
		patterns, err := expandSecretPatterns([]string{test.pattern}, instance)
		if err != nil {
			t.Fatal(err)
		}
		if secrets := readSecretPatterns(patterns); !secrets.match(test.inside) || secrets.match(test.outside) {
			t.Errorf("%s gives %q", test.pattern, patterns)
		}
	}
	if os.PathSeparator == '/' {
		patterns, err := expandSecretPatterns([]string{"${xdg.config}/a.json", "$DEMO_SETTINGS/b", "${windows.appdata}/c"}, instance)
		if secrets := readSecretPatterns(patterns); err != nil || len(secrets) != 2 || !secrets.match(home+"/conf/a.json") || !secrets.match(home+"/demo/b") {
			t.Errorf("patterns %q, %v", patterns, err)
		}
		t.Setenv("DEMO_SETTINGS", filepath.Join(base, "demo")+"/") // a person can write it so
		for _, test := range []struct{ pattern, inside string }{
			{"$DEMO_SETTINGS/b", "/demo/b"},
			{"$DEMO_SETTINGS/private/**", "/demo/private/one"},
			{"${DEMO_SETTINGS}/deep/**/token.json", "/demo/deep/x/token.json"},
			{"$DEMO_SETTINGS/key*", "/demo/key1"},
		} {
			patterns, err := expandSecretPatterns([]string{test.pattern}, instance)
			if err != nil {
				t.Fatal(err)
			}
			secrets := readSecretPatterns(patterns)
			if !secrets.match(home+test.inside) || secrets.match(home+"/demo/theme.json") {
				t.Errorf("%s gives %q", test.pattern, patterns)
			}
			if len(secrets.reader()) > 0 && !secrets.reader().start(home+test.inside).withheld {
				t.Errorf("%s does not withhold %s in a search", test.pattern, test.inside)
			}
		}
	}
	if !readSecretPatterns([]string{`\\server\share\\app\**`}).match(`\\server\share\app\key`) {
		t.Error("a pattern on a network share lost its place")
	}
	if _, err := expandSecretPatterns([]string{"${instance.root}/a"}, modules.ConfigInstance{}); err == nil {
		t.Error("a variable without a value must stop the settings")
	}

	writeSettings(t, base, "app/settings.json", "app/login.json", "app/deep/key.pem", "app/deep/theme.json")
	saved, excluded := savedSettings(t, demoModule([]modules.CaptureFile{{Source: "~/app", Dest: "app"}}, nil, []string{"~/app/login.json", "${home}/app/**/key*"}))
	wantSettings(t, saved, "app/settings.json", "app/deep/theme.json")
	if excluded != 2 {
		t.Errorf("%d withheld, want 2", excluded)
	}
}

// A withheld name can lead to another folder that the module captures. The folder stays out, and
// the save says so.
func TestCaptureNamesAFolderBehindAWithheldLink(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, "app/settings.json", "themes/one.json")
	linkSettings(t, filepath.Join("..", "themes"), filepath.Join(base, "app", "keys"))
	mod := demoModule([]modules.CaptureFile{{Source: filepath.Join(base, "app"), Dest: "app"}, {Source: filepath.Join(base, "themes"), Dest: "themes"}},
		nil, []string{filepath.Join(base, "app", "keys")})
	legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, t.TempDir(), false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := legacy.modules[0]
	if len(got.Warnings) != 1 || got.Warnings[0] != "The save does not hold themes of Demo, because "+whyPrivateLink || got.Reason != CaptureReasonWithheld || got.Status != LegacyCaptureStatusCaptured {
		t.Errorf("%+v", got)
	}
	// A folder that the module withholds by its own name needs no word.
	mod.Secrets.Files = []string{filepath.Join(base, "themes")}
	if legacy, err = collectLegacyCaptureLanes([]*modules.Module{mod}, t.TempDir(), false, nil, nil); err != nil || len(legacy.modules[0].Warnings) != 0 {
		t.Errorf("%+v, %v", legacy, err)
	}
}

// Only the place of the temporary folder itself is replaced, not the same letters elsewhere.
func TestWarningsReplaceOnlyTheTemporaryFolder(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("a temporary folder of Windows has no short name like /tmp")
	}
	t.Setenv("TMPDIR", "/t")
	for text, want := range map[string]string{
		"open /t/x: no":            "open (temporary folder)/x: no",
		`source "/t" is gone`:      `source "(temporary folder)" is gone`,
		"open /apps/t/x and /t.":   "open /apps/t/x and (temporary folder).",
		"open ~/.config/app/t/x":   "open ~/.config/app/t/x",
		"open /tools/x, /t-1, /t2": "open /tools/x, /t-1, /t2",
	} {
		if got := withoutAccount(text); got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}

// Windows takes a path in each letter case, and gives a long name a short one as well.
func TestAHomeFolderOfWindowsGoesInEachSpelling(t *testing.T) {
	for text, want := range map[string]string{
		`open c:\users\MIRA LEE\x: no`:                   `open ~\x: no`,
		`open C:\Users\MIRALE~1\AppData: no`:             `open ~\AppData: no`,
		`source "C:\\Users\\mira lee\\a" is gone`:        `source "~\\a" is gone`,
		`open C:/Users/Mira Lee/a and c:\users\miRa lee`: `open ~/a and ~`,
		`open C:\Users\Public\x`:                         `open C:\Users\Public\x`,
		`open D:\Games\MIRALE~1\x`:                       `open D:\Games\MIRALE~1\x`,
		`open C:\Users\Mira Leeds\x`:                     `open C:\Users\Mira Leeds\x`,
	} {
		if got := withoutHomeOfWindows(text, `C:\Users\Mira Lee`); got != want {
			t.Errorf("%s becomes %s, want %s", text, got, want)
		}
	}
}

// The cause of a diagnostic can hold a quoted path, and the warning quotes the cause again.
func TestAWarningOfADiagnosticLeavesTheAccountOut(t *testing.T) {
	// A backslash is written anew by each quoting, as in each path of Windows.
	home := filepath.Join(t.TempDir(), `users\mira`)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	linked := filepath.Join(home, "AppData")
	diagnostic := CaptureBundleDiagnostic{CaptureID: "demo", Detail: fmt.Sprintf("%v: %q", errBundleLink, linked)}
	got := withoutAccount(captureBundleDiagnosticWarning(diagnostic))
	if strings.Contains(got, "mira") || !strings.Contains(got, "AppData") {
		t.Errorf("warning = %s, want one that names AppData and not the home folder", got)
	}
}

// A set of settings withholds by the same patterns as the settings of a module.
func TestConfigSetExpandsSecretVariables(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	inst := filepath.Join(root, "inst")
	writeSettings(t, inst, "keep/prefs.json", "keep/real.json", "keep/second.json", "keep/third.json")
	linkSettings(t, filepath.Join("keep", "real.json"), filepath.Join(inst, "login.json"))
	linkSettings(t, filepath.Join("inst", "keep", "second.json"), filepath.Join(root, "token.json"))
	plan := testConfigSetCapturePlan(inst, &modules.CaptureDef{Files: []modules.CaptureFile{{Source: `${instance.root}/keep`, Dest: "keep"}}})
	plan.Module.Secrets = &modules.SecretsDef{Files: []string{"${instance.root}/login.json", "${home}/token.json", "${instance.root}/**/third.*"}}
	preflight, err := preflightConfigCopies(plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(preflight.items) != 1 || preflight.items[0].dest != "keep/prefs.json" || preflight.secretsExcluded != 3 {
		t.Errorf("items = %+v, withheld %d", preflight.items, preflight.secretsExcluded)
	}
	plan.Instance.Version = modules.VersionEvidence{}
	plan.Module.Secrets.Files = []string{"${instance.version}/login.json"}
	if _, err := preflightConfigCopies(plan, nil); ConfigCaptureDiagnosticCode(err) != ConfigCaptureInvalidPlan {
		t.Errorf("a variable without a value: %v", err)
	}
}
