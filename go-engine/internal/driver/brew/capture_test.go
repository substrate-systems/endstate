// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// scriptedByVector drives a distinct (exitCode, stdout) response per FULL brew
// arg vector (joined by spaces), so `list --installed-on-request`, `list --cask`, `list --versions`,
// and `list --cask --versions` each get their OWN output. The shared
// scriptedCommand keys only on args[0] ("list"), which collides the cask listing
// with both --versions calls — masking a phantom-cask bug where formulae get
// parsed as casks too. Keying on the full vector closes that gap.
func scriptedByVector(byVector map[string]scriptedResponse) func(string, ...string) *exec.Cmd {
	return func(name string, args ...string) *exec.Cmd {
		key := strings.Join(args, " ")
		resp, ok := byVector[key]
		if !ok {
			// An unscripted vector is a test bug — surface it as a non-zero exit with
			// a marker on stderr so a missing key is visible rather than silently empty.
			resp = scriptedResponse{exitCode: 3, stderr: "UNSCRIPTED VECTOR: brew " + key}
		}
		cs := append([]string{"-test.run=TestHelperProcess", "--"}, args...)
		cmd := exec.Command(os.Args[0], cs...)
		cmd.Env = append(os.Environ(),
			"GO_WANT_HELPER_PROCESS=1",
			"FAKE_EXIT_CODE="+itoa(resp.exitCode),
			"FAKE_STDOUT="+resp.stdout,
			"FAKE_STDERR="+resp.stderr,
		)
		return cmd
	}
}

// itoa is a tiny local int→string helper (avoids importing strconv just for the
// helper-process env wiring).
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// TestEnumerateInstalled_FormulaeAndCasks: the first call lists the chosen formulae
// and `brew list --cask` lists casks; versions come from `brew list --versions`
// (formulae) and `brew list --cask --versions` (casks). Casks are emitted with a
// "cask:" ref; formulae bare. The fake keys on the FULL arg vector so each query
// returns a DISTINCT realistic listing, and the test asserts the EXACT enumerated
// set — including that NO phantom cask:<formula> entry leaks in.
func TestEnumerateInstalled_FormulaeAndCasks(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{
		// Top-level formulae (bare tokens, one per line).
		chosen: {exitCode: 0, stdout: "ripgrep\njq\n"},
		// Installed casks (cask tokens ONLY — must NOT include any formula).
		"list --cask": {exitCode: 0, stdout: "firefox\ngoogle-chrome\n"},
		allCasks:      {exitCode: 0, stdout: "firefox\ngoogle-chrome\n"},
		// Formula versions: name + version columns (formulae only).
		"list --formula --versions": {exitCode: 0, stdout: "ripgrep 14.1.0\njq 1.7\n"},
		// Cask versions: name + version columns (casks only).
		"list --cask --versions": {exitCode: 0, stdout: "firefox 122.0\ngoogle-chrome 121.0\n"},
	})}

	got, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled error: %v", err)
	}

	byRef := map[string]driver.InstalledPackage{}
	for _, a := range got {
		byRef[a.Ref] = a
	}

	// --- Exact formulae ---
	if a, ok := byRef["ripgrep"]; !ok || a.DisplayName != "ripgrep" || a.Version != "14.1.0" {
		t.Errorf("ripgrep = %+v (ok=%v), want formula version 14.1.0", a, ok)
	}
	if a, ok := byRef["jq"]; !ok || a.DisplayName != "jq" || a.Version != "1.7" {
		t.Errorf("jq = %+v (ok=%v), want formula version 1.7", a, ok)
	}

	// --- Exact casks (cask: ref, Cask=true, cask versions) ---
	if a, ok := byRef["cask:firefox"]; !ok || a.DisplayName != "firefox" || a.Version != "122.0" {
		t.Errorf("cask:firefox = %+v (ok=%v), want cask version 122.0", a, ok)
	}
	if a, ok := byRef["cask:google-chrome"]; !ok || a.DisplayName != "google-chrome" || a.Version != "121.0" {
		t.Errorf("cask:google-chrome = %+v (ok=%v), want cask version 121.0", a, ok)
	}

	// --- No PHANTOM cask: a formula must NEVER be enumerated as a cask. The old
	// args[0]-only fake returned the same listing for `list --cask` as for the
	// formula listing, so ripgrep/jq leaked in as cask:ripgrep / cask:jq. Assert
	// those phantoms are ABSENT. ---
	for _, phantom := range []string{"cask:ripgrep", "cask:jq", "cask:firefox-formula"} {
		if _, ok := byRef[phantom]; ok {
			t.Errorf("phantom cask entry %q leaked into the enumeration: %+v", phantom, got)
		}
	}
	// And no formula should be carrying a cask token's ref either.
	if _, ok := byRef["firefox"]; ok {
		t.Errorf("cask token 'firefox' must NOT be enumerated as a bare formula: %+v", got)
	}

	// --- Exact total: 2 formulae + 2 casks, nothing more. ---
	if len(got) != 4 {
		t.Errorf("enumerated %d apps, want exactly 4 (ripgrep, jq, cask:firefox, cask:google-chrome): %+v", len(got), got)
	}
}

