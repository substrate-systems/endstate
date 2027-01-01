// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func TestAPlaceOfTheOtherSystemIsFound(t *testing.T) {
	for _, test := range []struct {
		from, file, text string
		line             int
	}{
		{"windows", "a.conf", "x=1\r\nshell=C:\\Tools\\shell.exe\r\n", 2},
		{"windows", "a.conf", "# d:\\new\\tools", 1},
		{"windows", "a.conf", "shell=C:/Tools/shell.exe", 1},
		{"windows", "a.conf", "root=file:///C:/Tools", 1},
		{"windows", "a.json", "{\n\n \"shell\": \"C:\\\\new\\\\shell.exe\" }", 3},
		{"windows", "a.json", `{ "root": "D:\\" }`, 1},
		{"windows", "a.json", `// look in C:\Users`, 1},
		{"windows", "a.json", `{ "share": "\\\\server\\folder" }`, 1},
		{"windows", "a.conf", `share=\\server\folder`, 1},
		{"windows", "a.conf", `share=\\\\server\\folder`, 1},
		{"windows", "a.conf", `dir=%USERPROFILE%\Pictures`, 1},
		{"windows", "a.json", `{ "dir": "%APPDATA%\\Tool" }`, 1},
		{"", "a.conf", `dir=%APPDATA%\Tool`, 1}, // an older save names no system
		{"windows", "a.json", `{ "link": "https://example.org/a", "note": "mailto:a@example.org" }`, 0},
		{"windows", "a.json", `{ "body": "if x:\n\tpass\nprint(\"x:\\n\")" }`, 0},
		{"windows", "a.code-snippets", `{ "body": ["\\begin{a}\n", "\\hline\n", "for x:\nprint\n", "%d%\n"] }`, 0},
		{"windows", "a.conf", `match=[a-z]:\s*\w+ key:\tvalue x:\n`, 0},
		{"windows", "a.css", "a:/* note */ b { color: red } // note", 0},
		{"windows", "a.conf", "shell=/usr/bin/tool", 0},
		{"windows", "a.conf", "C:\\Tools\\shell.exe\x00", 0},
		{"windows", "a.conf", strings.Repeat("x\n", 1<<19) + `C:\Tools\shell.exe`, 0},
		{"linux", "a.conf", "x\nshell=/usr/bin/tool", 2},
		{"linux", "a.json", `{ "dir": "/home/someone/pictures", "link": "https://example.org/a" }`, 1},
		{"linux", "a.json", `{ "dir": "file:///opt/tool" }`, 1},
		{"linux", "a.conf", "x\ndir=/mnt/disk/one", 2},
		{"linux", "a.conf", "x\n\ndir = '/media/one/two'", 3},
		{"linux", "a.toml", `socket = "/run/user/1000/one.sock"`, 1},
		{"linux", "a.json", `{ "dir": "/tmp/one" }`, 1},
		{"linux", "a.conf", "https://example.org/mnt/a https://example.org/tmp/a ~/run/a one/media/a /running/a", 0},
		{"linux", "one.sh", "#!/bin/bash\nls", 0}, // the first line of a script names its interpreter
		{"linux", "one.sh", "#!/usr/bin/env python\ncat /etc/one", 2},
		{"linux", "one.sh", "#!/usr/bin/env python\r\n#!/usr/bin/two", 2},
		// A part for Linux is right in every copy of the file.
		{"linux", "settings.json", `{ "terminal.integrated.profiles.linux": { "one": { "path": "/usr/bin/one" } }, "one.linux": "/opt/one" }`, 0},
		{"linux", "settings.json", "{ \"one.linux\": { \"path\": \"/usr/bin/one\" },\n \"two\": \"/opt/two\" }", 2},
		{"linux", "a.toml", "[one.linux]\nshell = \"/usr/bin/one\"\n\n[two]\ndir = \"/opt/two\"", 5},
		{"linux", "a.conf", "dir = /home/linux/one", 1}, // the name of a folder names no system
		{"linux", "a.conf", "https://example.org/usr/a ./etc/a ${ROOT}/var/a ~/bin/a **/opt/** C:\\Tools\\a", 0},
	} {
		if line, _ := foreignIn(test.from, test.file, []byte(test.text), nowhere); line != test.line {
			t.Errorf("%s, %s: line %d, want %d: %.80s", test.from, test.file, line, test.line, test.text)
		}
	}
}

