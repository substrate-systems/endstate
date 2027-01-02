// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// optionOf says for each option of a command which field of its flags it sets. The parser of
// the program has the same test data, so both read a command alike.
var optionOf = map[string]struct {
	field string
	value bool
}{
	"--manifest": {"Manifest", true}, "--from": {"From", true}, "--choices": {"Choices", true}, "--only": {"Only", true}, "--install-added": {"InstallAdded", true},
	"--restore-filter": {"RestoreFilter", true}, "--restore-target": {"RestoreTargets", true}, "--export": {"Export", true},
	"--expect-manifest-hash": {"ExpectManifestHash", true}, "--events": {"Events", true}, "--target": {"Target", true},
	"--run-id": {"RunID", true}, "--remove-apps": {"RemoveApps", true}, "--out": {"Out", true}, "--exclude": {"Exclude", true}, "--name": {"Name", true},
	"--enable-restore": {"EnableRestore", false}, "--no-restore": {"NoRestore", false}, "--dry-run": {"DryRun", false},
	"--confirm": {"Confirm", false}, "--prune": {"Prune", false}, "--repin": {"Repin", false}, "--show-left-out": {"ShowLeftOut", false},
	"--bootstrap-backends": {"BootstrapBackends", false}, "--no-bootstrap": {"NoBootstrap", false}, "--also": {"Also", true}, "--all": {"All", false},
	"--portable": {"Portable", false}, "--sanitize": {"Sanitize", false}, "--pin": {"Pin", false}, "--share": {"Share", false}, "--update": {"Update", false},
}

// read puts the options of words into flags.
func read(words []string, flags any) error {
	fields := map[string]any{}
	leftOut := slices.Contains(words, "--show-left-out")
	for i := 0; i < len(words); i++ {
		name, value, joined := strings.Cut(words[i], "=")
		option, ok := optionOf[name]
		switch {
		case !ok:
			return fmt.Errorf("no option %q", words[i])
		case !option.value:
			fields[option.field] = true
			continue
		case !joined:
			if i++; i == len(words) || strings.HasPrefix(words[i], "-") {
				return fmt.Errorf("%s has no value", name)
			}
			value = words[i]
		}
		if value == "," && leftOut {
			value = NoIDs
		}
		if option.field == "RestoreTargets" {
			all, _ := fields[option.field].([]string)
			fields[option.field] = append(all, value)
		} else if earlier, ok := fields[option.field].(string); ok && option.field == "Exclude" {
			fields[option.field] = earlier + "," + value
		} else {
			fields[option.field] = value
		}
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(flags)
}

// optionLines is the shared test data: each command with all of its options, and its flags.
func optionLines(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile("testdata/command-options.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestTheOptionsAreReadAsTheProgramReadsThem ties the reader above to the parser: the test of
// that name in cmd/endstate has the same lines.
func TestTheOptionsAreReadAsTheProgramReadsThem(t *testing.T) {
	flags := map[string]any{"plan": &PlanFlags{}, "apply": &ApplyFlags{}, "rebuild": &RebuildFlags{}, "restore": &RestoreFlags{},
		"verify": &VerifyFlags{}, "capture": &CaptureFlags{}, "rollback": &RollbackFlags{}, "revert": &RevertFlags{}, "extract-settings": &ExtractSettingsFlags{}}
	lines := optionLines(t)
	if len(lines) != len(flags) {
		t.Errorf("the test data has %d commands, want %d", len(lines), len(flags))
	}
	seen := map[string]bool{}
	for line, want := range lines {
		words := strings.Fields(line)
		if err := read(words[1:], flags[words[0]]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		for _, word := range words {
			name, _, _ := strings.Cut(word, "=")
			seen[name] = true
		}
		got, _ := json.Marshal(flags[words[0]])
		var a, b any
		if json.Unmarshal(got, &a) != nil || json.Unmarshal(want, &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s\ngives %s\nwant  %s", line, got, want)
		}
	}
	for name := range optionOf {
		if !seen[name] {
			t.Errorf("the test data has no %s", name)
		}
	}
}

// typedRun does what the program does with words.
func typedRun(words ...string) (result any, envErr *envelope.Error, err error) {
	runs := map[string]func([]string){
		"plan": func(w []string) {
			var f PlanFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunPlan(f)
			}
		},
		"apply": func(w []string) {
			var f ApplyFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunApply(f)
			}
		},
		"rebuild": func(w []string) {
			var f RebuildFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunRebuild(f)
			}
		},
		"restore": func(w []string) {
			var f RestoreFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunRestore(f)
			}
		},
		"verify": func(w []string) {
			var f VerifyFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunVerify(f)
			}
		},
		"capture": func(w []string) {
			var f CaptureFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunCapture(f)
			}
		},
		"rollback": func(w []string) {
			var f RollbackFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunRollback(f)
			}
		},
		"revert": func(w []string) {
			var f RevertFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunRevert(f)
			}
		},
		"extract-settings": func(w []string) {
			var f ExtractSettingsFlags
			if err = read(w, &f); err == nil {
				result, envErr = RunExtractSettings(f)
				err = os.RemoveAll(f.Out) // the next one of the test needs a new folder too
			}
		},
	}
	run := runs[words[0]]
	if run == nil {
		return nil, nil, fmt.Errorf("no command %q", words[0])
	}
	run(words[1:])
	return result, envErr, err
}

