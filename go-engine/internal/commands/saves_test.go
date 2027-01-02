// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// savesComputer is a computer with its folder of kept saves and the files of its person.
type savesComputer struct {
	*testing.T
	id     string
	folder string // of the person
}

var savesDay = time.Date(2021, 5, 5, 9, 0, 0, 0, time.UTC)

func newSavesComputer(t *testing.T, goos string) savesComputer {
	t.Helper()
	ownUserDir(t)
	host, capture, catalog, list := hostOSFn, captureGOOSFn, loadModuleCatalogFn, readARPInventoryFn
	t.Cleanup(func() {
		hostOSFn, captureGOOSFn, loadModuleCatalogFn, readARPInventoryFn = host, capture, catalog, list
	})
	readARPInventoryFn = func() []arp.Entry { return nil }
	hostOSFn = func() string { return goos }
	captureGOOSFn = hostOSFn
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{
			"apps.tool": {ID: "apps.tool", DisplayName: "Example Tool", Matches: modules.MatchCriteria{Winget: []string{"Example.Tool"}, Chocolatey: []string{"tool"}}},
			"apps.go":   {ID: "apps.go", DisplayName: "Example Go", Matches: modules.MatchCriteria{Winget: []string{"Example.Go"}}},
		}, nil
	}
	return savesComputer{t, computerID(), t.TempDir()}
}

// saveContent is what the tests put into a save.
type saveContent struct {
	Name           string
	Apps           []manifest.App
	LeftOut        []manifest.LeftOutApp
	UnreadApps     []manifest.LeftOutApp
	ReadSources    []string
	UnreadSettings []string
	Settings       []manifest.PortableSetting
	Inventory      map[string][]string
	Sections       map[string]map[string]string
	Missing        *manifest.MissingSettings
}

func (s saveContent) manifest() *manifest.Manifest {
	save := &manifest.Manifest{Name: s.Name, Apps: s.Apps, Settings: s.Settings, SourceInventory: s.Inventory, SourceInventorySections: s.Sections}
	save.LeftOut, save.ReadSources, save.UnreadSettings, save.UnreadApps = s.LeftOut, s.ReadSources, s.UnreadSettings, s.UnreadApps
	save.MissingSettings = s.Missing
	return save
}

var allOfWindows = []string{"chocolatey", "msstore", "uninstall_list", "winget"}

// file writes a save that capture made at hour. settings has the text of the settings of each module.
func (c savesComputer) file(name string, hour int, content saveContent, settings map[string]string) string {
	c.Helper()
	save := content.manifest()
	save.Version, save.CaptureOS, save.ComputerID = 1, captureGOOSFn(), c.id
	save.Captured = savesDay.Add(time.Duration(hour) * time.Hour).Format(time.RFC3339)
	folder := c.TempDir()
	for module, text := range settings {
		save.ConfigModules = append(save.ConfigModules, module)
		if err := os.MkdirAll(filepath.Join(folder, "configs", moduleDirName(module)), 0o700); err != nil {
			c.Fatal(err)
		}
		write(c.T, filepath.Join(folder, "configs", moduleDirName(module), "settings.json"), text)
	}
	slices.Sort(save.ConfigModules)
	text, err := json.Marshal(save)
	if err != nil {
		c.Fatal(err)
	}
	write(c.T, filepath.Join(folder, "manifest.jsonc"), string(text))
	path := filepath.Join(c.folder, name+".endstate")
	if err := os.Rename(zipFolder(c.T, folder), path); err != nil {
		c.Fatal(err)
	}
	return path
}

func (c savesComputer) keep(path string) KeptFile {
	c.Helper()
	answer, err := RunSaves(SavesFlags{Subcommand: "keep", From: path})
	if err != nil {
		c.Fatalf("keep: %+v", err)
	}
	return answer.(SavesKeep).Kept
}

func (c savesComputer) list() SavesList {
	c.Helper()
	answer, err := RunSaves(SavesFlags{Subcommand: "list"})
	if err != nil {
		c.Fatalf("list: %+v", err)
	}
	return answer.(SavesList)
}

// newest reads the kept save that counts.
func (c savesComputer) newest() *manifest.Manifest {
	c.Helper()
	save, err := manifest.LoadManifestOrBundle(c.list().Newest.File)
	if err != nil {
		c.Fatal(err)
	}
	return save
}

// tree gives every file of the kept saves, so that a test sees that nothing changed.
func (c savesComputer) tree() map[string]string {
	dir := filepath.Dir(keptSavesFn().Path(saves.File{Name: "x"}))
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	return readTree(c.T, dir)
}

func (c savesComputer) refused(flags SavesFlags, code envelope.ErrorCode) *envelope.Error {
	c.Helper()
	before := c.tree()
	_, err := RunSaves(flags)
	if err == nil || err.Code != code {
		c.Fatalf("%+v: %+v, want %s", flags, err, code)
	}
	if !reflect.DeepEqual(c.tree(), before) {
		c.Errorf("%+v changed the kept saves", flags)
	}
	return err
}

func wingetApp(id, key, version string) manifest.App {
	return manifest.App{ID: strings.ToLower(id), Refs: map[string]string{"windows": "Example." + id}, Driver: "winget", DisplayName: "Example " + id,
		SeenSource: "winget", SeenVersion: version, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: "Example"}}
}

func listedApp(id, name, key, version string) manifest.App {
	return manifest.App{ID: id, Refs: map[string]string{}, DisplayName: name, SeenSource: "uninstall_list", SeenVersion: version,
		Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: "Example", Version: version}}
}