func nowhere(string) bool { return false }

func TestAProgramOfWindowsIsFound(t *testing.T) {
	for _, test := range []struct {
		file, text string
		line       int
	}{
		{"alacritty.toml", "[window]\r\nopacity = 1\r\n[terminal.shell]\r\nprogram = \"powershell\"\r\n", 4},
		{"alacritty.toml", `terminal.shell = { program = "wsl.exe", args = ["-d", "one"] }`, 1},
		{"alacritty.toml", `shell = 'C:\Program Files\PowerShell\7\pwsh.exe'`, 1},
		{"config.kdl", `default_shell "pwsh"`, 1},
		{"config.kdl", "    pane command=\"cmd\" {\n        args \"/c\"\n", 1},
		{"config.kdl", `copy_command "clip.exe"`, 1},
		{"config.toml", `shell = ["powershell", "-NoLogo", "-Command"]`, 1},
		{"config.yml", "os:\n  edit: notepad.exe {{filename}}", 2},
		{"config.yml", "    command: powershell -File one.ps1", 1},
		{"config.yml", "programs:\n  - one.exe", 2},
		{"config", "--pager=\"less.exe -R\"", 1},
		{"init.lua", `vim.o.shell = "powershell"`, 1},
		{"tasks.json", `{ "command": "cmd", "args": ["/c", "one"] }`, 1},
		{"tasks.json", `{ "command": "C:\\Windows\\System32\\cmd.exe" }`, 1},
		{"settings.json", "{\n  \"terminal.integrated.profiles.linux\": {\n    \"one\": { \"path\": \"pwsh\" }\n  }\n}", 3},
		{"config.yml", "editor: 'notepad.exe'\npager: less", 1},
		{"config.nu", `$env.config.buffer_editor = "notepad.exe"`, 1},
		{"config.toml", "shell = [\n  \"pwsh\",\n  \"-c\",\n]", 2},
		{"tasks.json", "{ \"command\": [\n  \"cmd\", \"/c\" ] }", 2},
		{"settings.json", `{ "terminal.external.linuxExec": "one.exe", "git.path": "git.exe" }`, 1},
		// A comment does not say for which system a line is, and neither does the path of the program.
		{"alacritty.toml", `program = "powershell.exe" # Windows PowerShell`, 1},
		{"alacritty.toml", "[terminal.shell] # on Windows\nprogram = \"pwsh\"", 2},
		{"init.lua", "vim.o.shell = 'pwsh' -- as on Windows", 1},
		{"config.kdl", `default_shell "pwsh" // Windows`, 1},
		{"one.ini", "shell=cmd.exe ; on Windows", 1},
		{"config.yml", "# Windows\nshell: pwsh", 2},
		{"config.toml", `shell = 'C:\Program Files\Windows PowerShell\one.exe'`, 1},
		{"config.toml", "#a = \"b\nshell = \"pwsh\" # it's a \"shell\" of Windows", 2},
		// In JSON the names above the value say it, and not the line.
		{"tasks.json", `{ "windows": { "command": "cmd" }, "command": "powershell" }`, 1},
		{"settings.json", `{ "one.windows": { "path": "cmd.exe" }, "one.linux": { "path": "pwsh" } }`, 1},
		{"settings.json", `{ "title": "My Windows", "path": "pwsh", // Windows` + "\n}", 1},
		{"tasks.json", `[{ "os": "windows", "command": "cmd" }, { "command": "pwsh"`, 1},
		// Right as they are.
		{"settings.json", "{\n  \"terminal.integrated.profiles.windows\": {\n    \"one\": {\n      \"path\": \"C:\\\\Tools\\\\one.exe\"\n    },\n    \"two\": { \"path\": \"pwsh.exe\" }\n  }\n}", 0},
		{"tasks.json", "{\n\t\"command\": \"ls\",\n\t\"windows\": {\n\t\t\"command\": \"cmd\"\n\t},\n\t\"args\": []\n}", 0},
		{"tasks.json", `{ "windows": { "command": "powershell" }, "command": "ls" }`, 0},
		{"init.lua", "if vim.fn.has('win32') == 1 then\n  vim.o.shell = 'powershell'\nend", 0},
		{"config.toml", "[one.windows]\nshell = [\"cmd\"]\n\n[one.linux]\nshell = [\"sh\"]", 0},
		{"config.toml", "[one.windows]\nshell = [\"cmd\"]\n\n[one.linux]\nshell = [\"pwsh\"]", 5},
		{"profile.ps1", "if ($IsWindows) {\n    $shell = \"cmd.exe\"\n}", 0},
		{"yazi.toml", `open = [{ run = 'explorer.exe "%1"', for = "windows" }, { run = "xdg-open", for = "linux" }]`, 0},
		{"alacritty.toml", "# program = \"powershell\"", 0},
		{"config.kdl", `    // default_shell "cmd"`, 0},
		{"init.lua", `-- vim.o.shell = "powershell"`, 0},
		{"init.lua", "--- shell = 'powershell.exe',", 0},
		{"init.lua", `if shell == "pwsh" or vim.fn.executable("powershell") == 1 then`, 0},
		{"one.json", `{ "body": "Start setup.exe, or type cmd: one.exe" }`, 0},
		{"one.json", `{ "link": "https://example.org/setup.exe", "scope": "powershell", "**/*.exe": true, "one.exe": 1 }`, 0},
		{"config", `--map-syntax "*.one:PowerShell"`, 0},
		{"one.yml", "link: https://example.org/setup.exe\nname: cmd\nlanguage: powershell", 0},
		{"keys.json", `{ "key": "cmd+k cmd+s", "mac": "cmd-x" }`, 0},
		{"tasks.json", `{ "windows": { "options": { "shell": { "executable": "cmd.exe" } } }, "command": "ls" }`, 0},
		{"settings.json", `{ "terminal.external.windowsExec": "C:\\Windows\\System32\\cmd.exe" }`, 0},
		{"tasks.json", `[{ "command": "cmd", "os": "windows" }]`, 0},
		{"config.toml", "[custom.one]\ncommand = \"one.exe\"\nos = \"windows\"\n\n[two]\na = 1", 0},
		{"match.yml", "matches:\n  - trigger: a\n    shell: pwsh\n    os: windows\n  - trigger: b", 0},
		{"config.yml", "filter_os: windows\nshell: powershell", 0},
		{"init.lua", "--[[\nvim.o.shell = 'pwsh'\n]]\nif is_windows then\n  -- Windows\n  vim.o.shell = 'pwsh'\nend", 0},
		{"one.vim", "\" set shell=powershell\n\"shell=cmd", 0},
		{"profile.ps1", "<#\n$shell = 'cmd'\n#>\n# $shell = 'cmd'", 0},
		{"init.lua", "if vim.fn.executable('pwsh') == 1 then\n  vim.o.shell = 'pwsh'\nend", 0},
		// These settings run nothing.
		{"starship.toml", "[shell]\npowershell_indicator = \"pwsh\"\ncmd_indicator = \"cmd\"", 0},
		{"profile.ps1", "Write-Host \"PowerShell $($PSVersionTable.PSVersion)\"\nWrite-Output \"cmd\"\n$one = Get-Command \"one.exe\"", 0},
		{"default.yml", "filter_exec: Telegram.exe", 0},
		{"base.yml", "matches:\n  - trigger: \":one\"\n    replace: \"setup.exe\"", 0},
		{"one.json", `{ "replace": "setup.exe", "process": "one.exe", "args": ["cmd"], "command": ["ls", "cmd"] }`, 0},
		{"config.yml", "ignored_programs:\n  - one.exe\nnames:\n  - two.exe", 0},
	} {
		if _, line := foreignIn("windows", test.file, []byte(test.text), nowhere); line != test.line {
			t.Errorf("%s: line %d, want %d: %s", test.file, line, test.line, test.text)
		}
	}
	// A part for Windows names its own places too.
	if place, _ := foreignIn("windows", "a.json", []byte("{\n \"one.windows\": {\n  \"path\": \"C:\\\\Tools\\\\one\"\n },\n \"two\": \"C:\\\\Windows\\\\two\"\n}"), nowhere); place != 5 {
		t.Errorf("line %d, want 5", place)
	}
	if place, _ := foreignIn("windows", "a.json", []byte("{ \"one.windows\": { \"path\": \"C:\\\\Tools\\\\one\" },\n \"two.windowsPath\": \"C:\\\\two\", \"three\": \"C:\\\\Windows\\\\three\"}"), nowhere); place != 2 {
		t.Errorf("one line for both: line %d, want 2", place)
	}
	// The time grows with the size and not with its square.
	begin := time.Now()
	for _, part := range []string{"os: windows\n", " /*\n", "\"a\" ", "- pwsh\n", `{"command":"cmd","a":`} {
		text := []byte(strings.Repeat(part, maxForeignText/2/len(part)))
		foreignIn("windows", "a.conf", text, nowhere)
		foreignIn("windows", "a.json", text, nowhere)
	}
	for _, end := range []string{"}", `,"os":"windows"}`} {
		foreignIn("windows", "a.json", []byte(strings.Repeat(`{"windows":`, 40_000)+"1"+strings.Repeat(end, 40_000)), nowhere)
	}
	if took := time.Since(begin); took > 30*time.Second {
		t.Errorf("large files took %v", took)
	}
	// Here it is there, as PowerShell can be.
	if _, line := foreignIn("windows", "a.kdl", []byte("default_shell \"pwsh\"\ncopy_command \"clip.exe\""), func(name string) bool { return name == "pwsh" }); line != 2 {
		t.Errorf("line %d, want 2", line)
	}
}