// TestEnumerateInstalled_MissingVersionIsEmptyNotError: a formula with no version
// in the versions listing is captured with an empty version, not an error.
func TestEnumerateInstalled_MissingVersionIsEmptyNotError(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{
		chosen:                      {exitCode: 0, stdout: "somepkg\n"},
		"list --cask":               {exitCode: 0, stdout: ""},
		allCasks:                    {exitCode: 0, stdout: ""},
		"list --formula --versions": {exitCode: 0, stdout: ""}, // no version listed for somepkg
		"list --cask --versions":    {exitCode: 0, stdout: ""},
	})}

	got, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled error: %v", err)
	}
	found := false
	for _, a := range got {
		if a.Ref == "somepkg" {
			found = true
			if a.Version != "" {
				t.Errorf("expected empty version for somepkg, got %q", a.Version)
			}
		}
	}
	if !found {
		t.Errorf("somepkg not enumerated: %+v", got)
	}
	// Exactly one app (the bare formula), no phantom cask from the empty cask list.
	if len(got) != 1 {
		t.Errorf("enumerated %d apps, want exactly 1 (somepkg): %+v", len(got), got)
	}
}

// TestEnumerateInstalled_BrewMissing: a missing brew binary surfaces as
// ErrBrewNotAvailable (callers treat it as backend-unavailable, not per-package).
func TestEnumerateInstalled_BrewMissing(t *testing.T) {
	d := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		return exec.Command("endstate-no-such-brew-binary-xyz")
	}}
	_, err := d.EnumerateInstalled()
	if err != ErrBrewNotAvailable {
		t.Errorf("expected ErrBrewNotAvailable, got %v", err)
	}
}

// TestEnumerateInstalled_Empty: no formulae, no casks → empty slice, no error.
func TestEnumerateInstalled_Empty(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"list": {exitCode: 0, stdout: "\n"},
	}, nil)}
	got, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected no apps, got %+v", got)
	}
}

// A formula can be there because the person asked for it, or only because another one needs it, and
// that changes when they install or remove the other one. Only the person's own are apps of theirs.
func TestEnumerateInstalled_NamesWhatOnlyAnotherFormulaNeeds(t *testing.T) {
	want := []driver.InstalledPackage{
		{Ref: "example-lang", DisplayName: "example-lang", Version: "3.12"}, // another one needs it too
		{Ref: "example-user/tap/example-tool", DisplayName: "example-user/tap/example-tool", Version: "2.0"},
		{Ref: "example-lib", DisplayName: "example-lib", Version: "1.0", Dependency: true},
	}
	for name, call := range map[string]string{"now": chosen, "an older Homebrew": chosenBefore} {
		script := map[string]scriptedResponse{
			chosen:                      {exitCode: 1},
			"list --cask":               {},
			allCasks:                    {},
			"list --formula --versions": {stdout: "example-lang 3.12 3.11\nexample-lib 1.0\nexample-tool 2.0\n"},
		}
		script[call] = scriptedResponse{stdout: "example-lang\nexample-user/tap/example-tool\n"}
		got, err := (&BrewDriver{ExecCommand: scriptedByVector(script)}).EnumerateInstalled()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v\nwant %+v", name, got, err, want)
		}
		script["list --formula --versions"] = scriptedResponse{exitCode: 1}
		if _, err := (&BrewDriver{ExecCommand: scriptedByVector(script)}).EnumerateInstalled(); !errors.Is(err, ErrListIncomplete) {
			t.Errorf("%s: nobody knows which other formulae are there, and the error is %v", name, err)
		}
	}
}

