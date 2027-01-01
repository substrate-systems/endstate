// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
)

type entry struct{ name, content string }

func writeEntries(t *testing.T, entries ...entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setup.endstate")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for _, entry := range entries {
		out, err := archive.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// largestSave is more than one computer has: every app is one of 3,000, each entry of the catalogue
// of modules is there (it has about 1,300, with at most 8 exclude patterns each, and 400 modules),
// a Linux computer lists 10,000 packages, and the settings of the modules have 10,000 files.
func largestSave() *Manifest {
	id := strings.Repeat("a", 30)
	save := &Manifest{Version: 2, Name: id, SourceInventory: map[string][]string{}, SourceInventorySections: map[string]map[string]string{"apt": {}}}
	for i := range 3_000 {
		save.Apps = append(save.Apps, App{
			ID: fmt.Sprint(id, i), Refs: map[string]string{"windows": fmt.Sprint(id, i)}, Driver: "winget", Source: "winget",
			DisplayName: id, SeenVersion: "1.2.3.4", SeenSource: "winget",
			Fingerprint: &InstallFingerprint{Key: id + id, Publisher: id, Version: "1.2.3.4"},
		})
	}
	for i := range 1_300 {
		kind := "copy"
		if i < 260 { // merges and registry imports, also when a save to share prefers a merge
			kind = "merge-ini"
		}
		entry := RestoreEntry{
			Type: kind, Source: fmt.Sprintf("./configs/%s/%d/settings", id, i), Target: fmt.Sprintf("%%APPDATA%%/%s/%d/settings", id, i),
			Backup: true, Optional: true, FromModule: id, LegacyCaptureID: id + id,
		}
		for range 8 {
			entry.Exclude = append(entry.Exclude, "**/"+id+"/**")
		}
		save.Restore = append(save.Restore, entry)
		save.Verify = append(save.Verify, VerifyEntry{Type: "file-exists", Path: entry.Target, FromModule: id})
	}
	for i := range 10_000 {
		name := fmt.Sprint("lib", id, i)
		save.SourceInventory["apt"] = append(save.SourceInventory["apt"], name)
		save.SourceInventorySections["apt"][name] = "libs"
	}
	for i := range 400 {
		capture := ConfigCapture{
			CaptureID: id + id, ModuleID: id, ConfigSetID: id, SourceGeneration: id, SourceGenerationFingerprint: id + id,
			SourceInstance: ConfigSourceInstance{ID: id + id, DetectorID: id, Evidence: &ConfigSourceInstanceEvidence{Type: id, AppID: id}},
			CaptureModule:  CaptureModuleProvenance{ContentHash: id + id, SnapshotPath: id + id}, PayloadRoot: id + id,
		}
		for j := range 25 {
			capture.PayloadManifest = append(capture.PayloadManifest, PayloadManifestEntry{RelativePath: fmt.Sprint(id, "/", id, i, j), Size: 100_000, SHA256: id + id})
		}
		save.ConfigModules = append(save.ConfigModules, fmt.Sprint(id, i))
		save.ConfigCaptures = append(save.ConfigCaptures, capture)
	}
	return save
}

// A limit must never stop an honest save, so each one is about ten times the largest save or more.
func TestTheLimitsHaveRoomForTheLargestSave(t *testing.T) {
	save := largestSave()
	text, err := json.MarshalIndent(save, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	size := configdoc.MeasureJSON(text)
	reads, folders := 0, 0
	for _, entry := range save.Restore {
		folders += pathNames(config.ExpandPath(entry.Target))
		if entry.Type != "copy" {
			reads++
		}
	}
	for name, use := range map[string]struct{ has, limit int }{
		"apps":               {len(save.Apps), maxBundleApps},
		"restore entries":    {len(save.Restore), MaxBundleRestores},
		"merges and imports": {reads, maxBundleReads},
		"modules":            {len(save.ConfigCaptures), maxBundleModules},
		"rows":               {size.Rows, maxManifestRows},
		"values":             {size.Values, maxManifestValues},
		"folders of targets": {folders, BundleLimits.Entries},
	} {
		if use.has*10 > use.limit {
			t.Errorf("%s: the largest save has %d, and the limit is %d", name, use.has, use.limit)
		}
	}
	// The entry with the most exclude patterns takes every file that a save can have.
	if use := excludeWork(save.Restore[0], extent{objects: BundleLimits.Entries, names: BundleLimits.Entries * 100}); use > maxExcludeWork {
		t.Errorf("exclude patterns: %.0f, and the limit is %d", use, maxExcludeWork)
	}
	// The text of the largest save has long names everywhere, so here four times is enough room.
	if len(text)*4 > MaxManifestBytes {
		t.Errorf("the text of the largest save has %d bytes", len(text))
	}
	if err := checkBundleLists(save); err != nil {
		t.Error(err)
	}
}

func TestAManifestWithTooManyRowsIsRefusedBeforeItIsDecoded(t *testing.T) {
	// The rest of the text is no JSON, so only the count can give this error.
	rows := `{"version":1,"apps":[` + strings.Repeat("{},", maxManifestRows+1)
	values := `{"version":1,"apps":[{"a":[` + strings.Repeat("1,", maxManifestValues+1)
	for name, text := range map[string]string{"rows": rows, "values": values} {
		path := filepath.Join(t.TempDir(), "manifest.jsonc")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadManifest(path); !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "too many rows") {
			t.Errorf("%s in a manifest: %v", name, err)
		}
		if result := ValidateProfile(path); result.Valid || !strings.Contains(result.Errors[0].Message, "too many rows") {
			t.Errorf("%s in a profile: %+v", name, result)
		}
		if _, err := LoadManifestOrBundle(writeEntries(t, entry{"manifest.jsonc", text})); !errors.Is(err, ErrBundleDamaged) {
			t.Errorf("%s in a bundle: %v", name, err)
		}
		if _, err := LoadManifestOrBundle(writeEntries(t, entry{"manifest.jsonc", `{"version":1,"apps":[]}`}, entry{"metadata.json", text})); !errors.Is(err, ErrBundleDamaged) {
			t.Errorf("%s in the metadata: %v", name, err)
		}
	}
}

func TestEachListOfABundleHasALimit(t *testing.T) {
	for name, save := range map[string]*Manifest{
		"apps":              {Apps: make([]App, maxBundleApps+1)},
		"restore":           {Restore: make([]RestoreEntry, MaxBundleRestores+1)},
		"configCaptures":    {ConfigCaptures: make([]ConfigCapture, maxBundleModules+1)},
		"configModules":     {ConfigModules: make([]string, maxBundleModules+1)},
		"legacyConfigLanes": {LegacyConfigLanes: make([]LegacyConfigLane, maxBundleModules+1)},
		"additions":         {Additions: make([]Addition, maxAdditions+1)},
	} {
		if err := checkBundleLists(save); !errors.Is(err, ErrBundleDamaged) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, kind := range []string{"merge-json", "merge-ini", "append", "registry-import"} {
		save := &Manifest{Restore: make([]RestoreEntry, maxBundleReads+1)}
		for i := range save.Restore {
			save.Restore[i].Type = kind
		}
		if err := checkBundleLists(save); !errors.Is(err, ErrBundleDamaged) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	// The files and the secrets for Home Manager count together.
	home := &HomeManagerConfig{Settings: &HomeManagerSettings{Files: map[string]string{".a": "./a"}}, Secrets: make([]HomeManagerSecret, maxBundleReads-1)}
	save := &Manifest{HomeManager: home}
	if err := checkBundleLists(save); err != nil {
		t.Error(err)
	}
	home.Secrets = append(home.Secrets, home.Secrets[0])
	if err := checkBundleLists(save); !errors.Is(err, ErrBundleDamaged) {
		t.Errorf("secrets for Home Manager: %v", err)
	}
}

// Many entries can have one source, so what they write together has the limits of the bundle.
func TestRestoreEntriesTogetherStayWithinTheLimits(t *testing.T) {
	before := BundleLimits
	t.Cleanup(func() { BundleLimits = before })
	BundleLimits.Entries, BundleLimits.Bytes = 60, 100

	copies := func(count int, source, more string) string {
		row := fmt.Sprintf(`{"type":"copy","source":%q,"target":"a"%s}`, source, more)
		return `{"version":1,"apps":[],"restore":[` + strings.TrimSuffix(strings.Repeat(row+",", count), ",") + `]}`
	}
	content := strings.Repeat("a", 20)
	for name, test := range map[string]struct {
		manifest string
		refused  bool
	}{
		"the size once":            {copies(1, "./configs/a", ""), false},
		"the size at the limit":    {copies(5, "./configs/a/one", ""), false},
		"the size over the limit":  {copies(6, "./configs/a/one", ""), true},
		"the files over the limit": {copies(21, "./configs/empty", ""), true},
		"the whole save":           {copies(6, ".", ""), true},
		"no such source":           {copies(50, "./configs/b", ""), false},
		// The restore expands these, so what they write is not in the count.
		"a variable first":          {copies(1, "${UNSET}configs/a", ""), true},
		"a variable last":           {copies(1, "configs/a/$UNSET", ""), true},
		"a variable of Windows":     {copies(1, `%UNSET%\configs\a`, ""), true},
		"the home folder":           {copies(1, "~/big", ""), true},
		"an absolute path":          {copies(1, "/big", ""), true},
		"a drive":                   {copies(1, `C:\big`, ""), true},
		"a share":                   {copies(1, `\\server\big`, ""), true},
		"above the save":            {copies(1, "./configs/../../big", ""), true},
		"above it with a backslash": {copies(1, `..\big`, ""), true},
		"not canonical":             {copies(1, "./configs/b/../a", ""), false},
		"not canonical, too much":   {copies(6, "./configs/b/../a", ""), true},
		"a backslash":               {copies(1, `configs\a`, ""), false},
		"dots in a name":            {copies(1, "..a", ""), false},
		"one percent sign":          {copies(1, "configs/50% wide.json", ""), false},
	} {
		limit := BundleLimits.Bytes
		BundleLimits.Bytes = 1 << 20 // for the text of the manifest
		path := writeEntries(t, entry{"manifest.jsonc", test.manifest}, entry{"configs/a/one", content}, entry{"configs/a.txt", content}, entry{"configs/empty/a", ""})
		archive, err := OpenBundle(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		archive.File = archive.File[1:]
		BundleLimits.Bytes = limit
		var save Manifest
		if err := json.Unmarshal([]byte(test.manifest), &save); err != nil {
			t.Fatal(err)
		}
		if err := archive.checkRestores(runtime.GOOS, &save); errors.Is(err, ErrBundleDamaged) != test.refused {
			t.Errorf("%s: %v", name, err)
		}
		_ = archive.Close()
	}
}

func TestExcludePatternsAreLimitedByWhatTheyAreComparedWith(t *testing.T) {
	long := strings.Repeat("a/", maxEntryDepth-1) + "a"
	bundle := &Bundle{Reader: &zip.Reader{}}
	for i := range 8 { // each brings 256 folders, which are compared too
		bundle.File = append(bundle.File, &zip.File{FileHeader: zip.FileHeader{Name: fmt.Sprint("configs/", i, "/", long)}})
	}
	patterns := []string{strings.Repeat("**/", 10_000)}
	entries := make([]RestoreEntry, 2)
	for i := range entries {
		entries[i] = RestoreEntry{Type: "copy", Source: "./configs", Exclude: patterns}
	}
	if err := bundle.checkRestores(runtime.GOOS, &Manifest{Restore: entries[:1]}); err != nil {
		t.Errorf("one entry: %v", err)
	}
	if err := bundle.checkRestores(runtime.GOOS, &Manifest{Restore: entries}); !errors.Is(err, ErrBundleDamaged) || !strings.Contains(err.Error(), "exclude patterns") {
		t.Errorf("two entries: %v", err)
	}
}

// The file system can have more names for a file than the bundle has, on each system. Whatever name a
// setting has for its files, the count is not below what it writes.
func TestOtherNamesOfAFileCount(t *testing.T) {
	before := BundleLimits
	t.Cleanup(func() { BundleLimits = before })
	BundleLimits.Entries, BundleLimits.Bytes = 30, 100

	copies := func(count int, source string) *Manifest {
		return &Manifest{Restore: slices.Repeat([]RestoreEntry{{Type: "copy", Source: source, Target: "a"}}, count)}
	}
	sets := func(roots ...string) *Manifest {
		m := &Manifest{}
		for _, root := range roots {
			m.ConfigCaptures = append(m.ConfigCaptures, ConfigCapture{PayloadRoot: root})
		}
		return m
	}
	home := func(count int, source string) *Manifest {
		files := map[string]string{}
		for i := range count {
			files[fmt.Sprint(i)] = source
		}
		return &Manifest{HomeManager: &HomeManagerConfig{Settings: &HomeManagerSettings{Files: files}}}
	}
	content := strings.Repeat("a", 40) // two of these are within the limit, and three are not
	large := entry{"configs/long folder name/file", content}
	for name, test := range map[string]struct {
		save    *Manifest
		files   []entry
		refused bool
	}{
		"its own name":                         {copies(2, "./configs/long folder name"), []entry{large}, false},
		"its own name, too much":               {copies(3, "./configs/long folder name"), []entry{large}, true},
		"a short name":                         {copies(2, "./configs/LONGFO~1"), []entry{large}, false},
		"a short name, too much":               {copies(3, "./configs/LONGFO~1"), []entry{large}, true},
		"a short name of a folder above":       {copies(3, "./CONFIG~1/long folder name/file"), []entry{large}, true},
		"a short name that a small file has":   {copies(3, "./configs/LONGFO~1"), []entry{large, {"configs/LONGFO~1", ""}}, true},
		"another letter case":                  {copies(3, "./Configs/LONG folder name"), []entry{large}, true},
		"a dot at the end":                     {copies(3, "./configs/long folder name./file"), []entry{large}, true},
		"a space at the end":                   {copies(3, "./configs/long folder name /file"), []entry{large}, true},
		"a name of only dots":                  {copies(3, "./configs/.../long folder name"), []entry{large}, true},
		"a part of a file":                     {copies(3, "./configs/long folder name/file:"), []entry{large}, true},
		"another spelling of a letter":         {copies(3, "./configs/cafe\u0301"), []entry{{"configs/caf\u00e9", content}}, true},
		"a letter that is ASCII in lower case": {copies(3, "./configs/\u212aey"), []entry{{"configs/key", content}}, true},

		"a file in the folder by a short name":            {copies(3, "./configs/long folder name"), []entry{{"configs/LONGFO~1/file", content}}, true},
		"a file in the folder by a short name above it":   {copies(3, "./configs/long folder name"), []entry{{"CONFIG~1/long folder name/file", content}}, true},
		"a file in the folder by a letter like one of it": {copies(3, "./configs/key"), []entry{{"configs/\u212aey/file", content}}, true},
		"a file with a short name in another folder":      {copies(3, "./configs/a"), []entry{{"configs/a", ""}, {"configs/b/LONGFO~1", content}}, false},

		"no source":                   {copies(3, ""), []entry{large}, true},
		"only a space":                {copies(3, " "), []entry{large}, true},
		"a deletion without a source": {&Manifest{Restore: slices.Repeat([]RestoreEntry{{Type: "delete-glob", Target: "~/a"}}, 50)}, []entry{large}, false},
		"folders":                     {copies(4, "./configs/a"), []entry{{"configs/a/b/c/d/e/f/g/h/", ""}}, true},

		"settings of apps": {sets("configs/long folder name", "configs/other"), []entry{large}, false},
		"settings of apps in one folder by letter case":  {sets("configs/long folder name", "configs/Long folder name", "configs/lOng folder name"), []entry{large}, true},
		"settings of apps in one folder by a short name": {sets("configs/long folder name", "configs/LONGFO~1", "configs/LONGFO~2"), []entry{large}, true},
		"files of Home Manager":                          {home(2, "configs/long folder name/file"), []entry{large}, false},
		"files of Home Manager, too much":                {home(3, "configs/long folder name/file"), []entry{large}, true},
	} {
		bundle := &Bundle{Reader: &zip.Reader{}}
		for _, file := range test.files {
			bundle.File = append(bundle.File, &zip.File{FileHeader: zip.FileHeader{Name: file.name, UncompressedSize64: uint64(len(file.content))}})
		}
		for _, goos := range []string{"windows", "darwin", "linux"} {
			if err := bundle.checkRestores(goos, test.save); errors.Is(err, ErrBundleDamaged) != test.refused {
				t.Errorf("%s on %s: %v", name, goos, err)
			}
		}
	}
}

// A save with many names beyond ASCII is an ordinary one: each counts only where it can be.
func TestAnHonestSaveWithOtherNamesOpens(t *testing.T) {
	before := BundleLimits
	t.Cleanup(func() { BundleLimits = before })
	BundleLimits.Entries, BundleLimits.Bytes = 1_000, 1_000

	bundle, save := &Bundle{Reader: &zip.Reader{}}, &Manifest{}
	for i := range 100 {
		file := fmt.Sprint("configs/app-", i, "/\u00fcbersicht.json")
		bundle.File = append(bundle.File, &zip.File{FileHeader: zip.FileHeader{Name: file, UncompressedSize64: 5}})
		save.Restore = append(save.Restore, RestoreEntry{Type: "copy", Source: file})
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		if err := bundle.checkRestores(goos, save); err != nil {
			t.Errorf("%s: %v", goos, err)
		}
	}
}

// Only a save cannot have such a source. A manifest that a person writes can.
func TestAManifestOfAPersonCanReadTheComputer(t *testing.T) {
	const text = `{"version":1,"apps":[],"restore":[{"type":"copy","source":"~/a","target":"~/b"},{"type":"copy","source":"$HOME/a","target":"~/c"}]}`
	path := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if read, err := LoadManifestOrBundle(path); err != nil || len(read.Restore) != 2 {
		t.Errorf("a manifest: %+v, %v", read, err)
	}
	if _, err := LoadManifestOrBundle(writeEntries(t, entry{"manifest.jsonc", text})); !errors.Is(err, ErrBundleDamaged) {
		t.Errorf("a save: %v", err)
	}
}

// wholeCatalogue is the save of a computer that has every app of the catalogue and all their settings,
// under a home folder with a long name. A capture writes a row of a module as it is here, with its
// variables, and an answer has the longer text with their values.
func wholeCatalogue(t *testing.T) *Manifest {
	t.Helper()
	files, err := filepath.Glob("../../../modules/apps/*/module.jsonc")
	if err != nil || len(files) < 100 {
		t.Fatalf("%d modules, %v", len(files), err)
	}
	place := strings.Repeat("h", 200) + "/AppData/Roaming"
	variable := regexp.MustCompile(`^~|%[A-Za-z_()0-9]+%|\$\{?[A-Za-z_]+\}?`)
	hash := strings.Repeat("0", 64)
	save := &Manifest{Version: 2}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var module struct {
			ID, DisplayName string
			Matches         struct{ Winget []string }
		}
		var all any
		if err := errors.Join(json.Unmarshal(StripJsoncComments(data), &module), json.Unmarshal(StripJsoncComments(data), &all)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		refs := map[string]string{}
		for _, ref := range module.Matches.Winget {
			refs["windows"] = ref
		}
		save.ConfigModules = append(save.ConfigModules, module.ID)
		save.Apps = append(save.Apps, App{
			ID: module.ID, Refs: refs, Driver: "winget", Source: "winget", DisplayName: module.DisplayName, SeenVersion: "1.2.3.4", SeenSource: "winget",
			Fingerprint: &InstallFingerprint{Key: hash, Publisher: module.DisplayName, Version: "1.2.3.4"},
		})
		capture := ConfigCapture{
			CaptureID: hash, ModuleID: module.ID, ConfigSetID: "settings", SourceGeneration: "current", SourceGenerationFingerprint: hash,
			SourceInstance: ConfigSourceInstance{ID: hash, DetectorID: "installed", Evidence: &ConfigSourceInstanceEvidence{Type: "package", AppID: module.ID}},
			CaptureModule:  CaptureModuleProvenance{ContentHash: hash, SnapshotPath: "modules/" + hash}, PayloadRoot: "configs/" + hash,
		}
		as := func(row, to any) {
			text, err := json.Marshal(row)
			if err == nil {
				err = json.Unmarshal(text, to)
			}
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
		var walk func(value any)
		walk = func(value any) {
			switch v := value.(type) {
			case []any:
				for _, item := range v {
					walk(item)
				}
			case map[string]any:
				rows, _ := v["restore"].([]any)
				for _, row := range rows {
					var entry RestoreEntry
					as(row, &entry)
					entry.Source = strings.Replace(entry.Source, "./payload/", "./configs/", 1)
					entry.Target = variable.ReplaceAllLiteralString(entry.Target, place)
					entry.FromModule, entry.LegacyCaptureID = module.ID, hash
					save.Restore = append(save.Restore, entry)
					capture.PayloadManifest = append(capture.PayloadManifest, PayloadManifestEntry{RelativePath: entry.Source, SHA256: hash})
				}
				rows, _ = v["verify"].([]any)
				for _, row := range rows {
					var entry VerifyEntry
					as(row, &entry)
					entry.Path, entry.FromModule = variable.ReplaceAllLiteralString(entry.Path, place), module.ID
					save.Verify = append(save.Verify, entry)
				}
				for _, item := range v {
					walk(item)
				}
			}
		}
		walk(all)
		save.ConfigCaptures = append(save.ConfigCaptures, capture)
	}
	return save
}

func TestTheTextsOfTheWholeCatalogueFitEightTimes(t *testing.T) {
	save := wholeCatalogue(t)
	if err := save.countTexts(ErrBundleDamaged); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d modules with %d restore and %d verify entries have %d KiB of texts", len(save.ConfigModules), len(save.Restore), len(save.Verify), save.texts>>10)
	if len(save.Restore) < 1000 || save.texts*8 > maxManifestTexts {
		t.Errorf("%d restore entries, and %d bytes of texts for a limit of %d", len(save.Restore), save.texts, maxManifestTexts)
	}
	// More than one computer has, with long names everywhere.
	save = largestSave()
	if err := save.countTexts(ErrBundleDamaged); err != nil {
		t.Error(err)
	}
	t.Logf("the largest save has %d KiB of texts", save.texts>>10)
}

// The matcher also compares a pattern with the folders of the target, so a target costs work too: once
// for each file and pattern, and once more for each of its folders that the pattern can begin with.
func TestTheTargetCountsInTheWorkOfTheExcludePatterns(t *testing.T) {
	bundle, err := OpenBundle(writeEntries(t, entry{"s/0", ""}, entry{"s/1", ""}))
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	deep, long := "~"+strings.Repeat("/a", 1_900), "~/"+strings.Repeat("a", 30_000)
	t.Setenv("ENDSTATE_DEMO_PLACE", long[1:])
	variable := "$ENDSTATE_DEMO_PLACE"
	if runtime.GOOS == "windows" {
		variable = "%ENDSTATE_DEMO_PLACE%"
	}
	for name, test := range map[string]struct {
		target, pattern string
		patterns        int
		refused         bool
	}{
		"many names of one pattern":     {deep, strings.Repeat("a/", 800_000) + "b", 1, true},
		"the same below a short target": {"~/a", strings.Repeat("a/", 800_000) + "b", 1, false},
		"many patterns, a long target":  {long, "a/b", 50_000, true},
		"a target behind a variable":    {variable, "a/b", 50_000, true},
		"many patterns, a short target": {"~/a", "a/b", 50_000, false},
		"patterns that cannot begin":    {long, "b", 50_000, false},
		"a deep target":                 {deep, "**/a/b/**", 100, false},
	} {
		restore := RestoreEntry{Type: "copy", Source: "./s", Target: test.target, Exclude: slices.Repeat([]string{test.pattern}, test.patterns)}
		err := bundle.checkRestores(runtime.GOOS, &Manifest{Restore: []RestoreEntry{restore}})
		if refused := err != nil && strings.Contains(err.Error(), "exclude patterns"); refused != test.refused || err != nil && !refused {
			t.Errorf("%s: %v", name, err)
		}
	}
}