func TestAShellOfLinuxIsFound(t *testing.T) {
	for _, test := range []struct {
		file, text string
		line       int
	}{
		{"alacritty.toml", "[window]\nopacity = 1\n[terminal.shell]\nprogram = \"fish\"\n", 4},
		{"alacritty.toml", `terminal.shell = { program = "/usr/bin/fish", args = ["-l"] }`, 1},
		{"config.kdl", "theme \"one\"\ndefault_shell \"zsh\"", 2},
		{"config.yml", "os:\n  shell: bash -l", 2},
		{"settings.json", `{ "one.shell": "bash" }`, 1},
		{"settings.json", `{ "terminal.integrated.profiles.linux": { "one": { "path": "bash" } } }`, 0},
		{"config.toml", "[one.linux]\nshell = [\"sh\"]\n\n[one.windows]\nshell = [\"pwsh\"]", 0},
		{"config.toml", "# shell = \"bash\"", 0},
		{"snippets.json", `{ "language": "bash", "scope": "fish" }`, 0},
		{"config.toml", `editor = "fish-editor"`, 0},
		{"config.toml", `editor = "vim"`, 0}, // missed: its name does not say that only Linux has it
	} {
		if _, line := foreignIn("linux", test.file, []byte(test.text), nowhere); line != test.line {
			t.Errorf("%s: line %d, want %d: %s", test.file, line, test.line, test.text)
		}
	}
	if _, line := foreignIn("linux", "a.kdl", []byte("default_shell \"bash\""), func(name string) bool { return name == "bash" }); line != 0 {
		t.Errorf("a shell that is there: line %d", line)
	}
}