// A list that Homebrew did not finish still gives the apps that it named, and says
// that others can be missing.
func TestEnumerateInstalled_FailedListIsIncomplete(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{
		chosen:                   {exitCode: 1},
		chosenBefore:             {exitCode: 1},
		"list --cask":            {exitCode: 0, stdout: "firefox\n"},
		allCasks:                 {exitCode: 0, stdout: "firefox\n"},
		"list --cask --versions": {exitCode: 0, stdout: "firefox 122.0\n"},
	})}
	got, err := d.EnumerateInstalled()
	if !errors.Is(err, ErrListIncomplete) {
		t.Errorf("error = %v, want ErrListIncomplete", err)
	}
	if len(got) != 1 || got[0].Ref != "cask:firefox" || got[0].Version != "122.0" {
		t.Errorf("apps = %+v, want the cask", got)
	}
}

func TestEnumerateInstalled_FailedListOfCasksIsIncomplete(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{
		chosen:                      {exitCode: 0, stdout: "ripgrep\n"},
		"list --cask":               {exitCode: 1},
		allCasks:                    {exitCode: 1},
		"list --formula --versions": {exitCode: 0, stdout: "ripgrep 14.1.0\n"},
	})}
	got, err := d.EnumerateInstalled()
	if !errors.Is(err, ErrListIncomplete) || len(got) != 1 || got[0].Ref != "ripgrep" {
		t.Errorf("apps = %+v, error = %v; want the formula and ErrListIncomplete", got, err)
	}
}

// Homebrew's own tap can have another app under the token of a cask of another tap. Without the tap, a setup
// would install that one.
func TestEnumerateInstalled_NamesTheTapOfACask(t *testing.T) {
	script := map[string]scriptedResponse{
		chosen:                      {},
		"list --formula --versions": {},
		"list --cask":               {stdout: "example-notes\nexample-viewer\nexample-worn\n"},
		allCasks:                    {stdout: "example-notes\nexample-user/tap/example-viewer\n"}, // the third one cannot be read
		"list --cask --versions":    {stdout: "example-notes 1.0\nexample-viewer 2.0\n"},
	}
	want := []driver.InstalledPackage{
		{Ref: "cask:example-notes", DisplayName: "example-notes", Version: "1.0"},
		{Ref: "cask:example-user/tap/example-viewer", DisplayName: "example-user/tap/example-viewer", Version: "2.0"},
		{Ref: "cask:example-worn", DisplayName: "example-worn", TapUnknown: true},
	}
	got, err := (&BrewDriver{ExecCommand: scriptedByVector(script)}).EnumerateInstalled()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("casks = %+v, %v\nwant    %+v", got, err, want)
	}
	script[allCasks] = scriptedResponse{exitCode: 1, stdout: "example-notes\n"}
	got, err = (&BrewDriver{ExecCommand: scriptedByVector(script)}).EnumerateInstalled()
	if !errors.Is(err, ErrListIncomplete) || !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("without all full names: %+v, %v; want only the cask with one", got, err)
	}
}

func TestHangingProgram(t *testing.T) {
	if os.Getenv("ES_HANGING_PROGRAM") == "1" {
		time.Sleep(time.Minute)
	}
}

