// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package snapshot

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// sampleWingetOutput is a realistic winget list output used across tests.
const sampleWingetOutput = `Name                             Id                                Version        Source
---------------------------------------------------------------------------------------------------------
Visual Studio Code               Microsoft.VisualStudioCode        1.85.0         winget
Git                              Git.Git                           2.43.0         winget
Google Chrome                    Google.Chrome                     120.0.6099.130 winget
`

// withFakeExec temporarily replaces ExecCommand with a function that returns
// the given output and error. The original is restored when the returned
// cleanup function is called.
func withFakeExec(output []byte, err error) func() {
	orig := ExecCommand
	ExecCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
		return output, err
	}
	return func() { ExecCommand = orig }
}

// TestTakeSnapshotSource_UsesNonInteractiveFlags guards the winget list call
// against interactive prompts (e.g. the msstore source agreement) that would
// hang or fail on non-interactive stdin, and pins the source-scoped flag set.
func TestTakeSnapshotSource_UsesNonInteractiveFlags(t *testing.T) {
	orig := ExecCommand
	t.Cleanup(func() { ExecCommand = orig })
	var gotArgs []string
	ExecCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
		gotArgs = append([]string{name}, args...)
		return []byte(sampleWingetOutput), nil
	}
	if _, err := TakeSnapshotSource("msstore"); err != nil {
		t.Fatalf("TakeSnapshotSource returned unexpected error: %v", err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"list", "--source msstore", "--accept-source-agreements", "--disable-interactivity"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %q, want to contain %q", joined, want)
		}
	}
}

func TestWingetDetailsSourceParsesARPWithoutTreatingIndentedUpgradeAsHeading(t *testing.T) {
	orig := ExecCommand
	t.Cleanup(func() { ExecCommand = orig })
	var gotArgs []string
	ExecCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
		gotArgs = append([]string{name}, args...)
		return []byte("Google Chrome [Google.Chrome]\n  ARP\\Machine\\X64\\Google Chrome\n  winget [17.14.23]\n"), nil
	}

	details, err := Reader{}.Details("WINGET")
	if err != nil {
		t.Fatalf("WingetDetailsSource: %v", err)
	}
	app, ok := details["google.chrome"]
	if !ok {
		t.Fatalf("details = %#v, want Google.Chrome", details)
	}
	if !app.InventoryRelationshipKnown || len(app.InventoryLocalIdentifiers) != 1 || app.InventoryLocalIdentifiers[0] != `ARP\Machine\X64\Google Chrome` {
		t.Fatalf("details app = %#v", app)
	}
	if _, ok := details["17.14.23"]; ok {
		t.Fatalf("indented upgrade line became a details heading: %#v", details)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"list --details", "--source winget", "--accept-source-agreements", "--disable-interactivity"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %q, want to contain %q", joined, want)
		}
	}
}

func TestParseWingetDetailsParsesRealWindowsCRLFBlocks(t *testing.T) {
	details := parseWingetDetails([]byte("(1/130) Google Chrome [Google.Chrome]\r\nVersion: 150.0\r\nLocal Identifier: ARP\\Machine\\X64\\Google Chrome\r\n"))
	app, ok := details["google.chrome"]
	if !ok {
		t.Fatalf("details = %#v, want Google.Chrome from CRLF output", details)
	}
	if app.Name != "Google Chrome" {
		t.Fatalf("name = %q, want ordinal-free display name", app.Name)
	}
	if !app.InventoryRelationshipKnown || len(app.InventoryLocalIdentifiers) != 1 || app.InventoryLocalIdentifiers[0] != `ARP\Machine\X64\Google Chrome` {
		t.Fatalf("details app = %#v, want authoritative Chrome ARP binding", app)
	}
}

// From a computer with ARM: Winget writes "Arm64", and nothing else in capitals or small letters is sure.
func TestParseWingetDetailsReadsAnARMComputer(t *testing.T) {
	details := parseWingetDetails([]byte("Notepad++ (ARM 64-bit) [Notepad++.Notepad++]\r\nVersion: 8.9.9\r\nPublisher: Notepad++ Team\r\nLocal Identifier: ARP\\Machine\\Arm64\\Notepad++\r\n"))
	if app := details["notepad++.notepad++"]; len(app.InventoryLocalIdentifiers) != 1 || app.InventoryLocalIdentifiers[0] != `ARP\Machine\Arm64\Notepad++` {
		t.Fatalf("details app = %#v, want the ARP binding", app)
	}
}

