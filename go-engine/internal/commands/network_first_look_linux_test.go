// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// watchedShare gives a folder in the form of a network path, and tells whether anybody
// looked up something below it since: Linux writes down when a link was last followed, and
// the folder is behind one. So it notices a question about a file too, not only a read.
func watchedShare(t *testing.T) (share string, looked func() bool) {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"there/settings.json": `{"theme":"dark"}`, "there/settings.ini": "[a]\nb=c\n", "there/settings.reg": "Windows Registry Editor Version 5.00\n",
		"there/set/settings.json": `{"theme":"dark"}`, "there/tool": "x", "there/tool.exe": "x", "there/flake.nix": "{}", "there/home.nix": "{}",
	})
	door := filepath.Join(dir, "door")
	if err := os.Symlink("there", door); err != nil {
		t.Fatal(err)
	}
	followed := func() syscall.Timespec {
		info, err := os.Lstat(door)
		if err != nil {
			t.Fatal(err)
		}
		return info.Sys().(*syscall.Stat_t).Atim
	}
	before := followed()
	time.Sleep(20 * time.Millisecond) // more than one step of the clock of the file system
	return "/" + door, func() bool { return followed() != before }
}

// A setup from a stranger must not make this computer talk to a server. The first look at
// one, a preview without a restore and without lists, looks up nothing on a network share
// that plan does not look up, in whatever part the setup names the place.
func TestTheFirstLookOpensNoShareThatPlanLeaves(t *testing.T) {
	share, looked := watchedShare(t)
	if _, err := os.Stat(share + "/tool"); err != nil {
		t.Fatal(err)
	}
	if !looked() {
		t.Skip("this file system does not write down when a link was followed")
	}

	type parts = map[string]any
	list := func(entries ...any) []any { return entries }
	restoreFrom := func(kind, name string) func(string, string) parts {
		return func(_, place string) parts {
			return parts{"restore": list(parts{"type": kind, "source": place + "/" + name, "target": "~/.example"})}
		}
	}
	restoreTo := func(kind, name string) func(string, string) parts {
		return func(folder, place string) parts {
			writeTree(t, folder, map[string]string{"own/settings.json": `{"a":1}`, "own/settings.ini": "[a]\nb=d\n"})
			source := "./own/settings.json"
			if kind == "merge-ini" {
				source = "./own/settings.ini"
			}
			return parts{"restore": list(parts{"type": kind, "source": source, "target": place + "/" + name, "pattern": "*.json"})}
		}
	}
	// linked puts a link to the place into the setup, where its own file would be.
	linked := func(folder, name, to string) {
		file := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(file); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, file); err != nil {
			t.Fatal(err)
		}
	}
	var catalog map[string]*modules.Module
	set := func(link func(folder, place, snapshot string)) func(string, string) parts {
		return func(folder, place string) parts {
			writeTree(t, folder, map[string]string{"configs/set-one/settings.json": `{"theme":"dark"}`})
			payload, err := bundle.BuildPayloadManifest(filepath.Join(folder, "configs", "set-one"))
			if err != nil {
				t.Fatal(err)
			}
			snapshot, revision := writeCommandTestModuleSnapshot(t, folder, "apps.sets-one")
			generation := catalog["apps.sets-one"].Config.Sets[0].Generations[0]
			link(folder, place, snapshot)
			return parts{"apps": list(parts{"id": "sets-one", "refs": parts{"windows": setsPackage("one")}}), "configCaptures": list(manifest.ConfigCapture{
				CaptureID: "set-one", ModuleID: "apps.sets-one", ConfigSetID: "preferences",
				SourceInstance: manifest.ConfigSourceInstance{ID: "source", DetectorID: "installed", RawVersion: "1.0", NormalizedVersion: "1",
					Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", Backend: "winget", Ref: setsPackage("one")}},
				SourceGeneration: generation.ID, SourceGenerationFingerprint: generation.Fingerprint,
				CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: revision, SnapshotPath: snapshot},
				PayloadRoot:   "configs/set-one", PayloadManifest: payload,
			})}
		}
	}
	home := func(value func(place string) parts) func(string, string) parts {
		return func(_, place string) parts { return parts{"homeManager": value(place)} }
	}

	kinds := map[string]func(folder, place string) parts{
		"verify path": func(_, place string) parts {
			return parts{"verify": list(parts{"type": "file-exists", "path": place + "/settings.json"})}
		},
		"verify path with a star": func(_, place string) parts {
			return parts{"verify": list(parts{"type": "file-exists", "path": place + "/*.json"})}
		},
		"verify command": func(_, place string) parts {
			return parts{"verify": list(parts{"type": "command-exists", "command": place + "/tool"})}
		},
		"manual.verifyPath": func(_, place string) parts {
			return parts{"apps": list(parts{"id": "tool", "manual": parts{"verifyPath": place + "/tool"}})}
		},
		"verifyPath of an app from a link": func(_, place string) parts {
			return parts{"apps": list(parts{"id": "tool", "manual": parts{"verifyPath": place + "/tool"}, "download": parts{
				"url": "https://downloads.example.com/tool.zip", "sha256": sumOf("tool"), "kind": "zip", "version": "1.2", "program": "Tool.exe", "signer": ""}})}
		},
		"verifyPath of an app whose link cannot be used": func(_, place string) parts {
			return parts{"apps": list(parts{"id": "tool", "manual": parts{"verifyPath": place + "/tool"}, "download": parts{"kind": "other"}})}
		},
		"verifyPath of an app that a link brought": func(_, place string) parts {
			return parts{"apps": list(parts{"id": "tool", "manual": parts{"verifyPath": place + "/tool", "from": parts{"sha256": sumOf("tool"), "program": "Tool.exe"}}})}
		},
		"source of copy":           restoreFrom("copy", "settings.json"),
		"source of copy, a folder": restoreFrom("copy", "set"),
		"source of merge-json":     restoreFrom("merge-json", "settings.json"),
		"source of merge-ini":      restoreFrom("merge-ini", "settings.ini"),
		"source of append":         restoreFrom("append", "settings.ini"),
		"source that is not there": restoreFrom("copy", "none.json"),
		"target of copy":           restoreTo("copy", "settings.json"),
		"target of merge-json":     restoreTo("merge-json", "settings.json"),
		"target of merge-ini":      restoreTo("merge-ini", "settings.ini"),
		"target of append":         restoreTo("append", "settings.ini"),
		"target of delete-glob":    restoreTo("delete-glob", "set"),
		"registry import file": func(_, place string) parts {
			return parts{"restore": list(parts{"type": "registry-import", "source": place + "/settings.reg", "target": `HKCU\Software\Example`})}
		},
		"link in the setup to a file": func(folder, place string) parts {
			linked(folder, "own/settings.json", place+"/settings.json")
			return parts{"restore": list(parts{"type": "copy", "source": "./own/settings.json", "target": "~/.example"})}
		},
		"link in the setup to a folder": func(folder, place string) parts {
			linked(folder, "own", place)
			return parts{"restore": list(parts{"type": "copy", "source": "./own/settings.json", "target": "~/.example"},
				parts{"type": "registry-import", "source": "./own/settings.reg", "target": `HKCU\Software\Example`})}
		},
		"config set, a file":     set(func(folder, place, _ string) { linked(folder, "configs/set-one/settings.json", place+"/settings.json") }),
		"config set, its folder": set(func(folder, place, _ string) { linked(folder, "configs/set-one", place+"/set") }),
		"config set, its module": set(func(folder, place, snapshot string) { linked(folder, snapshot, place+"/settings.json") }),
		"settings of a module": func(folder, place string) parts {
			lane := bundle.LegacyCaptureID("apps.git")
			linked(folder, "configs/"+lane, place)
			return parts{"apps": list(parts{"id": "git", "refs": parts{"windows": "Git.Git"}}), "configModules": list("apps.git"),
				"legacyConfigLanes": list(manifest.LegacyConfigLane{CaptureID: lane, ModuleID: "apps.git", ModuleSchemaVersion: 1, PayloadRoot: "configs/" + lane}),
				"restore":           list(parts{"type": "copy", "source": "./configs/" + lane + "/settings.ini", "target": "~/.gitconfig", "fromModule": "apps.git", "legacyCaptureId": lane})}
		},
		"looks of the apps": func(folder, place string) parts {
			linked(folder, "looks", place)
			return parts{"apps": list(parts{"id": "git", "refs": parts{"windows": "Git.Git"}})}
		},
		"homeManager.flake":  home(func(place string) parts { return parts{"flake": place} }),
		"homeManager.config": home(func(place string) parts { return parts{"config": place + "/home.nix"} }),
		"homeManager files": home(func(place string) parts {
			return parts{"settings": parts{"files": parts{".example": place + "/settings.json"}}}
		}),
		"homeManager.secrets": home(func(place string) parts {
			return parts{"settings": parts{"git": parts{"userName": "Example"}}, "secrets": list(parts{"name": "token", "path": place + "/tool", "env": "EXAMPLE_FILE"})}
		}),
	}
	for _, goos := range []string{"windows", "linux"} {
		for name, setup := range kinds {
			for _, through := range []string{"", " through a link"} {
				if name == "verify path with a star" && through == "" {
					continue // outside Windows the folder of such a path has no network form any more
				}
				t.Run(goos+" "+name+through, func(t *testing.T) {
					newComputer(t, goos)
					was, sets := captureGOOSFn, loadConfigRestoreCatalogFn
					t.Cleanup(func() { captureGOOSFn, loadConfigRestoreCatalogFn = was, sets })
					captureGOOSFn = func() string { return goos }
					catalog = exampleSets(useWholeCatalogue(t))
					loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
					loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
						return modules.FilterCatalogForPlatform(catalog, goos), nil
					}
					loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
						return catalog, nil, nil
					}
					winget := &sourcesDriver{installed: map[string]string{setsPackage("one"): "1.5", "Git.Git": "2.5"}, asked: map[string][]string{}}
					newDriverFn = func() (driver.Driver, error) { return winget, nil }

					place, looked := watchedShare(t)
					if through != "" {
						near := filepath.Join(t.TempDir(), "near")
						if err := os.Symlink(place, near); err != nil {
							t.Fatal(err)
						}
						place = near
					}
					folder := t.TempDir()
					mf := parts{"version": 1, "name": "example", "apps": list()}
					maps.Copy(mf, setup(folder, place))
					if mf["configCaptures"] != nil {
						mf["version"] = 2
					}
					text, err := json.Marshal(mf)
					if err != nil {
						t.Fatal(err)
					}
					writeTree(t, folder, map[string]string{"setup.jsonc": string(text)})
					path := filepath.Join(folder, "setup.jsonc")

					if looked() {
						t.Fatal("the test itself looked")
					}
					_, _ = RunPlan(PlanFlags{Manifest: path, Events: "jsonl", ShowLeftOut: true, Icons: true})
					byPlan := looked()
					_, _ = RunApply(ApplyFlags{Manifest: path, DryRun: true, Events: "jsonl", ShowLeftOut: true, Icons: true})
					if byPlan || looked() {
						t.Errorf("somebody looked on the share: plan %v, the preview after it %v", byPlan, looked())
					}
				})
			}
		}
	}
}
