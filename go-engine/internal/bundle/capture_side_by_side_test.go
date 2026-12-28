// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The settings of the modules are read side by side. What the save holds and says is the same as when
// they are read one after the other, also with modules that fail, and nothing stays behind.
func TestSettingsReadSideBySideGiveTheSameSave(t *testing.T) {
	fakeRegistry(t, func(name string) (string, bool, error) {
		if strings.HasPrefix(name, "bad") {
			return "", false, errors.New("access denied")
		}
		return "value of " + name, true, nil
	})
	dir, work := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", work)
	t.Setenv("TMP", work)
	t.Setenv("TEMP", work)
	var mods []*modules.Module
	for i := range 12 {
		mods = append(mods, testLegacyCaptureModule(t, dir, fmt.Sprintf("apps.files%02d", i), fmt.Sprintf("leaf%02d", i)))
		missing := testLegacyCaptureModule(t, dir, fmt.Sprintf("apps.missing%02d", i), fmt.Sprintf("gone%02d", i))
		if err := os.Remove(missing.Capture.Files[0].Source); err != nil {
			t.Fatal(err)
		}
		mods = append(mods, missing, registryModule(fmt.Sprintf("apps.values%02d", i), false, fmt.Sprintf("good%02d", i), fmt.Sprintf([]string{"fine%02d", "bad%02d"}[i%2], i)))
	}
	var plans []ConfigSetCapturePlan
	for i := range 6 {
		root := filepath.Join(dir, fmt.Sprintf("v2-%d", i))
		if i != 2 {
			writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte(root))
		}
		plan := testGenerationCapturePlan(t, fmt.Sprintf("apps.v2-%d", i), "instance-a", root, false, false)
		plans, mods = append(plans, plan), append(mods, plan.Module)
	}

	save := func(atOnce int, plans []ConfigSetCapturePlan) (*CaptureBundleResult, map[string]string) {
		defer func(n int) { maxModulesAtOnce = n }(maxModulesAtOnce)
		maxModulesAtOnce = atOnce
		request := testCaptureBundleRequest(t, dir, mods, plans)
		result, err := CreateCaptureBundle(request)
		if err != nil {
			t.Fatal(err)
		}
		held := map[string]string{}
		root := filepath.Dir(extractCaptureBundle(t, request.OutputPath))
		for _, name := range zipEntryNames(t, request.OutputPath) {
			if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err == nil && name != "metadata.json" { // which has the time
				held[name] = string(data)
			}
		}
		return result, held
	}
	for name, plans := range map[string][]ConfigSetCapturePlan{"only the first schema": nil, "both schemas": plans} {
		t.Run(name, func(t *testing.T) {
			want, wantHeld := save(1, plans)
			if len(want.LegacyModules) < 36 || len(wantHeld) < 12+6 || len(want.CaptureWarnings) == 0 || len(want.ConfigCaptures) != len(plans)*5/6 {
				t.Fatalf("the save proves too little: %d modules, files %v, %d warnings, %d sets", len(want.LegacyModules), slices.Sorted(maps.Keys(wantHeld)), len(want.CaptureWarnings), len(want.ConfigCaptures))
			}
			got, gotHeld := save(6, plans)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("answer = %+v\nwant     %+v", got, want)
			}
			if !reflect.DeepEqual(gotHeld, wantHeld) {
				t.Errorf("the saves hold different files:\n%v\n%v", gotHeld, wantHeld)
			}
		})
	}
	place, err := UnpackFolder()
	if err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(place)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range left {
		if !strings.HasPrefix(folder.Name(), UnpackedPrefix) { // these are the ones that this test unpacked
			t.Errorf("a work folder stayed: %s", folder.Name())
		}
	}
}
