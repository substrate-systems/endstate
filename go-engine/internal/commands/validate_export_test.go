// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Every source of an export is a file of the export. One that lies elsewhere is an error,
// whether the entry is optional or not, and whether the file is there or not.
func TestValidateExportRefusesASourceOutsideTheExport(t *testing.T) {
	dir := t.TempDir()
	export := filepath.Join(dir, "export")
	for _, path := range []string{filepath.Join(export, "sub", "inside"), filepath.Join(dir, "beside")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SAMPLE_PLACE", dir)
	outside := map[string]string{
		"parent":           "../beside",
		"parent, missing":  "../absent",
		"parent, within":   "sub/../../beside",
		"absolute":         filepath.Join(dir, "beside"),
		"through variable": "$SAMPLE_PLACE/beside",
	}
	inside := map[string]string{
		"file":              "sub/inside",
		"back into":         "sub/../sub/inside",
		"absolute in place": filepath.Join(export, "sub", "inside"),
	}
	if runtime.GOOS != "windows" {
		for name, target := range map[string]string{"linked": filepath.Join(dir, "beside"), "linked-inside": filepath.Join(export, "sub", "inside")} {
			if err := os.Symlink(target, filepath.Join(export, name)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(dir, filepath.Join(export, "folder")); err != nil {
			t.Fatal(err)
		}
		outside["link"], outside["through a linked folder"] = "linked", "folder/beside"
		inside["link inside"] = "linked-inside"
	}
	var events string
	check := func(source string, optional bool) *ValidateExportData {
		text, err := json.Marshal(manifest.Manifest{Version: 1, Restore: []manifest.RestoreEntry{{Type: "copy", Source: source, Target: "~/.sample", Optional: optional}}})
		if err != nil {
			t.Fatal(err)
		}
		path := writeTempManifest(t, string(text))
		var data interface{}
		var failure *envelope.Error
		events = captureStderr(t, func() {
			data, failure = RunValidateExport(ValidateExportFlags{Manifest: path, Export: export, Events: "jsonl"})
		})
		if failure != nil {
			t.Fatal(failure)
		}
		return data.(*ValidateExportData)
	}
	for _, optional := range []bool{false, true} {
		for name, source := range outside {
			t.Run(fmt.Sprintf("outside/%s/%v", name, optional), func(t *testing.T) {
				if got := check(source, optional); got.Valid || got.FailCount != 1 || got.WarnCount != 0 || !strings.Contains(got.Errors[0], source) || !strings.Contains(got.Errors[0], "outside") {
					t.Errorf("result = %+v", got)
				}
				if named := strings.Contains(events, `"reason":"outside_export"`); named != true {
					t.Errorf("events = %s", events)
				}
			})
		}
		for name, source := range inside {
			t.Run(fmt.Sprintf("inside/%s/%v", name, optional), func(t *testing.T) {
				if got := check(source, optional); !got.Valid || got.ValidCount != 1 {
					t.Errorf("result = %+v", got)
				}
				if named := strings.Contains(events, `"reason":"outside_export"`); named != false {
					t.Errorf("events = %s", events)
				}
			})
		}
	}
}