func TestKeepAFile(t *testing.T) {
	c := newSavesComputer(t, "windows")
	path := c.file("one", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{wingetApp("Go", "go", "1")},
		LeftOut: []manifest.LeftOutApp{{Source: "uninstall_list", Ref: "chess", Publisher: "Example"}}}, nil)
	bytes, _ := os.ReadFile(path)
	first := c.keep(path)
	if first.Status != "saved" || !first.Newest || first.NotChecked != nil || first.StartedOver {
		t.Fatalf("%+v", first)
	}
	list := c.list()
	at := savesDay.Format(time.RFC3339)
	if len(list.History) != 1 || list.History[0].MadeAt.Format(time.RFC3339) != at || list.History[0].Apps != 1 ||
		len(list.History[0].Places) != 2 || list.History[0].Places[1].File != path || list.CompareWith.File != list.Newest.File {
		t.Fatalf("%+v", list)
	}
	if after, _ := os.ReadFile(path); string(after) != string(bytes) {
		t.Error("the file of the person changed")
	}
	if kept, _ := os.ReadFile(list.Newest.File); string(kept) != string(bytes) {
		t.Error("nothing had to be merged, and the kept save has other bytes")
	}
	// The daily look does not take this entry for a new one.
	if stored, err := keptSavesFn().Read(); err != nil || !reflect.DeepEqual(stored.Notes.Seen, []saves.Entry{{Key: "chess", Publisher: "Example"}}) {
		t.Errorf("seen = %+v, %v", stored.Notes.Seen, err)
	}

	again := c.keep(path)
	moved := filepath.Join(c.folder, "moved.endstate")
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	if third := c.keep(moved); !reflect.DeepEqual(again, first) || !reflect.DeepEqual(third, first) {
		t.Errorf("the same file gives %+v and %+v", again, third)
	}
	if list = c.list(); len(list.History) != 1 || list.History[0].Places[1].File != moved {
		t.Errorf("%+v", list.History)
	}
	// The person can delete their file.
	if err := os.Remove(moved); err != nil || len(c.newest().Apps) != 1 {
		t.Error("the kept save went with the file of the person")
	}
}

// A person who took a password has the locked copy. The engine keeps the ordinary one, because the daily run reads it.
func TestKeepASaveThatThePersonLocked(t *testing.T) {
	c := newSavesComputer(t, "linux")
	path := c.file("one", 0, saveContent{ReadSources: []string{"nix"}}, nil)
	locked := filepath.Join(c.folder, "one (locked).endstate")
	for _, wrong := range []string{locked, path} { // not there, and not locked
		_, failure := RunSaves(SavesFlags{Subcommand: "keep", From: path, Locked: wrong})
		if failure == nil || failure.Code != envelope.ErrManifestValidationError || len(c.list().History) != 0 {
			t.Errorf("%s: %+v", wrong, failure)
		}
	}
	if err := os.WriteFile(locked, []byte("age-encryption.org/v1\n-> scrypt invented 18\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, failure := RunSaves(SavesFlags{Subcommand: "keep", From: path, Locked: locked}); failure != nil {
		t.Fatal(failure)
	}
	list := c.list()
	if len(list.History) != 1 || list.History[0].Places[1].File != locked {
		t.Fatalf("%+v", list.History)
	}
	ordinary, _ := os.ReadFile(path)
	if kept, _ := os.ReadFile(list.Newest.File); string(kept) != string(ordinary) {
		t.Error("the kept copy is not the ordinary save")
	}
}

func TestOtherFoldersFindTheSameSaves(t *testing.T) {
	c := newSavesComputer(t, "linux")
	kept := c.keep(c.file("one", 0, saveContent{ReadSources: []string{"nix"}}, nil))
	for _, name := range []string{"ENDSTATE_STATE_ROOT", "ENDSTATE_ROOT", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, t.TempDir())
	}
	if list := c.list(); len(list.History) != 1 {
		t.Fatalf("%+v", list)
	}
	two := c.keep(c.file("two", 1, saveContent{ReadSources: []string{"nix"}, Name: "two"}, nil))
	answer, err := RunSaves(SavesFlags{Subcommand: "undo", ID: two.ID, To: kept.ID})
	if err != nil || answer.(*SavesUndo).Newest.ID != kept.ID {
		t.Errorf("%+v, %+v", answer, err)
	}
}