// The person hears of the line, the file keeps its bytes, and no answer or event holds its text.
func TestAFileThatNamesTheOldComputerComesUnchanged(t *testing.T) {
	const private = "invented-folder"
	const text = "[View]\nshell=C:\\Tools\\" + private + "\\shell\nother=D:\\Tools\\" + private + "\\x\n"
	home := linuxHost{catalog: inventedCatalog(t), flatpak: true, nix: true}.use(t)
	file := saveFromWindows(t, paintApp+","+viewerApp, savedKeys+","+savedBrushes+","+savedViewer, "", "")
	putHome(t, filepath.Dir(file), map[string]string{
		"configs/paint/keys.ini": text, "configs/paint/brushes/deep/round.brush": "\n\n" + text, "configs/viewer/config": "shell=/usr/bin/tool",
	})
	want := CommandWarning{Code: WarningNamesOtherSystem, ModuleID: "apps.paint", Files: 2, Path: "configs/paint/keys.ini", Line: 2,
		Message: "2 settings files of Paint name a place of the old computer. The first is in line 2 of keys.ini. The files come unchanged, so correct the lines there if Paint needs them."}
	check := func(command string, run func() (any, *envelope.Error), bad ...CommandWarning) (raw any) {
		t.Helper()
		events := captureStderr(t, func() {
			var err *envelope.Error
			if raw, err = run(); err != nil {
				t.Errorf("%s: %v", command, err)
			}
		})
		answer, err := json.Marshal(raw)
		if err != nil || strings.Contains(string(answer)+events, private) {
			t.Errorf("%s: %v, %s %s", command, err, answer, events)
		}
		var got struct {
			Warnings []CommandWarning
			Apply    struct{ Warnings []CommandWarning }
		}
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var found []CommandWarning
		for _, w := range append(got.Warnings, got.Apply.Warnings...) {
			if w.Code == WarningNamesOtherSystem {
				found = append(found, w)
			}
		}
		if !slices.EqualFunc(found, bad, sameWarning) {
			t.Errorf("%s: %+v, want %+v", command, found, bad)
		}
		return raw
	}
	plan := func(flags PlanFlags) func() (any, *envelope.Error) {
		return func() (any, *envelope.Error) { return RunPlan(flags) }
	}
	apply := func(flags ApplyFlags) func() (any, *envelope.Error) {
		return func() (any, *envelope.Error) { return RunApply(flags) }
	}
	check("plan", plan(PlanFlags{Manifest: file, Events: "jsonl"}), want)
	check("plan, another module", plan(PlanFlags{Manifest: file, RestoreFilter: "viewer"}))
	check("plan --target", plan(PlanFlags{Manifest: file, Target: "linux", Events: "jsonl"}), want)
	check("preview", apply(ApplyFlags{Manifest: file, DryRun: true, EnableRestore: true, Events: "jsonl"}), want)
	check("apply without restore", apply(ApplyFlags{Manifest: file}))
	applied := check("apply", apply(ApplyFlags{Manifest: file, EnableRestore: true, Events: "jsonl"}), want)
	if outcome := applied.(*ApplyResult).Outcome; outcome != "complete" {
		t.Errorf("outcome %s", outcome)
	}
	if got, err := os.ReadFile(filepath.Join(home, paintKeys)); err != nil || string(got) != text {
		t.Errorf("%q, %v", got, err)
	}
	rebuilt := check("rebuild", func() (any, *envelope.Error) {
		return RunRebuild(RebuildFlags{From: file, Confirm: true, Events: "jsonl"})
	}, want)
	if outcome := rebuilt.(*RebuildResult).Apply.(*ApplyResult).Outcome; outcome != "complete" {
		t.Errorf("outcome %s", outcome)
	}
	// A plan reads a save in an archive without an extraction.
	if err := os.Rename(file, filepath.Join(filepath.Dir(file), "manifest.jsonc")); err != nil {
		t.Fatal(err)
	}
	check("plan of an archive", plan(PlanFlags{Manifest: zipFolder(t, filepath.Dir(file))}), want)
}