func TestParseWingetDetailsRetainsBindingsFromRepeatedPackageBlocks(t *testing.T) {
	details := parseWingetDetails([]byte("VC++ Redist [Microsoft.VCRedist.2015+.x64]\n  ARP\\Machine\\X64\\VC Redist\nVC++ Redist [Microsoft.VCRedist.2015+.x64]\n  ARP\\Machine\\X86\\VC Redist\n"))
	app := details["microsoft.vcredist.2015+.x64"]
	if !app.InventoryRelationshipKnown || len(app.InventoryLocalIdentifiers) != 2 || app.InventoryLocalIdentifiers[0] != `ARP\Machine\X64\VC Redist` || app.InventoryLocalIdentifiers[1] != `ARP\Machine\X86\VC Redist` {
		t.Fatalf("details app = %#v, want both ARP bindings", app)
	}
}

func TestTakeSnapshot_ParsesCorrectly(t *testing.T) {
	cleanup := withFakeExec([]byte(sampleWingetOutput), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}

	if len(apps) != 3 {
		t.Fatalf("expected 3 apps, got %d", len(apps))
	}

	// Verify first app.
	if apps[0].Name != "Visual Studio Code" {
		t.Errorf("expected Name=%q, got %q", "Visual Studio Code", apps[0].Name)
	}
	if apps[0].ID != "Microsoft.VisualStudioCode" {
		t.Errorf("expected ID=%q, got %q", "Microsoft.VisualStudioCode", apps[0].ID)
	}
	if apps[0].Version != "1.85.0" {
		t.Errorf("expected Version=%q, got %q", "1.85.0", apps[0].Version)
	}
	if apps[0].Source != "winget" {
		t.Errorf("expected Source=%q, got %q", "winget", apps[0].Source)
	}

	// Verify second app.
	if apps[1].Name != "Git" {
		t.Errorf("expected Name=%q, got %q", "Git", apps[1].Name)
	}
	if apps[1].ID != "Git.Git" {
		t.Errorf("expected ID=%q, got %q", "Git.Git", apps[1].ID)
	}
	if apps[1].Version != "2.43.0" {
		t.Errorf("expected Version=%q, got %q", "2.43.0", apps[1].Version)
	}

	// Verify third app.
	if apps[2].Name != "Google Chrome" {
		t.Errorf("expected Name=%q, got %q", "Google Chrome", apps[2].Name)
	}
	if apps[2].ID != "Google.Chrome" {
		t.Errorf("expected ID=%q, got %q", "Google.Chrome", apps[2].ID)
	}
	if apps[2].Version != "120.0.6099.130" {
		t.Errorf("expected Version=%q, got %q", "120.0.6099.130", apps[2].Version)
	}
}

func TestTakeSnapshot_HeaderOnlyNoData_ReturnsEmptySlice(t *testing.T) {
	headerOnly := `Name                             Id                                Version        Source
---------------------------------------------------------------------------------------------------------
`
	cleanup := withFakeExec([]byte(headerOnly), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}

	if len(apps) != 0 {
		t.Errorf("expected 0 apps, got %d", len(apps))
	}
}

func TestTakeSnapshot_ShortLinesSkipped(t *testing.T) {
	outputWithShortLine := `Name                             Id                                Version        Source
---------------------------------------------------------------------------------------------------------
Visual Studio Code               Microsoft.VisualStudioCode        1.85.0         winget
Short
Git                              Git.Git                           2.43.0         winget
`
	cleanup := withFakeExec([]byte(outputWithShortLine), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}

	// Short line should be skipped; expect 2 apps.
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps (short line skipped), got %d", len(apps))
	}

	if apps[0].ID != "Microsoft.VisualStudioCode" {
		t.Errorf("expected first app ID=%q, got %q", "Microsoft.VisualStudioCode", apps[0].ID)
	}
	if apps[1].ID != "Git.Git" {
		t.Errorf("expected second app ID=%q, got %q", "Git.Git", apps[1].ID)
	}
}

// layoutRow renders one winget-list row by left-padding each field to the
// real column offsets observed from `winget list --source winget` on winget
// v1.28: Name@0, Id@44, Version@89, Available@109. Passing available="" models
// an app that is up to date (no upgrade in the Available column).
func layoutRow(name, id, version, available string) string {
	pad := func(s string, width int) string {
		if len(s) >= width {
			return s
		}
		return s + strings.Repeat(" ", width-len(s))
	}
	return pad(name, 44) + pad(id, 45) + pad(version, 20) + available
}