func TestKeepRefusesAFile(t *testing.T) {
	c := newSavesComputer(t, "windows")
	base := manifest.Manifest{Version: 1, CaptureOS: "windows", Captured: savesDay.Format(time.RFC3339), Apps: []manifest.App{}}
	base.ComputerID, base.ReadSources = c.id, allOfWindows
	file := func(change func(*manifest.Manifest)) string {
		save := base
		change(&save)
		text, _ := json.Marshal(save)
		folder := t.TempDir()
		write(t, filepath.Join(folder, "manifest.jsonc"), string(text))
		return zipFolder(t, folder)
	}
	good := file(func(*manifest.Manifest) {})
	data, _ := os.ReadFile(good)
	for name, test := range map[string]struct {
		path string
		code envelope.ErrorCode
	}{
		"no path":          {"", envelope.ErrManifestValidationError},
		"no file":          {filepath.Join(c.folder, "none.endstate"), envelope.ErrManifestNotFound},
		"a folder":         {c.folder, envelope.ErrManifestParseError},
		"no archive":       {write(t, filepath.Join(c.folder, "a.endstate"), "text"), envelope.ErrManifestParseError},
		"cut off":          {write(t, filepath.Join(c.folder, "b.endstate"), string(data[:len(data)-30])), envelope.ErrManifestParseError},
		"another byte":     {write(t, filepath.Join(c.folder, "c.endstate"), string(data[:80])+string([]byte{data[80] ^ 1})+string(data[81:])), envelope.ErrManifestParseError},
		"for others":       {file(func(s *manifest.Manifest) { s.ComputerID, s.ReadSources = "", nil }), envelope.ErrManifestValidationError},
		"no time":          {file(func(s *manifest.Manifest) { s.Captured = "" }), envelope.ErrManifestValidationError},
		"another computer": {file(func(s *manifest.Manifest) { s.ComputerID = strings.Repeat("0", 32) }), envelope.ErrManifestValidationError},
		"another system":   {file(func(s *manifest.Manifest) { s.CaptureOS = "linux" }), envelope.ErrManifestValidationError},
		"an app with a login": {file(func(s *manifest.Manifest) {
			s.Apps = []manifest.App{{ID: "tool", Refs: map[string]string{"windows": addressWithLogin}}}
		}), envelope.ErrManifestValidationError},
		"a login that it left out":   {file(func(s *manifest.Manifest) { s.LeftOut = []manifest.LeftOutApp{{Source: "nix", Ref: addressWithLogin}} }), envelope.ErrManifestValidationError},
		"Home Manager with a login":  {file(func(s *manifest.Manifest) { s.HomeManager = &manifest.HomeManagerConfig{Flake: addressWithLogin} }), envelope.ErrManifestValidationError},
		"no archive, and a manifest": {write(t, filepath.Join(c.folder, "d.jsonc"), `{"version": 1, "apps": []}`), envelope.ErrManifestValidationError},
	} {
		t.Run(name, func(t *testing.T) { c.refused(SavesFlags{Subcommand: "keep", From: test.path}, test.code) })
	}
	if len(c.tree()) != 0 {
		t.Error("a refused file left something behind")
	}
	c.keep(good)
	if err := os.Remove(filepath.Join(os.Getenv("LOCALAPPDATA"), "Endstate", "computer-id")); err == nil {
		c.refused(SavesFlags{Subcommand: "keep", From: file(func(s *manifest.Manifest) { s.Name = "later" })}, envelope.ErrManifestValidationError)
	}
}

// The app shows what it found, and the person can press Save long after that.
func TestKeepAnOlderFile(t *testing.T) {
	c := newSavesComputer(t, "windows")
	save := func(version string) saveContent {
		return saveContent{ReadSources: allOfWindows, Apps: []manifest.App{wingetApp("Go", "go", version)}}
	}
	first, look := c.file("first", 0, save("1"), nil), c.file("look", 1, save("2"), nil)
	c.keep(first)
	automatic := func(hour int, version string) {
		t.Helper()
		store := keptSavesFn()
		list, _ := store.Read()
		change := saves.Change{Source: "winget", Ref: "Example.Go", Change: "moved", To: version}
		if _, err := store.Add(list, saves.NewSave{Kind: saves.Automatic, At: savesDay.Add(time.Duration(hour) * time.Hour), File: c.file("auto", hour, save(version), nil),
			Answered: "", Apps: 1, Changes: []saves.Change{change}, Unanswered: []saves.Change{change}}, saves.Notes{Blocked: []saves.Block{
			{Source: "winget", Ref: "Example.Old", Since: savesDay}, {Source: "winget", Ref: "Example.New", Since: savesDay.Add(2 * time.Hour)}}}); err != nil {
			t.Fatal(err)
		}
	}
	automatic(2, "3")
	kept := c.keep(look)
	if !kept.Newest || c.newest().Apps[0].SeenVersion != "2" {
		t.Errorf("%+v", kept)
	}
	stored, _ := keptSavesFn().Read()
	if blocked := stored.Notes.Blocked; len(blocked) != 1 || blocked[0].Ref != "Example.New" {
		t.Errorf("a change that came after the look has its answer: %+v", blocked)
	}

	later := c.keep(c.file("later", 4, save("5"), nil))
	older := c.keep(c.file("older", 3, save("4"), nil))
	if older.Newest || c.list().Newest.ID != later.ID || len(c.list().History) != 5 {
		t.Errorf("%+v, %+v", older, c.list())
	}
	// A clock that was wrong must not make each later save an older one.
	c.keep(c.file("future", 24*365*200, save("6"), nil))
	if kept := c.list().Newest; kept.MadeAt.After(time.Now()) {
		t.Errorf("made at %s", kept.MadeAt)
	}
}

