// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// readersOfAPath are all functions that read where a setup says that an app is, with what they do for an
// app from a link. A stranger can write that path, and Windows can offer the login of the person to the
// server that it names. So a new function here looks only through lookForManualApp, or compares the text.
var readersOfAPath = map[string]string{
	"lookForManualApp": "the only look: never on a network share for an app with a download",
	"planManualApp":    "apply, its preview and rebuild: through lookForManualApp",
	"verifyManualApp":  "verify, and the check of rebuild: through lookForManualApp",
	"manualPlanAction": "plan: through lookForManualApp, and with --target not at all",
	"comparisonWith":   "scan with a save: through lookForManualApp",
	"driverLanePlan":   "gives the planner only apps with a package: installedByHand takes each app with a download out",

	"checkVerifyPathWithValidation": "the look itself, called by lookForManualApp",
	"checkVerifyPath":               "the look itself, called by checkVerifyPathWithValidation",

	"movedMacApp":     "after lookForManualApp, and only on a Mac",
	"appHoldsLogin":   "text",
	"bring":           "text",
	"leftOutEntry":    "text",
	"update":          "text",
	"installedByHand": "text",
	"noteCopies":      "text",
	"nameMacApps":     "text",
	"isFolderOf":      "text",
	"savedAppOf":      "text",
	"canBe":           "text",
	"match":           "text",
	"missing":         "text",

	"walkValidationModuleDeclarations": "only in a validation run, which confines the path to its own folders",
}

func TestEachReaderOfThePathOfAnAppIsKnown(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declared := range file.Decls {
			function, ok := declared.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(function, func(node ast.Node) bool {
				var word *ast.Ident
				switch node := node.(type) {
				case *ast.SelectorExpr:
					word = node.Sel
				case *ast.CallExpr:
					word, _ = node.Fun.(*ast.Ident)
				}
				if word != nil && slices.Contains([]string{"VerifyPath", "manualPath", "checkVerifyPath", "checkVerifyPathWithValidation", "lookForManualApp", "FindOnHost", "ComputePlan", "ComputePlanForHost"}, word.Name) {
					found[function.Name.Name] = true
				}
				return true
			})
		}
	}
	for name := range found {
		if readersOfAPath[name] == "" {
			t.Errorf("%s reads the path of an app. Say in readersOfAPath what it does for an app from a link, and add a command that looks to TestNoCommandLooksForAnAppFromALinkOnAShare", name)
		}
	}
	for name := range readersOfAPath {
		if !found[name] {
			t.Errorf("%s no longer reads the path of an app", name)
		}
	}
}

// The path leads to a file that is there, so a look would find it. On Windows it names a server.
func TestNoCommandLooksForAnAppFromALinkOnAShare(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		b := newLinkBox(t, goos)
		if goos == "linux" {
			workingBackends(t)
			b.on = func(run func()) { withFakeRealizer(&fakeRealizer{}, run) }
		}
		path := "/" + b.write("tool.exe", "program")
		if runtime.GOOS == "windows" {
			path = `\\server.invalid\share\tool.exe`
		}
		written, _ := json.Marshal(path)
		setup := b.setup(strings.Replace(linkRow("later", "kind=msi"), `"manual": {`, `"manual": {"verifyPath": `+string(written)+`, `, 1))

		app := manifest.App{ID: "later", Download: &manifest.Download{}, Manual: &manifest.ManualApp{VerifyPath: path}}
		for _, preview := range []bool{true, false} {
			if _, exists, onShare, err := lookForManualApp(app, preview, newMacLook()); exists || !onShare || err != nil {
				t.Errorf("%s, preview %v: exists %v, on a share %v, %v", goos, preview, exists, onShare, err)
			}
		}

		planned := b.plan(PlanFlags{Manifest: setup}).row("later")
		preview := b.apply(ApplyFlags{Manifest: setup, DryRun: true}).rows()["later"]
		applied := b.apply(ApplyFlags{Manifest: setup}).rows()["later"]
		checked := b.verify(setup)["later"]
		var rebuilt ApplyAction
		var rebuiltCheck VerifyItem
		b.on(func() {
			raw, err := RunRebuild(RebuildFlags{From: setup, Confirm: true})
			if err != nil {
				t.Fatalf("rebuild: %+v", err)
			}
			rebuilt = raw.(*RebuildResult).Apply.(*ApplyResult).rows()["later"]
			rebuiltCheck = raw.(*RebuildResult).Verify.(*VerifyResult).Results[0]
		})
		for command, got := range map[string][3]string{
			"plan": {planned.CurrentStatus, planned.Reason, planned.Message}, "the preview": {preview.Status, preview.Reason, preview.Message},
			"apply": {applied.Status, applied.Reason, applied.Message}, "rebuild": {rebuilt.Status, rebuilt.Reason, rebuilt.Message},
			"verify": {checked.Status, checked.Reason, checked.Message}, "the check of rebuild": {rebuiltCheck.Status, rebuiltCheck.Reason, rebuiltCheck.Message},
		} {
			if got[0] != "skipped" && got[0] != "skip" || got[1] != restore.ReasonNetworkPathNotChecked || !strings.Contains(got[2], "https://www.example.com/later") {
				t.Errorf("%s on %s: %q, want it not checked, with the page of the app", command, goos, got)
			}
		}
		if len(b.fetched) != 0 {
			t.Errorf("%s: %v asked", goos, b.fetched)
		}
	}
}

// A path on this computer is looked up as before.
func TestAnAppFromALinkIsStillFoundOnThisComputer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool.exe")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := manifest.App{ID: "later", Download: &manifest.Download{}, Manual: &manifest.ManualApp{VerifyPath: path}}
	if found, exists, onShare, err := lookForManualApp(app, false, newMacLook()); !exists || onShare || err != nil {
		t.Errorf("%s: exists %v, on a share %v, %v", found, exists, onShare, err)
	}
}