// TestTakeSnapshot_SourceWingetWithAvailableColumn is a regression guard for the
// real `winget list --source winget` layout: it omits the Source column and
// inserts an "Available" (upgrade) column when any listed app has an upgrade
// pending. The Version column must be bounded at Available, not extended to end
// of line — otherwise a pinned app's version is captured as "1.7.1   1.8.1",
// producing phantom version_drift in verify and apply --repin.
func TestTakeSnapshot_SourceWingetWithAvailableColumn(t *testing.T) {
	header := layoutRow("Name", "Id", "Version", "Available")
	sep := strings.Repeat("-", 120)
	jq := layoutRow("jq", "jqlang.jq", "1.7.1", "1.8.1") // upgrade pending
	git := layoutRow("Git", "Git.Git", "2.43.0", "")     // up to date
	out := strings.Join([]string{header, sep, jq, git}, "\n") + "\n"

	cleanup := withFakeExec([]byte(out), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps, got %d: %+v", len(apps), apps)
	}

	if apps[0].ID != "jqlang.jq" {
		t.Errorf("expected apps[0].ID=%q, got %q", "jqlang.jq", apps[0].ID)
	}
	if apps[0].Version != "1.7.1" {
		t.Errorf("expected apps[0].Version=%q (Available column must not leak in), got %q", "1.7.1", apps[0].Version)
	}
	if apps[1].ID != "Git.Git" {
		t.Errorf("expected apps[1].ID=%q, got %q", "Git.Git", apps[1].ID)
	}
	if apps[1].Version != "2.43.0" {
		t.Errorf("expected apps[1].Version=%q, got %q", "2.43.0", apps[1].Version)
	}
}

// TestTakeSnapshot_AvailableAndSourceColumns covers the multi-source list layout
// (no --source filter) where BOTH Available and Source columns are present:
// Version must be bounded at Available, and Source still captured.
func TestTakeSnapshot_AvailableAndSourceColumns(t *testing.T) {
	pad := func(s string, width int) string {
		if len(s) >= width {
			return s
		}
		return s + strings.Repeat(" ", width-len(s))
	}
	row := func(name, id, version, available, source string) string {
		return pad(name, 44) + pad(id, 45) + pad(version, 20) + pad(available, 16) + source
	}
	header := row("Name", "Id", "Version", "Available", "Source")
	sep := strings.Repeat("-", 130)
	jq := row("jq", "jqlang.jq", "1.7.1", "1.8.1", "winget")
	out := strings.Join([]string{header, sep, jq}, "\n") + "\n"

	cleanup := withFakeExec([]byte(out), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}
	if len(apps) != 1 {
		t.Fatalf("expected 1 app, got %d: %+v", len(apps), apps)
	}
	if apps[0].Version != "1.7.1" {
		t.Errorf("expected Version=%q (Available must not leak in), got %q", "1.7.1", apps[0].Version)
	}
	if apps[0].Source != "winget" {
		t.Errorf("expected Source=%q, got %q", "winget", apps[0].Source)
	}
}

func TestTakeSnapshot_WingetNotFound_ReturnsError(t *testing.T) {
	cleanup := withFakeExec(nil, &exec.Error{Name: "winget", Err: exec.ErrNotFound})
	defer cleanup()

	_, err := TakeSnapshot()
	if err == nil {
		t.Fatal("expected error when winget not found, got nil")
	}

	var execErr *exec.Error
	if !errors.As(err, &execErr) {
		t.Errorf("expected exec.Error, got %T: %v", err, err)
	}
}

