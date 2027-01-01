// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// setupLists has each list and map of a setup, with the rows of the largest one that the test reads and a
// field in it that takes a text.
var setupLists = map[string]struct {
	rows   int
	field  string
	before string // what the text starts with
	// refused says that every setup with such a list in a save is refused, or one with more than a few rows.
	refused bool
	change  func(setup *manifest.Manifest)
}{
	"apps":                     {rows: 20_000, field: "apps[].displayName"},
	"apps[].refs":              {rows: 20_000, field: "apps[].refs{key}"},
	"apps[].equivalents":       {rows: 20_000, field: "apps[].equivalents{key}", refused: true},
	"apps[].equivalents{}":     {rows: 20_000, field: "apps[].equivalents{}[]"},
	"includes":                 {rows: 20_000, field: "includes[]", refused: true},
	"restore":                  {rows: 5_000, field: "restore[].id"}, // of each type
	"restore[].exclude":        {rows: 20_000, field: "restore[].exclude[]"},
	"verify":                   {rows: 20_000, field: "verify[].path"},
	"configModules":            {rows: 5_000, field: "configModules[]", before: "apps."},
	"exclude":                  {rows: 20_000, field: "exclude[]"},
	"excludeConfigs":           {rows: 20_000, field: "excludeConfigs[]"},
	"configCaptures":           {rows: 1_250, field: "configCaptures[].captureId"},
	"legacyConfigLanes":        {rows: 1_250, field: "legacyConfigLanes[].moduleId", before: "apps.lane-"},
	"sourceInventory":          {rows: 20_000, field: "sourceInventory{key}", refused: true},
	"sourceInventory{}":        {rows: 20_000, field: "sourceInventory{}[]"},
	"sourceInventorySections":  {rows: 20_000, field: "sourceInventorySections{key}", refused: true},
	"settings":                 {rows: 20_000, field: "settings[].id"},
	"leftOut":                  {rows: 20_000, field: "leftOut[].ref"},
	"unreadSources":            {rows: 20_000, field: "unreadSources[]"},
	"leftOut[].also":           {rows: 20_000, field: "leftOut[].also[].ref"},
	"waitingApps":              {rows: 20_000, field: "waitingApps[].mayBe.ref"},
	"waitingApps[].mayBe.also": {rows: 20_000, field: "waitingApps[].mayBe.also[].ref"},
	"readSources":              {rows: 20_000, field: "readSources[]"},
	"unreadSettings":           {rows: 20_000, field: "unreadSettings[]"},
	"missingSettings.all":      {rows: 20_000, field: "missingSettings.all[]"},
	"missingSettings.some":     {rows: 20_000, field: "missingSettings.some[]"},
	"unreadApps":               {rows: 20_000, field: "unreadApps[].ref"},
	"unreadApps[].also":        {rows: 20_000, field: "unreadApps[].also[].ref"},

	"sourceInventorySections{}":                   {rows: 20_000, field: "sourceInventorySections{}{key}"},
	"configCaptures[].payloadManifest":            {rows: 5_000, field: "configCaptures[].payloadManifest[].relativePath"},
	"homeManager.settings.shell.aliases":          {rows: 20_000, field: "homeManager.settings.shell.aliases{key}"},
	"homeManager.settings.shell.sessionVariables": {rows: 20_000, field: "homeManager.settings.shell.sessionVariables{key}"},
	"homeManager.settings.bat.config":             {rows: 20_000, field: "homeManager.settings.bat.config{key}"},
	"homeManager.settings.eza.extraOptions":       {rows: 20_000, field: "homeManager.settings.eza.extraOptions[]"},
	"homeManager.settings.gh.settings":            {rows: 20_000, field: "homeManager.settings.gh.settings{key}"},
	"homeManager.settings.lazygit.settings":       {rows: 20_000, field: "homeManager.settings.lazygit.settings{key}"},
	"homeManager.settings.ripgrep.arguments":      {rows: 20_000, field: "homeManager.settings.ripgrep.arguments[]"},
	"homeManager.settings.fd.extraOptions":        {rows: 20_000, field: "homeManager.settings.fd.extraOptions[]"},
	"homeManager.settings.helix.settings":         {rows: 20_000, field: "homeManager.settings.helix.settings{key}"},
	"homeManager.settings.kitty.settings":         {rows: 20_000, field: "homeManager.settings.kitty.settings{key}"},
	"homeManager.settings.alacritty.settings":     {rows: 20_000, field: "homeManager.settings.alacritty.settings{key}"},
	"homeManager.settings.jujutsu.settings":       {rows: 20_000, field: "homeManager.settings.jujutsu.settings{key}"},
	"homeManager.settings.atuin.settings":         {rows: 20_000, field: "homeManager.settings.atuin.settings{key}"},
	"homeManager.settings.yazi.settings":          {rows: 20_000, field: "homeManager.settings.yazi.settings{key}"},
	"homeManager.settings.programs":               {rows: 20_000, field: "homeManager.settings.programs{key}"},
	"homeManager.settings.files": {rows: 3_000, field: "homeManager.settings.files{key}", change: func(setup *manifest.Manifest) {
		for name := range setup.HomeManager.Settings.Files {
			setup.HomeManager.Settings.Files[name] = "./a"
		}
	}},
	// Lists with rows of one kind, or that say the same of one app.
	"restore, copies": {rows: 5_000, field: "restore[].id", change: func(setup *manifest.Manifest) {
		for i := range setup.Restore {
			if setup.Restore[i].LegacyCaptureID == "" {
				setup.Restore[i] = manifest.RestoreEntry{Type: "copy", Source: "./a", Target: fmt.Sprint("~/demo/", i)}
			}
		}
	}},
	"leftOut, one app": {rows: 20_000, field: "leftOut[].name", change: func(setup *manifest.Manifest) {
		for i := range setup.LeftOut {
			setup.LeftOut[i].Source, setup.LeftOut[i].Ref = "flatpak", "org.example.Notes"
		}
	}},
	"leftOut[].also, one app": {rows: 20_000, field: "leftOut[].also[].name", change: func(setup *manifest.Manifest) {
		names := append(setup.LeftOut, setup.LeftOut[0].Also...)
		for i := range names {
			names[i].Source, names[i].Ref = "flatpak", "org.example.Notes"
		}
		setup.LeftOut[0], setup.LeftOut[0].Also = names[0], names[1:]
	}},
	"homeManager.secrets": {rows: 3_000, field: "homeManager.secrets[].name"},
	"additions": {rows: 20_000, field: "additions[].name", before: "example.", change: func(setup *manifest.Manifest) {
		for i := range setup.Additions { // else a command stops at the kind
			setup.Additions[i].Kind, setup.Additions[i].Source = additions.VSCode, additions.FromShop
		}
	}},
}

