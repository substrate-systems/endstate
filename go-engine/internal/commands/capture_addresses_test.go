// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const addressWithLogin = "git+https://user:sample-word@example.com/owner/tool?rev=0123456789abcdef0123456789abcdef01234567#default"

// noLoginIn fails when the written setup file or the answer has the login, and gives the
// warnings about addresses back.
func noLoginIn(t *testing.T, out string, result interface{}) []CommandWarning {
	t.Helper()
	written := readCaptureManifestBytes(t, out)
	answered, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written)+string(answered), "sample-word") {
		t.Errorf("the login is in the capture:\n%s\n%s", written, answered)
	}
	var warnings []CommandWarning
	for _, warning := range result.(*CaptureResult).Warnings {
		if warning.Code == "input_provenance_unavailable" {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

func TestCaptureLeavesOutAPackageWhoseAddressHoldsALogin(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.jsonc")
	set := nixSet("ripgrep")
	set.Elements["tool"] = realizer.Element{Name: addressWithLogin}
	fr := &fakeRealizer{currentSet: set}
	var emitted bytes.Buffer
	withFakeGenerations(nil, nil, func() {
		result, failure := runCaptureRealizer(CaptureFlags{Out: out}, fr, events.NewEmitterWithWriter("capture-1", true, &emitted))
		if failure != nil {
			t.Fatal(failure)
		}
		warnings := noLoginIn(t, out, result)
		if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "tool") {
			t.Errorf("warnings = %+v", warnings)
		}
	})
	if !strings.Contains(emitted.String(), "ripgrep") || strings.Contains(emitted.String(), "sample-word") {
		t.Errorf("events = %s", emitted.String())
	}
	if apps := readCapturedManifest(t, out).Apps; len(apps) != 1 || apps[0].ID != "ripgrep" {
		t.Errorf("apps = %+v", apps)
	}
}

// What an earlier capture wrote is written again by --update, so it is looked at as well.
func TestCaptureUpdateLeavesOutAnEarlierAddressWithALogin(t *testing.T) {
	dir := t.TempDir()
	existing, out := filepath.Join(dir, "existing.jsonc"), filepath.Join(dir, "out.jsonc")
	earlier := fmt.Sprintf(`{"version":1,"name":"box","apps":[{"id":"tool","refs":{%q:%q}},{"id":"kept","refs":{%q:"kept"}}],"homeManager":{"flake":%q}}`,
		runtime.GOOS, addressWithLogin, runtime.GOOS, addressWithLogin)
	if err := os.WriteFile(existing, []byte(earlier), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := CaptureFlags{Out: out, Update: true, Manifest: existing}
	fr := &fakeRealizer{currentSet: nixSet("ripgrep")}
	withFakeGenerations([]*provision.Generation{pkgGen()}, nil, func() {
		result, failure := runCaptureRealizer(flags, fr, noopEmitter())
		if failure != nil {
			t.Fatal(failure)
		}
		if warnings := noLoginIn(t, out, result); len(warnings) != 2 {
			t.Errorf("want a warning for the package and one for Home Manager: %+v", warnings)
		}
	})
	mf := readCapturedManifest(t, out)
	if len(mf.Apps) != 2 || mf.HomeManager != nil {
		t.Errorf("manifest = %+v", mf)
	}

	orig := newRealizerFn
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	defer func() { newRealizerFn = orig }()
	withMockSnapshot(sampleApps(), nil, func() {
		noopDisplayNames(func() {
			emptyCatalog(func() {
				result, failure := RunCapture(flags)
				if failure != nil {
					t.Fatal(failure)
				}
				if warnings := noLoginIn(t, out, result); len(warnings) != 1 {
					t.Errorf("warnings = %+v", warnings)
				}
			})
		})
	})
}

func TestCaptureRecoversNoHomeManagerAddressWithALogin(t *testing.T) {
	out := filepath.Join(t.TempDir(), "hm.jsonc")
	fr := &fakeRealizer{currentSet: nixSet("ripgrep")}
	fr.homeObservation = realizer.HomeObservation{Present: true, Generation: 3, ActivationOutput: "/nix/store/legacy-home-output"}
	withFakeGenerations([]*provision.Generation{hmGen(addressWithLogin, 3)}, nil, func() {
		result, failure := runCaptureRealizer(CaptureFlags{Out: out}, fr, noopEmitter())
		if failure != nil {
			t.Fatal(failure)
		}
		if warnings := noLoginIn(t, out, result); len(warnings) != 1 || !strings.Contains(warnings[0].Message, "Home Manager") {
			t.Errorf("warnings = %+v", warnings)
		}
	})
	if mf := readCapturedManifest(t, out); mf.HomeManager != nil {
		t.Errorf("homeManager = %+v", mf.HomeManager)
	}
}

// Recorded Home Manager settings lose the part with the address and keep the rest.
func TestHomeSettingsLoseOnlyThePartWithALogin(t *testing.T) {
	home := &manifest.HomeManagerConfig{Settings: &manifest.HomeManagerSettings{
		Git:      &manifest.GitSettings{UserName: "Sample"},
		Tmux:     &manifest.TmuxSettings{Enable: true, ExtraConfig: "set -g status-right 'https://user:sample-word@example.com'"},
		Shell:    &manifest.ShellSettings{SessionVariables: map[string]string{"HTTPS_PROXY": "http://user:sample-word@example.com:3128"}},
		Programs: map[string]any{"alpha": map[string]any{"url": "https://example.com/?token=sample-word"}, "beta": map[string]any{"enable": true, "count": 3}},
	}}
	got, warnings := homeWithoutLogins(home)
	if got == nil || got.Settings == nil || got.Settings.Git == nil || got.Settings.Tmux != nil || got.Settings.Shell != nil || len(got.Settings.Programs) != 1 || got.Settings.Programs["beta"] == nil {
		t.Errorf("settings = %+v", got)
	}
	if len(warnings) != 1 || warnings[0].Code != "input_provenance_unavailable" || strings.Contains(warnings[0].Message, "sample-word") {
		t.Fatalf("warnings = %+v", warnings)
	}
	for _, part := range []string{"tmux", "shell", "programs.alpha"} {
		if !strings.Contains(warnings[0].Message, part) {
			t.Errorf("the warning does not name %s: %s", part, warnings[0].Message)
		}
	}
	if same, none := homeWithoutLogins(got); same != got || none != nil {
		t.Errorf("settings without an address changed: %+v %+v", same, none)
	}
}