func TestIsRuntimePackage(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"Microsoft.VCRedist.2015+.x64", true},
		{"Microsoft.VCLibs.Desktop.14", true},
		{"Microsoft.UI.Xaml.2.8", true},
		{"Microsoft.DotNet.Runtime.8", true},
		{"Microsoft.WindowsAppRuntime.1.4", true},
		{"Microsoft.DirectX.Direct3D", true},
		{"Git.Git", false},
		{"Google.Chrome", false},
		{"Microsoft.VisualStudioCode", false},
	}

	for _, tt := range tests {
		got := IsRuntimePackage(tt.id)
		if got != tt.want {
			t.Errorf("IsRuntimePackage(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestIsStoreID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"9NKSQGP7F2NH", true},   // typical Store ID starting with 9
		{"XPDCFJDKLZJLP8", true}, // typical Store ID starting with XP
		{"Git.Git", false},
		{"Microsoft.VisualStudioCode", false},
	}

	for _, tt := range tests {
		got := IsStoreID(tt.id)
		if got != tt.want {
			t.Errorf("IsStoreID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestTakeSnapshot_NonZeroExitWithOutput_StillParses(t *testing.T) {
	// winget sometimes returns non-zero but still produces valid output.
	cleanup := withFakeExec([]byte(sampleWingetOutput), errors.New("exit status 1"))
	defer cleanup()

	apps, err := TakeSnapshot()
	if unsure := (*Unsure)(nil); !errors.As(err, &unsure) || !unsure.MayLack("Example.Other") {
		t.Fatalf("a list with an error can lack an app, got error: %v", err)
	}

	if len(apps) != 3 {
		t.Errorf("expected 3 apps, got %d", len(apps))
	}
}

// --- WingetExport tests ---

// sampleWingetExportJSON is a realistic winget export output used across tests.
const sampleWingetExportJSON = `{
  "$schema": "https://aka.ms/winget-packages.schema.2.0.json",
  "CreationDate": "2026-03-11T00:00:00.000Z",
  "Sources": [
    {
      "SourceDetails": {
        "Name": "winget",
        "Identifier": "Microsoft.Winget.Source_8wekyb3d8bbwe",
        "Argument": "https://cdn.winget.microsoft.com/cache",
        "Type": "Microsoft.PreIndexed.Package"
      },
      "Packages": [
        { "PackageIdentifier": "Microsoft.VisualStudioCode" },
        { "PackageIdentifier": "Git.Git" },
        { "PackageIdentifier": "Google.Chrome" }
      ]
    }
  ]
}`

// withFakeExecWithFile temporarily replaces ExecCommandWithFile with a function
// that writes the given file content to the outFile path and returns the given
// error.  The original is restored when the returned cleanup function is called.
func withFakeExecWithFile(fileContent []byte, cmdErr error) func() {
	orig := ExecCommandWithFile
	ExecCommandWithFile = func(_ context.Context, outFile string, name string, args ...string) (string, error) {
		if fileContent != nil {
			if writeErr := os.WriteFile(outFile, fileContent, 0600); writeErr != nil {
				return "", writeErr
			}
		}
		return "", cmdErr
	}
	return func() { ExecCommandWithFile = orig }
}

func TestParseWingetExport_ParsesCorrectly(t *testing.T) {
	apps, err := parseWingetExport([]byte(sampleWingetExportJSON))
	if err != nil {
		t.Fatalf("parseWingetExport returned unexpected error: %v", err)
	}

	if len(apps) != 3 {
		t.Fatalf("expected 3 apps, got %d", len(apps))
	}

	expected := []struct{ id, source string }{
		{"Microsoft.VisualStudioCode", "winget"},
		{"Git.Git", "winget"},
		{"Google.Chrome", "winget"},
	}

	for i, want := range expected {
		if apps[i].ID != want.id {
			t.Errorf("apps[%d].ID = %q, want %q", i, apps[i].ID, want.id)
		}
		if apps[i].Source != want.source {
			t.Errorf("apps[%d].Source = %q, want %q", i, apps[i].Source, want.source)
		}
		// Name is not populated by export — it comes from the display-name map.
		if apps[i].Name != "" {
			t.Errorf("apps[%d].Name = %q, want empty (export does not provide names)", i, apps[i].Name)
		}
	}
}

func TestParseWingetExport_EmptyInput_ReturnsNil(t *testing.T) {
	apps, err := parseWingetExport([]byte(""))
	if err != nil {
		t.Fatalf("expected no error on empty input, got: %v", err)
	}
	if apps != nil {
		t.Errorf("expected nil slice for empty input, got %v", apps)
	}
}

func TestParseWingetExport_NoSources_ReturnsEmpty(t *testing.T) {
	input := `{"Sources": []}`
	apps, err := parseWingetExport([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 0 {
		t.Errorf("expected 0 apps, got %d", len(apps))
	}
}

func TestParseWingetExport_SkipsEmptyPackageIdentifier(t *testing.T) {
	input := `{
  "Sources": [{
    "SourceDetails": {"Name": "winget"},
    "Packages": [
      {"PackageIdentifier": "Git.Git"},
      {"PackageIdentifier": ""},
      {"PackageIdentifier": "Google.Chrome"}
    ]
  }]
}`
	apps, err := parseWingetExport([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps (empty identifier skipped), got %d", len(apps))
	}
	if apps[0].ID != "Git.Git" {
		t.Errorf("expected apps[0].ID=%q, got %q", "Git.Git", apps[0].ID)
	}
	if apps[1].ID != "Google.Chrome" {
		t.Errorf("expected apps[1].ID=%q, got %q", "Google.Chrome", apps[1].ID)
	}
}

func TestParseWingetExport_MultipleSourcesNotIncluded(t *testing.T) {
	// In practice winget export --source winget returns only the winget source.
	// Verify the parser handles multiple sources correctly if they appear.
	input := `{
  "Sources": [
    {
      "SourceDetails": {"Name": "winget"},
      "Packages": [{"PackageIdentifier": "Git.Git"}]
    },
    {
      "SourceDetails": {"Name": "msstore"},
      "Packages": [{"PackageIdentifier": "9NKSQGP7F2NH"}]
    }
  ]
}`
	apps, err := parseWingetExport([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps across sources, got %d", len(apps))
	}
	if apps[0].Source != "winget" {
		t.Errorf("apps[0].Source = %q, want %q", apps[0].Source, "winget")
	}
	if apps[1].Source != "msstore" {
		t.Errorf("apps[1].Source = %q, want %q", apps[1].Source, "msstore")
	}
}

func TestParseWingetExport_InvalidJSON_ReturnsError(t *testing.T) {
	_, err := parseWingetExport([]byte("{not valid json"))
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestWingetExport_ParsesCorrectly(t *testing.T) {
	cleanup := withFakeExecWithFile([]byte(sampleWingetExportJSON), nil)
	defer cleanup()

	apps, err := Reader{}.Export("winget")
	if err != nil {
		t.Fatalf("WingetExport returned unexpected error: %v", err)
	}

	if len(apps) != 3 {
		t.Fatalf("expected 3 apps, got %d", len(apps))
	}

	if apps[0].ID != "Microsoft.VisualStudioCode" {
		t.Errorf("expected ID=%q, got %q", "Microsoft.VisualStudioCode", apps[0].ID)
	}
	if apps[1].ID != "Git.Git" {
		t.Errorf("expected ID=%q, got %q", "Git.Git", apps[1].ID)
	}
	if apps[2].ID != "Google.Chrome" {
		t.Errorf("expected ID=%q, got %q", "Google.Chrome", apps[2].ID)
	}
}

func TestWingetExport_WingetNotFound_ReturnsError(t *testing.T) {
	cleanup := withFakeExecWithFile(nil, &exec.Error{Name: "winget", Err: exec.ErrNotFound})
	defer cleanup()

	_, err := Reader{}.Export("winget")
	if err == nil {
		t.Fatal("expected error when winget not found, got nil")
	}

	var execErr *exec.Error
	if !errors.As(err, &execErr) {
		t.Errorf("expected exec.Error, got %T: %v", err, err)
	}
}

func TestWingetExport_NonZeroExitButFileWritten_StillParses(t *testing.T) {
	// winget export may return non-zero but still produce a valid file.
	cleanup := withFakeExecWithFile([]byte(sampleWingetExportJSON), errors.New("exit status 1"))
	defer cleanup()

	apps, err := Reader{}.Export("winget")
	if err != nil {
		t.Fatalf("WingetExport should parse output even with non-zero exit, got error: %v", err)
	}

	if len(apps) != 3 {
		t.Errorf("expected 3 apps, got %d", len(apps))
	}
}

func TestWingetExport_NonZeroExitWithEmptyFile_ReturnsError(t *testing.T) {
	cmdErr := errors.New("exit status 1")
	cleanup := withFakeExecWithFile(nil, cmdErr)
	defer cleanup()

	apps, err := Reader{}.Export("winget")
	if !errors.Is(err, cmdErr) {
		t.Fatalf("WingetExport error = %v, want command error %v", err, cmdErr)
	}
	if apps != nil {
		t.Fatalf("WingetExport apps = %v, want nil on command failure", apps)
	}
}

// ---------------------------------------------------------------------------
// IsRuntimePackage edge cases (mirrors Pester Capture.Filters.RuntimePackages)
// ---------------------------------------------------------------------------

func TestIsRuntimePackage_EmptyString(t *testing.T) {
	if IsRuntimePackage("") {
		t.Error("expected false for empty string")
	}
}

func TestIsRuntimePackage_RegularMicrosoftApps(t *testing.T) {
	// These are Microsoft apps but NOT runtimes.
	nonRuntime := []string{
		"Microsoft.VisualStudioCode",
		"Microsoft.PowerShell",
		"Microsoft.WindowsTerminal",
	}
	for _, id := range nonRuntime {
		if IsRuntimePackage(id) {
			t.Errorf("IsRuntimePackage(%q) = true, want false", id)
		}
	}
}

func TestIsRuntimePackage_AllRuntimeFamilies(t *testing.T) {
	runtimes := []struct {
		id   string
		desc string
	}{
		{"Microsoft.VCRedist.2015+.x64", "VCRedist"},
		{"Microsoft.VCRedist.2019.x86", "VCRedist variant"},
		{"Microsoft.VCLibs.140.00", "VCLibs"},
		{"Microsoft.VCLibs.Desktop", "VCLibs Desktop"},
		{"Microsoft.UI.Xaml.2.7", "UI Xaml 2.7"},
		{"Microsoft.UI.Xaml.2.8", "UI Xaml 2.8"},
		{"Microsoft.DotNet.DesktopRuntime.6", "DotNet DesktopRuntime"},
		{"Microsoft.DotNet.SDK.8", "DotNet SDK"},
		{"Microsoft.WindowsAppRuntime.1.4", "WindowsAppRuntime"},
		{"Microsoft.DirectX.Runtime", "DirectX Runtime"},
	}
	for _, tt := range runtimes {
		if !IsRuntimePackage(tt.id) {
			t.Errorf("IsRuntimePackage(%q) [%s] = false, want true", tt.id, tt.desc)
		}
	}
}

func TestIsRuntimePackage_NonMicrosoftApps(t *testing.T) {
	nonRuntime := []string{"Git.Git", "Mozilla.Firefox"}
	for _, id := range nonRuntime {
		if IsRuntimePackage(id) {
			t.Errorf("IsRuntimePackage(%q) = true, want false", id)
		}
	}
}

// ---------------------------------------------------------------------------
// IsStoreID edge cases (mirrors Pester Capture.Filters.StoreApps)
// ---------------------------------------------------------------------------

func TestIsStoreID_9NPattern(t *testing.T) {
	if !IsStoreID("9NBLGGH4NNS1") {
		t.Error("expected true for 9N* store ID pattern")
	}
}

func TestIsStoreID_XPPattern(t *testing.T) {
	if !IsStoreID("XPDC2RH70K22MN") {
		t.Error("expected true for XP* store ID pattern")
	}
}

func TestIsStoreID_RegularWingetID(t *testing.T) {
	regular := []string{"Git.Git", "Microsoft.VisualStudioCode", "Mozilla.Firefox"}
	for _, id := range regular {
		if IsStoreID(id) {
			t.Errorf("IsStoreID(%q) = true, want false", id)
		}
	}
}

func TestIsStoreID_EmptyString(t *testing.T) {
	if IsStoreID("") {
		t.Error("expected false for empty string")
	}
}

// ---------------------------------------------------------------------------
// Carriage return spinner cleanup (mirrors winget output edge cases)
// ---------------------------------------------------------------------------

func TestParseWingetList_CRSpinnerCleanup(t *testing.T) {
	// Winget writes progress spinners using \r. The parser must take text
	// after the last \r on each line.
	outputWithCR := "Some spinner\rName                             Id                                Version        Source\n" +
		"---------------------------------------------------------------------------------------------------------\n" +
		"Spinner\rGit                              Git.Git                           2.43.0         winget\n"

	cleanup := withFakeExec([]byte(outputWithCR), nil)
	defer cleanup()

	apps, err := TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot returned unexpected error: %v", err)
	}

	if len(apps) != 1 {
		t.Fatalf("expected 1 app after CR cleanup, got %d", len(apps))
	}
	if apps[0].ID != "Git.Git" {
		t.Errorf("expected ID=%q, got %q", "Git.Git", apps[0].ID)
	}
}

// ---------------------------------------------------------------------------
// Display name map edge case: empty output
// ---------------------------------------------------------------------------

// A look gives no agreement for the person, and it says which source waits for one.
func TestLooking(t *testing.T) {
	orig, save, saveFile := runLook, ExecCommand, ExecCommandWithFile
	t.Cleanup(func() { runLook, ExecCommand, ExecCommandWithFile = orig, save, saveFile })
	ExecCommand = func(context.Context, string, ...string) ([]byte, error) {
		t.Error("the command of a save")
		return nil, nil
	}
	ExecCommandWithFile = func(context.Context, string, string, ...string) (string, error) {
		t.Error("the command of a save")
		return "", nil
	}
	const exported = `{"Sources":[{"Packages":[{"PackageIdentifier":"Example.Notes","Version":"1.0"}]}]}`
	const listed = "Name  Id            Version\n---------------------------\nNotes Example.Notes 1.0\n"
	broken := errors.New("broken")
	reads := map[string]func(Reader) (int, error){
		"export":  func(r Reader) (int, error) { apps, err := r.Export("winget"); return len(apps), err },
		"list":    func(r Reader) (int, error) { apps, err := r.List("winget"); return len(apps), err },
		"details": func(r Reader) (int, error) { apps, err := r.Details("winget"); return len(apps), err },
	}
	for name, read := range reads {
		for _, tc := range []struct {
			name    string
			code    uint32
			err     error
			written bool
			want    error
		}{
			{"an answer", 0, nil, true, nil},
			{"an answer with a warning", 0x8A150006, nil, true, nil},
			{"waits for an agreement", 0x8A150046, nil, true, driver.ErrUpdatesNeedPersonalAnswer},
			{"cannot start", 0, broken, false, broken},
		} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				var asked []string
				runLook = func(_ context.Context, cmd *exec.Cmd, _ ...string) (string, int, error) {
					asked = cmd.Args
					if at := slices.Index(cmd.Args, "-o"); at > 0 && tc.written {
						if err := os.WriteFile(cmd.Args[at+1], []byte(exported), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					out := listed
					if name == "details" {
						out = "(1/1) Notes [Example.Notes]\nVersion: 1.0\n"
					}
					if tc.err != nil {
						out = ""
					}
					return out, int(tc.code), tc.err
				}
				count, err := read(Looking(context.Background()))
				if !errors.Is(err, tc.want) || (count == 1) != (tc.want == nil) {
					t.Errorf("%d apps, error %v; want error %v", count, err, tc.want)
				}
				if slices.Contains(asked, "--accept-source-agreements") || !slices.Contains(asked, "--disable-interactivity") {
					t.Errorf("asked %q", asked)
				}
			})
		}
		t.Run(name+" ends with its context", func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			runLook = func(_ context.Context, cmd *exec.Cmd, _ ...string) (string, int, error) {
				if at := slices.Index(cmd.Args, "-o"); at > 0 {
					_ = os.WriteFile(cmd.Args[at+1], []byte(exported), 0o600)
				}
				cancel()
				return listed, -1, ctx.Err()
			}
			if count, err := read(Looking(ctx)); !errors.Is(err, context.Canceled) || count > 0 {
				t.Errorf("%d apps, error %v; want no part of a list and the end of the context", count, err)
			}
		})
	}
}

// A computer can have Winget without one of its sources, for example without the Store.
func TestASourceThatWingetDoesNotHave(t *testing.T) {
	look, save, saveFile := runLook, ExecCommand, ExecCommandWithFile
	t.Cleanup(func() { runLook, ExecCommand, ExecCommandWithFile = look, save, saveFile })
	const text = "The source does not exist: msstore\n"
	for _, code := range []uint32{0x8A150012, 0x8A15003A} {
		runLook = func(context.Context, *exec.Cmd, ...string) (string, int, error) { return text, int(code), nil }
		ExecCommand = func(context.Context, string, ...string) ([]byte, error) { return nil, exitCode(code) }
		ExecCommandWithFile = func(context.Context, string, string, ...string) (string, error) { return text, exitCode(code) }
		for name, winget := range map[string]Reader{"a look": Looking(context.Background()), "a save": Within(context.Background())} {
			_, exported := winget.Export("msstore")
			_, listed := winget.List("msstore")
			_, details := winget.Details("msstore")
			for _, err := range []error{exported, listed, details} {
				if !errors.Is(err, ErrNoSource) {
					t.Errorf("%s with %#x: error %v, want ErrNoSource", name, code, err)
				}
			}
		}
	}
}

// A save waits for Winget as long as a look does.
func TestASaveEndsWithItsContext(t *testing.T) {
	saveFile := ExecCommandWithFile
	t.Cleanup(func() { ExecCommandWithFile = saveFile })
	ctx, cancel := context.WithCancel(context.Background())
	ExecCommandWithFile = func(asked context.Context, file, _ string, _ ...string) (string, error) {
		if asked != ctx {
			t.Error("Winget does not end with the context")
		}
		cancel()
		return "", os.WriteFile(file, []byte(`{"Sources":[{"Packages":[{"PackageIdentifier":"Example.Notes","Version":"1.0"}]}]}`), 0o600)
	}
	if apps, err := Within(ctx).Export("winget"); len(apps) != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("%d apps, error %v; want no part of a list and the end of the context", len(apps), err)
	}
	if _, err := defaultExecCommand(ctx, "go", "version"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want the end of the context", err)
	}
}

func TestParseWingetDetailsWithAPublisherInBrackets(t *testing.T) {
	const notes = "Notes [Example.Notes]\nVersion: 1.0\nPublisher: Example [Team]\nLocal Identifier: ARP\\Machine\\X64\\Notes\n"
	for name, tc := range map[string]struct {
		text string
		want int
	}{
		"one app":  {notes, 1},
		"two apps": {"(1/2) " + notes + "(2/2) Paint [Example.Paint]\nPublisher: Example [Team]\n", 2},
	} {
		details := parseWingetDetails([]byte(tc.text))
		if len(details) != tc.want || len(details["example.notes"].InventoryLocalIdentifiers) != 1 {
			t.Errorf("%s: %+v", name, details)
		}
	}
}

// Winget searches the source once for each installed app. When a part of the searches fails, it says so,
// writes the other apps and ends with 0. The texts are those of its translations.
func TestExport_AListThatLacksAPart(t *testing.T) {
	look, save := runLook, ExecCommandWithFile
	t.Cleanup(func() { runLook, ExecCommandWithFile = look, save })
	for name, tc := range map[string]struct {
		source, text string
		want         error
	}{
		"English":              {"msstore", "Failed when searching source; results will not be included: msstore\r\n", driver.ErrUpdatesUnreachable},
		"the source winget":    {"winget", "Failed when searching source; results will not be included: winget\n", driver.ErrUpdatesUnreachable},
		"after a progress bar": {"msstore", "\r   - \r   \\ \r            \rFailed when searching source; results will not be included: msstore\r\nInstalled package is not available from any source: Paint\r\n", driver.ErrUpdatesUnreachable},
		"French":               {"msstore", "Échec lors de la recherche de la source ; les résultats ne seront pas inclus\u00a0: msstore\n", driver.ErrUpdatesUnreachable},
		"Italian":              {"msstore", "Errore durante la ricerca nell'origine; i risultati non verranno inclusi: 'msstore'\n", driver.ErrUpdatesUnreachable},
		"Korean":               {"msstore", "원본을 검색하는 동안 실패했습니다. 결과가 포함되지 않습니다. msstore\n", driver.ErrUpdatesUnreachable},
		"Chinese":              {"msstore", "搜索源时失败;结果将不包括在内： msstore\n", driver.ErrUpdatesUnreachable},
		"without a network":    {"winget", "Failed in attempting to update the source: winget\r\n", nil},
		"German, no network":   {"winget", "Fehler beim Versuch, die Quelle zu aktualisieren: winget\n", nil},
		"Italian, no network":  {"winget", "\r   - \rNon è stato possibile aggiornare l'origine: winget\n", nil},
		"Korean, no network":   {"winget", "원본을 업데이트하지 못했습니다. winget\n", nil},
		"neither of the two":   {"winget", "Failed in attempting to update the source: winget\nFailed when searching source; results will not be included: winget\n", driver.ErrUpdatesUnreachable},
		"a package":            {"winget", "Package license agreement is required: Example.winget\n", nil},
		"no text":              {"msstore", "", nil},
		"both, without winget": {"", "Failed when searching source; results will not be included: winget\n", driver.ErrUpdatesUnreachable},
		"both, not the Store":  {"", "Failed when searching source; results will not be included: msstore\n", driver.ErrUpdatesUnreachable},
		"both, no network":     {"", "Failed in attempting to update the source: winget\n", nil},
		"another source":       {"winget", "Failed when searching source; results will not be included: msstore\n", nil},
		"an unknown app":       {"winget", "Installed package is not available from any source: Paint for winget\n", nil},
		"an unknown version":   {"winget", "Installed version of package is not available from any source: Example.Paint 1.0 winget\n", nil},
		"an agreement":         {"winget", "Package license agreement is required: Example.Paint\nThe source is winget\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			list := []byte(`{"Sources":[{"Packages":[{"PackageIdentifier":"Example.Notes","Version":"1.0"}]}]}`)
			var asked []string
			runLook = func(_ context.Context, cmd *exec.Cmd, _ ...string) (string, int, error) {
				asked = cmd.Args
				return tc.text, 0, os.WriteFile(cmd.Args[slices.Index(cmd.Args, "-o")+1], list, 0o600)
			}
			ExecCommandWithFile = func(_ context.Context, file, _ string, args ...string) (string, error) {
				asked = args
				return tc.text, os.WriteFile(file, list, 0o600)
			}
			for name, winget := range map[string]Reader{"a look": Looking(context.Background()), "a save": {}} {
				if apps, err := winget.Export(tc.source); slices.Contains(asked, "--source") != (tc.source != "") || !errors.Is(err, tc.want) || len(apps) != 1 {
					t.Errorf("%s: %d apps, error %v; want the one of the list and error %v", name, len(apps), err, tc.want)
				}
			}
		})
	}
}

func TestParseWingetDetailsReadsThePackageOfAStoreApp(t *testing.T) {
	apps := parseWingetDetails([]byte("(1/2) Example Notes [9NEXAMPLE001]\r\nVersion: 1.2\r\nLocal Identifier: MSIX\\Example.Notes_1.2.0.0_x64__8wekyb3d8bbwe\r\n\r\n(2/2) Player [Vendor.Player]\r\nLocal Identifier: ARP\\Machine\\X64\\player\r\n"))
	if got := apps["9nexample001"].StorePackage; got != "Example.Notes_1.2.0.0_x64__8wekyb3d8bbwe" {
		t.Errorf("the Store app has the package %q", got)
	}
	if got := apps["vendor.player"].StorePackage; got != "" {
		t.Errorf("a program has the package %q", got)
	}
}