// A shell of Windows that is not on this computer is named before the run and after it. In the
// part for Windows it is right.
func TestAProgramOfWindowsIsNamedForTheShippedApps(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	linuxWith(t, catalog, "alacritty", "vscode", "zellij")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	var apps, entries []string
	for _, row := range [][3]string{{"alacritty", "alacritty.toml", `%APPDATA%\alacritty\alacritty.toml`}, {"vscode", "settings.json", `%APPDATA%\Code\User\settings.json`}, {"zellij", "config.kdl", `%APPDATA%\Zellij\config\config.kdl`}} {
		apps = append(apps, `{"id":"`+row[0]+`","refs":{"windows":"`+catalog["apps."+row[0]].Matches.Winget[0]+`"}}`)
		entry, _ := json.Marshal(manifest.RestoreEntry{Type: "copy", Source: "./configs/" + row[0] + "/" + row[1], Target: row[2], Backup: true, Optional: true, FromModule: "apps." + row[0]})
		entries = append(entries, string(entry))
	}
	file := writeTempManifest(t, `{"version":1,"name":"shells","captureOs":"windows","apps":[`+strings.Join(apps, ",")+`],"restore":[`+strings.Join(entries, ",")+`]}`)
	putHome(t, filepath.Dir(file), map[string]string{
		"configs/alacritty/alacritty.toml": "[terminal.shell]\nprogram = \"powershell\"\n",
		"configs/zellij/config.kdl":        "// default_shell \"cmd\"\ndefault_shell \"pwsh\"\n",
		"configs/vscode/settings.json":     "{\n  \"terminal.integrated.profiles.windows\": {\n    \"one\": { \"path\": \"C:\\\\Tools\\\\pwsh.exe\" }\n  }\n}\n",
	})
	check := func(command string, want string, run func() (any, *envelope.Error)) {
		t.Helper()
		raw, e := run()
		if e != nil {
			t.Fatalf("%s: %+v", command, e)
		}
		answer, _ := json.Marshal(raw)
		var got struct{ Warnings []CommandWarning }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, w := range got.Warnings {
			if w.Code == WarningNamesOtherSystem {
				found = append(found, fmt.Sprintf("%s %d", w.ModuleID, w.Line))
				if w.ModuleID == "apps.alacritty" && w.Message != "A settings file of Alacritty starts a program of Windows that is not on this system, in line 2 of alacritty.toml. The file comes unchanged. Alacritty may not start, or what this line runs may not work, until you change it." {
					t.Errorf("%s: %s", command, w.Message)
				}
			}
		}
		if slices.Sort(found); strings.Join(found, ", ") != want {
			t.Errorf("%s: %v, want %s", command, found, want)
		}
	}
	preview := func() (any, *envelope.Error) {
		return RunApply(ApplyFlags{Manifest: file, DryRun: true, EnableRestore: true})
	}
	const both, one = "apps.alacritty 2, apps.zellij 2", "apps.alacritty 2"
	check("plan", both, func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: file}) })
	check("plan --target", both, func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: file, Target: "linux"}) })
	check("preview", both, preview)
	if err := os.WriteFile(filepath.Join(bin, "pwsh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	check("preview with PowerShell", one, preview)
	check("apply", one, func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: file, EnableRestore: true}) })
}

