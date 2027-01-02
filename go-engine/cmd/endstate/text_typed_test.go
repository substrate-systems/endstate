// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// printed is the text of a command on both streams, without --json.
func printed(t *testing.T, data interface{}) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := renderCLIResult(parsedArgs{}, data, nil, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, %s", code, stderr.String())
	}
	return stdout.String() + stderr.String()
}

// typed is what the shell prints for one line that a person copies.
func typed(t *testing.T, shell, home, path, line string, args ...string) string {
	t.Helper()
	cmd := exec.Command(shell, append(args, "-c", line)...)
	cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "PATH=" + path, "SHELL=" + shell, "TERM=dumb"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Errorf("%s %q %q: %v, %s", shell, args, line, err, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

// Each command that a text names is one line of a terminal, whatever the path of the setup.
func TestPrintedCommandsWorkWhenTyped(t *testing.T) {
	stubs := t.TempDir()
	for _, name := range []string{"endstate", "sudo"} {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const path = "/a b/it's $(id) & \"mine\" <1>.endstate"
	const setup = "sudo /usr/bin/env A=1 /usr/bin/zypper install nix || /usr/bin/test -x /usr/bin/nix && sudo /usr/bin/systemctl enable --now nix-daemon.service"
	needed := []commands.CommandWarning{{Code: commands.WarningBackendSetupRequired, Message: "1 program needs a setup."}}
	manual := []commands.CommandWarning{{Code: commands.WarningBackendSetupManual, Message: "Run this command in a terminal: `" + setup + "`"}}
	failed := commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: path}, Actions: []commands.ApplyAction{{ID: "rg", Status: "failed", Reason: "install_failed"}}}
	waits := commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: path}, Warnings: needed, Actions: []commands.ApplyAction{{ID: "rg", Status: "skipped", Reason: "backend_unavailable"}}}
	byHand := waits
	byHand.Warnings = manual
	preview := waits
	preview.DryRun = true
	differs := commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: path}, Actions: []commands.ApplyAction{{ID: "rg", Status: "present", Reason: "version_drift", Message: "installed 1, want 2"}}}
	differsAhead := differs
	differsAhead.DryRun = true
	done := commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: path}, StateRunID: "apply-1", Actions: []commands.ApplyAction{{ID: "rg", Status: "installed"}}}
	checked := &commands.VerifyResult{}
	hidden := commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: "a\nb"}}

	const why = "\nFILE stands for a path or a name with a character that a terminal cannot show or would change."
	if got := printed(t, &hidden); !strings.Contains(got, why) {
		t.Errorf("no line says why the path is not there:\n%s", got)
	}
	if got := printed(t, &done); strings.Contains(got, "FILE") {
		t.Errorf("a path that shows needs no such line:\n%s", got)
	}
	for name, c := range map[string]struct {
		data interface{}
		want []string // the words of each command, in its order
	}{
		"plan": {&commands.PlanResult{Manifest: commands.PlanManifestRef{Path: path}, Plan: planner.PlanSummary{ToInstall: 1}},
			[]string{"apply|--manifest|" + path}},
		"plan with a setup": {&commands.PlanResult{Manifest: commands.PlanManifestRef{Path: path}, Warnings: needed},
			[]string{"apply|--manifest|" + path + "|--bootstrap-backends"}},
		"capture": {&commands.CaptureResult{OutputPath: path}, []string{
			"lock|--from|" + path + "|--out|" + strings.TrimSuffix(path, ".endstate") + "-locked.endstate", "plan|--manifest|" + path}},
		"verify": {&commands.VerifyResult{Manifest: commands.VerifyManifestRef{Path: path}, Results: []commands.VerifyItem{{ID: "rg", Status: "fail", Reason: "missing"}}},
			[]string{"plan|--manifest|" + path}},
		"apply":            {&failed, []string{"apply|--manifest|" + path, "verify|--manifest|" + path + "|--no-restore"}},
		"apply --dry-run":  {&preview, []string{"apply|--manifest|" + path + "|--bootstrap-backends"}},
		"apply that waits": {&waits, []string{"apply|--manifest|" + path + "|--bootstrap-backends", "verify|--manifest|" + path + "|--no-restore"}},
		"apply after a command": {&byHand, []string{
			"/usr/bin/env|A=1|/usr/bin/zypper|install|nix|/usr/bin/systemctl|enable|--now|nix-daemon.service",
			"apply|--manifest|" + path, "verify|--manifest|" + path + "|--no-restore"}},
		"apply of another version":           {&differs, []string{"apply|--manifest|" + path + "|--repin|--confirm", "verify|--manifest|" + path + "|--no-restore"}},
		"apply --dry-run of another version": {&differsAhead, []string{"apply|--manifest|" + path + "|--repin|--confirm"}},
		"apply that installs":                {&done, []string{"verify|--manifest|" + path + "|--no-restore", "rollback|--run-id|apply-1|--enable-restore|--confirm"}},
		"apply of a path that does not show": {&hidden, []string{"verify|--manifest|FILE|--no-restore"}},
		"apply of a path with a wide space":  {&commands.ApplyResult{Manifest: commands.ApplyManifestRef{Path: "a\u3000b\u00a0c"}}, []string{"verify|--manifest|a\u3000b\u00a0c|--no-restore"}},
		"restore":                            {&commands.RestoreData{Results: []restore.RestoreResult{{Target: "/a", Status: "restored"}}}, []string{"revert"}},
		"rebuild that is done":               {&commands.RebuildResult{From: path, Apply: &done, Verify: checked}, []string{"rollback|--run-id|apply-1|--enable-restore|--confirm"}},
		"rebuild without a check":            {&commands.RebuildResult{From: path, Apply: &commands.ApplyResult{}}, []string{"rebuild|--from|" + path + "|--confirm"}},
		"rebuild":                            {&commands.RebuildResult{From: path, Apply: &failed}, []string{"rebuild|--from|" + path + "|--confirm"}},
		"rebuild that waits": {&commands.RebuildResult{From: path, Restore: "disabled", Apply: &waits},
			[]string{"rebuild|--from|" + path + "|--no-restore|--bootstrap-backends"}},
	} {
		var got []string
		for _, found := range regexp.MustCompile(`(?m)(?:: |^ +)((?:endstate|sudo) .*)$`).FindAllStringSubmatch(printed(t, c.data), -1) {
			got = append(got, strings.ReplaceAll(typed(t, "/bin/sh", stubs, stubs+":/usr/bin:/bin", found[1]), "\n", "|"))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: the shell reads the commands as\n%q\nwant\n%q", name, got, c.want)
		}
	}
}

