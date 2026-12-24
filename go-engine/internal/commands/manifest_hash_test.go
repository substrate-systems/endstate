// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// A client can see from manifest.hash that the file it showed a plan of is the file
// that apply reads, also for a part of the file and for a file from another system.
func TestPlanAndApplySendTheHashOfTheFile(t *testing.T) {
	writeRowsCatalogue(t)
	own := `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"direct","refs":{"linux":"shared"}},{"id":"tool","refs":{"linux":"other-tool"}}]}`
	foreign := `{"version":1,"name":"fixture","captureOs":"windows","apps":[{"id":"direct","refs":{"windows":"Example.Alpha"}},{"id":"tool","refs":{"windows":"Example.Gamma"}}],"includes":["more.jsonc"]}`
	for _, file := range []string{own, foreign} {
		path := writeTempManifest(t, file)
		putHome(t, filepath.Dir(path), map[string]string{"more.jsonc": `{"apps":[]}`})
		mf, err := manifest.LoadManifest(path)
		if err != nil {
			t.Fatal(err)
		}
		want := mf.Hash
		onFreshLinux(t, func() {
			for _, only := range []string{"", "direct"} {
				for name, run := range map[string]func() (interface{}, *envelope.Error){
					"plan": func() (interface{}, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path, Only: only}) },
					"plan --target": func() (interface{}, *envelope.Error) {
						return RunPlan(PlanFlags{Manifest: path, Only: only, Target: "windows"})
					},
					"dry run": func() (interface{}, *envelope.Error) {
						return RunApply(ApplyFlags{Manifest: path, Only: only, DryRun: true})
					},
					"apply": func() (interface{}, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path, Only: only}) },
				} {
					raw, failed := run()
					if failed != nil {
						t.Fatalf("%s: %+v", name, failed)
					}
					var answer struct {
						Manifest struct{ Hash string }
					}
					if text, err := json.Marshal(raw); err != nil || json.Unmarshal(text, &answer) != nil {
						t.Fatal(err)
					}
					if got := answer.Manifest.Hash; got != want || len(got) != 16 {
						t.Errorf("%s --only %q of a file from %s: hash %q, want %q", name, only, mf.CaptureOS, got, want)
					}
				}
			}
		})
	}
}

