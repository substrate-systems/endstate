// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func cliValidationRoot(t *testing.T) string {
	t.Helper()
	return cliValidationRootWithInventory(t, validationmode.Inventory{
		AppID: "notepad-plus-plus", Driver: "winget", Ref: "Notepad++.Notepad++",
		DisplayName: "Notepad++", Source: "winget", InitialState: "present",
	})
}

func TestHostedAuthorityEnvironmentIsClearedForTests(t *testing.T) {
	for _, name := range []string{"GITHUB_WORKSPACE", "RUNNER_WORKSPACE"} {
		if value, set := os.LookupEnv(name); set {
			t.Fatalf("%s remained in the test process: %q", name, value)
		}
	}
}

func TestMain(m *testing.M) {
	if os.Getenv(playsEndstate) != "" { // this process is endstate for a test
		os.Args = []string{"endstate", "version"}
		main()
	}
	// Validation mode deliberately guards ambient hosted workspaces. Unit tests
	// create their own disposable authority, so inherited runner workspaces are
	// foreign host state rather than part of the fixture contract.
	_ = os.Unsetenv("GITHUB_WORKSPACE")
	_ = os.Unsetenv("RUNNER_WORKSPACE")
	// A state root that the caller names would come before the one of a test.
	_ = os.Unsetenv("ENDSTATE_STATE_ROOT")
	os.Exit(runWithOwnHome(m))
}

const playsEndstate = "ENDSTATE_TEST_PLAYS_ENDSTATE"

// The first write to an output that nobody reads any more would end the process on Linux and macOS,
// in the middle of whatever a command does. The tests of the commands show what they then do; only
// main switches this on for all of them.
func TestAClosedOutputDoesNotEndTheProcess(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = read.Close()
	defer write.Close()
	command := exec.Command(os.Args[0], "-test.run=^$")
	command.Env = append(os.Environ(), playsEndstate+"=1")
	command.Stdout = write
	if err := command.Run(); err != nil {
		t.Errorf("endstate version | (nobody) = %v", err)
	}
}

// runWithOwnHome keeps every command of these tests away from the home folder of the
// person, where the lock of the package managers is. The caches of go stay where they
// are, because some tests build the engine.
func runWithOwnHome(m *testing.M) int {
	for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
		if os.Getenv(name) != "" {
			continue // also in a process that a test starts
		}
		value, err := exec.Command("go", "env", name).Output()
		if err != nil {
			panic(err)
		}
		_ = os.Setenv(name, strings.TrimSpace(string(value)))
	}
	home, err := os.MkdirTemp("", "endstate-cli-home-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA"} {
		_ = os.Setenv(name, home)
	}
	return m.Run()
}

func cliValidationRootWithInventory(t *testing.T, inventory validationmode.Inventory) string {
	t.Helper()
	root, err := os.MkdirTemp(os.TempDir(), "endstate-validation-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	nonce := strings.TrimPrefix(filepath.Base(root), "endstate-validation-")
	descriptor := validationmode.Descriptor{
		SchemaVersion: 1,
		ScenarioID:    "cli-validation",
		Nonce:         nonce,
		ModuleID:      "apps.notepad-plus-plus",
		Inventory:     inventory,
	}
	data, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".endstate"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".endstate", "validation-mode.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func decodeCLIEnvelope(t *testing.T, output string) map[string]interface{} {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &decoded); err != nil {
		t.Fatalf("decode envelope %q: %v", output, err)
	}
	return decoded
}

func TestRunCLIInactiveOmitsTestModeAndPreservesDispatch(t *testing.T) {
	t.Setenv(validationmode.TestModeEnvironment, "")
	originalDispatch := dispatchFn
	t.Cleanup(func() { dispatchFn = originalDispatch })
	called := false
	dispatchFn = func(p parsedArgs) (interface{}, *envelope.Error) {
		called = true
		return map[string]bool{"ok": true}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"plan", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr.String())
	}
	if !called {
		t.Fatal("inactive run did not dispatch")
	}
	decoded := decodeCLIEnvelope(t, stdout.String())
	if _, exists := decoded["testMode"]; exists {
		t.Fatalf("inactive envelope included testMode: %s", stdout.String())
	}
}

func TestRunCLIActiveSuccessAndFailureIncludeSafeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure *envelope.Error
		want    float64
	}{
		{name: "success", want: 0},
		{name: "failure", failure: envelope.NewError(envelope.ErrManifestParseError, "bad manifest"), want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := cliValidationRoot(t)
			t.Setenv(validationmode.TestModeEnvironment, "1")
			t.Setenv(validationmode.RootEnvironment, root)
			originalDispatch := dispatchFn
			t.Cleanup(func() { dispatchFn = originalDispatch })
			dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
				return map[string]string{"result": "ordinary-dispatch"}, tc.failure
			}
			var stdout, stderr bytes.Buffer
			code := runCLI([]string{"plan", "--json"}, &stdout, &stderr)
			if float64(code) != tc.want {
				t.Fatalf("exit = %d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
			}
			decoded := decodeCLIEnvelope(t, stdout.String())
			identity, ok := decoded["testMode"].(map[string]interface{})
			if !ok || identity["active"] != true || identity["scenarioId"] != "cli-validation" || identity["moduleId"] != "apps.notepad-plus-plus" {
				t.Fatalf("testMode = %#v", decoded["testMode"])
			}
			for _, forbidden := range []string{"root", "nonce", "source"} {
				if _, exists := identity[forbidden]; exists {
					t.Fatalf("testMode leaked %s: %#v", forbidden, identity)
				}
			}
		})
	}
}

func TestInvalidRollbackArgumentsCannotUndoLatest(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_STATE_ROOT", root)
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	for _, args := range [][]string{{"--run-id", ""}, {"--to", " "}, {"--run-id"}, {"--run-id="}, {"--run-id", "run", "--to", "1"}, {"--events", "--dry-run", "--confirm"}, {"--root", "--dry-run", "--confirm"},
		{"--remove-apps"}, {"--remove-apps", ""}, {"--remove-apps", "--confirm"}, {"--remove-apps", "all", "--confirm"}, {"--remove-apps", "winget:A", "--remove-apps", "winget:B"},
		{"--remove-apps", "winget:A", "--to", "1", "--confirm"}, {"--remove-apps", "winget:A", "--enable-restore", "--confirm"}} {
		_, e := dispatch(parseArgs(append([]string{"rollback"}, args...)))
		if e == nil || e.Code != envelope.ErrManifestValidationError {
			t.Fatalf("selector %q: %+v", args, e)
		}
	}
}

