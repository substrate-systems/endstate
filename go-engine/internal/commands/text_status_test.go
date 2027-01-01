// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// engineWords reads from the source of the engine each word that it gives to a status or a
// reason, and the states of a planned module's files.
func engineWords(t *testing.T) (statuses, reasons, planFiles map[string]bool) {
	t.Helper()
	statuses, reasons, planFiles = map[string]bool{}, map[string]bool{}, map[string]bool{}
	plain := regexp.MustCompile(`^[a-z][a-z_-]*$`)
	take := func(name string, values ...ast.Expr) {
		name = strings.ToLower(name)
		into := map[string]bool(nil)
		switch {
		case strings.HasPrefix(name, "planfiles"):
			into = planFiles
		case strings.Contains(name, "reason"):
			into = reasons
		case strings.Contains(name, "status") || name == "plannedaction" || name == "state":
			into = statuses
		default:
			return
		}
		for _, value := range values {
			// Only the value itself counts, not a word that an expression compares with.
			if literal, ok := value.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if word, err := strconv.Unquote(literal.Value); err == nil && plain.MatchString(word) {
					into[word] = true
				}
			}
		}
	}
	for _, folder := range []string{"commands", "driver", "planner", "portable", "restore", "discovery", "bundle", "modules", "realizer", "configrestore", "nativepackage"} {
		files, _ := filepath.Glob(filepath.Join("..", folder, "*.go"))
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			planTarget := filepath.Base(name) == "plan_target.go"
			ast.Inspect(file, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.ValueSpec:
					for i, name := range n.Names {
						if i < len(n.Values) {
							take(name.Name, n.Values[i])
							if kind, ok := n.Type.(*ast.Ident); ok && strings.HasSuffix(kind.Name, "State") {
								take("state", n.Values[i])
							}
						}
					}
				case *ast.KeyValueExpr:
					if key, ok := n.Key.(*ast.Ident); ok {
						take(key.Name, n.Value)
						if planTarget && key.Name == "Files" {
							take("planFiles", n.Value)
						}
					}
				case *ast.AssignStmt:
					if len(n.Lhs) != len(n.Rhs) {
						break
					}
					for i, left := range n.Lhs {
						switch name := left.(type) {
						case *ast.Ident:
							take(name.Name, n.Rhs[i])
						case *ast.SelectorExpr:
							take(name.Sel.Name, n.Rhs[i])
							if planTarget && name.Sel.Name == "Files" {
								take("planFiles", n.Rhs[i])
							}
						}
					}
				}
				return true
			})
		}
	}
	return statuses, reasons, planFiles
}

// The words that say that a thing is as the setup wants it, those that say it in a preview,
// and all others. A new word of the engine fails the test until it stands here.
var (
	doneWords    = strings.Fields("installed present restored skipped_up_to_date applied pass captured succeeded")
	plannedWords = strings.Fields("to_install planned drift")
	otherWords   = strings.Fields(`
		absent action_required added ambiguous available changed committed complete completed config_only configured configuring
		current discarded dry-run error fail failed included incomplete install installing kept left
		missing no_save none not_available not_checked not_in_profile nothing_to_save not_applicable partial
		pending preview removed resolved reverted rollback_failed rolled_back running saved skip skipped
		skipped_missing_source undone uninstalled unknown unresolved unsupported updated warn with_endstate would_export`)
)

type spot struct{ heading, count string }

// textKind is one kind of thing that a text lists.
type textKind struct {
	name    string
	line    string // the closing line that counts it
	preview bool
	places  map[string]spot // where each status stands
	other   spot            // where every other one stands
	special func(status, reason string) (spot, bool)
	silent  func(status, reason string) bool // the text needs no reason
	text    func(status, reason string) string
}

const thing = "example-thing"

