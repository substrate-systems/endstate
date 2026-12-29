// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	pairsID   = "apps.pairs"
	pairsLook = "Look at both folders of each pair before you use Pair Tool."
	pairsFile = "modules/apps/pairs/module.jsonc"
	pairsRule = `{
  "id":"apps.pairs","displayName":"Pair Tool","sensitivity":"low",
  "matches":{"winget":["Example.Pairs"]},
  "secrets":{"files":["~/.pairs/pairs.json"],"withoutLogin":[
    {"file":"~/.pairs/pairs.json","format":"json","what":"the folder pairs","names":["left","right"],"empty":[{"name":"password","words":"the password"}],"setup":"` + pairsLook + `"}]},
  "capture":{"files":[{"source":"~/.pairs/pairs.json","dest":"apps/pairs/pairs.json"},{"source":"~/.pairs/other.json","dest":"apps/pairs/other.json"}]},
  "restore":[
    {"type":"copy","source":"./payload/apps/pairs/pairs.json","target":"~/.pairs/pairs.json","backup":true,"optional":true},
    {"type":"copy","source":"./payload/apps/pairs/other.json","target":"~/.pairs/other.json","backup":true,"optional":true}]
}`
	savedPairs = "{\n  \"left\": \"C:/Photos\",\n  \"right\": \"E:/Photos\"\n}\n"
	loginPairs = `{"password": "kite9lamp", "right": "E:/Photos", "left": "C:/Photos"}`
)

// pairsSave makes a save of files on a computer with Windows.
func pairsSave(t *testing.T, files map[string]string) (archive string) {
	t.Helper()
	root := t.TempDir()
	writeRepoFile(t, root, pairsFile, pairsRule)
	return saveOfModule(t, root, pairsID, func(home string) { putHome(t, home, files) })
}

// saveOfModule makes a save of a module of root on a computer with Windows whose home put fills.
func saveOfModule(t *testing.T, root, id string, put func(home string)) (archive string) {
	t.Helper()
	resolve := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = resolve })
	resolveRepoRootFn = func() string { return root }
	catalog, err := modules.GetCatalog(root)
	if err != nil || catalog[id] == nil {
		t.Fatalf("module: %v", err)
	}
	newComputer(t, "windows")
	put(os.Getenv("HOME"))
	folder := t.TempDir()
	input := filepath.Join(folder, "source.json")
	putFile(t, input, `{"version":1,"name":"pairs","captureOS":"windows","apps":[]}`)
	archive = filepath.Join(folder, "pairs.endstate")
	if _, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: input, OutputPath: archive, OS: "windows", Modules: []*modules.Module{catalog[id]},
	}); err != nil {
		t.Fatal(err)
	}
	return archive
}

func lookWarnings(warnings []CommandWarning) (found []CommandWarning) {
	for _, warning := range warnings {
		if warning.Code == WarningSettingsNeedALook {
			found = append(found, warning)
		}
	}
	return found
}