func TestRunCLIActiveCaptureDefaultsToDescriptorDriver(t *testing.T) {
	root := cliValidationRootWithInventory(t, validationmode.Inventory{
		AppID: "tool", Driver: "chocolatey", Ref: "vendor-tool",
		DisplayName: "Tool", InitialState: "present",
	})
	t.Setenv(validationmode.TestModeEnvironment, "1")
	t.Setenv(validationmode.RootEnvironment, root)
	originalDispatch := dispatchFn
	t.Cleanup(func() { dispatchFn = originalDispatch })
	dispatchFn = func(p parsedArgs) (interface{}, *envelope.Error) {
		if !reflect.DeepEqual(p.drivers, []string{"chocolatey"}) {
			t.Fatalf("capture drivers = %v, want descriptor driver", p.drivers)
		}
		return struct{}{}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"capture", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestRunCLIInvalidActivationFailsBeforeDispatch(t *testing.T) {
	t.Setenv(validationmode.TestModeEnvironment, "yes")
	t.Setenv(validationmode.RootEnvironment, "")
	sensitiveManifest := filepath.Join(t.TempDir(), "must-not-leak.jsonc")
	originalDispatch := dispatchFn
	t.Cleanup(func() { dispatchFn = originalDispatch })
	dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
		t.Fatal("dispatch ran after invalid activation")
		return nil, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"plan", "--manifest", sensitiveManifest, "--debug-cli", "--json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit = %d stderr=%s", code, stderr.String())
	}
	for _, form := range []string{sensitiveManifest, strings.ReplaceAll(sensitiveManifest, `\`, `\\`), filepath.ToSlash(sensitiveManifest)} {
		if strings.Contains(stdout.String(), form) || strings.Contains(stderr.String(), form) {
			t.Fatalf("invalid activation leaked pre-validation debug path %q: stdout=%s stderr=%s", form, stdout.String(), stderr.String())
		}
	}
	decoded := decodeCLIEnvelope(t, stdout.String())
	if _, exists := decoded["testMode"]; exists {
		t.Fatalf("untrusted activation claimed testMode: %s", stdout.String())
	}
	errorObject := decoded["error"].(map[string]interface{})
	if errorObject["code"] != string(envelope.ErrTestModeInvalid) {
		t.Fatalf("error code = %v", errorObject["code"])
	}
}

func TestRunCLIActiveDebugAndEventsRedactValidationAuthority(t *testing.T) {
	root := cliValidationRoot(t)
	t.Setenv(validationmode.TestModeEnvironment, "1")
	t.Setenv(validationmode.RootEnvironment, root)
	loadedContext, err := validationmode.LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}

	originalDispatch := dispatchFn
	t.Cleanup(func() { dispatchFn = originalDispatch })
	dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
		emitter := events.NewEmitter("redaction-run", true)
		emitter.EmitArtifact("capture", "manifest", filepath.Join(root, "artifacts", "captured.jsonc"))
		reason := filepath.ToSlash(filepath.Join(root, "reasons", "configured"))
		remediation := filepath.Join(root, "remediation", "retry.txt")
		emitter.EmitConfigMigration(events.ConfigMigrationProgress{
			CaptureID:   "capture-settings",
			ConfigSetID: "settings",
			Stage:       events.ConfigMigrationStaging,
			Status:      events.ConfigProgressFailed,
			Reason:      &reason,
			Message:     `failed under ` + filepath.Join(root, "staging"),
			Remediation: &remediation,
		})
		backupPath := filepath.Join(root, "backups", "settings.json")
		emitter.EmitRestoreItem(events.RestoreItemProgress{
			ID:         "restore-settings",
			Module:     "apps.notepad-plus-plus",
			Restorer:   "copy",
			Source:     filepath.Join(root, "exports", "settings.json"),
			Target:     filepath.ToSlash(filepath.Join(root, "sandbox", "settings.json")),
			Status:     events.RestoreItemRestored,
			Reason:     &reason,
			BackupPath: &backupPath,
			Message:    `restored from ` + filepath.Join(root, "exports"),
		})
		return map[string]string{"artifact": filepath.Join(root, "result.json")}, nil
	}

	manifestPath := filepath.Join(root, "manifests", "active.jsonc")
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"plan", "--manifest", manifestPath, "--debug-cli", "--events", "jsonl", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `"event":"artifact"`) ||
		!strings.Contains(stderr.String(), `"event":"config-migration"`) ||
		!strings.Contains(stderr.String(), `"event":"restore-item"`) {
		t.Fatalf("active default events were not routed to CLI stderr: %s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "$ENDSTATE_ROOT") || !strings.Contains(stdout.String(), "$ENDSTATE_ROOT") {
		t.Fatalf("active output did not use the stable root placeholder: stdout=%s stderr=%s", stdout.String(), stderr.String())
	}

	for _, output := range []string{stdout.String(), stderr.String()} {
		for _, rootValue := range []string{root, loadedContext.Root()} {
			forms := []string{
				rootValue,
				filepath.ToSlash(rootValue),
				strings.ReplaceAll(rootValue, `/`, `\`),
				strings.ReplaceAll(rootValue, `\`, `\\`),
			}
			for _, form := range forms {
				if form != "" && strings.Contains(strings.ToLower(output), strings.ToLower(form)) {
					t.Fatalf("active output leaked disposable root form %q: %s", form, output)
				}
			}
		}
	}
}

func TestRunCLIActiveForbiddenCommandFailsBeforeDispatch(t *testing.T) {
	root := cliValidationRoot(t)
	t.Setenv(validationmode.TestModeEnvironment, "1")
	t.Setenv(validationmode.RootEnvironment, root)
	originalDispatch := dispatchFn
	t.Cleanup(func() { dispatchFn = originalDispatch })
	dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
		t.Fatal("forbidden command reached dispatch")
		return nil, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"doctor", "--json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit = %d stderr=%s", code, stderr.String())
	}
	decoded := decodeCLIEnvelope(t, stdout.String())
	errorObject := decoded["error"].(map[string]interface{})
	if errorObject["code"] != string(envelope.ErrTestModeCommandForbidden) {
		t.Fatalf("error code = %v", errorObject["code"])
	}
}

func TestRunCLIHelpAndForbiddenCommandsDoNotActivateValidationMode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "help", args: []string{"--help"}, wantCode: 0},
		{name: "forbidden", args: []string{"doctor", "--json"}, wantCode: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := cliValidationRoot(t)
			t.Setenv(validationmode.TestModeEnvironment, "1")
			t.Setenv(validationmode.RootEnvironment, root)
			originalActivate := activateCommandValidationModeFn
			t.Cleanup(func() { activateCommandValidationModeFn = originalActivate })
			activateCommandValidationModeFn = func(*validationmode.Context) (*commands.ValidationModeSession, error) {
				t.Fatal("help/forbidden command activated command validation mode")
				return nil, nil
			}
			var stdout, stderr bytes.Buffer
			if code := runCLI(tc.args, &stdout, &stderr); code != tc.wantCode {
				t.Fatalf("exit = %d, want %d stdout=%s stderr=%s", code, tc.wantCode, stdout.String(), stderr.String())
			}
			for _, forbiddenPath := range []string{
				filepath.Join(root, "sandbox"),
				filepath.Join(root, ".endstate", "validation-package-state.json"),
			} {
				if _, err := os.Lstat(forbiddenPath); !os.IsNotExist(err) {
					t.Fatalf("read-only pre-dispatch path created %s (err=%v)", forbiddenPath, err)
				}
			}
		})
	}
}

func TestRunCLIRestoresValidationEnvironmentAfterSuccessAndFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			root := cliValidationRoot(t)
			t.Setenv(validationmode.TestModeEnvironment, "1")
			t.Setenv(validationmode.RootEnvironment, root)
			t.Setenv("APPDATA", "original-appdata")
			originalDispatch := dispatchFn
			t.Cleanup(func() { dispatchFn = originalDispatch })
			dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
				if os.Getenv("APPDATA") == "original-appdata" {
					t.Fatal("validation environment was not active during dispatch")
				}
				if fail {
					return nil, envelope.NewError(envelope.ErrInternalError, "boom")
				}
				return struct{}{}, nil
			}
			var stdout, stderr bytes.Buffer
			_ = runCLI([]string{"verify", "--json"}, &stdout, &stderr)
			if got := os.Getenv("APPDATA"); got != "original-appdata" {
				t.Fatalf("APPDATA after run = %q", got)
			}
		})
	}
}

func TestRunCLIChecksIsolationAfterSuccessfulAndFailedDispatch(t *testing.T) {
	for _, dispatchFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "successful dispatch", true: "failed dispatch"}[dispatchFails], func(t *testing.T) {
			root := cliValidationRoot(t)
			t.Setenv(validationmode.TestModeEnvironment, "1")
			t.Setenv(validationmode.RootEnvironment, root)
			authority := t.TempDir()
			t.Setenv("GITHUB_WORKSPACE", authority)
			marker := filepath.Join(authority, "guarded.txt")
			if err := os.WriteFile(marker, []byte("before"), 0o600); err != nil {
				t.Fatal(err)
			}
			originalDispatch := dispatchFn
			t.Cleanup(func() { dispatchFn = originalDispatch })
			dispatchFn = func(parsedArgs) (interface{}, *envelope.Error) {
				if err := os.WriteFile(marker, []byte("after"), 0o600); err != nil {
					t.Fatal(err)
				}
				if dispatchFails {
					return nil, envelope.NewError(envelope.ErrInternalError, "ordinary dispatch failure")
				}
				return struct{}{}, nil
			}
			var stdout, stderr bytes.Buffer
			if code := runCLI([]string{"verify", "--json"}, &stdout, &stderr); code != 1 {
				t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			decoded := decodeCLIEnvelope(t, stdout.String())
			errorObject := decoded["error"].(map[string]interface{})
			if errorObject["code"] != string(envelope.ErrTestModeIsolationViolation) {
				t.Fatalf("error code = %v envelope=%s", errorObject["code"], stdout.String())
			}
			for _, output := range []string{stdout.String(), stderr.String()} {
				if strings.Contains(strings.ToLower(output), strings.ToLower(authority)) {
					t.Fatalf("CLI output leaked authority path: %s", output)
				}
			}
		})
	}
}

func TestRunCLIMapsPackageIdentityViolationsAndDoesNotMutateState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		driver string
		ref    string
		source string
	}{
		{name: "wrong driver", driver: "chocolatey", ref: "Notepad++.Notepad++", source: ""},
		{name: "wrong ref", driver: "winget", ref: "Other.Package", source: "winget"},
		{name: "wrong source", driver: "winget", ref: "Notepad++.Notepad++", source: "msstore"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := cliValidationRootWithInventory(t, validationmode.Inventory{
				AppID: "notepad-plus-plus", Driver: "winget", Ref: "Notepad++.Notepad++",
				DisplayName: "Notepad++", Source: "winget", InitialState: "absent",
			})
			t.Setenv(validationmode.TestModeEnvironment, "1")
			t.Setenv(validationmode.RootEnvironment, root)
			manifestPath := filepath.Join(root, "identity-violation.jsonc")
			manifest := `{"version":1,"name":"identity-violation","apps":[{"id":"candidate","displayName":"Candidate","driver":"` + tc.driver + `","source":"` + tc.source + `","refs":{"windows":"` + tc.ref + `"}}]}`
			if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			if code := runCLI([]string{"plan", "--manifest", manifestPath, "--json"}, &stdout, &stderr); code != 1 {
				t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			decoded := decodeCLIEnvelope(t, stdout.String())
			errorObject := decoded["error"].(map[string]interface{})
			if errorObject["code"] != string(envelope.ErrTestModeIsolationViolation) {
				t.Fatalf("error code = %v, envelope=%s", errorObject["code"], stdout.String())
			}
			stateData, err := os.ReadFile(filepath.Join(root, ".endstate", "validation-package-state.json"))
			if err != nil {
				t.Fatal(err)
			}
			var state struct {
				Present bool `json:"present"`
			}
			if err := json.Unmarshal(stateData, &state); err != nil {
				t.Fatal(err)
			}
			if state.Present {
				t.Fatalf("identity violation mutated package state: %s", stateData)
			}
		})
	}
}

func TestRunCLIActiveEnvelopeDoesNotSerializeDisposableRoot(t *testing.T) {
	root := cliValidationRoot(t)
	t.Setenv(validationmode.TestModeEnvironment, "1")
	t.Setenv(validationmode.RootEnvironment, root)
	manifestPath := filepath.Join(root, "valid-plan.jsonc")
	manifest := `{"version":1,"name":"valid-plan","apps":[{"id":"notepad-plus-plus","displayName":"Notepad++","driver":"winget","source":"winget","refs":{"windows":"Notepad++.Notepad++"}}]}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedContext, err := validationmode.LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"plan", "--manifest", manifestPath, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	rootForms := []string{root, loadedContext.Root(), strings.ReplaceAll(root, `\`, `\\`), strings.ReplaceAll(loadedContext.Root(), `\`, `\\`)}
	for _, rootForm := range rootForms {
		if !strings.Contains(strings.ToLower(stdout.String()), strings.ToLower(rootForm)) {
			continue
		}
		t.Fatalf("active envelope serialized disposable root: %s", stdout.String())
	}
}

func TestBuiltExecutableUsesDisposableEngineAcrossPlanApplyVerify(t *testing.T) {
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	buildRoot := t.TempDir()
	binaryPath := filepath.Join(buildRoot, "endstate-validation-test.exe")
	if !filepath.IsAbs(binaryPath) {
		t.Fatalf("binary path is not absolute: %s", binaryPath)
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/endstate")
	build.Dir = moduleRoot
	build.Env = make([]string, 0, len(os.Environ())+1)
	for _, item := range os.Environ() {
		name := strings.SplitN(item, "=", 2)[0]
		if !strings.EqualFold(name, "GOCACHE") {
			build.Env = append(build.Env, item)
		}
	}
	build.Env = append(build.Env, "GOCACHE="+filepath.Join(buildRoot, "gocache"))
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("fresh build failed: %v\n%s", err, output)
	}

	root := cliValidationRootWithInventory(t, validationmode.Inventory{
		AppID: "vendor-notepadplusplus", Driver: "winget", Ref: "Vendor.NotepadPlusPlus",
		DisplayName: "Notepad++", Version: "8.8.2", Source: "winget", InitialState: "absent",
	})
	moduleDir := filepath.Join(root, "modules", "apps", "notepad-plus-plus")
	if err := os.MkdirAll(moduleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	moduleJSON := `{"id":"apps.notepad-plus-plus","displayName":"Notepad++","sensitivity":"low","matches":{"winget":["Vendor.NotepadPlusPlus"]},"verify":[],"restore":[],"capture":{"files":[{"source":"%APPDATA%\\Notepad++\\config.xml","dest":"apps/notepad-plus-plus/config.xml","optional":true}],"excludeGlobs":[]}}`
	if err := os.WriteFile(filepath.Join(moduleDir, "module.jsonc"), []byte(moduleJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, "manifests", "engine-flow.jsonc")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":1,"name":"engine-flow","apps":[{"id":"vendor-notepadplusplus","displayName":"Notepad++","driver":"winget","source":"winget","version":"8.8.2","refs":{"windows":"Vendor.NotepadPlusPlus"}}]}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	childEnvironment := make([]string, 0, len(os.Environ())+2)
	for _, item := range os.Environ() {
		name := strings.SplitN(item, "=", 2)[0]
		if strings.EqualFold(name, validationmode.TestModeEnvironment) || strings.EqualFold(name, validationmode.RootEnvironment) {
			continue
		}
		childEnvironment = append(childEnvironment, item)
	}
	childEnvironment = append(childEnvironment,
		validationmode.TestModeEnvironment+"=1",
		validationmode.RootEnvironment+"="+root,
	)

	run := func(command string) map[string]interface{} {
		t.Helper()
		cmd := exec.Command(binaryPath, command, "--manifest", manifestPath, "--json")
		cmd.Dir = moduleRoot
		cmd.Env = childEnvironment
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s failed: %v\nstdout=%s\nstderr=%s", command, err, stdout.String(), stderr.String())
		}
		for _, output := range []string{stdout.String(), stderr.String()} {
			for _, rootForm := range []string{root, filepath.ToSlash(root), strings.ReplaceAll(root, `\`, `\\`)} {
				if rootForm != "" && strings.Contains(strings.ToLower(output), strings.ToLower(rootForm)) {
					t.Fatalf("%s output leaked disposable root form %q: %s", command, rootForm, output)
				}
			}
		}
		decoded := decodeCLIEnvelope(t, stdout.String())
		if decoded["success"] != true {
			t.Fatalf("%s envelope = %s", command, stdout.String())
		}
		identity, ok := decoded["testMode"].(map[string]interface{})
		if !ok || identity["scenarioId"] != "cli-validation" || identity["moduleId"] != "apps.notepad-plus-plus" {
			t.Fatalf("%s testMode = %#v", command, decoded["testMode"])
		}
		return decoded
	}

	planEnvelope := run("plan")
	planData := planEnvelope["data"].(map[string]interface{})
	planSummary := planData["plan"].(map[string]interface{})
	if planSummary["toInstall"] != float64(1) {
		t.Fatalf("initial plan = %#v", planSummary)
	}
	applyEnvelope := run("apply")
	applyData := applyEnvelope["data"].(map[string]interface{})
	applySummary := applyData["summary"].(map[string]interface{})
	if applySummary["success"] != float64(1) {
		t.Fatalf("apply summary = %#v", applySummary)
	}
	verifyEnvelope := run("verify")
	verifyData := verifyEnvelope["data"].(map[string]interface{})
	verifySummary := verifyData["summary"].(map[string]interface{})
	if verifySummary["pass"] != float64(1) || verifySummary["fail"] != float64(0) {
		t.Fatalf("verify summary = %#v", verifySummary)
	}

	packageStatePath := filepath.Join(root, ".endstate", "validation-package-state.json")
	packageStateBefore, err := os.ReadFile(packageStatePath)
	if err != nil {
		t.Fatal(err)
	}
	unsafeModuleJSON := `{"id":"apps.notepad-plus-plus","displayName":"Notepad++","sensitivity":"low","matches":{"winget":["Vendor.NotepadPlusPlus"]},"verify":[],"restore":[],"capture":{"files":[{"source":"C:\\host\\escape\\config.xml","dest":"apps/notepad-plus-plus/config.xml","optional":true}],"excludeGlobs":[]}}`
	if err := os.WriteFile(filepath.Join(moduleDir, "module.jsonc"), []byte(unsafeModuleJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binaryPath, "verify", "--manifest", manifestPath, "--json")
	cmd.Dir = moduleRoot
	cmd.Env = childEnvironment
	var failureStdout, failureStderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &failureStdout, &failureStderr
	if err := cmd.Run(); err == nil {
		t.Fatalf("unsafe production module unexpectedly succeeded: stdout=%s stderr=%s", failureStdout.String(), failureStderr.String())
	}
	failureEnvelope := decodeCLIEnvelope(t, failureStdout.String())
	errorObject, ok := failureEnvelope["error"].(map[string]interface{})
	if !ok || errorObject["code"] != string(envelope.ErrTestModeIsolationViolation) {
		t.Fatalf("unsafe module error = %#v envelope=%s", failureEnvelope["error"], failureStdout.String())
	}
	for _, output := range []string{failureStdout.String(), failureStderr.String()} {
		for _, rootForm := range []string{root, filepath.ToSlash(root), strings.ReplaceAll(root, `\`, `\\`)} {
			if rootForm != "" && strings.Contains(strings.ToLower(output), strings.ToLower(rootForm)) {
				t.Fatalf("unsafe module output leaked disposable root form %q: %s", rootForm, output)
			}
		}
	}
	packageStateAfter, err := os.ReadFile(packageStatePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(packageStateAfter, packageStateBefore) {
		t.Fatalf("unsafe production-module preflight mutated package state: before=%s after=%s", packageStateBefore, packageStateAfter)
	}
}

func TestParseArgsPreservesRepeatableRestoreTargets(t *testing.T) {
	parsed := parseArgs([]string{
		"rebuild",
		"--from", "profile.zip",
		"--restore-target", "capture-b=instance-2",
		"--restore-target", "capture-a=instance-1",
	})

	want := []string{"capture-b=instance-2", "capture-a=instance-1"}
	if !reflect.DeepEqual(parsed.restoreTargets, want) {
		t.Fatalf("restoreTargets = %#v, want %#v", parsed.restoreTargets, want)
	}
}

func TestParseArgsPreservesMissingRestoreTargetForValidation(t *testing.T) {
	parsed := parseArgs([]string{"restore", "--restore-target", "--dry-run"})
	if !reflect.DeepEqual(parsed.restoreTargets, []string{""}) {
		t.Fatalf("restoreTargets = %#v, want one empty value", parsed.restoreTargets)
	}
	if !parsed.dryRun {
		t.Fatal("following flag was consumed as a restore target")
	}
}

func TestRestoreCapableCommandUsageAdvertisesRestoreTarget(t *testing.T) {
	for _, command := range []string{"apply", "restore", "rebuild"} {
		usage := commandUsage(command)
		if !strings.Contains(usage, "--restore-target <captureId>=<targetInstanceId>") {
			t.Fatalf("%s usage does not advertise --restore-target: %s", command, usage)
		}
	}
	if !strings.Contains(usageText, "--restore-target <m>") {
		t.Fatalf("top-level usage does not advertise repeatable --restore-target: %s", usageText)
	}
}

func TestScheduleUsageAdvertisesBackupSelectionAndUncertainUploadResolution(t *testing.T) {
	usage := commandUsage("schedule")
	for _, want := range []string{"set --save-changes on|off", "--backup-id <id>", "discard-upload --artifact-sha256 <sha> --confirm"} {
		if !strings.Contains(usage, want) {
			t.Fatalf("schedule usage missing %q: %s", want, usage)
		}
	}
	if !strings.Contains(usageText, "discard-upload") || !strings.Contains(usageText, "--backup-id") {
		t.Fatalf("top-level usage omits schedule recovery: %s", usageText)
	}
	var out, problems bytes.Buffer
	if set := parseArgs([]string{"schedule", "set", "--save-changes", "off"}); set.saveChanges != "off" {
		t.Fatalf("schedule set args = %#v", set)
	}
	// A value that is none reaches neither the switch nor the scheduler.
	if code := runCLI([]string{"schedule", "set", "--save-changes", "maybe", "--json"}, &out, &problems); schedule.ManualSupported() && (code == 0 || !strings.Contains(out.String(), "MANIFEST_VALIDATION_ERROR")) {
		t.Fatalf("schedule set = %d %s %s", code, out.String(), problems.String())
	}
	parsed := parseArgs([]string{"schedule", "discard-upload", "--artifact-sha256", "capture-sha", "--confirm"})
	if parsed.artifactSHA256 != "capture-sha" || !parsed.confirm {
		t.Fatalf("schedule discard args = %#v", parsed)
	}
}

func TestParseArgs_CaptureRepeatableDriver(t *testing.T) {
	got := parseArgs([]string{"capture", "--driver", "winget", "--driver", "chocolatey", "--json"})
	if want := []string{"winget", "chocolatey"}; !reflect.DeepEqual(got.drivers, want) {
		t.Fatalf("drivers = %v, want %v", got.drivers, want)
	}
}

func TestCatalogPlanCLIForwardsTrackedBundleAndEmitsEnvelopeEvents(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	t.Setenv("ENDSTATE_ROOT", root)

	parsed := parseArgs([]string{"catalog-plan", "--bundle", "bundles/dev-tools.jsonc", "--json", "--events", "jsonl"})
	if parsed.bundle != "bundles/dev-tools.jsonc" {
		t.Fatalf("bundle = %q", parsed.bundle)
	}
	if !strings.Contains(commandUsage("catalog-plan"), "--bundle <tracked-bundle-path>") || !strings.Contains(usageText, "catalog-plan") {
		t.Fatal("catalog-plan help is incomplete")
	}

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"catalog-plan", "--bundle", "bundles/dev-tools.jsonc", "--json", "--events", "jsonl"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	env := decodeCLIEnvelope(t, stdout.String())
	if env["command"] != "catalog-plan" || env["success"] != true {
		t.Fatalf("envelope = %s", stdout.String())
	}
	data := env["data"].(map[string]interface{})
	if data["proof"] != "catalog" || data["actionCount"] != data["membershipCount"] || data["actionCount"].(float64) == 0 {
		t.Fatalf("data = %#v", data)
	}
}

func TestCatalogPlanCLIRejectsMissingBundleArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"catalog-plan", "--bundle", "--json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	env := decodeCLIEnvelope(t, stdout.String())
	if env["success"] != false {
		t.Fatalf("envelope = %s", stdout.String())
	}
	err := env["error"].(map[string]interface{})
	if err["code"] != string(envelope.ErrCatalogPlanInvalid) {
		t.Fatalf("error = %#v", err)
	}
}

func TestBuiltCatalogPlanEmitsContractValidJSONL(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	binaryPath := filepath.Join(t.TempDir(), "endstate-catalog-plan-test.exe")
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/endstate")
	build.Dir = filepath.Join(root, "go-engine")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}
	command := exec.Command(binaryPath, "catalog-plan", "--bundle", "bundles/core-utilities.jsonc", "--json", "--events", "jsonl")
	command.Dir = root
	command.Env = append(os.Environ(), "ENDSTATE_ROOT="+root)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("catalog-plan failed: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
	}
	for _, line := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid event %q: %v", line, err)
		}
		if event["event"] == "item" && (event["status"] != "present" || event["reason"] != "detected") {
			t.Fatalf("catalog item event = %#v", event)
		}
	}
}

func TestParseArgs_CaptureDriverRequiresValue(t *testing.T) {
	for _, args := range [][]string{
		{"capture", "--driver"},
		{"capture", "--driver", "--json"},
		{"capture", "--driver", "-h"},
	} {
		parsed := parseArgs(args)
		if !parsed.driverMissingValue {
			t.Fatalf("parseArgs(%v) did not record missing --driver value", args)
		}
		_, err := dispatch(parsed)
		if err == nil || err.Code != envelope.ErrManifestValidationError {
			t.Fatalf("dispatch(%v) error = %+v, want %s", args, err, envelope.ErrManifestValidationError)
		}
	}
}

// A restore filter that names nothing must not run as a restore without a filter.
func TestRestoreFilterThatNamesNothingIsRefused(t *testing.T) {
	for _, command := range []string{"plan", "apply", "restore", "rebuild", "verify"} {
		for name, value := range map[string][]string{
			"no value": {}, "another flag": {"--json"}, "empty": {""}, "separators": {" , ,"},
		} {
			args := append([]string{command, "--restore-filter"}, value...)
			_, err := dispatch(parseArgs(args))
			if err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, "--restore-filter") {
				t.Errorf("%s, %s: error = %+v, want %s", command, name, err, envelope.ErrManifestValidationError)
			}
		}
	}
	if parsed := parseArgs([]string{"apply", "--restore-filter", "--json"}); !parsed.jsonMode {
		t.Error("the flag after an empty --restore-filter is lost")
	}
}

// The value of a selection can follow an equals sign. An argument in that form must not be
// ignored, because the run would then select everything.
func TestSelectionFlagsTakeTheirValueAfterAnEqualsSign(t *testing.T) {
	for _, flag := range []string{"--restore-filter", "--only"} {
		for _, command := range []string{"plan", "apply", "rebuild", "verify"} {
			got := parseArgs([]string{command, flag + "=apps.alpha,_manifest", "--json"})
			want := parseArgs([]string{command, flag, "apps.alpha,_manifest", "--json"})
			if !reflect.DeepEqual(got, want) || got.only+got.restoreFilter != "apps.alpha,_manifest" {
				t.Errorf("%s %s=: parsed %+v, want %+v", command, flag, got, want)
			}
			for _, empty := range [][]string{{flag + "="}, {flag, ""}, {flag, " , "}} {
				_, err := dispatch(parseArgs(append([]string{command}, empty...)))
				if err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, flag) {
					t.Errorf("%s %q: error = %+v, want %s", command, empty, err, envelope.ErrManifestValidationError)
				}
			}
		}
	}
}

func TestParseArgs_RebuildBootstrapFlags(t *testing.T) {
	got := parseArgs([]string{"rebuild", "--from", "machine.zip", "--bootstrap-backends", "--no-bootstrap"})
	if !got.bootstrapBackends || !got.noBootstrap {
		t.Fatalf("bootstrap flags = (%v, %v), want both parsed", got.bootstrapBackends, got.noBootstrap)
	}
}

func TestCommandUsage_MultiDriverFlags(t *testing.T) {
	for _, tc := range []struct {
		command string
		flags   []string
	}{
		{command: "capture", flags: []string{"--driver <name>"}},
		{command: "rebuild", flags: []string{"--bootstrap-backends", "--no-bootstrap"}},
	} {
		usage := commandUsage(tc.command)
		for _, flag := range tc.flags {
			if !strings.Contains(usage, flag) {
				t.Errorf("%s usage missing %q: %s", tc.command, flag, usage)
			}
		}
	}
}

// --discover never did anything, so nothing offers it. A script that still
// passes it keeps working.
func TestCaptureNoLongerOffersDiscover(t *testing.T) {
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	if flags := data.(commands.CapabilitiesData).Commands["capture"].Flags; slices.Contains(flags, "--discover") {
		t.Errorf("capture advertises --discover: %v", flags)
	}
	if text := usageText + commandUsage("capture"); strings.Contains(text, "--discover") {
		t.Error("the usage text names --discover")
	}
	if parsed := parseArgs([]string{"capture", "--discover", "--out", "setup.endstate"}); !parsed.discover || parsed.out != "setup.endstate" {
		t.Errorf("--discover is no longer accepted: %+v", parsed)
	}
}

// A preview that runs live is the worst way to misread this flag, so only "false" turns it off.
func TestDryRunTakesAValueAfterAnEqualsSign(t *testing.T) {
	for arg, want := range map[string]bool{
		"--dry-run": true, "--dry-run=true": true, "--dry-run=1": true, "--dry-run=": true, "--dry-run=yes": true,
		"--dry-run=false": false, "--dry-run=False": false,
	} {
		for _, command := range []string{"apply", "restore", "revert", "rebuild"} {
			if parsed := parseArgs([]string{command, arg, "--json"}); parsed.dryRun != want || !parsed.jsonMode {
				t.Errorf("%s %s: dry run %v, want %v", command, arg, parsed.dryRun, want)
			}
		}
	}
}

// Without a flag that it does not know, a command could do more than the person asked for.
func TestUnknownFlagStopsACommandThatWrites(t *testing.T) {
	for _, command := range []string{"apply", "capture", "rebuild", "restore", "revert", "export-config"} {
		for arg, name := range map[string]string{
			"--dryrun": "--dryrun", "-DryRun": "-DryRun", "--sanitise": "--sanitise", "--manifesto=example-private-name": "--manifesto",
		} {
			parsed := parseArgs([]string{command, arg, "--json"})
			_, eerr := dispatch(parsed)
			if !parsed.jsonMode || eerr == nil || eerr.Code != envelope.ErrManifestValidationError ||
				!strings.Contains(eerr.Message, `"`+name+`"`) || strings.Contains(eerr.Message, "private") {
				t.Errorf("%s %s: error = %+v, want a refusal that names %s", command, arg, eerr, name)
			}
		}
	}
	for _, args := range [][]string{
		{"restore", "--only", "apps.example"}, {"revert", "--only", "apps.example"}, {"revert", "--restore-filter", "apps.example"},
		{"apply", "--exclude", "example"}, {"rebuild", "--exclude=example"}, {"restore", "--exclude"},
		{"export-config", "--only", "apps.example"}, {"export-config", "--exclude=example"}, {"export-config", "--restore-filter", "apps.example"},
	} {
		flag, _, _ := strings.Cut(args[1], "=")
		if _, eerr := dispatch(parseArgs(args)); eerr == nil || !strings.Contains(eerr.Message, `has no option "`+flag+`"`) {
			t.Errorf("%v: error = %+v, want a refusal that names %s", args, eerr, flag)
		}
	}
	// Only plan answers for another system. Any other command would answer for this one.
	keepRealRunsOut(t)
	for _, command := range []string{"apply", "capture", "rebuild", "restore", "revert", "verify", "report", "capabilities"} {
		for _, args := range [][]string{{"--target", "linux"}, {"--target=linux"}, {"--target"}} {
			_, eerr := dispatch(parseArgs(append([]string{command, "--dry-run"}, args...)))
			if eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, `has no option "--target"`) {
				t.Errorf("%s %v: error = %+v, want a refusal that names --target", command, args, eerr)
			}
		}
	}
	if _, eerr := dispatch(parseArgs([]string{"capabilities", "--example-flag", "--json"})); eerr != nil {
		t.Errorf("capabilities with an unknown flag: %+v, want an answer", eerr)
	}
}

// Somebody who asks for a dry run expects that nothing is written.
func TestACommandThatWritesAndHasNoDryRunRefusesIt(t *testing.T) {
	keepRealRunsOut(t)
	parsed := parseArgs([]string{"capture", "--dry-run=false"})
	if flag := unusableFlag(parsed); flag != "" {
		t.Errorf("capture --dry-run=false refuses %s", flag)
	}
	for _, args := range [][]string{
		{"capture"}, {"capture", "--out", filepath.Join(t.TempDir(), "example.endstate")}, {"import", "--from", "unigetui"}, {"bootstrap"},
		{"backup", "logout"}, {"account", "delete", "--confirm"}, {"schedule", "disable"}, {"links", "remove", "1"},
	} {
		for _, flag := range []string{"--dry-run", "--dry-run=true"} {
			line := append(slices.Clone(args), flag)
			// Ask first without the command: were the refusal missing, it would run.
			if unusableFlag(parseArgs(line)) != "--dry-run" {
				t.Errorf("%v: --dry-run is not refused", line)
				continue
			}
			_, eerr := dispatch(parseArgs(line))
			if eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, `has no option "--dry-run"`) {
				t.Errorf("%v: error = %+v, want a refusal that names --dry-run", line, eerr)
			}
		}
	}
	// A command that takes a dry run, or that writes nothing, goes on.
	data, eerr := commands.RunCapabilities()
	if eerr != nil {
		t.Fatal(eerr)
	}
	for command, supported := range data.(commands.CapabilitiesData).Commands {
		writes := slices.Contains([]string{"capture", "import", "bootstrap", "backup", "account", "schedule", "links"}, command)
		if refused := unusableFlag(parseArgs([]string{command, "--dry-run"})) != ""; refused != writes || refused && slices.Contains(supported.Flags, "--dry-run") {
			t.Errorf("%s --dry-run: refused %v, want %v", command, refused, writes)
		}
	}
}

// An option with a value takes the value also after an equals sign, or the command would run
// without it.
func TestAnOptionTakesItsValueAfterAnEqualsSign(t *testing.T) {
	for _, flag := range []string{
		"--choices", "--links", "--driver", "--interval", "--time", "--root", "--state-root", "--events", "--manifest", "--bundle", "--out", "--name",
		"--profile", "--last", "--run-id", "--export", "--restore-target", "--from", "--path", "--email", "--token", "--backup-id",
		"--artifact-sha256", "--version-id", "--to", "--save-recovery-to",
	} {
		bare, apart, joined := parseArgs([]string{"capture"}), parseArgs([]string{"capture", flag, "7=a"}), parseArgs([]string{"capture", flag + "=7=a"})
		if flag == "--last" {
			apart, joined = parseArgs([]string{"capture", flag, "7"}), parseArgs([]string{"capture", flag + "=7"})
		}
		if reflect.DeepEqual(apart, bare) || !reflect.DeepEqual(joined, apart) {
			t.Errorf("%s: after an equals sign %+v, want %+v", flag, joined, apart)
		}
	}
}

// Every flag that the engine lists must be known, or a caller that checks the list is refused.
func TestListedFlagsAreKnown(t *testing.T) {
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	listed := data.(commands.CapabilitiesData).Commands
	for command := range listed {
		if len(listed[command].Flags) == 0 {
			t.Errorf("%s lists no flags", command)
		}
		for _, flag := range listed[command].Flags {
			if parsed := parseArgs([]string{command, flag, "jsonl"}); parsed.unknownFlag != "" {
				t.Errorf("%s lists %s, but the parser does not know it", command, flag)
			}
		}
	}
}

func TestPlanOffersTarget(t *testing.T) {
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	if flags := data.(commands.CapabilitiesData).Commands["plan"].Flags; !slices.Contains(flags, "--target") {
		t.Errorf("plan does not advertise --target: %v", flags)
	}
	if text := commandUsage("plan"); !strings.Contains(text, "--target <windows|linux|darwin>") || !strings.Contains(text, "--choices <path>") {
		t.Errorf("the usage text misses an option: %s", text)
	}
	if parsed := parseArgs([]string{"plan", "--target", "linux", "--manifest", "setup.endstate"}); parsed.target != "linux" || parsed.manifest != "setup.endstate" {
		t.Errorf("parsed %+v", parsed)
	}
	if parsed := parseArgs([]string{"plan", "--target=linux", "--manifest", "setup.endstate"}); parsed.target != "linux" || parsed.targetMissing || parsed.manifest != "setup.endstate" {
		t.Errorf("parsed %+v", parsed)
	}
	for _, args := range [][]string{{"plan", "--target"}, {"plan", "--target="}, {"plan", "--target=example-os"}, {"plan", "--target", ""}, {"plan", "--target", "--json"}, {"plan", "--target", "example-os"}} {
		if _, eerr := dispatch(parseArgs(args)); eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, "--target") {
			t.Errorf("%v: %+v, want MANIFEST_VALIDATION_ERROR", args, eerr)
		}
	}
}

// An empty --only must not mean the whole file, also not beside a filter that selects
// what the file writes itself. A plan takes the filter only for this computer.
func TestPlanOffersTheSelectionOfApply(t *testing.T) {
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	for flag, usage := range map[string]string{"--only": "[--only <id[,id...]>]", "--restore-filter": "[--restore-filter <expr>]"} {
		if flags := data.(commands.CapabilitiesData).Commands["plan"].Flags; !slices.Contains(flags, flag) || !strings.Contains(commandUsage("plan"), usage) {
			t.Errorf("plan does not offer %s: %v", flag, flags)
		}
	}
	manifest := filepath.Join(t.TempDir(), "setup.jsonc")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"fixture","apps":[{"id":"one"},{"id":"two"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"plan", "apply", "verify"} {
		for _, args := range [][]string{{"--only"}, {"--only", ""}, {"--only", "--json"}, {"--only", " , "}, {"--only", "three"}} {
			for _, filter := range [][]string{nil, {"--restore-filter", "_manifest"}} {
				args := slices.Concat([]string{command, "--dry-run", "--manifest", manifest}, filter, args)
				if _, eerr := dispatch(parseArgs(args)); eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, "--only") {
					t.Errorf("%v: %+v, want MANIFEST_VALIDATION_ERROR", args, eerr)
				}
			}
		}
	}
	args := []string{"plan", "--manifest", manifest, "--target", "linux", "--restore-filter", "_manifest"}
	if _, eerr := dispatch(parseArgs(args)); eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, "--restore-filter") {
		t.Errorf("%v: %+v, want MANIFEST_VALIDATION_ERROR", args, eerr)
	}
}

// With --show-left-out an empty list selects nothing. A missing value and an unknown ID
// stay errors, also there, and so does an empty list of a command without the option.
func TestPreviewsOfferTheRowsThatTheListsLeaveOut(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	const flag = "--show-left-out"
	for _, command := range []string{"plan", "apply"} {
		if flags := data.(commands.CapabilitiesData).Commands[command].Flags; !slices.Contains(flags, flag) || !strings.Contains(commandUsage(command), "["+flag+"]") {
			t.Errorf("%s does not offer %s: %v", command, flag, flags)
		}
	}
	manifest := filepath.Join(t.TempDir(), "setup.jsonc")
	content := `{"version":1,"name":"fixture","apps":[{"id":"one","manual":{"verifyPath":"none"}},{"id":"two","manual":{"verifyPath":"none"}}]}`
	if err := os.WriteFile(manifest, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	selected := func(args ...string) string {
		t.Helper()
		result, eerr := dispatch(parseArgs(append(args, "--manifest", manifest, flag)))
		if eerr != nil {
			t.Fatalf("%v: %+v", args, eerr)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var answer struct {
			Actions []struct {
				ID       string `json:"id"`
				Selected *bool  `json:"selected"`
			} `json:"actions"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, row := range answer.Actions {
			if row.Selected == nil {
				t.Fatalf("%v: row %s does not say whether it is selected", args, row.ID)
			}
			rows = append(rows, fmt.Sprintf("%s %t", row.ID, *row.Selected))
		}
		return strings.Join(rows, ", ")
	}
	for _, command := range []string{"plan", "apply"} {
		for _, test := range []struct {
			arg  string
			want bool
		}{{flag, true}, {flag + "=true", true}, {flag + "=", true}, {flag + "=false", false}} {
			result, eerr := dispatch(parseArgs([]string{command, "--dry-run", test.arg, "--manifest", manifest}))
			raw, err := json.Marshal(result)
			if eerr != nil || err != nil || strings.Contains(string(raw), `"selected":`) != test.want {
				t.Errorf("%s %s: %+v, %s; rows say whether they are selected: want %t", command, test.arg, eerr, raw, test.want)
			}
		}
	}
	for _, command := range [][]string{{"plan"}, {"apply", "--dry-run"}} {
		for want, lists := range map[string][][]string{
			"one true, two true":   {{}, {"--restore-filter", "_manifest"}, {"--restore-filter", ""}, {"--restore-filter="}},
			"one false, two true":  {{"--only", "two"}, {"--only=two", "--restore-filter="}},
			"one false, two false": {{"--only", ""}, {"--only="}, {"--only", " , "}, {"--only", "two", "--only", ""}, {"--only=", "--restore-filter", " , "}},
		} {
			for _, list := range lists {
				if got := selected(slices.Concat(command, list)...); got != want {
					t.Errorf("%v %q has rows %s, want %s", command, list, got, want)
				}
			}
		}
	}
	for _, args := range [][]string{
		{"plan", "--only"}, {"plan", "--only", "", "--only"}, {"plan", "--restore-filter"}, {"plan", "--only", "three"}, {"apply", "--dry-run", "--only"}, {"apply", "--dry-run", "--restore-filter"},
		{"verify", "--only", ""}, {"verify", "--restore-filter="},
		{"apply"}, {"apply", "--only", ""}, {"apply", "--enable-restore", "--only", "one"},
	} {
		if _, eerr := dispatch(parseArgs(append(args, "--manifest", manifest, flag))); eerr == nil || eerr.Code != envelope.ErrManifestValidationError {
			t.Errorf("%v: %+v, want MANIFEST_VALIDATION_ERROR", args, eerr)
		}
	}
	keepRealRunsOut(t)
	for _, command := range []string{"capture", "rebuild", "restore", "revert", "verify", "report"} {
		if _, eerr := dispatch(parseArgs([]string{command, "--dry-run", flag})); eerr == nil || !strings.Contains(eerr.Message, `has no option "`+flag+`"`) {
			t.Errorf("%s: %+v, want a refusal that names the option", command, eerr)
		}
	}
}

// keepRealRunsOut is for a test that expects dispatch to refuse a command. When the refusal
// is missing, the test fails and this computer is neither captured nor changed.
func keepRealRunsOut(t *testing.T) {
	t.Helper()
	capture, rebuild := runCaptureFn, runRebuildFn
	t.Cleanup(func() { runCaptureFn, runRebuildFn = capture, rebuild })
	runCaptureFn = func(commands.CaptureFlags) (interface{}, *envelope.Error) { return nil, nil }
	runRebuildFn = func(commands.RebuildFlags) (interface{}, *envelope.Error) { return nil, nil }
	t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
}

// A person who reads text gets no icons, so the engine does not read them then.
func TestCaptureShowsIconsOnlyInJSON(t *testing.T) {
	orig := runCaptureFn
	defer func() { runCaptureFn = orig }()
	icons := false
	runCaptureFn = func(flags commands.CaptureFlags) (interface{}, *envelope.Error) {
		icons = flags.Icons
		return struct{}{}, nil
	}
	for _, args := range [][]string{{"capture", "--json"}, {"capture"}} {
		if _, eerr := dispatch(parseArgs(args)); eerr != nil || icons != (len(args) == 2) {
			t.Errorf("%v: %+v, icons = %v", args, eerr, icons)
		}
	}
}

func TestCaptureOffersExclude(t *testing.T) {
	orig := runCaptureFn
	defer func() { runCaptureFn = orig }()
	var captured []commands.CaptureFlags
	runCaptureFn = func(flags commands.CaptureFlags) (interface{}, *envelope.Error) {
		captured = append(captured, flags)
		return struct{}{}, nil
	}
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	if flags := data.(commands.CapabilitiesData).Commands["capture"].Flags; !slices.Contains(flags, "--exclude") {
		t.Errorf("capture does not advertise --exclude: %v", flags)
	}
	for _, text := range []string{commandUsage("capture"), usageText} {
		if !strings.Contains(text, "--exclude ") {
			t.Errorf("the usage text misses --exclude: %s", text)
		}
	}
	// A second --exclude adds to the first. Ignoring one would save what the
	// person left out.
	for _, args := range [][]string{
		{"capture", "--exclude", "example-notes,apps.example-editor", "--update"},
		{"capture", "--exclude", "example-notes", "--update", "--exclude", "apps.example-editor"},
		{"capture", "--exclude=example-notes", "--update", "--exclude=apps.example-editor"},
	} {
		if _, eerr := dispatch(parseArgs(args)); eerr != nil || len(captured) != 1 || captured[0].Exclude != "example-notes,apps.example-editor" || !captured[0].Update {
			t.Errorf("%v: %+v, forwarded %+v", args, eerr, captured)
		}
		captured = nil
	}
	for _, args := range [][]string{{"capture", "--exclude"}, {"capture", "--exclude", ""}, {"capture", "--exclude", " "}, {"capture", "--exclude", "--json"}, {"capture", "--exclude", "example-notes", "--exclude"}, {"capture", "--exclude="}, {"capture", "--exclude= "}} {
		if _, eerr := dispatch(parseArgs(args)); eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, "--exclude") || len(captured) != 0 {
			t.Errorf("%v: %+v, want MANIFEST_VALIDATION_ERROR and no capture", args, eerr)
		}
	}
}

func TestCaptureOffersWithoutKept(t *testing.T) {
	orig := runCaptureFn
	t.Cleanup(func() { runCaptureFn = orig })
	var captured []commands.CaptureFlags
	runCaptureFn = func(flags commands.CaptureFlags) (interface{}, *envelope.Error) {
		captured = append(captured, flags)
		return struct{}{}, nil
	}
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	flags := data.(commands.CapabilitiesData).Commands["capture"].Flags
	if !slices.Contains(flags, "--without-kept") || !strings.Contains(commandUsage("capture"), "--without-kept") {
		t.Error("capture does not advertise --without-kept")
	}
	args := []string{"capture", "--without-kept", "apps.first", "--without-kept=apps.second", "--json"}
	if _, err := dispatch(parseArgs(args)); err != nil || len(captured) != 1 || captured[0].WithoutKept != "apps.first,apps.second" {
		t.Fatalf("capture flags = %+v, %v", captured, err)
	}
	captured = nil
	for _, args := range [][]string{{"capture", "--without-kept"}, {"capture", "--without-kept= "}, {"capture", "--without-kept", "--json"}} {
		if _, err := dispatch(parseArgs(args)); err == nil || err.Code != envelope.ErrManifestValidationError || len(captured) != 0 {
			t.Errorf("%v: capture ran or returned the wrong error: %+v", args, err)
		}
	}
}

func TestDispatch_ForwardsCaptureDrivers(t *testing.T) {
	orig := runCaptureFn
	defer func() { runCaptureFn = orig }()
	var captured commands.CaptureFlags
	runCaptureFn = func(flags commands.CaptureFlags) (interface{}, *envelope.Error) {
		captured = flags
		return struct{}{}, nil
	}

	parsed := parseArgs([]string{"capture", "--out", "capture.jsonc", "--driver", "winget", "--driver", "chocolatey", "--pin", "--events", "jsonl"})
	if _, eerr := dispatch(parsed); eerr != nil {
		t.Fatalf("dispatch error: %v", eerr)
	}
	if !reflect.DeepEqual(captured.Drivers, []string{"winget", "chocolatey"}) || !captured.Pin || captured.Events != "jsonl" || captured.Out != "capture.jsonc" {
		t.Fatalf("forwarded capture flags = %+v", captured)
	}
}

func TestCaptureStoreFlags_AreCompatibleAndExcludeWins(t *testing.T) {
	orig := runCaptureFn
	defer func() { runCaptureFn = orig }()
	var captured commands.CaptureFlags
	runCaptureFn = func(flags commands.CaptureFlags) (interface{}, *envelope.Error) {
		captured = flags
		return struct{}{}, nil
	}

	parsed := parseArgs([]string{"capture", "--include-store-apps", "--exclude-store-apps"})
	if _, eerr := dispatch(parsed); eerr != nil {
		t.Fatal(eerr)
	}
	if !captured.IncludeStoreApps || !captured.ExcludeStoreApps {
		t.Fatalf("flags = %+v, want deprecated include accepted and explicit exclude forwarded", captured)
	}
	usage := commandUsage("capture")
	if !strings.Contains(usage, "--exclude-store-apps") || !strings.Contains(usage, "deprecated") {
		t.Fatalf("capture usage missing store compatibility details: %s", usage)
	}
}

func TestDispatch_ForwardsRebuildBootstrapFlags(t *testing.T) {
	orig := runRebuildFn
	defer func() { runRebuildFn = orig }()
	var captured commands.RebuildFlags
	runRebuildFn = func(flags commands.RebuildFlags) (interface{}, *envelope.Error) {
		captured = flags
		return struct{}{}, nil
	}

	parsed := parseArgs([]string{"rebuild", "--from", "machine.zip", "--bootstrap-backends", "--no-bootstrap", "--restore-filter", "apps.git", "--restore-target", "capture-a=instance-1", "--dry-run"})
	if _, eerr := dispatch(parsed); eerr != nil {
		t.Fatalf("dispatch error: %v", eerr)
	}
	if captured.From != "machine.zip" || !captured.BootstrapBackends || !captured.NoBootstrap || !captured.DryRun || captured.RestoreFilter != "apps.git" || !reflect.DeepEqual(captured.RestoreTargets, []string{"capture-a=instance-1"}) {
		t.Fatalf("forwarded rebuild flags = %+v", captured)
	}
}

// The desktop app reads the answer from the envelope, and a person finds the command in the help.
func TestUpdatesReachesTheCommand(t *testing.T) {
	orig := runUpdatesFn
	defer func() { runUpdatesFn = orig }()
	var got commands.UpdatesFlags
	runUpdatesFn = func(flags commands.UpdatesFlags) (interface{}, *envelope.Error) {
		got = flags
		return commands.UpdatesResult{Count: 2}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"updates", "--json", "--events", "jsonl"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	var answer struct {
		Command string
		Success bool
		Data    struct{ Count int }
	}
	if err := json.Unmarshal(stdout.Bytes(), &answer); err != nil || answer.Command != "updates" || !answer.Success || answer.Data.Count != 2 {
		t.Fatalf("envelope = %q (%v)", stdout.String(), err)
	}
	if got.Events != "jsonl" {
		t.Errorf("flags = %+v, want the events", got)
	}
	if !strings.Contains(usageText, "\n  updates ") || !strings.HasPrefix(commandUsage("updates"), "Usage: endstate updates [--json] [--events jsonl]") {
		t.Errorf("the help does not name the command")
	}
}

// The same for the list of apps, with the save to compare with.
func TestScanReachesTheCommand(t *testing.T) {
	orig := runScanFn
	defer func() { runScanFn = orig }()
	var got commands.ScanFlags
	runScanFn = func(flags commands.ScanFlags) (interface{}, *envelope.Error) {
		got = flags
		return commands.ScanResult{Apps: []commands.ScanApp{{Name: "Example Notes"}}}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"scan", "--manifest", "saved.zip", "--json", "--events", "jsonl"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	var answer struct {
		Command string
		Success bool
		Data    struct{ Apps []struct{ Name string } }
	}
	if err := json.Unmarshal(stdout.Bytes(), &answer); err != nil || answer.Command != "scan" || !answer.Success || len(answer.Data.Apps) != 1 {
		t.Fatalf("envelope = %q (%v)", stdout.String(), err)
	}
	if want := (commands.ScanFlags{Manifest: "saved.zip", Events: "jsonl", Icons: true}); got != want {
		t.Errorf("flags = %+v, want %+v", got, want)
	}
	// In a terminal, an icon is a page of letters.
	if runCLI([]string{"scan"}, &stdout, &stderr); got != (commands.ScanFlags{}) {
		t.Errorf("without --json: flags = %+v", got)
	}
	if !strings.Contains(usageText, "\n  scan ") || !strings.HasPrefix(commandUsage("scan"), "Usage: endstate scan [--manifest <path>] [--json] [--events jsonl]") {
		t.Errorf("the help does not name the command")
	}
}

func TestInstallUpdatesReachesTheCommand(t *testing.T) {
	orig := runInstallUpdatesFn
	defer func() { runInstallUpdatesFn = orig }()
	var got []commands.InstallUpdatesFlags
	runInstallUpdatesFn = func(flags commands.InstallUpdatesFlags) (interface{}, *envelope.Error) {
		got = append(got, flags)
		return commands.InstallUpdatesResult{DryRun: true}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"install-updates", "--from", "seen.json", "--only", "winget:Example.Notes", "--dry-run", "--stop-file", "stop", "--json", "--events", "jsonl"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	want := commands.InstallUpdatesFlags{From: "seen.json", Only: "winget:Example.Notes", DryRun: true, StopFile: "stop", Events: "jsonl"}
	if len(got) != 1 || got[0] != want || !strings.Contains(stdout.String(), `"command":"install-updates"`) {
		t.Errorf("flags = %+v, answer %s", got, stdout.String())
	}
	// A misspelt --dry-run must never become a run, an empty --only never all apps, and a run with a
	// stop file that has no name could not be stopped.
	for _, args := range [][]string{{"--dryrun"}, {"--stop-file", "--dry-run"}, {"--stop-file"}, {"--stop-file", ""}, {"--stop-file=x"}, {"--only"}, {"--only", ","}, {"--only", "", "--dry-run"}} {
		if code := runCLI(append([]string{"install-updates", "--from", "seen.json", "--json"}, args...), &stdout, &stderr); code != 1 {
			t.Errorf("%q ended with %d", args, code)
		}
	}
	if len(got) != 1 {
		t.Errorf("a wrong option reached the command: %+v", got)
	}
	if !strings.Contains(usageText, "\n  install-updates ") || !strings.HasPrefix(commandUsage("install-updates"), "Usage: endstate install-updates --from <file>") {
		t.Error("the help does not name the command")
	}
}

func TestProfileInspectParsingAndHelp(t *testing.T) {
	orig := runProfileFn
	defer func() { runProfileFn = orig }()
	var forwarded commands.ProfileFlags
	runProfileFn = func(flags commands.ProfileFlags) (interface{}, *envelope.Error) {
		forwarded = flags
		return struct{}{}, nil
	}

	parsed := parseArgs([]string{"profile", "inspect", "fixture.jsonc", "--json"})
	if !parsed.jsonMode || !reflect.DeepEqual(parsed.positionalArgs, []string{"inspect", "fixture.jsonc"}) {
		t.Fatalf("parsed profile inspect = %+v", parsed)
	}
	if _, err := dispatch(parsed); err != nil {
		t.Fatalf("dispatch error = %v", err)
	}
	if forwarded.Subcommand != "inspect" || !reflect.DeepEqual(forwarded.Args, []string{"fixture.jsonc"}) {
		t.Fatalf("forwarded profile flags = %+v", forwarded)
	}
	if !strings.Contains(usageText, "profile inspect <manifest-path>") {
		t.Fatalf("top-level help does not advertise profile inspect: %s", usageText)
	}
	usage := commandUsage("profile")
	if !strings.Contains(usage, "inspect <manifest-path>") || !strings.Contains(usage, "extracted") {
		t.Fatalf("profile help does not describe extracted inspection: %s", usage)
	}
}

func TestScheduleRootReachesNestedVerifyCatalog(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux nested root workflow")
	}
	root := t.TempDir()
	other := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", other)
	t.Setenv("XDG_CONFIG_HOME", root)
	moduleDir := filepath.Join(root, "modules", "apps", "scheduled-example")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatal(err)
	}
	expected := filepath.Join(root, "expected.conf")
	if err := os.WriteFile(expected, []byte("present"), 0600); err != nil {
		t.Fatal(err)
	}
	module := map[string]interface{}{"moduleSchemaVersion": 3, "id": "apps.scheduled-example", "displayName": "Scheduled example", "sensitivity": "low", "platforms": map[string]interface{}{runtime.GOOS: map[string]interface{}{"realization": "endstate-restore", "matches": map[string]interface{}{"pathExists": []string{"${xdg.config}/expected.conf"}}}}}
	data, err := json.Marshal(module)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "module.jsonc"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "profile.jsonc")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"schedule root","apps":[],"configModules":["apps.scheduled-example"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &schedule.Config{SchemaVersion: "1.0", Root: root, Enabled: true, Manifest: manifest}
	if err := schedule.WriteConfig(schedule.ConfigPath(filepath.Join(root, "state")), cfg); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"schedule", "run", "--root", root, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Verify struct {
				Summary struct{ Total, Pass, Fail int } `json:"summary"`
			} `json:"verify"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Success || result.Data.Verify.Summary.Total != 1 || result.Data.Verify.Summary.Pass != 1 {
		t.Fatalf("nested verify missed selected root's module catalog: %s", stdout.String())
	}
	if os.Getenv("ENDSTATE_ROOT") != other {
		t.Fatal("CLI root override escaped the invocation")
	}
	if _, err := os.Stat(schedule.LastRunPath(filepath.Join(other, "state"))); !os.IsNotExist(err) {
		t.Fatalf("nested run wrote another root: %v", err)
	}
}

// The registered timer passes the user state root back as --state-root. The
// scheduled run must read the saved schedule from that directory, as the call
// that registered it did, and must not leave the override in the environment.
func TestScheduleStateRootSelectsTheScheduledRunState(t *testing.T) {
	if !schedule.ManualSupported() {
		t.Skip("schedule run is unsupported on this platform")
	}
	root := t.TempDir()
	stateRoot := filepath.Join(t.TempDir(), "app-state")
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_STATE_ROOT", "")
	manifest := filepath.Join(root, "profile.jsonc")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"schedule state root","apps":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &schedule.Config{SchemaVersion: "1.0", Root: root, StateRoot: stateRoot, Enabled: true, Manifest: manifest}
	if err := schedule.WriteConfig(schedule.ConfigPath(stateRoot), cfg); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"schedule", "run", "--root", root, "--state-root", stateRoot, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(schedule.LastRunPath(stateRoot)); err != nil {
		t.Fatalf("scheduled run did not write its result under the state root: %v", err)
	}
	if _, err := os.Stat(schedule.LastRunPath(filepath.Join(root, "state"))); !os.IsNotExist(err) {
		t.Fatalf("scheduled run wrote the default state tree: %v", err)
	}
	if os.Getenv("ENDSTATE_STATE_ROOT") != "" {
		t.Fatal("state root override escaped the invocation")
	}

	stdout.Reset()
	stderr.Reset()
	runCLI([]string{"schedule", "run", "--root", root, "--state-root", "relative/state", "--json"}, &stdout, &stderr)
	if !strings.Contains(stdout.String(), "INTERNAL_ERROR") || !strings.Contains(stdout.String(), "state root") {
		t.Fatalf("a relative state root was accepted: %s", stdout.String())
	}
}

// The desktop app previews "Undo changes" with `revert --json --dry-run` and
// then confirms with `revert --json`. A parser that drops --dry-run runs the
// real revert for the preview, so the confirmation finds nothing to undo.
func TestRevertDryRunFlagReachesTheCommand(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_STATE_ROOT", "")
	source := filepath.Join(root, "desired.json")
	target := filepath.Join(root, "settings.json")
	for path, content := range map[string]string{source: "desired", target: "prior"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	results, err := restore.RunRestore([]restore.RestoreAction{
		{ID: "settings", Type: "copy", Source: filepath.Base(source), Target: target, Backup: true},
	}, restore.RestoreOptions{
		ManifestDir: root, BackupDir: filepath.Join(root, "state", "backups", "run-1"), RunID: "run-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restore.WriteJournal(filepath.Join(root, "logs"), "run-1", "", root, "", results); err != nil {
		t.Fatal(err)
	}

	revert := func(args ...string) (dryRun bool, runID any, reverted int) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := runCLI(append([]string{"revert", "--json"}, args...), &stdout, &stderr); code != 0 {
			t.Fatalf("revert %v: exit=%d stdout=%s stderr=%s", args, code, stdout.String(), stderr.String())
		}
		var out struct {
			Data struct {
				DryRun               bool `json:"dryRun"`
				RevertedRestoreRunID any  `json:"revertedRestoreRunId"`
				RevertCount          int  `json:"revertCount"`
			} `json:"data"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("revert %v output: %v: %s", args, err, stdout.String())
		}
		return out.Data.DryRun, out.Data.RevertedRestoreRunID, out.Data.RevertCount
	}

	if parsed := parseArgs([]string{"revert", "--skip-pending"}); !parsed.skipPending {
		t.Fatal("parseArgs dropped --skip-pending")
	}
	if dryRun, runID, count := revert("--dry-run"); !dryRun || runID != "run-1" || count != 1 {
		t.Fatalf("preview = dryRun %v run %v count %d, want a dry run of run-1 with one item", dryRun, runID, count)
	}
	if content, _ := os.ReadFile(target); string(content) != "desired" {
		t.Fatalf("preview changed the target to %q", content)
	}
	if dryRun, runID, count := revert(); dryRun || runID != "run-1" || count != 1 {
		t.Fatalf("revert after preview = dryRun %v run %v count %d, want run-1 with one item", dryRun, runID, count)
	}
	if content, _ := os.ReadFile(target); string(content) != "prior" {
		t.Fatalf("revert left the target as %q, want the prior content", content)
	}
}

// Text of a setup does not control the terminal. JSON for a client has its own escapes.
func TestTextForPeopleHasNoControlCharacters(t *testing.T) {
	const text = "demo\x1b[2J\u009b1mname"
	var out bytes.Buffer
	printError(&out, envelope.NewError(envelope.ErrManifestValidationError, text).WithRemediation(text))
	printData(&out, map[string]string{"name": text})
	if got := out.String(); strings.ContainsAny(got, "\x1b\u009b") || strings.Count(got, "name") != 4 {
		t.Errorf("output = %q", got)
	}
}

func TestSavesReachesTheCommand(t *testing.T) {
	orig := runSavesFn
	defer func() { runSavesFn = orig }()
	var got []commands.SavesFlags
	runSavesFn = func(flags commands.SavesFlags) (interface{}, *envelope.Error) {
		got = append(got, flags)
		return commands.SavesList{}, nil
	}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"saves", "keep", "--from", "my.endstate", "--locked", "locked.endstate", "--json", "--events", "jsonl"},
		{"saves", "list", "--json"},
		{"saves", "refresh", "--by-hand", "--json"},
		{"saves", "refresh", "--local-only", "--json"},
		{"saves", "undo", "--id", "b", "--to", "a", "--dry-run", "--json"},
	} {
		if code := runCLI(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q: exit code %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
	want := []commands.SavesFlags{{Subcommand: "keep", From: "my.endstate", Locked: "locked.endstate", Events: "jsonl"}, {Subcommand: "list"}, {Subcommand: "refresh", ByHand: true}, {Subcommand: "refresh", LocalOnly: true}, {Subcommand: "undo", ID: "b", To: "a", DryRun: true}}
	if !slices.Equal(got, want) || !strings.Contains(stdout.String(), `"command":"saves"`) {
		t.Errorf("flags = %+v, answer %s", got, stdout.String())
	}
	// Without its value, --to would undo something else, and a misspelt --dry-run would change the save.
	for _, args := range [][]string{{"--to"}, {"--to", "--dry-run"}, {"--to", ""}, {"--dryrun"}} {
		if code := runCLI(append([]string{"saves", "undo", "--id", "b", "--json"}, args...), &stdout, &stderr); code != 1 {
			t.Errorf("%q ended with %d", args, code)
		}
	}
	if len(got) != len(want) {
		t.Errorf("a wrong option reached the command: %+v", got[len(want):])
	}
	if !strings.Contains(usageText, "\n  saves ") || !strings.HasPrefix(commandUsage("saves"), "Usage: endstate saves <subcommand>") {
		t.Error("the help does not name the command")
	}
}

func TestLinksGetsTheNumberAndTheConfirmation(t *testing.T) {
	orig := runLinksFn
	defer func() { runLinksFn = orig }()
	var got []commands.LinksFlags
	runLinksFn = func(flags commands.LinksFlags) (interface{}, *envelope.Error) {
		got = append(got, flags)
		return &commands.LinksResult{}, nil
	}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"links", "--json"}, {"links", "remove", "3"}, {"links", "--confirm", "remove", "3"}, {"links", "forget", "3"}} {
		if code := runCLI(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q: exit code %d, stderr %q", args, code, stderr.String())
		}
	}
	remove := []string{"remove", "3"}
	want := []commands.LinksFlags{{}, {Args: remove}, {Args: remove, Confirm: true}, {Args: []string{"forget", "3"}}}
	if !reflect.DeepEqual(got, want) || !strings.Contains(stdout.String(), `"command":"links"`) {
		t.Errorf("flags = %+v, answer %s", got, stdout.String())
	}
	for _, args := range [][]string{{"links", "remove", "3", "--confrim"}, {"links", "add", "https://example.com/a.zip", "--signer", "--id", "a"}, {"links", "add", "--id="}, {"links", "look", "a", "--program"}} {
		if code := runCLI(args, &stdout, &stderr); code != 1 || len(got) != len(want) {
			t.Errorf("%q reached the command", args)
		}
	}
}