func textKinds() (kinds []textKind) {
	installed, here, failed, out := spot{"Installed", "installed"}, spot{"Here already", "here already"}, spot{"Failed", "failed"}, spot{"Not installed", "not installed"}
	byHand := spot{"You install these yourself", "for you to install"}
	for _, rebuild := range []bool{false, true} {
		wrap := func(r *ApplyResult) string {
			var data any = r
			if rebuild {
				data = &RebuildResult{DryRun: r.DryRun, Apply: r, Verify: &VerifyResult{}}
			}
			text := Text(data, false)
			return text
		}
		for _, preview := range []bool{false, true} {
			name := map[bool]string{false: "apply", true: "rebuild"}[rebuild] + map[bool]string{false: "", true: " preview"}[preview]
			in := func(live, ahead spot) spot {
				if preview {
					return ahead
				}
				return live
			}
			app := textKind{name: name + ": app", line: "Apps", preview: preview, other: spot{"Without an answer", "without an answer"},
				places: map[string]spot{"present": here, "failed": failed, "skipped": out,
					"installed": in(installed, spot{"Would be installed", "to install"})},
				special: func(status, reason string) (spot, bool) {
					switch {
					case reason == "manual_required":
						return byHand, true
					case reason == "version_drift" && (status == "present" || status == "installed"):
						return in(spot{"Here, but in another version than in the setup, so the check failed", "in another version"},
							spot{"Here, and would change to the version of the setup", "to change to another version"}), true
					}
					return spot{}, false
				},
				silent: func(_, reason string) bool { return reason == "manual_required" },
				text: func(status, reason string) string {
					return wrap(&ApplyResult{DryRun: preview, Actions: []ApplyAction{{ID: thing, Status: status, Reason: reason}}})
				}}
			if preview {
				app.places["to_install"] = spot{"Would be installed", "to install"}
			} else {
				app.silent = func(status, reason string) bool { return reason == "manual_required" || status == "to_install" }
			}
			preference := preferenceKind(name, preview, in(spot{"Preferences that were set", "set"}, spot{"Preferences that would be set", "to set"}),
				func(s portable.Result) string {
					return wrap(&ApplyResult{DryRun: preview, Settings: []portable.Result{s}})
				})
			kinds = append(kinds, app, preference)
			kinds = append(kinds, savedKinds(name, preview, func(items []restore.RestoreResult, groups []planner.ConfigResolution) string {
				return wrap(&ApplyResult{DryRun: preview, restoreOn: true, ConfigResultFields: &ConfigResultFields{RestoreItems: items, ConfigResolutions: groups}})
			})...)
		}
	}
	for _, preview := range []bool{false, true} {
		name := map[bool]string{false: "restore", true: "restore preview"}[preview]
		kinds = append(kinds, savedKinds(name, preview, func(items []restore.RestoreResult, groups []planner.ConfigResolution) string {
			text := Text(&RestoreData{DryRun: preview, Results: items, ConfigResultFields: &ConfigResultFields{ConfigResolutions: groups}}, false)
			return text
		})...)
	}

	drifted := func(status, reason string) (spot, bool) {
		return spot{"Here, but in another version than in the setup", "in another version"}, reason == "version_drift" && status == "present"
	}
	stays := spot{"Stays out", "not installed"}
	kinds = append(kinds,
		textKind{name: "plan: app", line: "Apps", places: map[string]spot{"present": here, "missing": stays, "skipped": stays},
			other: spot{"Could not be checked", "that could not be checked"}, special: drifted,
			text: func(status, reason string) string {
				return (&PlanResult{Actions: []planner.PlanAction{{ID: thing, CurrentStatus: status, Reason: reason, PlannedAction: "none"}}}).String()
			}},
		textKind{name: "plan: action", line: "Apps", places: map[string]spot{"install": {"Will be installed", "to install"}}, other: stays,
			text: func(action, reason string) string {
				return (&PlanResult{Actions: []planner.PlanAction{{ID: thing, CurrentStatus: "missing", Reason: reason, PlannedAction: action}}}).String()
			}},
		preferenceKind("plan", true, spot{"Preferences that apply sets with --enable-restore", "to set"}, func(s portable.Result) string {
			return (&PlanResult{Settings: []portable.Result{s}}).String()
		}),
		textKind{name: "verify", line: "Checks", places: map[string]spot{"pass": {"As in the setup", "ok"}, "fail": {"Not as in the setup", "failed"}},
			other: spot{"Not checked", "not checked"},
			text: func(status, reason string) string {
				return (&VerifyResult{Results: []VerifyItem{{ID: thing, Status: status, Reason: reason}}}).String()
			}},
		textKind{name: "capture: settings", line: "Saved settings", places: map[string]spot{"captured": {"Settings in the save", "in the save"}},
			other: spot{"Settings that are not in the save", "not in the save"},
			text: func(status, reason string) string {
				return (&CaptureResult{ConfigModules: []CaptureModuleResult{{ID: thing, Status: status, Reason: reason}}}).String()
			}},
		textKind{name: "capture: group", places: map[string]spot{"captured": {}}, other: spot{"Notes about the settings", ""},
			text: func(status, reason string) string {
				return (&CaptureResult{ConfigCapture: &CaptureConfigSummary{generationAware: true,
					ConfigSets: []CaptureConfigSetResult{{ConfigSetID: thing, Status: status, Reason: &reason}}}}).String()
			}},
		textKind{name: "capture: source", places: map[string]spot{"succeeded": {}}, other: spot{"Sources of apps without an answer", ""},
			silent: func(status, reason string) bool { return status == "not_available" || reason == "" },
			text: func(status, reason string) string {
				return (&CaptureResult{Discovery: &discovery.Result{Sources: []discovery.SourceStatus{{ID: thing, State: discovery.SourceState(status), Reason: reason}}}}).String()
			}},
	)
	return kinds
}