// What a person has to look at in the app before they use restored settings stands in the answer of
// each command that brings the file, before the run and after it, and once.
func TestASetupSaysWhatToLookAtFirst(t *testing.T) {
	archive := pairsSave(t, map[string]string{".pairs/pairs.json": savedPairs, ".pairs/other.json": "{}\n"})
	want := []CommandWarning{{Code: WarningSettingsNeedALook, ModuleID: pairsID, Message: pairsLook}}
	apply := func(flags ApplyFlags) func(*testing.T) ([]CommandWarning, *envelope.Error) {
		return func(t *testing.T) ([]CommandWarning, *envelope.Error) {
			result, err := RunApply(flags)
			if err != nil {
				return nil, err
			}
			run := result.(*ApplyResult)
			if want := map[bool]string{false: "complete", true: "preview"}[flags.DryRun]; run.Outcome != want {
				t.Errorf("outcome %s", run.Outcome)
			}
			return run.Warnings, nil
		}
	}
	plan := func(flags PlanFlags) func(*testing.T) ([]CommandWarning, *envelope.Error) {
		return func(*testing.T) ([]CommandWarning, *envelope.Error) {
			result, err := RunPlan(flags)
			if err != nil {
				return nil, err
			}
			return result.(*PlanResult).Warnings, nil
		}
	}
	put := func(name, text string) func(*testing.T) {
		return func(t *testing.T) { putFile(t, filepath.Join(os.Getenv("HOME"), ".pairs", name), text) }
	}
	for name, one := range map[string]struct {
		before func(*testing.T)
		run    func(*testing.T) ([]CommandWarning, *envelope.Error)
		says   bool
		leaves string // the pairs that are there after it, when the case is about them
	}{
		"plan":                     {run: plan(PlanFlags{Manifest: archive}), says: true},
		"plan for another system":  {run: plan(PlanFlags{Manifest: archive, Target: "windows"}), says: true},
		"plan of another app":      {run: plan(PlanFlags{Manifest: archive, RestoreFilter: "apps.other"})},
		"preview":                  {run: apply(ApplyFlags{Manifest: archive, DryRun: true, EnableRestore: true}), says: true},
		"apply":                    {run: apply(ApplyFlags{Manifest: archive, EnableRestore: true}), says: true},
		"apply without settings":   {run: apply(ApplyFlags{Manifest: archive})},
		"apply of another app":     {run: apply(ApplyFlags{Manifest: archive, EnableRestore: true, RestoreFilter: "apps.other"})},
		"apply over other pairs":   {before: put("pairs.json", "{}\n"), run: apply(ApplyFlags{Manifest: archive, EnableRestore: true}), says: true},
		"apply over the same file": {before: put("pairs.json", savedPairs), run: apply(ApplyFlags{Manifest: archive, EnableRestore: true})},
		"apply over the same pairs with a login": {
			before: put("pairs.json", loginPairs), run: apply(ApplyFlags{Manifest: archive, EnableRestore: true}), leaves: loginPairs,
		},
		"preview over the same pairs with a login": {
			before: put("pairs.json", loginPairs), run: apply(ApplyFlags{Manifest: archive, DryRun: true, EnableRestore: true}), leaves: loginPairs,
		},
		"apply over other pairs with a login": {
			before: put("pairs.json", strings.Replace(loginPairs, "E:", "F:", 1)), run: apply(ApplyFlags{Manifest: archive, EnableRestore: true}),
			says: true, leaves: savedPairs,
		},
		"restore": {says: true, run: func(*testing.T) ([]CommandWarning, *envelope.Error) {
			result, err := RunRestore(RestoreFlags{Manifest: archive, EnableRestore: true})
			if err != nil {
				return nil, err
			}
			return result.(*RestoreData).Warnings, nil
		}},
		"restore preview": {says: true, run: func(*testing.T) ([]CommandWarning, *envelope.Error) {
			result, err := RunRestore(RestoreFlags{Manifest: archive, EnableRestore: true, DryRun: true})
			if err != nil {
				return nil, err
			}
			return result.(*RestoreData).Warnings, nil
		}},
		"rebuild": {says: true, run: func(*testing.T) ([]CommandWarning, *envelope.Error) {
			result, err := RunRebuild(RebuildFlags{From: archive, Confirm: true})
			if err != nil {
				return nil, err
			}
			return result.(*RebuildResult).Apply.(*ApplyResult).Warnings, nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			newComputer(t, "windows")
			if one.before != nil {
				one.before(t)
			}
			warnings, err := one.run(t)
			if err != nil {
				t.Fatal(err)
			}
			found := lookWarnings(warnings)
			if one.says && !slices.EqualFunc(found, want, sameWarning) || !one.says && len(found) != 0 {
				t.Errorf("%+v", found)
			}
			if text, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".pairs", "pairs.json")); one.leaves != "" && string(text) != one.leaves {
				t.Errorf("the pairs are now %s", text)
			}
		})
	}
}

// A save that has only the other file of the module says nothing about the pairs.
func TestASetupWithoutTheFileSaysNothingAboutIt(t *testing.T) {
	archive := pairsSave(t, map[string]string{".pairs/other.json": "{}\n"})
	newComputer(t, "windows")
	planned, err := RunPlan(PlanFlags{Manifest: archive})
	if err != nil {
		t.Fatal(err)
	}
	applied, err := RunApply(ApplyFlags{Manifest: archive, EnableRestore: true})
	if err != nil {
		t.Fatal(err)
	}
	if text, readErr := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".pairs", "other.json")); readErr != nil || string(text) != "{}\n" {
		t.Errorf("the other file: %q, %v", text, readErr)
	}
	if found := append(lookWarnings(planned.(*PlanResult).Warnings), lookWarnings(applied.(*ApplyResult).Warnings)...); len(found) != 0 {
		t.Errorf("%+v", found)
	}
}