// A program without a publisher has an empty one, and some terminals take an empty text out of a command.
func TestLinksGetsWhatThePersonSaysOfANewApp(t *testing.T) {
	orig := runLinksFn
	defer func() { runLinksFn = orig }()
	var got commands.LinksFlags
	runLinksFn = func(flags commands.LinksFlags) (interface{}, *envelope.Error) {
		got = flags
		return &commands.LinksResult{}, nil
	}
	works, none := "Example Works", ""
	whole := commands.LinksFlags{Args: []string{"add", "https://example.com/a.zip"}, ID: "tool", Name: "A=B", SHA256: "0a", Program: "a/Tool.exe", Page: "https://example.com/?p=1", Signer: &works}
	unsigned := whole
	unsigned.Signer = &none
	apart := []string{"links", "add", "https://example.com/a.zip", "--id", "tool", "--name", "A=B", "--sha256", "0a", "--program", "a/Tool.exe", "--page", "https://example.com/?p=1", "--signer"}
	for _, test := range []struct {
		args []string
		want commands.LinksFlags
	}{
		{append(slices.Clone(apart), works), whole},
		{append(slices.Clone(apart), ""), unsigned},
		{[]string{"links", "--signer=", "--page=https://example.com/?p=1", "--program=a/Tool.exe", "--sha256=0a", "--name=A=B", "--id=tool", "add", "https://example.com/a.zip"}, unsigned},
		{[]string{"links", "look", "https://example.com/a.zip", "--program", "Tool.exe"}, commands.LinksFlags{Args: []string{"look", "https://example.com/a.zip"}, Program: "Tool.exe"}},
		{[]string{"links", "answer", "3", "yes"}, commands.LinksFlags{Args: []string{"answer", "3", "yes"}}},
	} {
		var stdout, stderr bytes.Buffer
		if code := runCLI(test.args, &stdout, &stderr); code != 0 || !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q: exit code %d, flags %+v, want %+v", test.args, code, got, test.want)
		}
	}
	for _, command := range []string{"apply", "capture", "plan"} {
		if flag := unusableFlag(parseArgs([]string{command, "--sha256", "0a"})); flag != "--sha256" {
			t.Errorf("%s takes --sha256", command)
		}
	}
}