// The line for the PATH, as bootstrap and apply print it, lets each new terminal and each new
// session find endstate. A person can type it twice, and then does not read it again.
func TestThePrintedPathLineWorksWhenTyped(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		program, err := exec.LookPath(shell)
		if err != nil {
			if shell == "bash" {
				t.Fatal("this test needs bash")
			}
			t.Logf("no %s here", shell)
			continue
		}
		for _, there := range [][]string{nil, {".bashrc", ".profile"}, {".bashrc", ".bash_profile", ".profile"}, {".zshrc", ".zprofile"}} {
			home := t.TempDir()
			for _, file := range there {
				if err := os.WriteFile(filepath.Join(home, file), []byte("KEPT=yes"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", home)
			t.Setenv("ZDOTDIR", "")
			t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			t.Setenv("PATH", "/usr/bin:/bin")
			t.Setenv("SHELL", program)
			line := pathLineOfBootstrap(t)
			if !strings.Contains(line, "PATH") {
				t.Fatalf("%s: bootstrap prints the line %q", shell, line)
			}

			for _, file := range there {
				if text, _ := os.ReadFile(filepath.Join(home, file)); string(text) != "KEPT=yes" {
					t.Errorf("%s: bootstrap itself edited %s", shell, file)
				}
			}

			// An apply says the same with a backtick on each side.
			applied := &commands.ApplyResult{Warnings: []commands.CommandWarning{{Code: "user_bin_not_on_path", Message: "Type this line: `" + line + "`"}}}
			for name, data := range map[string]interface{}{"apply": applied, "rebuild": &commands.RebuildResult{Apply: applied}} {
				if got := printed(t, data); !strings.Contains(got, "\n    "+line+"\n") {
					t.Errorf("%s does not print the line alone:\n%s", name, got)
				}
			}

			for range 2 {
				typed(t, program, home, "/usr/bin:/bin", line, "-i")
			}
			want := filepath.Join(home, ".local", "bin", "endstate")
			for _, args := range [][]string{{"-l"}, {"-i"}, {"-l", "-i"}} {
				// The files of the system can greet the person first.
				got := typed(t, program, home, "/usr/bin:/bin", "command -v endstate", args...)
				if got = got[strings.LastIndex(got, "\n")+1:]; got != want {
					t.Errorf("%s %q with %q finds %q, want %q", shell, args, there, got, want)
				}
			}
			for _, file := range there {
				if text, _ := os.ReadFile(filepath.Join(home, file)); string(text) != "KEPT=yes" && !strings.HasPrefix(string(text), "KEPT=yes\n") {
					t.Errorf("%s: the last line of %s was not kept: %q", shell, file, text)
				}
			}
			files, _ := filepath.Glob(filepath.Join(home, ".*"))
			for _, file := range files {
				if text, err := os.ReadFile(file); err == nil && strings.Count(string(text), ".local/bin") > 1 {
					t.Errorf("%s: typed twice, the line is twice in %s", shell, filepath.Base(file))
				}
			}
			if again := pathLineOfBootstrap(t); again != "" {
				t.Errorf("%s: the files have the line, and bootstrap prints %q", shell, again)
			}
		}
	}
}

// pathLineOfBootstrap runs bootstrap, and gives the line that it prints alone, or "".
func pathLineOfBootstrap(t *testing.T) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	var stdout bytes.Buffer
	code := runCLI([]string{"bootstrap"}, &stdout, w)
	os.Stderr = old
	_ = w.Close()
	said, _ := io.ReadAll(r)
	if code != 0 || strings.Contains(stdout.String(), "{") || !strings.Contains(stdout.String(), "Endstate is installed in ") {
		t.Fatalf("bootstrap ends with %d and prints\n%s%s", code, stdout.String(), said)
	}
	for _, line := range strings.Split(string(said), "\n") {
		if command, ok := strings.CutPrefix(line, "  "); ok {
			return command
		}
	}
	return ""
}