// A saved setup has the hash of the manifest inside it, whichever of the two a run reads.
func TestASavedSetupHasTheHashOfItsManifest(t *testing.T) {
	zipPath, _, _ := seedRoundTripBundle(t)
	inside, err := manifest.ReadBundleManifest(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	bundled, err := manifest.LoadManifestOrBundle(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	alone, err := manifest.LoadManifest(writeTempManifest(t, string(inside)))
	if err != nil {
		t.Fatal(err)
	}
	if bundled.Hash != alone.Hash || len(bundled.Hash) != 16 {
		t.Errorf("hash of the saved setup %q, of its manifest %q", bundled.Hash, alone.Hash)
	}
}

// apply runs on the file that a person saw, and on no other one: for another one it asks
// this computer nothing, writes nothing and sends no event.
func TestApplyStartsOnlyWithTheHashThatWasShown(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	const setup = `{"version":1,"name":"example","includes":["more.jsonc"],"apps":[{"id":"tool","refs":{"linux":"tool"}}],
		"restore":[{"type":"copy","source":"./rc","target":"~/.examplerc"}]}`
	folder := t.TempDir()
	file := filepath.Join(folder, "setup.jsonc")
	write := func(name, content string) { putHome(t, folder, map[string]string{name: content}) }
	write("setup.jsonc", setup)
	write("more.jsonc", `{"apps":[{"id":"more","refs":{"linux":"more"}}]}`)
	write("rc", "saved")
	alone := filepath.Join(t.TempDir(), "setup.jsonc") // an archive has no includes
	putFile(t, alone, strings.Replace(setup, `"includes":["more.jsonc"],`, "", 1))
	putFile(t, filepath.Join(filepath.Dir(alone), "rc"), "saved")
	archive := archiveOf(t, alone)
	putFile(t, filepath.Join(filepath.Dir(archive), "rc"), "saved") // a run reads it beside the archive

	var home string
	fresh := func(t *testing.T) {
		newComputer(t, "linux")
		home = os.Getenv("HOME")
	}
	hashOf := func(path string) string {
		t.Helper()
		raw, err := RunPlan(PlanFlags{Manifest: path})
		if err != nil {
			t.Fatal(err)
		}
		return raw.(*PlanResult).Manifest.Hash
	}
	previews := map[string]ApplyFlags{
		"apply":              {},
		"apply of a part":    {Only: "tool", RestoreFilter: "_manifest", EnableRestore: true},
		"dry run":            {DryRun: true},
		"dry run, every row": {DryRun: true, ShowLeftOut: true, Only: "tool"},
	}
	var sent bytes.Buffer
	emitter := newApplyEmitterFn
	t.Cleanup(func() { newApplyEmitterFn = emitter })
	newApplyEmitterFn = func(string, bool) *events.Emitter { return events.NewEmitterWithWriter("test", true, &sent) }

	for _, path := range []string{file, archive} {
		fresh(t)
		shown := hashOf(path)
		for name, flags := range previews {
			t.Run(name+" of the shown "+filepath.Ext(path), func(t *testing.T) {
				fresh(t)
				flags.Manifest, flags.ExpectManifestHash = path, shown
				raw, err := RunApply(flags)
				if err != nil || raw.(*ApplyResult).Manifest.Hash != shown {
					t.Fatalf("%+v, want a run", err)
				}
				if got, want := present(filepath.Join(home, ".examplerc")), flags.EnableRestore; got != want {
					t.Errorf("the run wrote the file: %t, want %t", got, want)
				}
			})
		}
	}

	fresh(t)
	shown := hashOf(file)
	refused := func(t *testing.T, path, expected string) {
		t.Helper()
		actual := hashOf(path)
		hold := func() func() {
			unlock, err := lockMachineState()
			if err != nil {
				t.Fatal(err)
			}
			return unlock
		}
		hold()() // the lock is a file, which nothing else reads on Windows while it is held
		before, saved := readTree(t, home), readTree(t, root)
		// Another run holds the lock: the file is wrong whether or not this one can start.
		unlock := hold()
		sent.Reset()
		noQueries(t)
		for name, flags := range previews {
			flags.Manifest, flags.ExpectManifestHash = path, expected
			raw, err := RunApply(flags)
			if err == nil || err.Code != envelope.ErrManifestChanged || raw != nil {
				t.Errorf("%s: %v, %+v, want MANIFEST_CHANGED", name, raw, err)
				continue
			}
			if want := map[string]string{"path": path, "expected": expected, "actual": actual}; !maps.Equal(err.Detail.(map[string]string), want) || !strings.Contains(err.Remediation, "plan") {
				t.Errorf("%s: detail %v, remediation %q, want %v", name, err.Detail, err.Remediation, want)
			}
		}
		unlock()
		if !maps.Equal(before, readTree(t, home)) || !maps.Equal(saved, readTree(t, root)) || sent.Len() > 0 {
			t.Errorf("a refused run wrote something, or sent %s", sent.String())
		}
	}
	for name, change := range map[string]func(){
		"another setup":   func() { write("setup.jsonc", strings.Replace(setup, "examplerc", "otherrc", 1)) },
		"another include": func() { write("more.jsonc", `{"apps":[{"id":"other","refs":{"linux":"other"}}]}`) },
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			text, more := readTree(t, folder)["setup.jsonc"], readTree(t, folder)["more.jsonc"]
			change()
			t.Cleanup(func() { write("setup.jsonc", text); write("more.jsonc", more) })
			refused(t, file, shown)
		})
	}
	t.Run("another archive", func(t *testing.T) { fresh(t); refused(t, archive, shown) })
	t.Run("another form of the hash", func(t *testing.T) { fresh(t); refused(t, file, strings.ToUpper(shown)+" ") })

	// A line end that an editor or a download changes is not another setup.
	write("setup.jsonc", strings.ReplaceAll(setup, "\n", "\r\n"))
	fresh(t)
	if _, err := RunApply(ApplyFlags{Manifest: file, ExpectManifestHash: shown, DryRun: true}); err != nil {
		t.Errorf("with other line ends: %+v", err)
	}
}