// A new session on Linux often has no folder for the commands of the user on its PATH, so a run
// that has just installed PowerShell cannot find it.
func TestAProgramThatTheRunInstalledIsNotMissing(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := json.Marshal(manifest.RestoreEntry{Type: "copy", Source: "./configs/alacritty/alacritty.toml", Target: `%APPDATA%\alacritty\alacritty.toml`, Backup: true, Optional: true, FromModule: "apps.alacritty"})
	for _, installed := range []string{"powershell", "none"} {
		for _, command := range []string{"apply", "rebuild"} {
			for _, before := range []bool{false, true} {
				there := []string{"alacritty"}
				if before {
					there = append(there, "powershell-profile")
				}
				linuxWith(t, catalog, there...)
				if !before {
					nix := &fakeRealizer{currentSet: setOf(1)}
					for id, module := range map[string]string{"alacritty": "alacritty", "powershell": "powershell-profile"} {
						if installed != "none" || id == "alacritty" {
							nix.planDiff.ToAdd = append(nix.planDiff.ToAdd, realizer.Installable{ID: id, Ref: catalog["apps."+module].Platforms["linux"].Install.Ref})
						}
					}
					nix.realizeResult = realizer.Result{Advanced: true, ToGeneration: 2}
					newRealizerFn = func() (realizer.Realizer, error) { return nix, nil }
				}
				t.Setenv("PATH", t.TempDir())
				apps := `{"id":"alacritty","refs":{"windows":"` + catalog["apps.alacritty"].Matches.Winget[0] + `"}}`
				if installed != "none" {
					apps += `,{"id":"powershell","refs":{"windows":"` + catalog["apps.powershell-profile"].Matches.Winget[0] + `"}}`
				}
				file := writeTempManifest(t, `{"version":1,"name":"shells","captureOs":"windows","apps":[`+apps+`],"restore":[`+string(entry)+`]}`)
				putHome(t, filepath.Dir(file), map[string]string{"configs/alacritty/alacritty.toml": "[terminal.shell]\nprogram = \"pwsh\"\n"})
				var result *ApplyResult
				if command == "apply" {
					raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					result = raw.(*ApplyResult)
				} else {
					raw, e := RunRebuild(RebuildFlags{From: file, Confirm: true})
					if e != nil {
						t.Fatal(e)
					}
					result = raw.(*RebuildResult).Apply.(*ApplyResult)
				}
				var statuses []string
				for _, action := range result.Actions {
					statuses = append(statuses, action.ID+" "+action.Status)
				}
				named := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == WarningNamesOtherSystem })
				if named != (installed == "none") {
					t.Errorf("%s, PowerShell %s, there before %v: named %v, %v", command, installed, before, named, statuses)
				}
				if want := map[bool]string{false: "installed", true: "present"}[before]; installed != "none" && statuses[0] != "powershell "+want {
					t.Errorf("%s, PowerShell %s: %v, want %s", command, installed, statuses, want)
				}
			}
		}
	}
}