func TestKeepWhileASourceFails(t *testing.T) {
	c := newSavesComputer(t, "windows")
	tool, golang, chess := wingetApp("Tool", "tool", "1"), wingetApp("Go", "go", "1"), listedApp("chess", "Example Chess 1.0", "chess", "1.0")
	golang.Version = "1" // held
	first := c.keep(c.file("first", 0, saveContent{
		ReadSources: allOfWindows, Apps: []manifest.App{tool, golang, chess},
		LeftOut:  []manifest.LeftOutApp{{Source: "winget", Ref: "Example.Paint", Name: "Example Paint 2.0", Key: "paint", Publisher: "Example"}},
		Settings: []manifest.PortableSetting{{AppID: "go", ModuleID: "apps.go", ID: "theme", SourceOS: "windows", Value: json.RawMessage(`"dark"`)}},
	}, map[string]string{"apps.tool": "one"}))

	// Winget does not answer: its apps are only entries of the uninstall list, and Paint is one of them.
	path := c.file("second", 1, saveContent{
		ReadSources: []string{"chocolatey", "uninstall_list"},
		Apps: []manifest.App{listedApp("go", "Example Go 2", "go", "2"), listedApp("tool-1", "Example Tool 1", "tool", "1"), chess,
			listedApp("paint", "Example Paint 3", "paint", "3"), listedApp("mixer", "Example Mixer", "mixer", "1")},
		Settings: []manifest.PortableSetting{{AppID: "go", ModuleID: "apps.go", ID: "theme", SourceOS: "windows", Value: json.RawMessage(`"light"`)}},
	}, nil)
	kept := c.keep(path)
	want := &NotChecked{
		Sources:  []NotCheckedSource{{"msstore"}, {"winget"}},
		Apps:     []NotCheckedApp{{"winget", "Example.Tool", "Example Tool", "1"}, {"winget", "Example.Go", "Example Go", "1"}},
		NotKept:  []NotCheckedApp{{Source: "uninstall_list", Ref: "paint", Name: "Example Paint 3"}},
		Settings: []NotCheckedSettings{{SavedSettings{"apps.tool", "Example Tool"}, first.ID}},
	}
	if !reflect.DeepEqual(kept.NotChecked, want) {
		t.Errorf("notChecked = %+v\nwant         %+v", kept.NotChecked, want)
	}
	if listed := c.list().History[0].NotChecked; !reflect.DeepEqual(listed, want) {
		t.Errorf("the history has %+v", listed)
	}
	save := c.newest()
	var ids []string
	for _, app := range save.Apps {
		ids = append(ids, app.ID+" "+app.SeenSource)
	}
	if want := []string{"chess uninstall_list", "mixer uninstall_list", "tool winget", "go winget"}; !slices.Equal(ids, want) {
		t.Errorf("apps = %q, want %q", ids, want)
	}
	if !reflect.DeepEqual(save.LeftOut, []manifest.LeftOutApp{{Source: "winget", Ref: "Example.Paint", Name: "Example Paint 2.0", Key: "paint", Publisher: "Example"}}) {
		t.Errorf("left out: %+v", save.LeftOut)
	}
	if !slices.Equal(save.ReadSources, allOfWindows) {
		t.Errorf("readSources = %q", save.ReadSources)
	}
	if len(save.Settings) != 1 || save.Settings[0].AppID != "go" || string(save.Settings[0].Value) != `"light"` {
		t.Errorf("the settings that this save read are %+v", save.Settings)
	}
	if app := save.Apps[3]; app.Version != "1" || !savedAppOf(app).held() {
		t.Errorf("the hold of the person is lost: %+v", app)
	}
	if file, _ := manifest.LoadManifestOrBundle(path); len(file.Apps) != 5 {
		t.Error("the file of the person changed")
	}

	// The source answers again, and the settings are there.
	if kept = c.keep(c.file("third", 2, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{tool, golang, chess}}, map[string]string{"apps.tool": "two"})); kept.NotChecked != nil {
		t.Errorf("%+v", kept.NotChecked)
	}
}

// A kept save of an older version can have an address that no new save takes over. The app is named without it.
func TestKeepTakesOverNoAddressThatACaptureLeavesOut(t *testing.T) {
	c := newSavesComputer(t, "linux")
	flat := manifest.App{ID: "notes", Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Notes"}, SeenSource: "flatpak", SeenVersion: "1"}
	tool := manifest.App{ID: "tool", Refs: map[string]string{"linux": addressWithLogin}, SeenSource: "nix_user", SeenVersion: "1", DisplayName: "Tool"}
	c.keep(c.file("first", 0, saveContent{ReadSources: []string{"flatpak"}, Apps: []manifest.App{flat}}, nil))
	older, err := os.ReadFile(c.file("older", 0, saveContent{ReadSources: []string{"flatpak", "nix_user"}, Apps: []manifest.App{tool, flat}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	write(t, c.list().Newest.File, string(older)) // keep takes in no such file now
	kept := c.keep(c.file("second", 1, saveContent{ReadSources: []string{"flatpak"}, Apps: []manifest.App{flat}}, nil))
	if n := kept.NotChecked; n == nil || len(n.Apps) != 0 || !reflect.DeepEqual(n.NotKept, []NotCheckedApp{{Source: "nix_user", Name: "Tool"}}) {
		t.Errorf("%+v", kept.NotChecked)
	}
	if save := c.newest(); len(save.Apps) != 1 || save.Apps[0].ID != "notes" {
		t.Errorf("%+v", save.Apps)
	}
}

// The source of the damaged app answered, and named the others.
func TestKeepWhileAnAppCannotBeRead(t *testing.T) {
	c := newSavesComputer(t, "windows")
	tool, chess := wingetApp("Tool", "tool", "1"), listedApp("chess", "Example Chess 1.0", "chess", "1.0")
	paint := manifest.LeftOutApp{Source: "winget", Ref: "Example.Paint", Name: "Example Paint"}
	c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{tool, chess}, LeftOut: []manifest.LeftOutApp{paint}}, nil))
	kept := c.keep(c.file("second", 1, saveContent{ReadSources: allOfWindows, UnreadApps: []manifest.LeftOutApp{
		{Source: "uninstall_list", Ref: "chess"}, {Source: "winget", Ref: "Example.Paint"},
	}}, nil))
	if want := (&NotChecked{Apps: []NotCheckedApp{{"uninstall_list", "chess", "Example Chess 1.0", "1.0"}}}); !reflect.DeepEqual(kept.NotChecked, want) {
		t.Errorf("notChecked = %+v, want %+v", kept.NotChecked, want)
	}
	save := c.newest()
	if len(save.Apps) != 1 || save.Apps[0].ID != "chess" {
		t.Errorf("apps = %+v, want only the one that could not be read", save.Apps)
	}
	if len(save.LeftOut) != 1 || save.LeftOut[0].Ref != paint.Ref {
		t.Errorf("left out: %+v", save.LeftOut)
	}
}

// Two entries of the kept save can want one ID.
func TestAnAppThatComesAlongGetsAnIDOfItsOwn(t *testing.T) {
	c := newSavesComputer(t, "windows")
	c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{wingetApp("Go", "go", "1")}}, nil))
	other := listedApp("GO", "Another Go", "other", "1")
	other.Fingerprint.Publisher = "Other"
	c.keep(c.file("second", 1, saveContent{ReadSources: []string{"chocolatey", "uninstall_list"}, Apps: []manifest.App{other}}, nil))
	if apps := c.newest().Apps; len(apps) != 2 || apps[0].ID != "GO" || apps[1].ID != "go-2" || apps[1].Refs["windows"] != "Example.Go" {
		t.Errorf("%+v", apps)
	}
}