func preferenceKind(name string, preview bool, set spot, text func(portable.Result) string) textKind {
	k := textKind{name: name + ": preference", line: "Preferences", preview: preview,
		places: map[string]spot{"applied": set, "present": {"Preferences that are as in the setup already", "as in the setup already"},
			"failed": {"Preferences that failed", "failed"}},
		other: spot{"Preferences that stay as they are", "not set"},
		special: func(status, reason string) (spot, bool) {
			return spot{"Preferences that stay as they are", "not set"}, reason == "version_drift" && (slices.Contains(doneWords, status) || slices.Contains(plannedWords, status))
		},
		text: func(status, reason string) string {
			return text(portable.Result{ModuleID: "apps.example", ID: thing, Status: status, Reason: reason})
		}}
	if preview {
		k.places["drift"], k.places["planned"] = set, set
	}
	return k
}

// savedKinds are the files, and the groups of fields, of a restore.
func savedKinds(name string, preview bool, text func([]restore.RestoreResult, []planner.ConfigResolution) string) []textKind {
	back, not, lost := spot{"Settings put back", "put back"}, spot{"Settings that were not put back", "not put back"}, spot{"Groups of settings that did not come back", "not back as a group"}
	if preview {
		back, not, lost = spot{"Settings that would be put back", "to put back"}, spot{"Settings that would not be put back", "that would not be put back"}, spot{"Groups of settings that would not come back", "that would not come back as a group"}
	}
	same, broken := spot{"Settings that are as in the setup already", "as in the setup already"}, spot{"Groups of settings that failed", "failed as a group"}
	files := textKind{name: name + ": file", line: "Saved settings", preview: preview, other: not,
		places: map[string]spot{"restored": back, "skipped_up_to_date": same, "failed": {"Settings that failed", "failed"}},
		text: func(status, reason string) string {
			return text([]restore.RestoreResult{{Target: thing, Status: status, Reason: reason}}, nil)
		}}
	groups := textKind{name: name + ": group", line: "Saved settings", preview: preview, other: lost,
		places: map[string]spot{"restored": back, "failed": broken, "rolled_back": broken, "rollback_failed": broken},
		special: func(status, reason string) (spot, bool) {
			return same, status == "skipped" && reason == "already_up_to_date"
		},
		silent: func(status, reason string) bool {
			return status == "planned" || status == "skipped" && reason == "already_up_to_date"
		},
		text: func(status, reason string) string {
			group := planner.ConfigResolution{ModuleID: "apps.example", ConfigSetID: thing, Status: planner.TerminalStatus(status)}
			if reason != "" {
				group.Reason = (*planner.ResolutionReason)(&reason)
			}
			return text(nil, []planner.ConfigResolution{group})
		}}
	if preview {
		files.places["planned"], groups.places["planned"] = back, back
	}
	// Another version is no success for a file or a group either.
	for i, k := range []*textKind{&files, &groups} {
		before := k.special
		k.special = func(status, reason string) (spot, bool) {
			if before != nil {
				if p, ok := before(status, reason); ok {
					return p, ok
				}
			}
			good := slices.Contains(doneWords, status) || slices.Contains(plannedWords, status)
			return []spot{not, lost}[i], good && reason == "version_drift"
		}
	}
	return []textKind{files, groups}
}

