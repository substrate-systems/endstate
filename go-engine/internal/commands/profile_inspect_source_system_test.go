// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestProfileInspectSourceSystem(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	emptyHome(t)

	const linuxApps = `"apps":[
		{"id":"lumaquill","refs":{"linux":"lumaquill","windows":" "}},
		{"id":"emberloom","refs":{"linux":"emberloom"}}
	]`
	for _, test := range []struct {
		name, setup, metadata, archiveExt, want string
	}{
		{
			name: "windows metadata is authoritative", setup: linuxApps,
			metadata: `{"os":"windows"}`, archiveExt: ".endstate", want: "windows",
		},
		{
			name: "linux capture with no apps", setup: `"captureOs":"linux","apps":[]`,
			metadata: `{"os":"linux"}`, archiveExt: ".endstate", want: "linux",
		},
		{
			name: "darwin manifest is authoritative", setup: `"captureOs":"darwin",` + linuxApps,
			metadata: `{}`, archiveExt: ".endstate", want: "darwin",
		},
		{
			name: "old save with unanimous refs", setup: linuxApps,
			metadata: `{}`, archiveExt: ".zip", want: "linux",
		},
		{
			name:     "old save with an app without refs",
			setup:    `"apps":[{"id":"lumaquill","refs":{"linux":"lumaquill"}},{"id":"emberloom"}]`,
			metadata: `{}`, archiveExt: ".zip",
		},
		{
			name:  "hand-written manifest for two systems",
			setup: `"apps":[{"id":"lumaquill","refs":{"linux":"lumaquill","windows":"Luma.Quill"}}]`,
		},
		{
			name: "excluded app still counts as evidence",
			setup: `"apps":[{"id":"lumaquill","refs":{"linux":"lumaquill"}},
				{"id":"emberloom","refs":{"windows":"Ember.Loom"}}],"exclude":["Ember.Loom"]`,
		},
		{
			name: "conflicting recorded systems", setup: `"captureOs":"darwin",` + linuxApps,
			metadata: `{"os":"windows"}`,
		},
		{
			name: "unknown metadata system", setup: linuxApps, metadata: `{"os":"freebsd"}`,
		},
		{
			name: "unsupported ref system", setup: `"apps":[{"id":"lumaquill","refs":{"freebsd":"lumaquill"}}]`,
		},
		{
			name: "no source evidence", setup: `"apps":[]`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			setup := `{"version":1,` + test.setup + `}`
			files := map[string]string{"manifest.jsonc": setup}
			if test.metadata != "" {
				files["metadata.json"] = test.metadata
			}
			writeTree(t, folder, files)
			paths := []string{filepath.Join(folder, "manifest.jsonc")}
			if test.archiveExt != "" {
				archive := filepath.Join(t.TempDir(), "save"+test.archiveExt)
				writeSetupFile(t, archive, [][2]string{{"manifest.jsonc", setup}, {"metadata.json", test.metadata}})
				paths = append(paths, archive)
			}
			for _, path := range paths {
				data, failure := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}})
				if failure != nil {
					t.Fatalf("inspect %s: %v", filepath.Base(path), failure)
				}
				output, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				var got struct {
					Profile map[string]json.RawMessage `json:"profile"`
				}
				if err := json.Unmarshal(output, &got); err != nil {
					t.Fatal(err)
				}
				source, present := got.Profile["sourceSystem"]
				switch {
				case test.want == "" && present:
					t.Errorf("%s: sourceSystem = %s, want field absent", filepath.Base(path), source)
				case test.want != "" && string(source) != `"`+test.want+`"`:
					t.Errorf("%s: sourceSystem = %q, want %q", filepath.Base(path), source, test.want)
				}
			}
		})
	}
}