func TestKeepOnLinuxWhileTheDistributionFails(t *testing.T) {
	c := newSavesComputer(t, "linux")
	editor := manifest.App{ID: "editor", Refs: map[string]string{}, SeenSource: "dnf", SeenVersion: "1", Equivalents: map[string][]string{"dnf": {"editor"}}, DisplayName: "Editor"}
	flat := manifest.App{ID: "notes", Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Notes"}, SeenSource: "flatpak", SeenVersion: "1"}
	c.keep(c.file("first", 0, saveContent{ReadSources: []string{"dnf", "flatpak"}, Apps: []manifest.App{editor, flat},
		Inventory: map[string][]string{"dnf": {"editor", "kernel"}}, Sections: map[string]map[string]string{"dnf": {"editor": "apps"}}}, nil))
	kept := c.keep(c.file("second", 1, saveContent{ReadSources: []string{"flatpak"}, Apps: []manifest.App{flat}}, nil))
	if n := kept.NotChecked; n == nil || !reflect.DeepEqual(n.Sources, []NotCheckedSource{{"dnf"}}) || len(n.Apps) != 1 || n.Apps[0].Ref != "editor" {
		t.Fatalf("%+v", kept.NotChecked)
	}
	save := c.newest()
	if len(save.Apps) != 2 || !slices.Equal(save.SourceInventory["dnf"], []string{"editor", "kernel"}) || save.SourceInventorySections["dnf"]["editor"] != "apps" ||
		!slices.Equal(save.ReadSources, []string{"dnf", "flatpak"}) {
		t.Errorf("%+v", save)
	}
}

func TestSettingsThatCouldNotBeRead(t *testing.T) {
	c := newSavesComputer(t, "windows")
	apps := []manifest.App{wingetApp("Tool", "tool", "1")}
	save := func(unread ...string) saveContent {
		return saveContent{ReadSources: allOfWindows, Apps: apps, UnreadSettings: unread}
	}
	if kept := c.keep(c.file("a", 0, save("apps.tool"), nil)); kept.NotChecked != nil {
		t.Errorf("no save ever had them: %+v", kept.NotChecked)
	}
	first := c.keep(c.file("b", 1, save(), map[string]string{"apps.tool": "one", "apps.go": "one"}))
	want := func(kept KeptFile, savedIn string, modules ...string) {
		t.Helper()
		var got []string
		if kept.NotChecked != nil {
			for _, s := range kept.NotChecked.Settings {
				got = append(got, s.Module)
				if s.SavedIn != savedIn {
					t.Errorf("savedIn = %q, want %q", s.SavedIn, savedIn)
				}
			}
		}
		if !slices.Equal(got, modules) {
			t.Errorf("settings = %q, want %q", got, modules)
		}
	}
	want(c.keep(c.file("c", 2, save("apps.tool"), nil)), first.ID, "apps.tool") // apps.go was read, and is gone
	want(c.keep(c.file("d", 3, save(manifest.AllSettings), nil)), first.ID, "apps.tool")
	for hour := 4; hour < 9; hour++ { // the save that has them keeps its file
		want(c.keep(c.file(fmt.Sprint(hour), hour, save("apps.tool"), nil)), first.ID, "apps.tool")
	}
	want(c.keep(c.file("part", 9, save("apps.tool"), map[string]string{"apps.tool": "a part"})), first.ID, "apps.tool")
	list, _ := keptSavesFn().Read()
	i := slices.IndexFunc(list.Saves, func(s saves.Save) bool { return s.ID == first.ID })
	if err := os.Remove(keptSavesFn().Path(*list.Saves[i].File)); err != nil {
		t.Fatal(err)
	}
	want(c.keep(c.file("e", 10, save("apps.tool"), nil)), "", "apps.tool") // nobody has them, and they are still named
	want(c.keep(c.file("f", 11, save(), map[string]string{"apps.tool": "two"})), "")

	// A key that nobody can ever read is no news with each save.
	c.keep(c.file("g", 12, save("apps.go"), map[string]string{"apps.go": "a part"}))
	want(c.keep(c.file("h", 13, save("apps.go"), map[string]string{"apps.go": "a part"})), "")
}

func TestTheListOfSavesCannotBeUsed(t *testing.T) {
	c := newSavesComputer(t, "windows")
	file := func(hour int) string {
		return c.file(fmt.Sprint(hour), hour, saveContent{ReadSources: allOfWindows, Name: fmt.Sprint(hour)}, nil)
	}
	first := c.keep(file(0))
	index := filepath.Join(filepath.Dir(c.list().Newest.File), "index.json")
	good, _ := os.ReadFile(index)

	lock := packageManagerLockPathFn
	packageManagerLockPathFn = func() string { return "" }
	for _, flags := range []SavesFlags{{Subcommand: "keep", From: file(1)}, {Subcommand: "undo", ID: first.ID}} {
		if err := c.refused(flags, envelope.ErrManifestWriteFailed); err.Detail.(map[string]string)["reason"] != "lock_unavailable" {
			t.Errorf("%+v", err)
		}
	}
	c.list() // needs no lock
	packageManagerLockPathFn = lock

	write(t, index, strings.Replace(string(good), `"schemaVersion":1`, `"schemaVersion":9`, 1))
	c.refused(SavesFlags{Subcommand: "keep", From: file(1)}, envelope.ErrSchemaIncompatible)
	c.refused(SavesFlags{Subcommand: "undo", ID: first.ID}, envelope.ErrSchemaIncompatible)
	if len(c.list().History) != 1 {
		t.Error("the list of a newer version is not shown")
	}

	for name, damage := range map[string]func(){
		"damaged": func() { write(t, index, "{") },
		"missing": func() { _ = os.Remove(index) },
	} {
		damage()
		c.refused(SavesFlags{Subcommand: "list"}, envelope.ErrManifestParseError)
		c.refused(SavesFlags{Subcommand: "undo", ID: first.ID}, envelope.ErrManifestParseError)
		c.refused(SavesFlags{Subcommand: "keep", From: filepath.Join(c.folder, "none")}, envelope.ErrManifestNotFound)
		if kept := c.keep(file(2)); !kept.StartedOver || len(c.list().History) != 1 {
			t.Errorf("%s: %+v", name, kept)
		}
	}
}

func TestTheCopyCannotBeWritten(t *testing.T) {
	c := newSavesComputer(t, "windows")
	path := c.file("one", 0, saveContent{ReadSources: allOfWindows}, nil)
	folder := filepath.Dir(keptSavesFn().Path(saves.File{Name: "x"}))
	write(t, folder, "a file in the place of the folder")
	before, _ := os.ReadFile(path)
	if _, err := RunSaves(SavesFlags{Subcommand: "keep", From: path}); err == nil {
		t.Error("the save is kept nowhere, and the command says nothing")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the file of the person changed")
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	c.keep(path)
}

func TestUndoSaysWhatBecomesAnother(t *testing.T) {
	c := newSavesComputer(t, "windows")
	held := wingetApp("Go", "go", "1")
	held.Version = "1"
	tool, chess := wingetApp("Tool", "tool", "1"), listedApp("chess", "Example Chess", "chess", "1")
	first := c.keep(c.file("a", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{held, tool},
		LeftOut: []manifest.LeftOutApp{{Source: "uninstall_list", Ref: "chess", Publisher: "Example"}}}, map[string]string{"apps.go": "one", "apps.tool": "one"}))
	second := c.keep(c.file("b", 1, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{wingetApp("Go", "go", "2"), chess, wingetApp("New", "new", "1")}},
		map[string]string{"apps.go": "two", "apps.tool": "one"}))

	before := c.tree()
	undo := func(flags SavesFlags) *SavesUndo {
		t.Helper()
		flags.Subcommand = "undo"
		answer, err := RunSaves(flags)
		if err != nil {
			t.Fatalf("%+v: %+v", flags, err)
		}
		return answer.(*SavesUndo)
	}
	look := undo(SavesFlags{ID: second.ID, To: first.ID, DryRun: true})
	if !reflect.DeepEqual(c.tree(), before) || !look.DryRun || !look.Undone.Current || look.Undone.UndoneAt != nil {
		t.Errorf("the dry run changed something: %+v", look)
	}
	var got []string
	for _, change := range look.Changes {
		got = append(got, strings.TrimSpace(change.Change+" "+change.Name+" "+change.From+" "+change.To))
	}
	if want := []string{"moved Example Go 2 1", "held Example Go", "new Example Tool  1", "left_out Example Chess 1", "gone Example New 1"}; !slices.Equal(got, want) {
		t.Errorf("changes = %q, want %q", got, want)
	}
	if want := []SavedSettings{{"apps.go", "Example Go"}}; !reflect.DeepEqual(look.Settings, want) {
		t.Errorf("settings = %+v, want %+v", look.Settings, want)
	}

	c.refused(SavesFlags{Subcommand: "undo"}, envelope.ErrManifestValidationError)
	c.refused(SavesFlags{Subcommand: "undo", ID: first.ID, To: second.ID}, envelope.ErrSaveNotNewest)
	c.refused(SavesFlags{Subcommand: "undo", ID: second.ID, To: "none"}, envelope.ErrSaveNotKept)
	c.refused(SavesFlags{Subcommand: "undo", ID: second.ID, To: second.ID}, envelope.ErrSaveNotKept)
	c.refused(SavesFlags{Subcommand: "undo", ID: second.ID}, envelope.ErrSaveNotNewest) // one by hand
	c.refused(SavesFlags{Subcommand: "undo", ID: second.ID, DryRun: true}, envelope.ErrSaveNotNewest)

	done := undo(SavesFlags{ID: second.ID, To: first.ID})
	if !reflect.DeepEqual(done.Changes, look.Changes) || !reflect.DeepEqual(done.Settings, look.Settings) || done.Undone.UndoneAt == nil || !done.Undone.CanGoBack || done.Undone.Current ||
		done.Newest.ID != first.ID || c.list().Newest.ID != first.ID {
		t.Errorf("%+v", done)
	}

	// The change of an update goes back without --to, once.
	store := keptSavesFn()
	list, _ := store.Read()
	moved := saves.Change{Source: "winget", Ref: "Example.Go", Change: "moved", From: "1", To: "3"}
	list, err := store.Add(list, saves.NewSave{Kind: saves.Update, At: savesDay.Add(2 * time.Hour), File: c.file("u", 2, saveContent{ReadSources: allOfWindows,
		Apps: []manifest.App{wingetApp("Go", "go", "3")}}, nil), Changes: []saves.Change{moved}}, list.Notes)
	if err != nil {
		t.Fatal(err)
	}
	if entry := c.list().History[0]; !entry.CanUndo {
		t.Errorf("%+v", entry)
	}
	if done = undo(SavesFlags{ID: list.Current}); done.Newest.ID != first.ID || len(done.Changes) == 0 {
		t.Errorf("%+v", done)
	}
	c.refused(SavesFlags{Subcommand: "undo", ID: first.ID}, envelope.ErrSaveNotNewest)
	if stored, _ := store.Read(); len(stored.Notes.Blocked) != 1 {
		t.Errorf("the undone change does not wait: %+v", stored.Notes.Blocked)
	}
}