// A command that only looks holds the lock of the package managers, so one that never answers must end.
func TestEnumerateInstalledWithin_EndsAPackageManagerThatDoesNotAnswer(t *testing.T) {
	hanging := func(string, ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHangingProgram$")
		cmd.Env = append(os.Environ(), "ES_HANGING_PROGRAM=1")
		return cmd
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	installed, err := driver.EnumerateInstalled(ctx, &BrewDriver{ExecCommand: hanging})
	if !errors.Is(err, context.DeadlineExceeded) || installed != nil {
		t.Errorf("installed = %v, error = %v; want no list and context.DeadlineExceeded", installed, err)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("it took %v", took)
	}
}

// A look at the installed packages must not first update Homebrew: that changes the computer and
// can take minutes.
func TestReads_DoNotUpdateHomebrew(t *testing.T) {
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "")
	t.Setenv("HOMEBREW_UPGRADE_GREEDY", "1")
	t.Setenv("HOMEBREW_UPGRADE_GREEDY_CASKS", "example-paint")
	var commands []*exec.Cmd
	var several sync.Mutex
	d := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		cmd := fakeCommand(0, "example-tool 1.0", "")(name, args...)
		several.Lock()
		defer several.Unlock()
		commands = append(commands, cmd)
		return cmd
	}}
	for name, read := range map[string]func() error{
		"Detect":             func() error { _, _, err := d.Detect("example-tool"); return err },
		"DetectBatch":        func() error { _, err := d.DetectBatch([]string{"example-tool", "cask:example-paint"}); return err },
		"EnumerateInstalled": func() error { _, err := d.EnumerateInstalled(); return err },
	} {
		commands = nil
		if err := read(); err != nil || len(commands) == 0 {
			t.Fatalf("%s: %d commands, error %v", name, len(commands), err)
		}
		for _, cmd := range commands {
			env := cmd.Environ() // the last value of each variable, as the program gets it
			if slices.ContainsFunc(onlyReads, func(want string) bool { return !slices.Contains(env, want) }) || !slices.Contains(env, "GO_WANT_HELPER_PROCESS=1") {
				t.Errorf("%s: %v has not the environment that it needs", name, cmd.Args)
			}
		}
	}
}

func TestInstalledCasks(t *testing.T) {
	const call = "info --json=v2 --installed --cask"
	answer := func(response scriptedResponse) *BrewDriver {
		return &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{call: response})}
	}
	list, err := answer(scriptedResponse{stdout: `{"formulae":[],"casks":[{"token":"player","artifacts":[{"app":["Player.app"],"target":"/Applications/Player.app"}]}]}`}).InstalledCasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"Player.app": "player", "Notes.app": ""} {
		if token, _ := list.Token("/Applications/"+file, ""); token != want {
			t.Errorf("the cask of %s is %q, want %q", file, token, want)
		}
	}
	for name, response := range map[string]scriptedResponse{"a failure": {exitCode: 1, stdout: `{"casks":[]}`}, "another answer": {stdout: "Warning"}} {
		if _, err := answer(response).InstalledCasks(t.Context()); err == nil {
			t.Errorf("%s is a list", name)
		}
	}
	missing := &BrewDriver{ExecCommand: func(string, ...string) *exec.Cmd { return exec.Command("no-such-program-here") }}
	if _, err := missing.InstalledCasks(t.Context()); !errors.Is(err, ErrBrewNotAvailable) {
		t.Errorf("without Homebrew: %v", err)
	}
}

