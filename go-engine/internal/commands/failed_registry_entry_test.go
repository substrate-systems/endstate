// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// Every command says in its result and in its events which entry has a registry file that the
// engine does not import, and why. The other entries are restored, and the command succeeds, as
// before.
func TestARefusedRegistryFileIsNamed(t *testing.T) {
	const line = "registry file line 4: neither a key nor a value nor a comment"
	for _, module := range []string{"", "apps.vendor"} {
		for name, run := range map[string]func(path string, preview bool) (interface{}, *envelope.Error){
			"restore": func(path string, preview bool) (interface{}, *envelope.Error) {
				return RunRestore(RestoreFlags{Manifest: path, DryRun: preview, EnableRestore: true, Events: "jsonl"})
			},
			"apply": func(path string, preview bool) (interface{}, *envelope.Error) {
				return RunApply(ApplyFlags{Manifest: path, DryRun: preview, EnableRestore: true, Events: "jsonl"})
			},
			"rebuild": func(path string, preview bool) (interface{}, *envelope.Error) {
				return RunRebuild(RebuildFlags{From: path, DryRun: preview, Confirm: true, Events: "jsonl"})
			},
		} {
			for _, preview := range []bool{true, false} {
				t.Run(name+" "+module, func(t *testing.T) {
					t.Setenv("ENDSTATE_ROOT", t.TempDir())
					placeOnHostOS(t, "windows")
					dir := t.TempDir()
					for file, content := range map[string]string{
						"panel.reg": "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Vendor]\r\nMode\r\n",
						"other.txt": "other",
					} {
						if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					written := filepath.Join(dir, "home", "other.txt")
					target, _ := json.Marshal(written)
					path := filepath.Join(dir, "manifest.jsonc")
					if err := os.WriteFile(path, []byte(`{"version": 1, "name": "demo", "apps": [], "restore": [
  {"type": "registry-import", "source": "./panel.reg", "target": "HKCU\\Software\\Vendor", "fromModule": "`+module+`"},
  {"type": "copy", "source": "./other.txt", "target": `+string(target)+`}
]}`), 0o600); err != nil {
						t.Fatal(err)
					}
					var raw interface{}
					var envErr *envelope.Error
					events := captureStderr(t, func() {
						withMockDriver(&mockDriver{}, func() { raw, envErr = run(path, preview) })
					})
					if envErr != nil {
						t.Fatalf("preview %v: %+v", preview, envErr)
					}
					if _, err := os.Stat(written); os.IsNotExist(err) != preview {
						t.Errorf("preview %v: the other entry: %v", preview, err)
					}

					var fields *ConfigResultFields
					var results []restore.RestoreResult
					switch result := raw.(type) {
					case *RestoreData:
						fields, results = result.ConfigResultFields, result.Results
					case *ApplyResult:
						fields = result.ConfigResultFields
					case *RebuildResult:
						fields = result.ConfigResultFields
					}
					if fields != nil {
						results = append(results, fields.RestoreItems...)
					}
					named := func(text string) bool {
						return strings.Contains(text, `HKCU\Software\Vendor`) && strings.Contains(text, line)
					}
					found := false
					for _, item := range results {
						found = found || item.Status == "failed" && named(item.Target+" "+item.Error)
					}
					if fields != nil {
						for _, set := range fields.ConfigResolutions {
							found = found || set.Status == "failed" && named(set.Message)
						}
					}
					if !found {
						t.Errorf("preview %v: result = %+v, %+v, want the entry and %q", preview, results, fields, line)
					}
					if !strings.Contains(events, `HKCU\\Software\\Vendor`) || !strings.Contains(events, line) {
						t.Errorf("preview %v: events = %s, want the entry and %q", preview, events, line)
					}
				})
			}
		}
	}
}