var headingLine = regexp.MustCompile(`^(\S.*) \(\d+\):`)

// headingOf is the heading above the line that names what, or "".
func headingOf(text, what string) string {
	heading := ""
	for _, line := range strings.Split(text, "\n") {
		if found := headingLine.FindStringSubmatch(line); found != nil {
			heading = found[1]
		}
		if strings.Contains(line, what) {
			return heading
		}
	}
	return ""
}

// counted are the numbers of a closing line, by their words.
func counted(t *testing.T, text, line string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	found := regexp.MustCompile(`(?m)^`+line+`: (\d.*)\.$`).FindAllStringSubmatch(text, -1)
	if len(found) == 0 {
		t.Fatalf("no closing line %q in\n%s", line, text)
	}
	last := found[0]
	if line != "Checks" { // a rebuild has the line of its checks after the others
		last = found[len(found)-1]
	}
	for _, part := range strings.Split(last[1], ", ") {
		n, words, _ := strings.Cut(part, " ")
		number, err := strconv.Atoi(n)
		if err != nil {
			t.Fatalf("closing line %q", last[0])
		}
		counts[words] = number
	}
	return counts
}

// Each thing stands under a heading that says what its status says, with its reason, and the
// closing line counts it there. So no status can read as done that is none.
func TestEachStatusStandsUnderItsHeading(t *testing.T) {
	statuses, reasons, planFiles := engineWords(t)
	t.Run("plan files", func(t *testing.T) {
		if !planFiles[planFilesPartly] {
			t.Fatal("engineWords did not find the partial file state")
		}
		for _, state := range slices.Sorted(maps.Keys(planFiles)) {
			words := planModuleFileWords[state]
			if words == "" || words == state {
				t.Errorf("plan file state %q has no words", state)
				continue
			}
			result := &PlanResult{Modules: []PlanModule{{DisplayName: thing, Files: state}}}
			if got := result.String(); !strings.Contains(got, words+": "+thing) {
				t.Errorf("plan file state %q should read %q in\n%s", state, words, got)
			}
		}
	})
	for _, word := range slices.Concat(doneWords, []string{"to_install", "planned", "drift", "failed", "skipped", "rolled_back", "not_available", "install"}) {
		if !statuses[word] {
			t.Errorf("the source of the engine does not have the status %q; does engineWords still find them?", word)
		}
	}
	known := slices.Concat(doneWords, plannedWords, otherWords)
	for _, word := range slices.Sorted(maps.Keys(statuses)) {
		if !slices.Contains(known, word) {
			t.Errorf("the status %q is new: put it into a list of this test, and into success if it is one", word)
		}
	}
	if len(reasons) < 50 {
		t.Fatalf("only %d reasons found", len(reasons))
	}
	sorted := append([]string{""}, slices.Sorted(maps.Keys(reasons))...)

	for _, kind := range textKinds() {
		t.Run(kind.name, func(t *testing.T) {
			for _, status := range append([]string{"", "a_new_word"}, known...) {
				want, own := kind.places[status]
				if !own {
					// A word of success that this kind never has, has no place here.
					if slices.Contains(doneWords, status) || kind.preview && slices.Contains(plannedWords, status) {
						continue
					}
					want = kind.other
				}
				try := sorted
				if !own && status != "" && status != "a_new_word" && status != "skipped" {
					try = []string{"", "missing"}
				}
				for _, reason := range try {
					want := want
					if kind.special != nil {
						if p, ok := kind.special(status, reason); ok {
							want = p
						}
					}
					good := slices.Contains(doneWords, status) || kind.preview && slices.Contains(plannedWords, status) || status == "install"
					if reason == "version_drift" && want == kind.places[status] && good && status != "install" {
						continue // the kind has no such answer
					}
					text := kind.text(status, reason)
					if got := headingOf(text, thing); got != want.heading {
						t.Fatalf("status %q, reason %q: it stands under %q, want %q:\n%s", status, reason, got, want.heading, text)
					}
					if want.heading == "" {
						continue
					}
					if !good && (kind.silent == nil || !kind.silent(status, reason)) {
						words := because("", reason)
						if !strings.Contains(text, words) && (reason != "" || !strings.Contains(text, because("", status))) {
							t.Fatalf("status %q: no reason %q (%s) in\n%s", status, reason, words, text)
						}
					}
					if kind.line == "" {
						continue
					}
					counts, sum := counted(t, text, kind.line), 0
					for words, n := range counts {
						if !strings.HasPrefix(words, "of them") {
							sum += n
						}
					}
					if counts[want.count] != 1 || sum != 1 {
						t.Fatalf("status %q, reason %q: the closing line counts %v, want 1 %s in\n%s", status, reason, counts, want.count, text)
					}
				}
			}
		})
	}
}

