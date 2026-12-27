// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// peakOf gives the most memory that the heap has while run runs, beyond what it has before.
func peakOf(run func()) uint64 {
	var memory runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memory)
	before, stop, peak := memory.HeapAlloc, make(chan bool), make(chan uint64)
	go func() {
		highest := before
		for {
			select {
			case <-stop:
				peak <- highest
				return
			case <-time.After(2 * time.Millisecond):
				var now runtime.MemStats
				runtime.ReadMemStats(&now)
				highest = max(highest, now.HeapAlloc)
			}
		}
	}()
	run()
	close(stop)
	return <-peak - before
}

// setupRows gives row i of the lists of a setup that need more than one text to be valid. The lists that
// it does not name have empty rows.
var setupRows = map[string]func(i int) any{
	"apps": func(i int) any {
		return manifest.App{ID: fmt.Sprint("demo-", i), Refs: map[string]string{"windows": fmt.Sprint("demo.", i), "linux": fmt.Sprint("demo", i), "darwin": fmt.Sprint("demo", i)}}
	},
	"apps[].manual": func(int) any { return manifest.ManualApp{VerifyPath: "/demo"} },
	"restore": func(i int) any {
		kinds := []string{"copy", "delete-glob", "registry-set", "merge-json", "merge-ini", "append", "registry-import"}
		entry := manifest.RestoreEntry{Type: kinds[i%len(kinds)], Source: "./a", Target: fmt.Sprint("~/demo/", i), Backup: true, Optional: true}
		switch entry.Type {
		case "delete-glob":
			entry.Source, entry.Pattern = "", "*"
		case "registry-set":
			entry = manifest.RestoreEntry{Type: entry.Type, Key: fmt.Sprint(`HKCU\Software\Demo\`, i), ValueName: "a", ValueType: "REG_SZ", Data: "a"}
		}
		return entry
	},
	"verify": func(i int) any {
		switch i % 3 {
		case 0:
			return manifest.VerifyEntry{Type: "file-exists", Path: fmt.Sprint("~/demo/", i)}
		case 1:
			return manifest.VerifyEntry{Type: "command-exists", Command: fmt.Sprint("demo-", i)}
		}
		return manifest.VerifyEntry{Type: "registry-value-equals", Path: fmt.Sprint(`HKCU\Software\Demo\`, i), ValueName: "a", ValueType: "REG_SZ", Data: "a"}
	},
	"configCaptures": func(i int) any {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte("saved")))
		return manifest.ConfigCapture{
			CaptureID: fmt.Sprint("capture-", i), ModuleID: fmt.Sprint("apps.demo-", i), ConfigSetID: "settings", SourceGeneration: "current", SourceGenerationFingerprint: hash,
			SourceInstance: manifest.ConfigSourceInstance{ID: "a", DetectorID: "a", Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", AppID: "a", Backend: "winget", Ref: "a"}},
			CaptureModule:  manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: hash, SnapshotPath: fmt.Sprint("provenance/modules/", i, ".json")},
			PayloadRoot:    fmt.Sprint("configs/", i), PayloadManifest: []manifest.PayloadManifestEntry{{RelativePath: "a", Size: 5, SHA256: hash}},
		}
	},
	"legacyConfigLanes": func(i int) any {
		return manifest.LegacyConfigLane{ModuleID: fmt.Sprint("apps.lane-", i), ModuleSchemaVersion: 1, PayloadRoot: fmt.Sprint("configs/lane-", i)}
	},
	"settings": func(i int) any {
		return manifest.PortableSetting{AppID: "demo", ModuleID: "apps.demo", ID: fmt.Sprint(i), SourceOS: captureGOOSFn(), Value: json.RawMessage("true")}
	},
	"waitingApps": func(i int) any {
		return manifest.WaitingApp{
			App:   json.RawMessage(fmt.Sprintf(`{"id": "waits-%d", "refs": {"windows": "Demo.Waits%[1]d"}}`, i)),
			MayBe: manifest.LeftOutApp{Source: "uninstall_list", Ref: fmt.Sprint("waits-", i)},
		}
	},
	"homeManager.secrets": func(i int) any { return manifest.HomeManagerSecret{Name: fmt.Sprint("demo-", i), Path: "/demo"} },
}

// textFields gives each place in a type that a setup can put a text into, such as "apps[].refs{key}".
func textFields(kind reflect.Type, at string, depth map[reflect.Type]int) (fields []string) {
	if kind == reflect.TypeFor[json.RawMessage]() {
		return []string{at}
	}
	switch kind.Kind() {
	case reflect.String, reflect.Interface:
		return []string{at}
	case reflect.Pointer:
		return textFields(kind.Elem(), at, depth)
	case reflect.Slice, reflect.Array:
		return textFields(kind.Elem(), at+"[]", depth)
	case reflect.Map:
		return append(textFields(kind.Key(), at+"{key}", depth), textFields(kind.Elem(), at+"{}", depth)...)
	case reflect.Struct:
		if depth[kind] == 2 { // a type can hold itself
			return nil
		}
		depth[kind]++
		defer func() { depth[kind]-- }()
		for i := range kind.NumField() {
			field := kind.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "-" || !field.IsExported() && !field.Anonymous {
				continue
			}
			if field.Anonymous {
				fields = append(fields, textFields(field.Type, at, depth)...)
			} else {
				fields = append(fields, textFields(field.Type, strings.TrimPrefix(at+"."+name, "."), depth)...)
			}
		}
	}
	return fields
}

// rowsOfFirst gives rows to the first list or map on the way to field, and one to those in it.
func rowsOfFirst(rows int, field string) func(list string, row int) int {
	return func(list string, _ int) int {
		_, inSystem := systemMaps[strings.TrimSuffix(list, "{}")]
		first := !strings.ContainsAny(strings.TrimSuffix(list, "{}"), "[{")
		if strings.HasSuffix(list, "{}") {
			first = first && inSystem
		} else if inSystem {
			first = first && field == list+"{key}"
		}
		if first {
			return rows
		}
		return 1
	}
}

// systemMaps have a row for each manager or system, and not for each thing.
var systemMaps = map[string]string{"sourceInventory": "apt", "sourceInventorySections": "apt", "apps[].equivalents": "apt", "apps[].refs": runtime.GOOS}

// putText puts texts into one field of a setup. rows says how many rows each list or map on the way to it
// gets, by its place and by the row that it is in.
func putText(value reflect.Value, at, field string, rows func(list string, row int) int, row int, text func(row int) string) {
	if value.Type() == reflect.TypeFor[json.RawMessage]() {
		data, _ := jsontext.Marshal(text(row))
		value.SetBytes(data)
		return
	}
	switch value.Kind() {
	case reflect.String:
		value.SetString(text(row))
	case reflect.Interface:
		value.Set(reflect.ValueOf(text(row)))
	case reflect.Pointer:
		if value.IsNil() {
			value.Set(reflect.New(value.Type().Elem()))
			if make := setupRows[at]; make != nil {
				value.Elem().Set(reflect.ValueOf(make(row)))
			}
		}
		putText(value.Elem(), at, field, rows, row, text)
	case reflect.Slice:
		for i := value.Len(); i < rows(at, row); i++ {
			item := reflect.New(value.Type().Elem()).Elem()
			if make := setupRows[at]; make != nil {
				item.Set(reflect.ValueOf(make(i)))
			}
			value.Set(reflect.Append(value, item))
		}
		for i := range rows(at, row) {
			putText(value.Index(i), at+"[]", field, rows, max(i, row), text)
		}
	case reflect.Map:
		if value.IsNil() {
			value.Set(reflect.MakeMap(value.Type()))
		}
		fixed := systemMaps[at]
		for i := range rows(at, row) {
			key, item := reflect.New(value.Type().Key()).Elem(), reflect.New(value.Type().Elem()).Elem()
			key.SetString(fmt.Sprint("demo-", i))
			if fixed != "" {
				key.SetString(fixed)
			}
			if field == at+"{key}" {
				putText(key, at, field, rows, max(i, row), text)
			} else {
				if held := value.MapIndex(key); held.IsValid() {
					item.Set(held)
				}
				putText(item, at+"{}", field, rows, max(i, row), text)
			}
			value.SetMapIndex(key, item)
		}
	case reflect.Struct:
		for i := range value.NumField() {
			part := value.Type().Field(i)
			name, _, _ := strings.Cut(part.Tag.Get("json"), ",")
			if part.Anonymous {
				if slices.Contains(textFields(part.Type, at, map[reflect.Type]int{}), field) {
					putText(value.Field(i), at, field, rows, row, text)
				}
				continue
			}
			next := strings.TrimPrefix(at+"."+name, ".")
			if name != "-" && part.IsExported() && (field == next || strings.HasPrefix(field, next+".") || strings.HasPrefix(field, next+"[") || strings.HasPrefix(field, next+"{")) {
				putText(value.Field(i), next, field, rows, row, text)
			}
		}
	}
}

// setupOf gives a setup with texts in fields, and what else it needs to be valid with them.
func setupOf(fields []string, rows int, text func(field string, row int) string) *manifest.Manifest {
	return setupWithRows(fields, func(field string) func(string, int) int { return rowsOfFirst(rows, field) }, text)
}

func setupWithRows(fields []string, rows func(field string) func(list string, row int) int, text func(field string, row int) string) *manifest.Manifest {
	setup := &manifest.Manifest{Version: 1, Name: "demo", Apps: []manifest.App{}}
	for _, field := range fields {
		putText(reflect.ValueOf(setup).Elem(), "", field, rows(field), 0, func(row int) string { return text(field, row) })
	}
	given := len(setup.LegacyConfigLanes)
	for i := range setup.Restore {
		if entry := &setup.Restore[i]; entry.LegacyCaptureID != "" {
			lane := setupRows["legacyConfigLanes"](i).(manifest.LegacyConfigLane)
			lane.CaptureID, lane.ModuleID, lane.PayloadRoot = entry.LegacyCaptureID, fmt.Sprint("apps.own-", i), fmt.Sprint("configs/own-", i)
			setup.LegacyConfigLanes = append(setup.LegacyConfigLanes, lane)
			entry.FromModule, entry.Source = lane.ModuleID, "./"+lane.PayloadRoot+"/a"
		}
	}
	for i := range setup.LegacyConfigLanes {
		lane := &setup.LegacyConfigLanes[i]
		if lane.CaptureID == "" {
			lane.CaptureID = bundle.LegacyCaptureID(lane.ModuleID)
		}
		setup.ConfigModules = append(setup.ConfigModules, lane.ModuleID)
		if i < given {
			setup.Restore = append(setup.Restore, manifest.RestoreEntry{Type: "copy", Source: "./" + lane.PayloadRoot + "/a", Target: fmt.Sprint("~/lane/", i), FromModule: lane.ModuleID, LegacyCaptureID: lane.CaptureID})
		}
	}
	if len(setup.ConfigCaptures)+len(setup.LegacyConfigLanes) > 0 {
		setup.Version = 2
		if len(setup.ConfigCaptures) == 0 {
			setup.ConfigCaptures = []manifest.ConfigCapture{setupRows["configCaptures"](0).(manifest.ConfigCapture)}
		}
	}
	return setup
}

// setupText is the text of setup. Only the text of a save has a form, and Manifest writes its own.
func setupText(setup *manifest.Manifest) ([]byte, error) {
	if setup.Form == nil {
		return jsontext.Marshal(setup)
	}
	type plain manifest.Manifest
	out := plain(*setup)
	out.Version = manifest.ChoicesVersion
	return jsontext.Marshal(out)
}

// setupFile writes setup as a save, and gives the path of it. more are files of it.
func setupFile(t *testing.T, setup *manifest.Manifest, more map[string]string) string {
	t.Helper()
	data, err := setupText(setup)
	if err != nil {
		t.Fatal(err)
	}
	tree := map[string]string{"a": "saved", "manifest.jsonc": string(data)}
	roots := []string{}
	for _, capture := range setup.ConfigCaptures {
		roots = append(roots, capture.PayloadRoot)
	}
	for _, lane := range setup.LegacyConfigLanes {
		roots = append(roots, lane.PayloadRoot)
	}
	for _, root := range roots {
		if strings.HasPrefix(root, "configs/") && len(root) < 200 {
			tree[root+"/a"] = "saved"
		}
	}
	for name, content := range more {
		tree[name] = content
	}
	folder := t.TempDir()
	writeTree(t, folder, tree)
	return zipFolder(t, folder)
}

func setupCommands() map[string]func(path string) (any, *envelope.Error) {
	return map[string]func(path string) (any, *envelope.Error){
		"rebuild": func(path string) (any, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: path, DryRun: true, NoBootstrap: true, Events: "jsonl"})
		},
		"plan": func(path string) (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path, Events: "jsonl"}) },
		"verify": func(path string) (any, *envelope.Error) {
			return RunVerify(VerifyFlags{Manifest: path, Events: "jsonl"})
		},
		"apply": func(path string) (any, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: path, EnableRestore: true, DryRun: true, NoBootstrap: true, Events: "jsonl"})
		},
		"restore": func(path string) (any, *envelope.Error) {
			return RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: true, Events: "jsonl"})
		},
	}
}

// A setup file has a limit for all its texts together, whichever field has them. So the memory of a
// command has a ceiling, also for a field that Manifest gets later: the fields come from its type.
func TestEveryTextOfASetupHasTheLimit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("it takes minutes, and no limit of a text depends on the system")
	}
	const (
		limit   = 8 << 20 // maxManifestTexts
		above   = limit * 11 / 10
		below   = limit * 98 / 100 // the home folder of "~" counts too
		part    = limit / 8
		ceiling = 400 << 20
		rows    = 300
	)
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

	// The first form that a field accepts. Go writes a tag character with ten characters where a message
	// quotes a text, and none is longer for its length in an answer.
	forms := []struct{ before, char string }{{"", "\U000E0001"}, {"", "a"}, {"apps.", "a"}, {"configs/", "a"}, {"provenance/modules/", "a"}}
	form := map[string]int{}
	// A row can need a text in more than one place. So the length of a setup without and with 40 more
	// bytes in each text says how many it has room for.
	texts := func(fields []string, size int) *manifest.Manifest {
		with := func(more int) *manifest.Manifest {
			return setupOf(fields, rows, func(field string, row int) string {
				f := forms[form[field]]
				return fmt.Sprintf("%sa%d", f.before, row) + strings.Repeat(f.char, more/jsontext.Size(f.char))
			})
		}
		length := func(setup *manifest.Manifest) int {
			data, _ := setupText(setup)
			return len(data)
		}
		short := length(with(0))
		return with((size - short) * 40 / (length(with(40)) - short))
	}
	var worst uint64
	var worstOf string
	run := func(name, path string) (string, uint64) {
		reason := ""
		used := peakOf(func() {
			answer, refused := setupCommands()[name](path)
			if refused != nil {
				reason = fmt.Sprint(refused.Code, " ", refused.Message, " ", refused.Detail)
				return
			}
			_ = envelope.Write(io.Discard, envelope.NewSuccess(name, "x", "1", "1", answer))
		})
		return reason, used
	}
	commands := slices.Sorted(maps.Keys(setupCommands()))
	turn := 0
	// It gives the most that a setup within the limit needs.
	check := func(name string, valid bool, sizes []int, fields ...string) (most uint64) {
		for _, size := range sizes {
			path := setupFile(t, texts(fields, size), nil)
			line, start := "", time.Now()
			for i, command := range commands {
				// All commands read a setup in the same way, so they take turns at the refusal of one field.
				if len(fields) == 1 && size == above && i != turn%len(commands) {
					continue
				}
				reason, used := run(command, path)
				line += fmt.Sprintf(" %s %d", command, used>>20)
				if used > ceiling || size == part && used > ceiling/4 {
					t.Errorf("%s with %d bytes in %s takes %d MiB", command, size, name, used>>20)
				}
				if size != above {
					most = max(most, used)
				}
				if used > worst {
					worst, worstOf = used, command+" with "+name
				}
				if size != above {
					if valid && reason != "" {
						t.Errorf("%s with %d bytes in %s: %.300q", command, size, name, reason)
					}
				} else if valid && !strings.Contains(reason, "too long together") {
					t.Errorf("%s with %d bytes in %s: %.300q", command, size, name, reason)
				}
			}
			t.Logf("%s, %d bytes:%s MiB, %.1f s", name, size, line, time.Since(start).Seconds())
		}
		turn++
		return most
	}

	host := func(f func()) { withFakeRealizer(&fakeRealizer{}, f) }
	if runtime.GOOS == "windows" {
		host = func(f func()) { withMockDriver(&mockDriver{installed: map[string]bool{}}, f) }
	}
	host(func() {
		var never []string
		var groups [][]string
		need := map[string]uint64{}
		valid := func(fields ...string) bool {
			path := setupFile(t, setupOf(fields, 2, func(field string, row int) string {
				return fmt.Sprintf("%sa%d", forms[form[field]].before, row) + strings.Repeat(forms[form[field]].char, 300)
			}), nil)
			for _, command := range commands {
				if reason, _ := run(command, path); reason != "" {
					return false
				}
			}
			return true
		}
		for _, field := range textFields(reflect.TypeFor[manifest.Manifest](), "", map[reflect.Type]int{}) {
			accepted := false
			for i := 0; i < len(forms) && !accepted; i++ {
				form[field] = i
				accepted = valid(field)
			}
			if !accepted {
				form[field] = 0
				never = append(never, field)
			}
			// The memory grows with the length of a text. So an eighth of the limit shows which fields need
			// the most, and those run just below the limit too.
			need[field] = check(field, accepted, []int{part, above}, field)
			if !accepted {
				continue
			}
			// Some fields exclude each other, so each joins the first group that is valid with it.
			group := 0
			for group < len(groups) && !valid(append(slices.Clone(groups[group]), field)...) {
				group++
			}
			if group == len(groups) {
				groups = append(groups, nil)
			}
			groups[group] = append(groups[group], field)
		}
		t.Logf("fields that take no free text: %q", never)
		heaviest := slices.SortedFunc(maps.Keys(need), func(a, b string) int { return cmp.Compare(need[b], need[a]) })
		for _, field := range heaviest[:8] {
			check(field, !slices.Contains(never, field), []int{below}, field)
		}
		for _, group := range groups {
			check(fmt.Sprintf("%d fields together, from %s", len(group), group[0]), true, []int{below, above}, group...)
		}
	})
	t.Logf("the most is %d MiB, for %s", worst>>20, worstOf)
}