// The shipped folder pairs can delete files on either side, so their sentence is about both. It comes with
// the pairs and stays away with them: on Linux the program has them in another place.
func TestTheFolderPairsOfFreeFileSyncNeedALook(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const file = "modules/apps/freefilesync/module.jsonc"
	shipped, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	// Only Windows reads %APPDATA%, so the capture has another name for it. The places of a restore stay.
	readable := strings.NewReplacer(`"target": "%APPDATA%`, `"target": "%APPDATA%`, `%APPDATA%\\FreeFileSync\\`, "${APPDATA}/FreeFileSync/")
	test := t.TempDir()
	writeRepoFile(t, test, file, readable.Replace(string(shipped)))
	archive := saveOfModule(t, test, "apps.freefilesync", func(home string) {
		t.Setenv("APPDATA", filepath.Join(home, "roaming"))
		putFile(t, filepath.Join(home, "roaming", "FreeFileSync", "LastRun.ffs_gui"), `<?xml version="1.0" encoding="utf-8"?>
<FreeFileSync XmlType="GUI" XmlFormat="23"><FolderPairs><Pair><Left>C:\Photos</Left><Right>E:\Photos</Right></Pair></FolderPairs></FreeFileSync>
`)
	})
	resolveRepoRootFn = func() string { return root }
	for _, flags := range []PlanFlags{{Manifest: archive}, {Manifest: archive, Target: "windows"}, {Manifest: archive, Target: "linux"}} {
		for _, host := range []string{"windows", "linux"} {
			newComputer(t, host)
			t.Setenv("APPDATA", filepath.Join(os.Getenv("HOME"), "roaming"))
			result, planErr := RunPlan(flags)
			if planErr != nil {
				t.Fatal(planErr)
			}
			found := lookWarnings(result.(*PlanResult).Warnings)
			switch comes := cmp.Or(flags.Target, host) == "windows"; {
			case !comes && len(found) != 0:
				t.Errorf("a plan for %q on %s: %+v", flags.Target, host, found)
			case comes && (len(found) != 1 || !strings.Contains(found[0].Message, "both folders of each pair") || !strings.Contains(found[0].Message, "drive letter")):
				t.Errorf("a plan for %q on %s: %+v", flags.Target, host, found)
			}
		}
	}
}

// What FreeFileSync has on this computer and a save never holds is not lost when the rest is the same. When
// the saved files replace other ones, the sentences name what goes.
func TestTheLoginsThatFreeFileSyncHasStay(t *testing.T) {
	shipped, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", "freefilesync", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	// Only Windows reads %APPDATA%.
	root := t.TempDir()
	writeRepoFile(t, root, "modules/apps/freefilesync/module.jsonc", strings.ReplaceAll(string(shipped), `%APPDATA%\\FreeFileSync\\`, "${APPDATA}/FreeFileSync/"))
	const start = "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<FreeFileSync XmlType=\"GUI\" XmlFormat=\"23\">"
	session, options := "LastRun.ffs_gui", "GlobalSettings.xml"
	files := map[string]string{
		session: start + `<Notes>mine</Notes><FolderPairs><Pair><Left>sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w</Left><Right>E:\Photos</Right></Pair></FolderPairs></FreeFileSync>`,
		options: start + `<Language Name="English"/><CommandHistory><Item>upload --password kite9lamp</Item></CommandHistory></FreeFileSync>`,
	}
	put := func(home string, change func(string) string) {
		t.Setenv("APPDATA", filepath.Join(home, "roaming"))
		for name, text := range files {
			putFile(t, filepath.Join(home, "roaming", "FreeFileSync", name), change(text))
		}
	}
	same := func(text string) string { return text }
	other := strings.NewReplacer("E:", "F:", "English", "Eesti").Replace
	archive := saveOfModule(t, root, "apps.freefilesync", func(home string) { put(home, same) })
	for name, test := range map[string]struct {
		change func(string) string
		says   []string // words of the sentences, in the order of the entries
	}{
		"the same settings": {same, nil},
		"other settings":    {other, []string{"the commands that you typed", "both folders of each pair"}},
	} {
		t.Run(name, func(t *testing.T) {
			newComputer(t, "windows")
			home := os.Getenv("HOME")
			put(home, test.change)
			result, runErr := RunRestore(RestoreFlags{Manifest: archive, EnableRestore: true})
			if runErr != nil {
				t.Fatal(runErr)
			}
			found := lookWarnings(result.(*RestoreData).Warnings)
			if len(found) != len(test.says) {
				t.Fatalf("%+v", found)
			}
			for i, words := range test.says {
				if !strings.Contains(found[i].Message, words) || !strings.Contains(found[i].Message, "passwords of servers") {
					t.Errorf("%s", found[i].Message)
				}
			}
			for file, text := range files {
				now, _ := os.ReadFile(filepath.Join(home, "roaming", "FreeFileSync", file))
				if stays := string(now) == test.change(text); stays != (test.says == nil) {
					t.Errorf("%s is now\n%s", file, now)
				}
			}
		})
	}
}