// A run that stopped says so, and names what it has no answer about.
func TestAStoppedRunNamesWhatIsNotKnown(t *testing.T) {
	left := false
	rows := []RestoreEntryRow{
		{DisplayName: "Example Notes", Module: "apps.example-notes", Target: "/a"},
		{DisplayName: "Example Notes", Module: "apps.example-notes", Target: "/b"},
		{DisplayName: "Example Tool", Module: "apps.example-tool", Target: "/c", Selected: &left},
	}
	applied := &ApplyResult{Manifest: ApplyManifestRef{Path: "a.jsonc"}, StateRunID: "run-1", RestoreEntries: rows, restoreOn: true,
		Actions:            []ApplyAction{{ID: "ripgrep", Status: "installed"}, {ID: "fd", Status: "to_install"}},
		restoreItems:       []restore.RestoreResult{{Target: "/a", Status: "restored"}},
		settingsNotReached: []portable.Result{{ModuleID: "apps.example-notes", ID: "theme", Status: "skipped", Reason: runStopped}}}
	for name, data := range map[string]any{
		"apply":   applied,
		"rebuild": &RebuildResult{Apply: applied},
		"restore": &RestoreData{RestoreEntries: rows, Results: applied.restoreItems, runID: "run-1"},
	} {
		text := Text(data, true)
		want := []string{"\nThe run stopped before its end. The error says why.\n", "\nSettings put back (1):\n  /a\n",
			"\nSaved settings without an answer (1):\n  the run stopped, so nobody knows whether they were written: Example Notes: 1 place\n",
			"\nSaved settings: 1 put back, 1 without an answer, 1 left out.\n", "\nTo try again", "\nThe ID of this run: run-1\n", "endstate revert"}
		if name != "restore" {
			want = append(want, "\nInstalled (1):\n  ripgrep\n", "\nWithout an answer (1):\n  the run did not get to its result: fd\n",
				"\n  the run stopped before it: apps.example-notes theme\n", "\nPreferences: 1 not set.\n",
				"endstate rollback --run-id run-1 --enable-restore --confirm\n")
		}
		if name == "rebuild" {
			want = append(want, "\nThe result was not checked.\n")
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q is missing in\n%s", name, w, text)
			}
		}
	}
}

