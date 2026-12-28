// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A save can have an app under a package ID that its package manager has no more. The app of now is the
// same one: an update keeps one entry with its settings, and --exclude takes it out by either ID.
func TestAnUpdateKnowsAnAppByItsEarlierID(t *testing.T) {
	useShippedCatalogue(t)
	withShippedCatalog(t) // placement uses the original paths
	root := resolveRepoRootFn()
	catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range catalog {
		for i := 0; module.Capture != nil && i < len(module.Capture.Files); i++ { // only Windows reads %APPDATA%
			if at, found := strings.CutPrefix(module.Capture.Files[i].Source, `%APPDATA%\`); found {
				module.Capture.Files[i].Source = "${APPDATA}/" + strings.ReplaceAll(at, `\`, "/")
			}
		}
	}
	loadCaptureModuleCatalogFn = func(dir string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		if dir != root {
			return modules.GetCatalogWithDiagnostics(dir)
		}
		return catalog, diagnostics, nil
	}
	for old, test := range map[string]struct {
		name        string
		source, ref string // the package of now, or the uninstall list when no manager has the app
		folder      string // of the settings, below the one for app data
		settings    string
	}{
		"RustDesk.RustDesk":                 {"RustDesk", "chocolatey", "rustdesk", "", ""}, // the module saves no settings
		"Zotero.Zotero":                     {"Zotero", "winget", "DigitalScholar.Zotero", "Zotero/Zotero/Profiles", "a.default/treePrefs.json"},
		"Codeium.Windsurf":                  {"Windsurf", "uninstall_list", "", "Windsurf/User/settings.json", ""},
		"AlekseyHoffman.Sigma-File-Manager": {"Sigma File Manager", "winget", "AlekseyHoffman.SigmaFileManager", "Sigma file manager/app storage/settings.json", ""},
	} {
		for _, entry := range []string{"app", "app-new"} { // the uninstall entry can be another one too
			t.Run(old+", entry "+entry, func(t *testing.T) {
				recordWindows(t, nil)
				data := filepath.Join(emptyHome(t), "AppData", "Roaming")
				t.Setenv("APPDATA", data)
				t.Setenv("LOCALAPPDATA", filepath.Join(filepath.Dir(data), "Local"))
				run := func(flags CaptureFlags) savedSetup {
					t.Helper()
					flags.Drivers = []string{"winget", "chocolatey"}
					saved, err := captureTo(t, flags)
					if err != nil {
						t.Fatalf("%+v", err)
					}
					saved.Apps = slices.DeleteFunc(saved.Apps, func(id string) bool {
						return strings.Contains(id, "base") || id == "chocolatey" || id == "9nblggh49999"
					})
					return saved
				}
				text := func(says string) {
					if test.folder != "" {
						putFile(t, filepath.Join(data, test.folder, test.settings), `{"file":"of `+says+`"}`)
					}
				}
				holds := func(what string, saved savedSetup, apps int, says string) {
					t.Helper()
					files := []string{}
					if says != "" && test.folder != "" {
						files = []string{says}
					}
					if len(saved.Apps) != apps || !slices.Equal(saved.Files, files) {
						t.Errorf("%s: apps %q, settings %q, warnings %+v", what, saved.Apps, saved.Files, saved.Warnings)
					}
				}

				text("one")
				windowsHas("winget|" + old + "|" + test.name + "|1.0|app")
				first := run(CaptureFlags{})
				holds("the first save", first, 1, "one")
				if len(first.Apps) != 1 {
					return
				}

				text("two")
				ref := test.ref
				if test.source == "uninstall_list" {
					ref = entry
					windowsHas("uninstall_list|" + entry + "|" + test.name + "|2.0")
				} else {
					windowsHas(test.source + "|" + ref + "|" + test.name + "|2.0|" + entry)
				}
				kept := run(CaptureFlags{Update: true, Manifest: first.Path})
				holds("the update", kept, 1, "two")
				holds("the next update", run(CaptureFlags{Update: true, Manifest: kept.Path}), 1, "two")
				for _, id := range []string{"winget:" + old, first.Apps[0], test.source + ":" + ref} {
					out := run(CaptureFlags{Update: true, Manifest: first.Path, Exclude: id})
					holds("without "+id, out, 0, "")
					holds("the update after it", run(CaptureFlags{Update: true, Manifest: out.Path}), 0, "")
				}
			})
		}
	}
}