// PowerShell counts as there when the run installs it or finds it.
func TestAnAppThatTheRunInstallsBringsItsPrograms(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	apps := []manifest.App{{ID: "shell", Refs: map[string]string{"windows": catalog["apps.powershell-profile"].Matches.Winget[0]}}}
	for _, test := range []struct {
		action     ApplyAction
		want       bool
		afterSetup bool
	}{
		{ApplyAction{Status: "skipped", Reason: "backend_unavailable"}, true, true},
		{ApplyAction{Status: "skipped", Reason: "backend_unavailable"}, false, false},
		{ApplyAction{Status: "to_install"}, true, false},
		{ApplyAction{Status: "installed"}, true, false},
		{ApplyAction{Status: "present"}, true, false},
		{ApplyAction{Status: "failed", AddedOnFailure: true}, true, false},
		{ApplyAction{Status: "failed"}, false, false},
		{ApplyAction{Status: "skipped"}, false, false},
		{ApplyAction{Status: "to_install", Reason: "manual_required"}, false, false},
		{ApplyAction{}, false, false},
	} {
		test.action.ID = "shell"
		there := programsThere("linux", false, test.afterSetup, []ApplyAction{test.action}, apps, catalog)
		if there("pwsh") != test.want || there("powershell") {
			t.Errorf("%+v: pwsh %v, powershell %v", test.action, there("pwsh"), there("powershell"))
		}
	}
}