// A run that changed nothing names no command that undoes something else.
func TestARunThatChangedNothingOffersNoUndo(t *testing.T) {
	for name, data := range map[string]any{
		"apply":   &ApplyResult{StateRunID: "run-1", Actions: []ApplyAction{{ID: "fd", Status: "present"}, {ID: "rg", Status: "failed"}}},
		"preview": &ApplyResult{DryRun: true, StateRunID: "run-1", Actions: []ApplyAction{{ID: "fd", Status: "installed"}}},
		"restore": &RestoreData{runID: "run-1", Results: []restore.RestoreResult{{Target: "/a", Status: "skipped_up_to_date"}, {Target: "/b", Status: "failed"}}},
	} {
		if text := Text(data, false); strings.Contains(text, "undo") || strings.Contains(text, "run-1") {
			t.Errorf("%s:\n%s", name, text)
		}
	}
	// A new version of a package that was there is a change, but rollback does not undo it.
	text := Text(&ApplyResult{StateRunID: "run-1", Actions: []ApplyAction{{ID: "fd", Status: "installed", WasPresent: true}}}, false)
	if !strings.Contains(text, "\nThe ID of this run: run-1") || strings.Contains(text, "undo") {
		t.Errorf("a new version:\n%s", text)
	}
}

// An app that the check at the end did not find is no success, whatever the install said.
func TestAnAppThatIsGoneAfterTheRunFailed(t *testing.T) {
	text := (&ApplyResult{Actions: []ApplyAction{{ID: thing, Status: "installed", checkFailed: missingAfterApply}}}).String()
	if headingOf(text, thing) != "Failed" || !strings.Contains(text, missingAfterApply) || !strings.Contains(text, "0 installed, 0 here already, 0 not installed, 1 failed") {
		t.Errorf("it prints\n%s", text)
	}

	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	path, _, module := postInstallGenerationFixture(t)
	installConfigRestoreCommandCatalog(t, module, t.TempDir())
	backend := &mockDriver{installed: map[string]bool{}}
	backend.afterInstall = func(ref string) { delete(backend.installed, ref) }
	withMockDriver(backend, func() {
		result, envErr := RunApply(ApplyFlags{Manifest: path})
		if envErr != nil {
			t.Fatalf("RunApply: %+v", envErr)
		}
		if text := Text(result, false); headingOf(text, missingAfterApply) != "Failed" {
			t.Errorf("it prints\n%s", text)
		}
	})
}