// The desktop app shows the icons of a save, and a terminal does not.
func TestPlansAndInspectionShowIconsOnlyInJSON(t *testing.T) {
	plan, apply, profile := runPlanFn, runApplyFn, runProfileFn
	defer func() { runPlanFn, runApplyFn, runProfileFn = plan, apply, profile }()
	icons := false
	runApplyFn = func(flags commands.ApplyFlags) (interface{}, *envelope.Error) {
		icons = flags.Icons
		return struct{}{}, nil
	}
	runPlanFn = func(flags commands.PlanFlags) (interface{}, *envelope.Error) {
		icons = flags.Icons
		return struct{}{}, nil
	}
	runProfileFn = func(flags commands.ProfileFlags) (interface{}, *envelope.Error) {
		icons = flags.Icons
		return struct{}{}, nil
	}
	for _, args := range [][]string{{"plan", "--manifest", "saved.endstate"}, {"apply", "--manifest", "saved.endstate", "--dry-run"}, {"profile", "inspect", "manifest.jsonc"}} {
		for _, asJSON := range []bool{true, false} {
			if asJSON {
				args = append(args, "--json")
			} else {
				args = args[:len(args)-1]
			}
			if _, eerr := dispatch(parseArgs(args)); eerr != nil || icons != asJSON {
				t.Errorf("%v: %+v, icons = %v", args, eerr, icons)
			}
		}
	}
}