// A real capture has all that a kept save needs: a second one while Winget fails loses nothing.
func TestKeepWhatCaptureWrote(t *testing.T) {
	c := newSavesComputer(t, "windows")
	recordWindows(t, nil)
	first, _ := seenCapture(t, CaptureFlags{Exclude: "vendor-player"})
	first = captureOutputPathForTest(first)
	c.keep(first)
	before := keptContent(c.newest())
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second))) // the time of a save has whole seconds

	recordWindows(t, map[string]error{"winget": errors.New("no answer")})
	second, _ := seenCapture(t, CaptureFlags{})
	kept := c.keep(captureOutputPathForTest(second))
	if kept.NotChecked == nil || !reflect.DeepEqual(kept.NotChecked.Sources, []NotCheckedSource{{"winget"}}) {
		t.Fatalf("%+v", kept)
	}
	names := func(apps []keep.App) (names []string) {
		for _, app := range apps {
			names = append(names, app.Source+" "+app.Ref)
		}
		slices.Sort(names)
		return names
	}
	after := keptContent(c.newest())
	if !slices.Equal(names(after.Apps), names(before.Apps)) || !slices.Equal(names(after.LeftOut), names(before.LeftOut)) {
		t.Errorf("the save had %q without %q, and has %q without %q", names(before.Apps), names(before.LeftOut), names(after.Apps), names(after.LeftOut))
	}
	if n := kept.NotChecked.NotKept; len(n) != 1 || n[0].Ref != "Player_is1" { // Winget knows it as an app that the person left out
		t.Errorf("notKept = %+v", n)
	}

	for name, flags := range map[string]CaptureFlags{"share": {Share: true}, "portable": {Portable: true}, "sanitize": {Sanitize: true}} {
		flags.Only = "vendor-player"
		recordWindows(t, nil)
		file, _ := seenCapture(t, flags)
		t.Run(name, func(t *testing.T) {
			c.refused(SavesFlags{Subcommand: "keep", From: captureOutputPathForTest(file)}, envelope.ErrManifestValidationError)
		})
	}
}