// A program that came after the start of this process is there too.
func TestAProgramOfThePathOfTodayIsThere(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "example-shell.exe"), []byte("test program"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	original := commandpath.ReadValue
	t.Cleanup(func() { commandpath.ReadValue = original })
	commandpath.ReadValue = func(_, name string) (registryvalue.Value, bool, bool, error) {
		return registryvalue.Value{Type: "REG_SZ", Data: folder}, name == "Path", true, nil
	}
	if !programsThere("windows", true, false, nil, nil, nil)("example-shell.exe") {
		t.Error("the program is missing")
	}
	if programsThere("linux", false, false, nil, nil, nil)("example-shell.exe") {
		t.Error("a program of this computer counts for another one")
	}
}

// Before the setup of Nix, PowerShell counts as coming when the same run sets up Nix and installs it.
func TestAProgramThatComesAfterTheSetupIsNotMissing(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	app := func(id, module string) string {
		return `{"id":"` + id + `","refs":{"windows":"` + catalog["apps."+module].Matches.Winget[0] + `"}}`
	}
	entry, _ := json.Marshal(manifest.RestoreEntry{Type: "copy", Source: "./configs/zellij/config.kdl", Target: `%APPDATA%\Zellij\config\config.kdl`, Backup: true, Optional: true, FromModule: "apps.zellij"})
	for apps, warns := range map[string]bool{
		app("zellij", "zellij"): true,
		app("zellij", "zellij") + "," + app("powershell", "powershell-profile"): false,
	} {
		linuxWith(t, catalog)
		t.Setenv("PATH", t.TempDir())
		setup, ensure := newBootstrapperFn, bootstrapBackendsFn
		t.Cleanup(func() { newBootstrapperFn, bootstrapBackendsFn = setup, ensure })
		bootstrapBackendsFn = realEnsureBackends
		newBootstrapperFn = func() *bootstrap.Bootstrapper { return bootstrapperWithoutNix(t, false) }
		file := writeTempManifest(t, `{"version":1,"name":"shells","captureOs":"windows","apps":[`+apps+`],"restore":[`+string(entry)+`]}`)
		putHome(t, filepath.Dir(file), map[string]string{"configs/zellij/config.kdl": "default_shell \"pwsh\"\n"})
		check := func(command string, warnings []CommandWarning) {
			if slices.ContainsFunc(warnings, func(w CommandWarning) bool { return w.Code == WarningNamesOtherSystem }) != warns {
				t.Errorf("%s of %s: want a warning %t, got %+v", command, apps, warns, warnings)
			}
		}
		check("plan", runTargetPlan(t, PlanFlags{Manifest: file}).Warnings)
		raw, e := RunApply(ApplyFlags{Manifest: file, DryRun: true, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		applied := raw.(*ApplyResult)
		check("preview", applied.Warnings)
		if got := resolutionOf(applied, "apps.zellij"); got != "planned" {
			t.Errorf("the file of Zellij: %s, want planned", got)
		}
	}
}

// What the module leaves out is not written, so nobody has to correct it.
func TestAFileThatDoesNotComeIsNotSearched(t *testing.T) {
	dir := t.TempDir()
	putHome(t, dir, map[string]string{"configs/paint/brushes/cache/a": `C:\Tools\a`, "configs/paint/brushes/b": `C:\Tools\b`})
	owners := newRestoreEntryOwners(nil, filepath.Join(dir, "manifest.jsonc"), "")
	entry := manifest.RestoreEntry{Type: "copy", Source: "./configs/paint/brushes", Target: "~/brushes", Place: "~/brushes", From: "windows", FromModule: "apps.paint", Files: map[string]bool{"": true, "b": true}}
	lane := configRestoreLegacyLane{moduleID: "apps.paint", selected: true, restoreEntries: []manifest.RestoreEntry{entry}}
	if got := owners.foreignPlaces([]configRestoreLegacyLane{lane}, nowhere); len(got) != 1 || got[0].Path != "configs/paint/brushes/b" {
		t.Errorf("%+v", got)
	}
}