// apply takes the hash of the file that was shown, also after an equals sign. No other
// command takes it, and none ignores a hash that is not there.
func TestApplyTakesTheHashOfTheShownFile(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	const flag = "--expect-manifest-hash"
	for name, command := range data.(commands.CapabilitiesData).Commands {
		if got, want := slices.Contains(command.Flags, flag), name == "apply"; got != want || strings.Contains(commandUsage(name), "["+flag+" <hash>]") != want {
			t.Errorf("%s offers %s: %t, want %t", name, flag, got, want)
		}
	}
	manifest := filepath.Join(t.TempDir(), "setup.jsonc")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"fixture","apps":[{"id":"one","manual":{"verifyPath":"none"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, eerr := dispatch(parseArgs([]string{"plan", "--manifest", manifest}))
	if eerr != nil {
		t.Fatal(eerr)
	}
	hash := plan.(*commands.PlanResult).Manifest.Hash
	for _, test := range []struct {
		args []string
		want envelope.ErrorCode
	}{
		{[]string{flag, hash}, ""}, {[]string{flag + "=" + hash}, ""},
		{[]string{flag, "0000000000000000"}, envelope.ErrManifestChanged}, {[]string{flag + "=0000000000000000"}, envelope.ErrManifestChanged},
		{[]string{flag}, envelope.ErrManifestValidationError}, {[]string{flag, ""}, envelope.ErrManifestValidationError}, {[]string{flag + "="}, envelope.ErrManifestValidationError},
		{[]string{flag, "--json"}, envelope.ErrManifestValidationError}, {[]string{flag, hash, flag}, envelope.ErrManifestValidationError},
	} {
		_, eerr := dispatch(parseArgs(append([]string{"apply", "--dry-run", "--manifest", manifest}, test.args...)))
		if (eerr == nil) != (test.want == "") || eerr != nil && eerr.Code != test.want {
			t.Errorf("%q: %+v, want %q", test.args, eerr, test.want)
		}
	}
	keepRealRunsOut(t)
	for _, command := range []string{"capture", "rebuild", "restore", "revert", "plan", "verify"} {
		for _, args := range [][]string{{flag, hash}, {flag}, {flag + "=" + hash}} {
			if _, eerr := dispatch(parseArgs(append([]string{command, "--dry-run"}, args...))); eerr == nil || !strings.Contains(eerr.Message, `has no option "`+flag+`"`) {
				t.Errorf("%s %q: %+v, want a refusal that names the option", command, args, eerr)
			}
		}
	}
}

// apply and rebuild take the names of additions, also after an equals sign. An option without a name stops the run.
func TestOnlyAnInstallationTakesApprovals(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	keepRealRunsOut(t)
	for _, command := range []string{"apply", "rebuild"} {
		if p := parseArgs([]string{command, "--links", "approved.json"}); p.links != "approved.json" || unusableFlag(p) != "" {
			t.Errorf("%s does not take --links: %+v", command, p)
		}
		if !strings.Contains(commandUsage(command), "[--links ") {
			t.Errorf("the help of %s does not name --links", command)
		}
		if _, err := dispatch(parseArgs([]string{command, "--from", "setup.jsonc", "--dry-run", "--links"})); err == nil || !strings.Contains(err.Message, "--links requires a value") {
			t.Errorf("%s --links without a file: %+v", command, err)
		}
	}
	if p := parseArgs([]string{"capture", "--links", "approved.json"}); unusableFlag(p) != "--links" {
		t.Error("capture takes --links")
	}
}

func TestInstallAdded(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	data, err := commands.RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	const flag = "--install-added"
	for name, command := range data.(commands.CapabilitiesData).Commands {
		if got, want := slices.Contains(command.Flags, flag), name == "apply" || name == "rebuild"; got != want || strings.Contains(commandUsage(name), "["+flag+" ") != want {
			t.Errorf("%s offers %s: %t, want %t", name, flag, got, want)
		}
	}
	manifest := filepath.Join(t.TempDir(), "setup.jsonc")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"fixture","apps":[{"id":"one","manual":{"verifyPath":"none"}}],"additions":[{"kind":"future","name":"thing","source":"shop"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args []string
		want envelope.ErrorCode
	}{
		{[]string{flag, "all"}, ""}, {[]string{flag + "=future:thing"}, ""},
		{[]string{flag, "future:other"}, envelope.ErrManifestValidationError},
		{[]string{flag}, envelope.ErrManifestValidationError}, {[]string{flag, ""}, envelope.ErrManifestValidationError}, {[]string{flag + "="}, envelope.ErrManifestValidationError},
		{[]string{flag, "--json"}, envelope.ErrManifestValidationError},
	} {
		_, eerr := dispatch(parseArgs(append([]string{"apply", "--dry-run", "--manifest", manifest}, test.args...)))
		if (eerr == nil) != (test.want == "") || eerr != nil && eerr.Code != test.want {
			t.Errorf("%q: %+v, want %q", test.args, eerr, test.want)
		}
	}
	keepRealRunsOut(t)
	for _, command := range []string{"capture", "restore", "revert", "plan", "verify"} {
		for _, args := range [][]string{{flag, "all"}, {flag}, {flag + "=all"}} {
			if _, eerr := dispatch(parseArgs(append([]string{command, "--dry-run"}, args...))); eerr == nil || !strings.Contains(eerr.Message, `has no option "`+flag+`"`) {
				t.Errorf("%s %q: %+v, want a refusal that names the option", command, args, eerr)
			}
		}
	}
}