// The sequences of internal/saves test the rules on lists of apps. Here the same rules work on files:
// for generated saves, the kept file has exactly what the rules say, and says it in the same words.
func TestAKeptFileHasWhatTheRulesSay(t *testing.T) {
	c := newSavesComputer(t, "windows")
	random := rand.New(rand.NewSource(1))
	merged := 0
	for run := range 60 {
		failed := map[string]bool{}
		for _, source := range []string{"winget", "chocolatey", "msstore"} {
			failed[source] = random.Intn(3) == 0
		}
		content := func(failed map[string]bool) (save saveContent) {
			for _, source := range allOfWindows {
				if !failed[source] {
					save.ReadSources = append(save.ReadSources, source)
				}
			}
			for n := range 7 {
				version, key := fmt.Sprint(1+random.Intn(3)), fmt.Sprintf("k%d-%d", n, random.Intn(2))
				source := []string{"winget", "chocolatey", "uninstall_list", "winget", "msstore", "uninstall_list", "chocolatey"}[n]
				ref := fmt.Sprintf("Example.%d", n)
				app := manifest.App{ID: fmt.Sprintf("app%d", n), Refs: map[string]string{"windows": ref}, Driver: "winget", DisplayName: fmt.Sprintf("Example %c %s", 'a'+n, version),
					SeenSource: source, SeenVersion: version, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: "Example", Version: version}}
				switch {
				case source == "chocolatey":
					app.Driver = "chocolatey"
				case source == "msstore":
					app.Source = "msstore"
				case source == "uninstall_list" || failed[source]:
					app.SeenSource, app.Driver, app.Refs = "uninstall_list", "", map[string]string{}
				}
				if failed[source] {
					app.SeenSource, app.Driver, app.Source, app.Refs = "uninstall_list", "", "", map[string]string{}
				}
				switch random.Intn(5) {
				case 0: // not on the computer
				case 1:
					save.LeftOut = append(save.LeftOut, leftOutEntry(savedAppOf(app).capturedApp))
				default:
					save.Apps = append(save.Apps, app)
				}
			}
			return save
		}
		first := content(nil)
		c.keep(c.file("first", 2*run, first, nil))
		base := keptContent(c.newest())
		second := content(failed)
		failed["winget"], failed["chocolatey"] = !slices.Contains(second.ReadSources, "winget"), !slices.Contains(second.ReadSources, "chocolatey")
		file := keptContent(second.manifest())
		rules := keep.ByHand(file, base, base.LeftOut, failed)
		kept := c.keep(c.file("second", 2*run+1, second, nil))

		want := keep.Content{}
		for _, app := range rules.LeftOut { // a save has its version only when the name alone does not say it
			version := versionOfName(app.Name, app.Version)
			want.LeftOut = append(want.LeftOut, keep.App{Source: app.Source, Ref: app.Ref, Key: app.Key, Publisher: app.Publisher, Name: app.Name, Title: keep.Title(app.Name, version), Install: app.Install, Version: version})
		}
		for i, app := range file.Apps {
			if !slices.Contains(rules.Drop, i) {
				want.Apps = append(want.Apps, app)
			}
		}
		for _, n := range rules.Take {
			want.Apps, merged = append(want.Apps, base.Apps[n]), merged+1
		}
		got := keptContent(c.newest())
		waits := func(app, mayBe keep.App) string {
			return app.Source + ":" + app.Ref + " can be " + mayBe.Source + ":" + mayBe.Ref
		}
		var waiting, wantWaiting []string
		for _, w := range got.Waiting {
			waiting = append(waiting, waits(w.App, w.MayBe))
		}
		for _, w := range rules.Wait { // the first save has no app that waits, and neither has the file
			wantWaiting = append(wantWaiting, waits(base.Apps[w.At], w.MayBe))
		}
		slices.Sort(waiting)
		slices.Sort(wantWaiting)
		if !slices.Equal(waiting, wantWaiting) || len(kept.NotSaved) != len(rules.Wait) {
			t.Errorf("run %d, failed %v: %q wait and the answer names %+v, want %q", run, failed, waiting, kept.NotSaved, wantWaiting)
		}
		got.Waiting = nil
		order := func(a, b keep.App) int { return strings.Compare(a.Source+a.Ref+a.Key, b.Source+b.Ref+b.Key) }
		for _, apps := range [][]keep.App{want.Apps, want.LeftOut, got.Apps, got.LeftOut} {
			slices.SortFunc(apps, order)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			for i := range max(len(got.Apps), len(got.LeftOut), len(want.Apps), len(want.LeftOut)) {
				for _, apps := range [][2][]keep.App{{got.Apps, want.Apps}, {got.LeftOut, want.LeftOut}} {
					if a, b := fmt.Sprintf("%+v", apps[0][min(i, len(apps[0])):min(i+1, len(apps[0]))]), fmt.Sprintf("%+v", apps[1][min(i, len(apps[1])):min(i+1, len(apps[1]))]); a != b {
						t.Errorf("run %d, failed %v:\ngot  %s\nwant %s", run, failed, a, b)
					}
				}
			}
			t.FailNow()
		}
		named := 0
		if kept.NotChecked != nil {
			named = len(kept.NotChecked.NotKept)
		}
		if named != len(rules.NotKept) {
			t.Errorf("run %d: %d entries are named, want %d", run, named, len(rules.NotKept))
		}
	}
	if merged < 20 {
		t.Errorf("only %d apps came along", merged)
	}
}