// setupPairs has lists of a save that a command compares with each other. A change gets the largest setup.
var setupPairs = map[string]struct {
	rows   map[string]int
	change func(setup *manifest.Manifest)
	// only names the commands to run, for a pair with so many rows that the others would take minutes. The other
	// pairs run them with the same lists.
	only []string
}{
	"files and their checks": {map[string]int{"restore, copies": 2_500, "verify": 5_000}, func(setup *manifest.Manifest) {
		for i := range setup.Verify {
			setup.Verify[i] = manifest.VerifyEntry{Type: "file-exists", Path: fmt.Sprintf("~/demo/%d/%d", i/2, i)}
		}
	}, nil},
	"files of modules and their checks": {map[string]int{"restore, copies": 2_500, "verify": 5_000, "configModules": 1_250}, func(setup *manifest.Manifest) {
		for i := range setup.Restore {
			setup.Restore[i].FromModule = setup.ConfigModules[i%len(setup.ConfigModules)]
		}
		for i := range setup.Verify {
			setup.Verify[i] = manifest.VerifyEntry{Type: "file-exists", Path: fmt.Sprint("~/demo/", i/2), FromModule: setup.ConfigModules[i%len(setup.ConfigModules)]}
			if i%2 == 1 {
				setup.Verify[i].FromModule = ""
			}
		}
	}, nil},
	"registry values and their checks": {map[string]int{"restore, copies": 2_500, "verify": 5_000}, func(setup *manifest.Manifest) {
		key := func(i int) string { return fmt.Sprintf(`HKCU\Software\Demo\%d`, i) }
		for i := range setup.Restore {
			setup.Restore[i] = manifest.RestoreEntry{Type: "registry-set", Key: key(i), ValueName: "Word", ValueType: "string", Data: "x"}
		}
		for i := range setup.Verify {
			setup.Verify[i] = manifest.VerifyEntry{Type: "registry-key-exists", Path: key(i / 2)}
			if i%2 == 1 {
				setup.Verify[i] = manifest.VerifyEntry{Type: "registry-value-equals", Path: key(i / 2), ValueName: "Word", ValueType: "string", Data: "x"}
			}
		}
	}, nil},
	"registry values of a module": {map[string]int{"restore, copies": 2_500}, func(setup *manifest.Manifest) {
		for i := range setup.Restore {
			setup.Restore[i] = manifest.RestoreEntry{Type: "registry-set", Key: `HKCU\Software\Demo`, ValueName: fmt.Sprint("Word", i), ValueType: "string", Data: "x", FromModule: "apps.known"}
		}
	}, nil},
	"files of a module": {map[string]int{"restore, copies": 2_500}, func(setup *manifest.Manifest) {
		for i := range setup.Restore {
			setup.Restore[i].FromModule = "apps.known"
		}
	}, nil},
	"modules and entries that name none":     {map[string]int{"restore, copies": 2_500, "legacyConfigLanes": 1_250}, nil, nil},
	"config sets and entries that name none": {map[string]int{"restore, copies": 20_000, "configCaptures": 3_000}, nil, []string{"plan", "scan", "verify"}},
	"apps and left-out apps":                 {map[string]int{"apps": 7_250, "leftOut": 10_000}, nil, nil},
}

