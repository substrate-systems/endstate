// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// An app that came from its maker's site is in the list of installed software and in no package
// manager. Its files and its preferences are saved like those of a package, and nothing says that
// they were not. What it left behind when it was removed does not replace what the save has.
func TestASaveHoldsTheSettingsOfAnAppWithoutAPackage(t *testing.T) {
	put, capture := computerWith(t, "windows", []aProgram{
		{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
		{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"}, named: map[string][]string{"windows winget": {"Vendor.Tuner"}}},
	})
	holds := func(label string, saved savedSetup) {
		t.Helper()
		folder, err := bundle.ExtractBundle(saved.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(folder))
		files, _ := filepath.Glob(filepath.Join(filepath.Dir(folder), "configs", "tuner*", "settings.json"))
		if len(files) != 1 {
			t.Fatalf("%s holds the files %q", label, files)
		}
		if data, err := os.ReadFile(files[0]); err != nil || string(data) != `{"file":"of tuner"}` {
			t.Errorf("%s holds the file %q (%v)", label, data, err)
		}
		mf, err := manifest.LoadManifest(folder)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(mf.Settings, func(s manifest.PortableSetting) bool { return s.ModuleID == "apps.tuner" })
		if at < 0 || string(mf.Settings[at].Value) != "true" || !slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return app.ID == mf.Settings[at].AppID }) {
			t.Errorf("%s holds the preferences %+v", label, mf.Settings)
		}
	}

	other := aCopy{"winget", "Vendor.Other", "Other"}
	put([]aCopy{other, {"listed", "Tuner_is1", "Example Tuner 4.6"}})
	first, err := capture(CaptureFlags{})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	holds("the save", first)
	if first.says("app_identity_unavailable", "apps.tuner") {
		t.Errorf("the save says that it does not know the app: %+v", first.Warnings)
	}

	put([]aCopy{other})
	putHome(t, os.Getenv("HOME"), map[string]string{".tuner/settings.json": `{"file":"left behind"}`, "AppData/Roaming/tuner/s.json": `{"tabs":false}`})
	again, err := capture(CaptureFlags{Update: true, Manifest: first.Path})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	holds("the save after the app was removed", again)
}
