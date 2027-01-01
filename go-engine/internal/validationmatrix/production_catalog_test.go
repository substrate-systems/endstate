// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationmatrix

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestHashBoundTextAssetsArePinnedToLF(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join(productionCatalogRepoRoot(t), ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]struct{}{}
	for _, line := range strings.Split(string(data), "\n") {
		lines[strings.TrimSpace(line)] = struct{}{}
	}
	for _, required := range []string{
		"modules/apps/**/seed.ps1 text eol=lf",
		"modules/apps/**/validation-fixtures/** text eol=lf",
		"go-engine/internal/validationharness/testdata/restore-contract/** text eol=lf",
	} {
		if _, ok := lines[required]; !ok {
			t.Errorf(".gitattributes missing %q", required)
		}
	}
}

// sync-revisions reads every module of the catalog itself, so a module that only the
// catalog loader accepts would stop the command for all of them.
func TestSyncRevisionsAcceptsTheProductionCatalog(t *testing.T) {
	t.Parallel()

	result, err := SyncRevisions(productionCatalogRepoRoot(t), false, time.Now().UTC())
	if err != nil || result != (RevisionSyncResult{}) {
		t.Fatalf("SyncRevisions = %+v, %v (code %q)", result, err, ErrorCode(err))
	}
}

func TestProductionCatalogValidationMetadataIsComplete(t *testing.T) {
	t.Parallel()

	repoRoot := productionCatalogRepoRoot(t)
	catalog, err := LoadCatalog(repoRoot, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}

	if len(catalog.Modules) == 0 || len(catalog.Modules) != len(catalog.Records) {
		t.Fatalf("production catalog has %d modules and %d validation records", len(catalog.Modules), len(catalog.Records))
	}

	wantOneWay := prefixedModuleIDs(strings.Fields(`
		azure-data-studio cobian-reflector cursor dbpoweramp gpu-tweak-iii marmoset-toolbag modo
		mullvad-browser mysql-workbench parsec poetry realvnc-viewer ripgrep
		serato-dj spyder staxrip tigervnc vorta vscode vscodium windsurf
	`))
	wantInstallOnly := prefixedModuleIDs(strings.Fields(`
		aida64 anki anydesk aria2 aws-cli betterbird bitwarden bitwarden-cli bizhawk brave bruno btop
		claude-desktop clementine cloudflared conda cryptomator dbgate deno devin-desktop digikam discord ditto
		docker-desktop duplicati dxo-photolab electronic-id endstate fancontrol fastrawviewer faststone-image-viewer
		ferdium ffmpeg files firefox flycast free-download-manager freecommander git glasswire go
		google-chrome gpu-z greenshot helm heroic insomnia internet-download-manager irfanview
		itunes kate keepass keepassxc kopia ksnip kubectl kvirc libre-hardware-monitor macrium-reflect mailbird
		makemkv malwarebytes mariadb-server maven mediamonkey microsoft-edge motrix mremoteng musescore netbird nodejs
		nomachine nomacs nordvpn obs-studio ocenaudio oh-my-posh ollama onlyoffice-desktop opencode-desktop
		openvpn-connect pdf-xchange-editor peazip picard picgo pipx plex pnpm portmaster postgresql-18 potplayer premiere-pro
		prism-launcher process-lasso proton-vpn python-3-14 qbittorrent qownnotes rambox rancher-desktop rclone redisinsight rekordbox remmina
		remote-desktop-manager resilio-sync revo-uninstaller royal-ts rpcs3 rustdesk screenpresso sharex
		shutter-encoder signal slack smartmontools spotify sqlitestudio steam strawberry stream-deck
		sumatra-pdf syncthing tableplus tailscale telegram temurin-8-jre terraform tesseract texstudio thunderbird tixati
		totalcommander treesize-free ultimate-vocal-remover uv virtualbox vlc warp-terminal waveform winbox
		winscp wireguard wiztree wps-office xnconvert xtreme-download-manager yt-dlp yubikey-manager
		yubikey-manager-cli zoom
	`))
	wantMixedReasons := map[string]string{
		"apps.azure-data-studio": "restore-would-replace-accounts",
		"apps.cursor":            "non-restorable-inventory",
		"apps.mysql-workbench":   "restore-would-replace-accounts",
		"apps.vscode":            "non-restorable-inventory",
		"apps.vscodium":          "non-restorable-inventory",
		"apps.windsurf":          "non-restorable-inventory",
	}

	scenarioKinds := map[ScenarioKind]int{}
	liveModes := map[LiveMode]int{}
	gotOneWay := make([]string, 0, len(wantOneWay))
	gotInstallOnly := make([]string, 0, len(wantInstallOnly))
	totalScenarios := 0
	for moduleID, record := range catalog.Records {
		liveModes[record.Live.Mode]++
		if len(record.Quarantines) != 0 {
			t.Errorf("%s quarantines = %d, want zero", moduleID, len(record.Quarantines))
		}
		for _, scenario := range record.Synthetic.Scenarios {
			totalScenarios++
			scenarioKinds[scenario.Mode]++
			switch scenario.Mode {
			case ScenarioCaptureContract, ScenarioRestoreContract:
				gotOneWay = append(gotOneWay, moduleID)
				review := scenario.Review
				if review == nil {
					t.Errorf("%s one-way scenario has no review", moduleID)
					continue
				}
				wantReason := "documented-sensitive-one-way"
				wantReviewedOn := "2026-07-22"
				if catalog.Modules[moduleID].UsesImplicitConfigGeneration() {
					// Each flat-variant capture review carries the date of the change that made it.
					wantReason, wantReviewedOn = "capture-provenance-only", map[string]string{"apps.ripgrep": "2026-11-05", "apps.poetry": "2026-11-07"}[moduleID]
				}
				if mixedReason, ok := wantMixedReasons[moduleID]; ok {
					wantReason = mixedReason
					if mixedReason == "restore-would-replace-accounts" {
						wantReviewedOn = "2026-12-22"
					}
				}
				if review.Decision != "approved-one-way" || review.ReasonCode != wantReason ||
					review.Reviewer != "endstate-maintainers" || review.ReviewedOn != wantReviewedOn ||
					strings.TrimSpace(review.Evidence) == "" {
					t.Errorf("%s one-way review = %+v, want frozen reviewed decision with reason %q", moduleID, review, wantReason)
				}
			case ScenarioInstallContract:
				gotInstallOnly = append(gotInstallOnly, moduleID)
			}
		}
	}

	wantScenarioKinds := map[ScenarioKind]int{
		ScenarioConfigRoundtripV1:  223,
		ScenarioCaptureContract:    21,
		ScenarioInstallContract:    len(wantInstallOnly),
		ScenarioConfigGenerationV2: 30,
		ScenarioConfigMigrationV2:  1,
		ScenarioRestoreContract:    0,
	}
	wantTotal := 0
	for kind, want := range wantScenarioKinds {
		wantTotal += want
		if got := scenarioKinds[kind]; got != want {
			t.Errorf("scenario kind %s count = %d, want %d", kind, got, want)
		}
	}
	if totalScenarios != wantTotal {
		t.Errorf("synthetic scenario count = %d, want %d", totalScenarios, wantTotal)
	}
	const manualCount = 62
	wantLiveModes := map[LiveMode]int{
		LiveCandidate:     len(catalog.Modules) - manualCount,
		LiveManual:        manualCount,
		LiveHosted:        0,
		LiveBlocked:       0,
		LiveLab:           0,
		LiveNotApplicable: 0,
	}
	for mode, want := range wantLiveModes {
		if got := liveModes[mode]; got != want {
			t.Errorf("live mode %s count = %d, want %d", mode, got, want)
		}
	}

	assertModuleIDSet(t, "reviewed one-way", gotOneWay, wantOneWay)
	assertModuleIDSet(t, "install-only", gotInstallOnly, wantInstallOnly)
}

func TestProductionCatalogKeepsExplicitVerificationOverrides(t *testing.T) {
	t.Parallel()

	catalog, err := LoadCatalog(productionCatalogRepoRoot(t), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for moduleID, record := range catalog.Records {
		for _, scenario := range record.Synthetic.Scenarios {
			if scenario.MinimumAssertions[AssertionVerify] == 2 {
				got = append(got, moduleID)
			}
		}
	}
	want := prefixedModuleIDs([]string{"houdini", "maya", "rawtherapee", "rustup-cargo", "ssms"})
	assertModuleIDSet(t, "explicit verify: 2 overrides", got, want)
}

func productionCatalogRepoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
}

func prefixedModuleIDs(names []string) []string {
	ids := make([]string, len(names))
	for index, name := range names {
		ids[index] = "apps." + name
	}
	sort.Strings(ids)
	return ids
}

func assertModuleIDSet(t *testing.T, name string, got, want []string) {
	t.Helper()
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s module IDs:\n got %v\nwant %v", name, got, want)
	}
}