// setupTexts gives a setup one long text with variables, which a command expands.
var setupTexts = map[string]func(setup *manifest.Manifest, text string){
	"a path of a check": func(setup *manifest.Manifest, text string) {
		setup.Verify = []manifest.VerifyEntry{{Type: "file-exists", Path: text}}
	},
	"a target": func(setup *manifest.Manifest, text string) {
		setup.Restore = []manifest.RestoreEntry{{Type: "copy", Source: "./a", Target: "~/demo/" + text}}
	},
	"a path of an app": func(setup *manifest.Manifest, text string) {
		setup.Apps = []manifest.App{{ID: "demo", Manual: &manifest.ManualApp{VerifyPath: "~/demo/" + text}}}
	},
}

// longText is so long that a run takes seconds when it looks at the rest of the text for each variable.
const longText = 1 << 18

// listsOf gives each list and map that the fields are in.
func listsOf(fields []string) []string {
	lists := map[string]bool{}
	for _, field := range fields {
		for i, char := range field {
			if char == '[' || char == '{' {
				lists[field[:i]] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(lists))
}

const (
	mostTimes = 7.5 // times the work for four times the rows
	leastTime = 0.6 // seconds of a run whose computing is compared; less is noise on a slow machine
)

// work is what a run takes, without the time that it waits.
type work struct{ allocations, bytes, cpu float64 }

func workOf(run func()) work {
	cpu := func() float64 {
		var used syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &used)
		return float64(used.Utime.Sec+used.Stime.Sec) + float64(used.Utime.Usec+used.Stime.Usec)/1e6
	}
	var before, after runtime.MemStats
	runtime.GC() // twice, because a sync.Pool keeps its buffers through the first
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := cpu()
	run()
	used := cpu() - start
	runtime.ReadMemStats(&after)
	return work{float64(after.Mallocs - before.Mallocs), float64(after.TotalAlloc - before.TotalAlloc), used}
}

// saveWithRows writes a save with rows in lists of setupLists, and gives the path of it.
func saveWithRows(t *testing.T, rows map[string]int, change func(*manifest.Manifest)) string {
	t.Helper()
	module := `{"moduleSchemaVersion":2,"id":"apps.demo"}` + strings.Repeat(" ", 20_000)
	var fields []string
	for list := range rows {
		fields = append(fields, setupLists[list].field)
	}
	slices.Sort(fields)
	setup := setupWithRows(fields, func(string) func(string, int) int {
		return func(list string, row int) int {
			most := 1
			if row > 0 { // the first row of a list has the rows of the lists in it
				return most
			}
			for name, rows := range rows {
				if kind, _, _ := strings.Cut(name, ","); kind == list {
					most = max(most, rows)
				}
			}
			return most
		}
	}, func(field string, row int) string {
		for list := range rows {
			if setupLists[list].field == field {
				return fmt.Sprintf("%stext-%06d", setupLists[list].before, row)
			}
		}
		return ""
	})
	more := map[string]string{"provenance/modules/demo.json": module}
	for i := range setup.ConfigCaptures { // the sets of one app name one module file
		of := &setup.ConfigCaptures[i].CaptureModule
		of.SnapshotPath, of.ContentHash = "provenance/modules/demo.json", fmt.Sprintf("%x", sha256.Sum256([]byte(module)))
		payload := setup.ConfigCaptures[i].PayloadManifest
		for j := range payload {
			if payload[j].SHA256 == "" {
				payload[j].Size, payload[j].SHA256 = 5, fmt.Sprintf("%x", sha256.Sum256([]byte("saved")))
			}
			more[setup.ConfigCaptures[i].PayloadRoot+"/"+payload[j].RelativePath] = "saved"
		}
	}
	for list := range rows {
		if change := setupLists[list].change; change != nil {
			change(setup)
		}
	}
	if change != nil {
		change(setup)
	}
	if len(rows) > 1 { // so large that the reader counts what each entry writes, also with a quarter of the rows
		more["large"] = strings.Repeat(" ", 4<<20)
	}
	return setupFile(t, setup, more)
}

// The work of a command, in allocations, in memory and in computing, grows with
// the size of a save, and not faster, whichever list has the rows. A list that Manifest gets later needs an
// entry in setupLists.
func TestTheWorkGrowsWithTheSizeOfASetup(t *testing.T) {
	lists := listsOf(textFields(reflect.TypeFor[manifest.Manifest](), "", map[reflect.Type]int{}))
	for _, list := range lists {
		if _, there := setupLists[list]; !there {
			t.Errorf("setupLists has no entry for %s", list)
		}
	}
	discard, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer discard.Close()
	stderr := os.Stderr
	os.Stderr = discard // the events
	defer func() { os.Stderr = stderr }()
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	emptyHome(t)

	commands := scalingCommands(t)
	delete(commands, "apply") // rebuild runs the same apply
	// The modules of this repository are the same for each save, so they are read once for all runs. The clone
	// still makes a command that asks for them once for each row grow faster.
	read, readFn := map[string]map[string]*modules.Module{}, loadModuleCatalogFn
	loadModuleCatalogFn = func(root string) (map[string]*modules.Module, error) {
		if read[root] == nil {
			catalog, err := readFn(root)
			if err != nil {
				return nil, err
			}
			read[root] = catalog
		}
		return maps.Clone(read[root]), nil
	}
	defer func() { loadModuleCatalogFn = readFn }()
	measure := func(command, path string) (work, string) {
		reason := ""
		return workOf(func() {
			answer, refused := commands[command](path)
			if refused != nil {
				reason = fmt.Sprint(refused.Code, " ", refused.Message, " ", refused.Detail)
				return
			}
			_ = envelope.Write(io.Discard, envelope.NewSuccess(command, "x", "1", "1", answer))
		}), reason
	}
	// saves gives a save with next to nothing, one with a quarter and one with all. Four times the rows are
	// four times the work when each row is looked at alone, and sixteen times when each is compared with each.
	checkSaves := func(name string, refused bool, saves func(*testing.T) [3]string) {
		t.Run(name, func(t *testing.T) {
			paths := saves(t)
			line, names := "", slices.Sorted(maps.Keys(commands))
			if only := setupPairs[name].only; only != nil {
				names = only
			}
			for _, command := range names {
				// Another program can take time of a run, and never gives any. So the least of all runs with a save
				// counts, and never the ratio of one pair of runs.
				used := [3]work{}
				run := func(i int) {
					now, reason := measure(command, paths[i])
					if reason != "" && !refused && i == 2 {
						t.Errorf("%s with %s: %.300q", command, name, reason)
					}
					if used[i] == (work{}) {
						used[i] = now
					}
					used[i] = work{min(used[i].allocations, now.allocations), min(used[i].bytes, now.bytes), min(used[i].cpu, now.cpu)}
				}
				ratio := func(of func(work) float64) float64 {
					return (of(used[2]) - of(used[0])) / max(of(used[1])-of(used[0]), of(used[2])/16)
				}
				allocations, bytes := func(w work) float64 { return w.allocations }, func(w work) float64 { return w.bytes }
				cpu := func() float64 {
					if used[2].cpu < leastTime {
						return 0
					}
					return ratio(func(w work) float64 { return w.cpu })
				}
				over := func() bool {
					return ratio(allocations) > mostTimes || ratio(bytes) > mostTimes || cpu() > mostTimes
				}
				for i := range paths {
					run(i)
				}
				for more := 0; more < 2 && used[2].cpu >= leastTime || more < 12 && over(); more++ {
					if used[2].cpu > 15 && over() { // no other program takes that much
						break
					}
					run(1)
					if over() {
						run(2)
						run(0)
					}
				}
				line += fmt.Sprintf(" %s %.1f %.1f %.1f(%.2fs)", command, ratio(allocations), ratio(bytes), cpu(), used[2].cpu)
				if over() {
					t.Errorf("%s: four times as much in %s is %.1f times the allocations, %.1f times the memory and %.1f times the computing",
						command, name, ratio(allocations), ratio(bytes), cpu())
				}
			}
			t.Log(name, line)
		})
	}
	check := func(name string, refused bool, quarter, full map[string]int, change func(*manifest.Manifest)) {
		checkSaves(name, refused, func(t *testing.T) [3]string {
			none := map[string]int{}
			for list := range full {
				none[list] = 1
			}
			return [3]string{saveWithRows(t, none, change), saveWithRows(t, quarter, change), saveWithRows(t, full, change)}
		})
	}
	withFakeRealizer(&fakeRealizer{}, func() {
		quarter, full := map[string]int{}, map[string]int{}
		for _, name := range slices.Sorted(maps.Keys(setupLists)) {
			list := setupLists[name]
			check(name, list.refused, map[string]int{name: list.rows / 4}, map[string]int{name: list.rows}, nil)
			if !list.refused && slices.Contains(lists, name) && name != "configModules" { // each of these lanes adds its module
				quarter[name], full[name] = list.rows/20, list.rows/5
			}
		}
		check("all lists", false, quarter, full, nil)
		for _, name := range slices.Sorted(maps.Keys(setupPairs)) {
			quarter := map[string]int{}
			for list, rows := range setupPairs[name].rows {
				quarter[list] = rows / 4
			}
			check(name, false, quarter, setupPairs[name].rows, setupPairs[name].change)
		}
		for _, name := range slices.Sorted(maps.Keys(setupTexts)) {
			checkSaves(name, false, func(t *testing.T) (paths [3]string) {
				for i, length := range []int{2, longText / 4, longText} {
					setup := &manifest.Manifest{Version: 1, Name: "demo"}
					setupTexts[name](setup, strings.Repeat("${", length/2))
					paths[i] = setupFile(t, setup, map[string]string{"a": "saved"})
				}
				return paths
			})
		}
	})
}