// The next reading compares the name of a left-out app, so an ID must not look like one.
func TestALeftOutAppWithoutANameHasNone(t *testing.T) {
	newSavesComputer(t, "windows")
	app := manifest.App{ID: "example-paint", Refs: map[string]string{"windows": "Example.Paint"}, SeenSource: "winget"}
	want := manifest.LeftOutApp{Source: "winget", Ref: "Example.Paint"}
	if got := leftOutOf(keepApp(app)); !reflect.DeepEqual(got, want) {
		t.Errorf("left out = %+v, want %+v", got, want)
	}
	app.DisplayName, want.Name = "Example Paint 2.0", "Example Paint 2.0"
	if got := leftOutOf(keepApp(app)); !reflect.DeepEqual(got, want) {
		t.Errorf("left out = %+v, want %+v", got, want)
	}
	// One number alone can be part of the name, so the record says that it is the version.
	app.DisplayName, app.SeenVersion = "Example Paint 2", "2"
	want.Name, want.Version = "Example Paint 2", "2"
	if got := leftOutOf(keepApp(app)); !reflect.DeepEqual(got, want) {
		t.Errorf("left out = %+v, want %+v", got, want)
	}
	if got := keptContent(&manifest.Manifest{CaptureRecord: manifest.CaptureRecord{LeftOut: []manifest.LeftOutApp{want}}}).LeftOut[0].Title; got != "example paint" {
		t.Errorf("the next reading looks for %q", got)
	}
}