// box is a computer with stand-ins for its package managers: an app that is there, one more
// that no setup names, and three files that a restore can write.
type box struct {
	nix, ready bool // Nix instead of the lanes of Windows, and whether it is set up
	dir        string
	apps       map[string]string
	earlier    []map[string]string // the generations of Nix
	broken     map[string]bool     // cannot be installed
	gone       string              // goes away when it was installed
}

const boxSetup = "my setup's.jsonc"

func (b *box) path(name string) string { return filepath.Join(b.dir, name) }

func boxPackage(name string) string { return "Example." + strings.ToUpper(name[:1]) + name[1:] }

func boxName(ref string) string {
	ref = ref[strings.LastIndexAny(ref, "#.")+1:]
	return strings.ToLower(ref)
}

var boxApps = []string{"tool", "other", "here"}

// The worlds of a box: the package lanes of Windows with a setup of Windows, Nix with one of
// Linux, and Nix with one of Windows.
const (
	boxLanes    = "windows"
	boxOwnNix   = "nix"
	boxOtherNix = "nix with a setup of windows"
)

func newBox(t *testing.T, world, outcome string) *box {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "box")
	if err != nil {
		t.Fatal(err)
	}
	nix := world != boxLanes
	b := &box{nix: nix, ready: outcome != "needs a setup" && outcome != "needs a person", dir: dir, apps: map[string]string{"here": "1", "extra": "1"}, broken: map[string]bool{}}
	b.earlier = []map[string]string{maps.Clone(b.apps)}
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(b.path(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b.path(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var apps, entries []string
	for _, name := range boxApps {
		version := ""
		if name == "here" && !nix {
			version = `,"version":"2"`
		}
		system, ref := "windows", boxPackage(name)
		if world == boxOwnNix {
			system, ref = "linux", name
		}
		apps = append(apps, fmt.Sprintf(`{"id":%q,"refs":{%q:%q}%s}`, name, system, ref, version))
		entries = append(entries, fmt.Sprintf(`{"type":"copy","source":"./files/%s","target":%q,"backup":true,"fromModule":"apps.%s"}`, name, b.path("home/"+name), name))
		write("root/modules/apps/"+name+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":"%[1]s","sensitivity":"none","matches":{"winget":[%[2]q]},"verify":[],"restore":[%[3]s],"capture":{"files":[]},
  "platforms":{"linux":{"class":"exact","install":{"ref":"%[1]s"},"restore":[%[3]s]},"darwin":{"class":"exact","install":{"ref":"%[1]s"},"restore":[%[3]s]},"windows":{"class":"exact","install":{"driver":"winget","ref":%[2]q}}}}`,
			name, boxPackage(name), fmt.Sprintf(`{"type":"copy","source":"./files/%s","target":%q}`, name, b.path("home/"+name))))
		write("files/"+name, name+" of the setup")
		write("exported/files/"+name, name+" of the export")
	}
	write("home/here", "here of the person")
	target, from, other := "windows", "windows", "winget:Example.Other"
	if nix {
		target = "linux"
	}
	if world == boxOwnNix {
		from, other = "linux", modules.PackageIdentity("linux", "", "other")
	}
	write("choices.json", `{"version":1,"target":"`+target+`","apps":{"`+other+`":{"skip":true}}}`)
	write(boxSetup, `{"version":1,"name":"boxed","captureOs":"`+from+`","apps":[`+strings.Join(apps, ",")+`],"restore":[`+strings.Join(entries, ",")+`]}`)
	switch outcome {
	case "part":
		b.broken["other"] = true
		_ = os.Remove(b.path("files/other"))
		_ = os.Remove(b.path("exported/files/other"))
	case "failure":
		for _, name := range boxApps {
			b.broken[name] = true
			_ = os.Remove(b.path("files/" + name))
			_ = os.Remove(b.path("exported/files/" + name))
		}
	case "no history":
		write("root/state/generations", "in the way")
	}
	t.Setenv("ENDSTATE_ROOT", b.path("root"))
	b.connect(outcome == "needs a person")
	return b
}

// heal repairs what made the first run fail.
func (b *box) heal() {
	b.broken = map[string]bool{}
	for _, name := range boxApps {
		_ = os.WriteFile(b.path("files/"+name), []byte(name+" of the setup"), 0o644)
		_ = os.WriteFile(b.path("exported/files/"+name), []byte(name+" of the export"), 0o644)
	}
	if info, err := os.Stat(b.path("root/state/generations")); err == nil && !info.IsDir() {
		_ = os.Remove(b.path("root/state/generations"))
	}
	if b.nix {
		b.connect(false)
	}
}

// connect makes the engine see the box.
func (b *box) connect(byHand bool) {
	lanes := func(name string) (driver.Driver, error) {
		if name = strings.ToLower(name); name == "winget" && !b.nix {
			return &boxDriver{b}, nil
		}
		return nil, ErrUnsupportedDriver
	}
	newNamedDriverFn, rollbackDriverFn = lanes, lanes
	newDriverFn = func() (driver.Driver, error) { return lanes("winget") }
	newBrewDriverFn = func() (driver.Driver, error) { return nil, ErrNoBrewDriver }
	newFlatpakDriverFn = func() (driver.Driver, error) { return nil, errNoFlatpakDriver }
	newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: distro.DNF} }
	goos := "windows"
	if b.nix {
		goos = "linux"
	}
	hostOSFn = func() string { return goos }
	captureGOOSFn = hostOSFn
	newRealizerFn = func() (realizer.Realizer, error) {
		if !b.nix {
			return nil, ErrNoRealizer
		}
		return &boxNix{b}, nil
	}
	resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
		if b.broken["other"] && (name == "chocolatey" || b.broken["here"]) { // one source, or all of them
			return fakeInstalledEnumerator{err: errors.New("no answer")}, nil
		}
		var there []driver.InstalledPackage
		for app, version := range b.apps {
			if name == "winget" {
				there = append(there, driver.InstalledPackage{Ref: boxPackage(app), DisplayName: app, Version: version})
			}
		}
		return fakeInstalledEnumerator{packages: there}, nil
	}
	bootstrapBackendsFn = realEnsureBackends
	newBootstrapperFn = func() *bootstrap.Bootstrapper {
		there := func(k bootstrap.Backend) (bool, error) { return b.ready && b.nix, nil }
		return &bootstrap.Bootstrapper{Detect: there, Verify: there,
			Install: func(bootstrap.Backend) error { b.ready = true; return nil },
			NixSetup: func() bootstrap.Setup {
				return bootstrap.Setup{Command: "engine-setup", TerminalCommand: "sudo engine-setup", NeedsTerminal: byHand}
			}}
	}
}

type boxDriver struct{ b *box }

func (d *boxDriver) Name() string { return "winget" }
func (d *boxDriver) Detect(ref string) (bool, string, error) {
	_, there := d.b.apps[boxName(ref)]
	return there, ref, nil
}
func (d *boxDriver) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	all := map[string]driver.DetectResult{}
	for _, ref := range refs {
		version, there := d.b.apps[boxName(ref)]
		all[ref] = driver.DetectResult{Installed: there, DisplayName: ref, Version: version}
	}
	return all, nil
}
func (d *boxDriver) Install(ref string) (*driver.InstallResult, error) {
	return d.InstallVersion(ref, "1")
}
func (d *boxDriver) InstallVersion(ref, version string) (*driver.InstallResult, error) {
	if d.b.broken[boxName(ref)] {
		return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed, Message: "no luck"}, nil
	}
	if boxName(ref) != d.b.gone {
		d.b.apps[boxName(ref)] = version
	}
	return &driver.InstallResult{Status: driver.StatusInstalled}, nil
}
func (d *boxDriver) ReinstallVersion(ref, version string) (*driver.InstallResult, error) {
	return d.InstallVersion(ref, version)
}
func (d *boxDriver) Uninstall(ref string) (*driver.UninstallResult, error) {
	if _, there := d.b.apps[boxName(ref)]; !there {
		return &driver.UninstallResult{Status: driver.StatusAbsent}, nil
	}
	delete(d.b.apps, boxName(ref))
	return &driver.UninstallResult{Status: driver.StatusUninstalled}, nil
}

type boxNix struct{ b *box }

func (n *boxNix) Name() string { return "nix" }
func (n *boxNix) set() realizer.Set {
	set := realizer.Set{Generation: len(n.b.earlier), Elements: map[string]realizer.Element{}}
	for name := range n.b.apps {
		set.Elements[name] = realizer.Element{Name: name, AttrPath: "legacyPackages.x86_64-linux." + name}
	}
	return set
}
func (n *boxNix) silent() error {
	if n.b.ready {
		return nil
	}
	return &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "daemon"}
}
func (n *boxNix) Current() (realizer.Set, error) { return n.set(), n.silent() }
func (n *boxNix) Plan(desired []realizer.Installable) (diff realizer.Diff, err error) {
	for _, one := range desired {
		if _, there := n.b.apps[boxName(one.Ref)]; there {
			diff.Present = append(diff.Present, one)
		} else {
			diff.ToAdd = append(diff.ToAdd, one)
		}
	}
	return diff, n.silent()
}
func (n *boxNix) change(change func()) realizer.Result {
	from := len(n.b.earlier)
	change()
	n.b.earlier = append(n.b.earlier, maps.Clone(n.b.apps))
	return realizer.Result{Advanced: true, FromGeneration: from, ToGeneration: from + 1, After: n.set()}
}
func (n *boxNix) Realize(add []realizer.Installable) (realizer.Result, error) {
	failed := map[int]realizer.ItemFailure{}
	reason := &realizer.Error{Code: envelope.ErrInstallFailed, Subcode: "network", Raw: "no luck"}
	for i, one := range add {
		if n.b.broken[boxName(one.Ref)] {
			failed[i] = realizer.ItemFailure{Err: reason}
		}
	}
	if len(failed) == len(add) {
		return realizer.Result{FromGeneration: len(n.b.earlier), ToGeneration: len(n.b.earlier), After: n.set(), Err: reason}, nil
	}
	result := n.change(func() {
		for i, one := range add {
			if _, no := failed[i]; !no && boxName(one.Ref) != n.b.gone {
				n.b.apps[boxName(one.Ref)] = "1"
			}
		}
	})
	result.Failed = failed
	return result, nil
}
func (n *boxNix) Remove(names []string) (realizer.Result, error) {
	return n.change(func() {
		for _, name := range names {
			delete(n.b.apps, name)
		}
	}), nil
}
func (n *boxNix) Capabilities() provision.Capabilities {
	return provision.Capabilities{AtomicSet: true, NativeRollback: true}
}
func (n *boxNix) Rollback(to int) error {
	if to == -1 { // the one before
		to = len(n.b.earlier) - 1
	}
	n.change(func() { n.b.apps = maps.Clone(n.b.earlier[to-1]) })
	return nil
}

// boxState is what a person finds on the box.
type boxState struct{ apps, files map[string]string }

func (b *box) look() boxState {
	files := map[string]string{}
	for _, name := range boxApps {
		if text, err := os.ReadFile(b.path("home/" + name)); err == nil {
			files[name] = string(text)
		}
	}
	return boxState{maps.Clone(b.apps), files}
}

func (s boxState) same(other boxState) bool {
	return maps.Equal(s.apps, other.apps) && maps.Equal(s.files, other.files)
}

// shellWords are the words that the shell reads in line.
func shellWords(t *testing.T, line string) []string {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", `endstate() { printf '%s\0' "$@"; }; `+line).Output()
	if err != nil {
		t.Fatalf("the shell does not read %s: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

type printedCommand struct{ sentence, line string }

var printedCommandLine = regexp.MustCompile(`^(?:(.*): | +)(endstate .*)$`)

func printedCommands(text string) (all []printedCommand) {
	for _, line := range strings.Split(text, "\n") {
		if m := printedCommandLine.FindStringSubmatch(line); m != nil {
			all = append(all, printedCommand{m[1], m[2]})
		}
	}
	return all
}

// lookedAt are the apps that a result is about.
func lookedAt(result any) (ids []string) {
	switch r := result.(type) {
	case *ApplyResult:
		for _, a := range r.Actions {
			if a.Selected == nil || *a.Selected {
				ids = append(ids, a.ID)
			}
		}
	case *PlanResult:
		for _, a := range r.Actions {
			if a.Selected == nil || *a.Selected {
				ids = append(ids, a.ID)
			}
		}
	case *CaptureResult:
		for _, a := range r.AppsIncluded {
			ids = append(ids, a.ManifestID)
		}
	case *VerifyResult:
		for _, v := range r.Results {
			if v.Type == "app" {
				ids = append(ids, v.ID)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

func drop(words []string, names ...string) (rest []string) {
	for i := 0; i < len(words); i++ {
		if slices.Contains(names, words[i]) {
			if optionOf[words[i]].value {
				i++
			}
			continue
		}
		rest = append(rest, words[i])
	}
	return rest
}

func plus(words []string, names ...string) []string {
	words = slices.Clone(words)
	for _, name := range names {
		if !slices.Contains(words, name) {
			words = append(words, name)
		}
	}
	return words
}

// keepBoxSeams puts back what box.connect replaces, and gives an empty home.
func keepBoxSeams(t *testing.T) {
	t.Helper()
	named, rolled, first, brew, flatpak, host := newNamedDriverFn, rollbackDriverFn, newDriverFn, newBrewDriverFn, newFlatpakDriverFn, newHostPackagesFn
	goos, captured, nix, setup, strap, off, list := hostOSFn, captureGOOSFn, newRealizerFn, bootstrapBackendsFn, newBootstrapperFn, hostPlacementOff, resolveCaptureEnumeratorFn
	t.Cleanup(func() {
		newNamedDriverFn, rollbackDriverFn, newDriverFn, newBrewDriverFn, newFlatpakDriverFn, newHostPackagesFn = named, rolled, first, brew, flatpak, host
		hostOSFn, captureGOOSFn, newRealizerFn, bootstrapBackendsFn, newBootstrapperFn, hostPlacementOff, resolveCaptureEnumeratorFn = goos, captured, nix, setup, strap, off, list
	})
	hostPlacementOff = false
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
}

// TestEachPrintedCommandDoesWhatItsLineSays runs each command with each of its options alone
// and in pairs, on a box where all, a part or nothing works, then each command that its text
// prints, exactly as printed, and compares the box. A usual run does each option alone
// everywhere, --prune with --confirm too, and each other pair in one place of five, but not where
// the setup is of another system. ENDSTATE_ALL_OPTION_SETS=1 does all of them.
func TestEachPrintedCommandDoesWhatItsLineSays(t *testing.T) {
	keepBoxSeams(t)

	options := map[string][]string{
		"plan": {"--choices CHOICES", "--only tool", "--restore-filter apps.tool", "--show-left-out", "--events jsonl"},
		"apply": {"--choices CHOICES", "--only tool", "--enable-restore", "--restore-filter apps.tool", "--restore-target no=one", "--export EXPORT", "--prune",
			"--repin", "--confirm", "--bootstrap-backends", "--no-bootstrap", "--expect-manifest-hash HASH", "--events jsonl"},
		"rebuild": {"--choices CHOICES", "--only tool", "--no-restore", "--restore-filter apps.tool", "--restore-target no=one", "--confirm",
			"--bootstrap-backends", "--no-bootstrap", "--events jsonl"},
		"restore": {"--enable-restore", "--restore-filter apps.tool", "--restore-target no=one", "--export EXPORT", "--events jsonl"},
		"capture": {"--out OUT", "--name mine", "--only tool", "--exclude here", "--manifest SETUP --update", "--share", "--pin", "--portable", "--sanitize", "--events jsonl"},
		"verify":  {"--choices CHOICES", "--only tool", "--restore-filter apps.tool", "--no-restore", "--events jsonl"},
	}
	sets, silent, ran, wrong := 0, 0, 0, 0
	kinds := map[string]int{}
	shown := map[string]int{}
	for _, world := range []string{boxLanes, boxOwnNix, boxOtherNix} {
		for _, command := range slices.Sorted(maps.Keys(options)) {
			if command == "capture" && world != boxLanes {
				continue // the same text; the box has no lists of Nix
			}
			outcomes := []string{"success", "part", "failure"}
			if command == "apply" || command == "rebuild" {
				outcomes = append(outcomes, "no history")
			}
			if world != boxLanes && command != "restore" {
				outcomes = append(outcomes, "needs a setup", "needs a person")
			}
			chosen := []string{""}
			for i, one := range options[command] {
				chosen = append(chosen, one)
				for _, two := range options[command][i+1:] {
					chosen = append(chosen, one+" "+two)
				}
			}
			place, every := 0, 5
			if len(outcomes) < 5 {
				every = len(outcomes)
			}
			if os.Getenv("ENDSTATE_ALL_OPTION_SETS") != "" {
				every = 1
			}
			for _, outcome := range outcomes {
				for _, preview := range []bool{false, true} {
					if preview && (command == "plan" || command == "verify" || command == "capture" || outcome == "no history") {
						continue
					}
					place++
					for i, set := range chosen {
						if pair := strings.Count(set, "--") > 1; pair && set != "--prune --confirm" && ((place+i)%every != 0 || world == boxOtherNix && every > 1) {
							continue
						}
						sets++
						c := boxCase{world: world, outcome: outcome, command: command, options: strings.Fields(set)}
						if preview {
							c.options = append(c.options, "--dry-run")
						}
						first := c.run(t)
						text := first.text
						if text == "" {
							silent++
							first.drop()
							continue
						}
						for i, printed := range printedCommands(text) {
							ran++
							if i > 0 {
								first.drop()
								first = c.run(t)
							}
							problem, kind := c.follow(t, first, i)
							kinds[kind]++
							if problem != "" {
								wrong++
								if shown[kind+printed.sentence]++; shown[kind+printed.sentence] <= 3 {
									t.Errorf("%v, line %q\n%s\nof the text\n%s", c, printed.line, problem, text)
								}
							}
						}
						first.drop()
					}
				}
			}
		}
	}
	t.Logf("option sets: %d (%d refused before a result), printed commands that ran: %d, wrong: %d, kinds: %v", sets, silent, ran, wrong, kinds)
	if ran < sets/2 {
		t.Errorf("only %d commands ran for %d option sets", ran, sets)
	}
}

type boxCase struct {
	world, outcome, command string
	options                 []string
}

func (c boxCase) words(b *box) []string {
	words := []string{c.command, "--manifest", b.path(boxSetup)}
	switch c.command {
	case "rebuild":
		words[1] = "--from"
	case "capture":
		words = words[:1]
	}
	for _, option := range c.options {
		switch option {
		case "CHOICES":
			option = b.path("choices.json")
		case "SETUP":
			option = b.path(boxSetup)
		case "OUT":
			option = b.path("the save.jsonc")
		case "EXPORT":
			option = b.path("exported")
		case "HASH":
			if setup, err := loadManifest(b.path(boxSetup)); err == nil {
				option = setup.Hash
			}
		}
		words = append(words, option)
	}
	return words
}

// boxRun is a case that ran, with the box that it leaves.
type boxRun struct {
	*box
	before boxState
	result any
	text   string // "" when the command had no result
}

func (r boxRun) drop() { _ = os.RemoveAll(r.dir) }

// run does the case on a new box.
func (c boxCase) run(t *testing.T) boxRun {
	t.Helper()
	b := newBox(t, c.world, c.outcome)
	before := b.look()
	result, envErr, err := typedRun(c.words(b)...)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		if after := b.look(); !after.same(before) {
			t.Errorf("%v changed the computer and gives no result: %+v", c, envErr)
		}
		return boxRun{b, before, nil, ""}
	}
	text := Text(result, envErr != nil)
	c.checkUndo(t, before, b.look(), text)
	return boxRun{b, before, result, text}
}

// checkUndo finds a change that the text does not help to undo.
func (c boxCase) checkUndo(t *testing.T, before, after boxState, text string) {
	t.Helper()
	added := false
	for name := range after.apps {
		_, there := before.apps[name]
		added = added || !there
	}
	if added && !strings.Contains(text, "endstate rollback") && !strings.Contains(text, "remove them yourself") {
		t.Errorf("%v: nothing says how to undo the installs:\n%s", c, text)
	}
	if !maps.Equal(before.files, after.files) != strings.Contains(text, "endstate revert") {
		t.Errorf("%v: files %v, then %v, and the text says of revert\n%s", c, before.files, after.files, text)
	}
}

var ideals = map[string]boxState{}

// ideal is the box after words on one where everything works.
func (c boxCase) ideal(t *testing.T, current *box, change func(words []string) []string) boxState {
	t.Helper()
	outcome := c.outcome
	if outcome != "needs a setup" && outcome != "needs a person" {
		outcome = "success"
	}
	// The key ignores the box directory. Only a cache miss needs a fresh computer.
	words := change(c.words(current))
	key := fmt.Sprint(c.world, outcome, "\x00") + strings.ReplaceAll(strings.Join(words, "\x00"), current.dir, "")
	if known, ok := ideals[key]; ok {
		return boxState{maps.Clone(known.apps), known.files}
	}
	b := newBox(t, c.world, outcome)
	if outcome == "needs a person" {
		b.ready = true
	}
	defer boxRun{box: b}.drop()
	words = change(c.words(b))
	if _, _, err := typedRun(words...); err != nil {
		t.Fatal(err)
	}
	ideals[key] = b.look()
	return b.look()
}

// filterOf gives the settings that the options choose.
func filterOf(words []string) string {
	if i := slices.Index(words, "--restore-filter"); i >= 0 && i+1 < len(words) {
		return words[i+1]
	}
	return ""
}

// lockAsPrinted locks the save that a line names, as a person with a password does, and opens the copy again.
func lockAsPrinted(t *testing.T, words []string) (problem string) {
	t.Helper()
	if len(words) != 4 || words[0] != "--from" || words[2] != "--out" {
		return fmt.Sprintf("it has the options %q", words)
	}
	save, err := os.ReadFile(words[1])
	if err != nil {
		return err.Error()
	}
	again := filepath.Join(t.TempDir(), "again.endstate")
	_, envErr := runLock(words[1], words[3], typed(t, inventedPassword, io.Discard), manifest.CheckBundle)
	if envErr == nil {
		_, envErr = runUnlock(words[3], again, typed(t, inventedPassword, io.Discard), manifest.CheckBundle, nil)
	}
	if envErr != nil {
		return fmt.Sprintf("it ends with the error %s: %s", envErr.Code, envErr.Message)
	}
	if got, err := os.ReadFile(again); err != nil || !bytes.Equal(got, save) {
		return fmt.Sprintf("the locked copy is of another save: %v", err)
	}
	return ""
}

// follow runs the command i of the text on the box after its case.
func (c boxCase) follow(t *testing.T, run boxRun, i int) (problem, kind string) {
	t.Helper()
	b, before, result, text := run.box, run.before, run.result, run.text
	after := b.look()
	printed := printedCommands(text)[i]
	words := shellWords(t, printed.line)
	verb := words[0]
	kind = c.command + " then " + verb
	if verb == "lock" {
		if problem = lockAsPrinted(t, words[1:]); problem == "" && !b.look().same(after) {
			problem = "it changed the computer"
		}
		return problem, kind
	}

	live := func(words []string) []string {
		words = drop(words, "--dry-run", "--show-left-out")
		if c.outcome == "needs a setup" && !slices.Contains(words, "--no-bootstrap") {
			words = plus(words, "--bootstrap-backends")
		}
		if words[0] == "apply" && (slices.Contains(words, "--prune") || slices.Contains(words, "--repin")) || words[0] == "rebuild" && !slices.Contains(words, "--no-restore") {
			words = plus(words, "--confirm")
		}
		if words[0] == "restore" {
			words = plus(words, "--enable-restore")
		}
		return words
	}
	converge := strings.Contains(printed.sentence, "versions that differ")
	settings := strings.Contains(printed.sentence, "ettings") && c.command != "restore"
	if verb != "rollback" && verb != "revert" && verb != "verify" {
		b.heal()
		if c.outcome == "needs a person" {
			b.ready = true
		}
	}
	got, envErr, err := typedRun(words...)
	if err != nil {
		return err.Error(), kind
	}
	now := b.look()
	if envErr != nil {
		return fmt.Sprintf("it ends with the error %s: %s", envErr.Code, envErr.Message), kind
	}
	differ := func(want boxState) string {
		if now.same(want) {
			return ""
		}
		return fmt.Sprintf("the computer has\n%v\nand not\n%v", now, want)
	}
	switch verb {
	case "rollback":
		want := boxState{maps.Clone(before.apps), after.files}
		if c.world == boxLanes { // the apps of Winget stay
			want.apps = maps.Clone(after.apps)
		}
		if version := after.apps["here"]; version != "" { // nobody goes back to an earlier version
			want.apps["here"] = version
		}
		return differ(want), kind
	case "revert":
		return differ(boxState{after.apps, before.files}), kind
	case "extract-settings":
		return differ(after), kind
	case "verify", "plan":
		if !now.same(after) {
			return "it changed the computer", kind
		}
		if !slices.Equal(lookedAt(got), lookedAt(result)) {
			return fmt.Sprintf("it looks at %v and not at %v", lookedAt(got), lookedAt(result)), kind
		}
		if had, has := filterOf(c.words(b)), filterOf(words); had != "" && has != had {
			return fmt.Sprintf("it has the filter %q and not %q", has, had), kind
		}
		if applied, ok := result.(*ApplyResult); ok {
			if fields := words; applied.restoreOn == slices.Contains(fields, "--no-restore") {
				return "it does not check the settings as the run left them", kind
			}
		}
		return "", kind
	}

	// What is left are the runs that change something.
	want := c.ideal(t, b, func(words []string) []string {
		switch {
		case c.command == "plan":
			words = append([]string{"apply"}, words[1:]...)
			if settings {
				words = plus(words, "--enable-restore")
			}
		case c.command == "verify":
			words = append([]string{"apply"}, drop(words, "--no-restore")[1:]...)
		case settings && words[0] == "rebuild":
			words = drop(words, "--no-restore")
		case settings:
			words = plus(words, "--enable-restore")
		}
		if converge && c.command != "rebuild" {
			words = plus(words, "--repin")
		}
		return live(words)
	})
	if converge && c.command == "rebuild" {
		if _, inScope := want.apps["here"]; inScope && slices.Contains(lookedAt(result.(*RebuildResult).Apply), "here") {
			want.apps["here"] = "2"
		}
		want.files = after.files
	}
	return differ(want), kind
}