// The restore of an apply cannot start: no file is written, and the text says none was.
func TestAnApplyWhoseRestoreCannotStart(t *testing.T) {
	path, targetRoot, module := postInstallGenerationFixture(t)
	installConfigRestoreCommandCatalog(t, module, t.TempDir())
	addSetting(t, path)
	if err := os.MkdirAll(targetRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	begin := beginLiveConfigRestoreFn
	t.Cleanup(func() { beginLiveConfigRestoreFn = begin })
	beginLiveConfigRestoreFn = func(context.Context, string, string, configrestore.RegistryMutator, configrestore.HostBoundary) (liveConfigRestoreGuard, error) {
		return nil, errors.New("another restore is running")
	}
	backend := &mockDriver{installed: map[string]bool{"Vendor.App": true}, versions: map[string]string{"Vendor.App": "2.0"}}
	withMockDriver(backend, func() {
		result, envErr := RunApply(ApplyFlags{Manifest: path, EnableRestore: true})
		if envErr == nil || result == nil {
			t.Fatalf("RunApply: %+v, %+v", result, envErr)
		}
		text := Text(result, true)
		for _, want := range []string{"The run stopped before its end.", "  the run stopped before it: apps.example theme\n", "To try again: "} {
			if !strings.Contains(text, want) {
				t.Errorf("%q is missing in\n%s", want, text)
			}
		}
		if strings.Contains(text, "put back (") || strings.Contains(text, "revert") || !regexp.MustCompile(`(?m)^Saved settings: 1 (without an answer|not back as a group|failed as a group|failed, 1 failed as a group)\.$`).MatchString(text) {
			t.Errorf("it prints\n%s", text)
		}
	})
}

// A setup without a config payload has no items in the JSON, and the text has them.
func TestAnApplyNamesEachFileOfAPlainRestore(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	folder := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(source, target string) map[string]string {
		return map[string]string{"type": "copy", "source": "./" + source, "target": filepath.Join(folder, "home", target)}
	}
	if err := os.MkdirAll(filepath.Join(folder, "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "home", "two"), []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "setup.jsonc")
	write := func(entries ...any) {
		encoded, _ := json.Marshal(map[string]any{"version": 1, "name": "plain", "apps": []any{}, "restore": entries})
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	withMockDriver(&mockDriver{}, func() {
		write(entry("one", "one"), entry("two", "two"))
		result, envErr := RunApply(ApplyFlags{Manifest: path, EnableRestore: true})
		if envErr != nil || result.(*ApplyResult).ConfigResultFields != nil {
			t.Fatalf("RunApply: %+v, %+v", result, envErr)
		}
		if text := Text(result, false); !strings.Contains(text, "\nSaved settings: 1 put back, 1 as in the setup already.\n") || !strings.Contains(text, "endstate revert") {
			t.Errorf("it prints\n%s", text)
		}

		if err := os.Remove(filepath.Join(folder, "home", "one")); err != nil {
			t.Fatal(err)
		}
		write(entry("one", "one"), entry("two", "two"), entry("gone", "gone"))
		result, envErr = RunApply(ApplyFlags{Manifest: path, EnableRestore: true})
		if result == nil {
			t.Fatalf("RunApply: %+v", envErr)
		}
		text := Text(result, envErr != nil)
		for name, heading := range map[string]string{"one": "Settings put back", "two": "Settings that are as in the setup already", "gone": "Settings that failed"} {
			if got := headingOf(text, filepath.Join("home", name)); got != heading {
				t.Errorf("%s stands under %q, want %q:\n%s", name, got, heading, text)
			}
		}
		if !strings.Contains(text, "\nSaved settings: 1 put back, 1 as in the setup already, 1 failed.\n") || !strings.Contains(text, "endstate revert") || !strings.Contains(text, "\nTo try again") {
			t.Errorf("it prints\n%s", text)
		}

		if err := os.Remove(filepath.Join(folder, "home", "one")); err != nil {
			t.Fatal(err)
		}
		restored, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true})
		text = Text(restored, envErr != nil)
		if headingOf(text, filepath.Join("home", "one")) != "Settings put back" || !strings.Contains(text, "\nThe ID of this run: restore-") || !strings.Contains(text, "endstate revert") {
			t.Errorf("restore prints\n%s", text)
		}
	})
}

// addSetting gives the setup in path one preference.
func addSetting(t *testing.T, path string) {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var setup map[string]any
	if err := json.Unmarshal(text, &setup); err != nil {
		t.Fatal(err)
	}
	setup["settings"] = []any{map[string]any{"appId": "example", "moduleId": "apps.example", "id": "theme", "sourceOs": "windows", "value": "dark"}}
	if text, err = json.Marshal(setup); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The closing line counts the configuration of Home Manager by what became of it.
func TestHomeManagerCountsInTheClosingLine(t *testing.T) {
	for want, r := range map[string]*ApplyResult{
		"1 active with Home Manager":          {HomeManager: &ApplyHomeManager{Flake: "a", Activated: true}},
		"1 not active with Home Manager":      {HomeManager: &ApplyHomeManager{Flake: "a"}},
		"1 to make active with Home Manager":  {DryRun: true, HomeManager: &ApplyHomeManager{Flake: "a"}},
		"1 not looked at with Home Manager":   {DryRun: true, HomeManager: &ApplyHomeManager{Flake: "a", Message: "Not checked."}},
		"1 waiting for you with Home Manager": {HomeManager: &ApplyHomeManager{Flake: "a", OwnershipAction: &HomeManagerOwnershipAction{Message: "Import it."}}},
	} {
		text := r.String()
		if !strings.Contains(text, "\nSaved settings: "+want+".\n") || strings.Contains(text, "To try again") != (want == "1 not active with Home Manager") {
			t.Errorf("%s is missing, or the next step is wrong, in\n%s", want, text)
		}
	}
}