// Of a cask with an installer only macOS knows the apps. The two casks have the entries of Homebrew's public list.
func TestInstalledCasksAsksForTheAppsOfAnInstaller(t *testing.T) {
	const dirs = "--only-dirs --files "
	script := map[string]scriptedResponse{
		"info --json=v2 --installed --cask": {stdout: `{"casks":[
			{"token":"virtualbox","artifacts":[{"pkg":["VirtualBox.pkg"]},{"uninstall":[{"pkgutil":"org.virtualbox.pkg.*"}]}]},
			{"token":"r-app","artifacts":[{"pkg":["R.pkg"]},{"uninstall":[{"pkgutil":["org.r-project*","org.R-project*"]}]}]},
			{"token":"player","artifacts":[{"app":["Player.app"]},{"uninstall":[{"pkgutil":"org.example.player"}]}]}]}`},
		"--pkgs=org.virtualbox.pkg.*":              {stdout: "org.virtualbox.pkg.virtualbox\n--forget\norg.virtualbox.pkg.gone\n"},
		"--pkg-info org.virtualbox.pkg.virtualbox": {stdout: "package-id: org.virtualbox.pkg.virtualbox\nversion: 7\nvolume: /\nlocation: Applications\ninstall-time: 1\n"},
		dirs + "org.virtualbox.pkg.virtualbox":     {stdout: "VirtualBox.app\nVirtualBox.app/Contents\nVirtualBox.app/Contents/Resources/VirtualBoxVM.app\n"},
		"--pkgs=org.r-project*":                    {exitCode: 1},
		"--pkgs=org.R-project*":                    {stdout: "org.R-project.R.GUI.pkg\n"},
		"--pkg-info org.R-project.R.GUI.pkg":       {stdout: "volume: /\nlocation: Applications/R.app\n"},
		dirs + "org.R-project.R.GUI.pkg":           {stdout: "Contents\n"},
	}
	var programs []string
	run := scriptedByVector(script)
	b := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		key := strings.Join(args, " ")
		if key == "--caskroom" {
			return run(name, args...) // this Homebrew does not say where it is
		}
		if script[key].stdout == "" && !strings.Contains(key, "org.r-project") && !strings.Contains(key, "pkg.gone") {
			t.Errorf("unexpected: %s %s", name, key)
		}
		programs = append(programs, name)
		return run(name, args...)
	}}
	list, err := b.InstalledCasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/Applications/VirtualBox.app": "virtualbox", "/Applications/R.app": "r-app", "/Applications/Old/VirtualBox.app": ""} {
		if token, _ := list.Token(path, ""); token != want {
			t.Errorf("the cask of %s is %q, want %q", path, token, want)
		}
	}
	if programs[0] != "brew" || slices.ContainsFunc(programs[1:], func(name string) bool { return name != "/usr/sbin/pkgutil" }) {
		t.Errorf("it ran %q", programs)
	}

	// Many packages end the questions, and a macOS that says nothing leaves the list as it was.
	script["--pkgs=org.virtualbox.pkg.*"] = scriptedResponse{stdout: strings.Repeat("org.virtualbox.pkg.virtualbox\n", 5)}
	left := 3
	programs = nil
	if b.appsOfReceipts(t.Context(), []string{"org.virtualbox.pkg.*"}, &left); left != 0 || len(programs) != 1+2*3 {
		t.Errorf("%d are left after %d calls", left, len(programs))
	}
	b.ExecCommand = func(name string, args ...string) *exec.Cmd {
		if name == "brew" {
			return run(name, args...)
		}
		return exec.Command(filepath.Join(t.TempDir(), "no-such-program"))
	}
	if list, err = b.InstalledCasks(t.Context()); err != nil {
		t.Fatal(err)
	}
	if token, _ := list.Token("/Applications/VirtualBox.app", ""); token != "" {
		t.Errorf("without an answer the app has the cask %q", token)
	}
}

// A Homebrew that is here and cannot start is no computer without Homebrew.
func TestNewRunsTheHomebrewOffThePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Homebrew has no Windows version")
	}
	binary := brewBinary
	t.Cleanup(func() { brewBinary = binary })
	folder := t.TempDir()
	t.Setenv("PATH", folder)
	own := filepath.Join(folder, "own-brew")
	brewBinary = func() string { return own }
	if err := os.WriteFile(own, []byte("#!/bin/sh\necho '{\"casks\":[]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New().InstalledCasks(t.Context()); err != nil {
		t.Errorf("Homebrew off the PATH: %v", err)
	}
	if cmd := New().ExecCommand(pkgutil); cmd.Path != pkgutil {
		t.Errorf("pkgutil is %q", cmd.Path)
	}
	if err := os.Chmod(own, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New().InstalledCasks(t.Context()); err == nil || errors.Is(err, ErrBrewNotAvailable) {
		t.Errorf("Homebrew that cannot start: %v", err)
	}
	brewBinary = func() string { return "" }
	if _, err := New().InstalledCasks(t.Context()); !errors.Is(err, ErrBrewNotAvailable) {
		t.Errorf("no Homebrew: %v", err)
	}
}
