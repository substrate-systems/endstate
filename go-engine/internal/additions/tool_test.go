// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestValidName(t *testing.T) {
	good := map[string][]string{
		VSCode: {"example.linter", "Example-Co.vscode-tool"},
		NPM:    {"typescript", "@example/tool", "JSONStream"},
		Pipx:   {"black", "my_tool.x"},
		UV:     {"ruff"},
		Cargo:  {"ripgrep", "cargo_edit"},
		Go:     {"golang.org/x/tools/gopls", "example.com/~user/tool/v2"},
		DotNet: {"dotnet-ef"},
	}
	for kindName, names := range good {
		for _, name := range names {
			if !ValidName(kindName, name) {
				t.Errorf("%s: %q was refused", kindName, name)
			}
		}
	}
	bad := []string{"", " ", "tool & calc", "tool|calc", "-g", "--registry=https://example.com", "../up", "a/../b", "/etc/passwd", `C:\tool`,
		"https://example.com/x", "git+ssh://x", "name@latest", "name@file:x", "name==1", "tool\nname", "tool\x00", `"quoted"`, "$(calc)", "%PATH%",
		"file.tgz", "x.whl", "x.TAR.GZ", "ünicode", strings.Repeat("a", 400)}
	for _, kindName := range Kinds() {
		for _, name := range bad {
			if name == "file.tgz" || name == "x.whl" || name == "x.TAR.GZ" {
				if !AsksShop(kindName) {
					continue
				}
			}
			if ValidName(kindName, name) {
				t.Errorf("%s: %q was taken", kindName, name)
			}
		}
	}
	if ValidName("other", "name") {
		t.Error("a name of an unknown kind was taken")
	}
}

func TestShops(t *testing.T) {
	var asked []string
	var lock sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		asked = append(asked, r.URL.EscapedPath())
		lock.Unlock()
		if strings.Contains(strings.Join(r.Header.Values("User-Agent"), ""), "/") || r.Header.Get("Cookie")+r.Header.Get("Authorization") != "" {
			t.Errorf("the question holds more than the name: %v", r.Header)
		}
		switch r.URL.EscapedPath() {
		case "/typescript/5.0.0", "/@example%2Ftool/1.0.0", "/pypi/black/1.0.0/json":
			_, _ = w.Write([]byte("{}"))
		case "/away/1.0.0":
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		case "/broken/1.0.0":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	shops := PublicShops()
	shops.NPM, shops.PyPI = server.URL, server.URL
	list := []manifest.Addition{
		{Kind: NPM, Name: "typescript", Version: "5.0.0", Source: FromUnknown},
		{Kind: NPM, Name: "@example/tool", Version: "1.0.0", Source: FromUnknown},
		{Kind: NPM, Name: "private-tool", Version: "1.0.0", Source: FromUnknown},
		{Kind: NPM, Name: "away", Version: "1.0.0", Source: FromUnknown},
		{Kind: NPM, Name: "broken", Version: "1.0.0", Source: FromUnknown},
		{Kind: Pipx, Name: "black", Version: "1.0.0", Source: FromUnknown},
		// The engine asks nothing for these.
		{Kind: NPM, Name: "elsewhere", Version: "1.0.0", Source: FromOther},
		{Kind: NPM, Name: "unversioned", Source: FromUnknown},
		{Kind: NPM, Name: "tool & calc", Version: "1.0.0", Source: FromUnknown},
		{Kind: VSCode, Name: "example.linter", Version: "1.0.0", Source: FromUnknown},
	}
	want := []Answer{InShop, InShop, NotInShop, NoAnswer, NoAnswer, InShop, NoAnswer, NoAnswer, NoAnswer, NoAnswer}
	if got := shops.Confirm(context.Background(), list); !slices.Equal(got, want) {
		t.Errorf("answers = %v, want %v", got, want)
	}
	if len(asked) != 6 {
		t.Errorf("asked %v", asked)
	}
	server.Close()
	if got := shops.Confirm(context.Background(), list[:1]); got[0] != NoAnswer {
		t.Errorf("without a connection = %v", got)
	}
}

// recorder takes the place of every program.
type recorder struct {
	commands []Command
	output   string
	exit     int
	err      error
}

func (r *recorder) run(_ context.Context, c Command) (string, int, error) {
	r.commands = append(r.commands, c)
	return r.output, r.exit, r.err
}

// The same run can install a tool, and then only the profile of Endstate has it.
func TestToolThatEndstateInstalled(t *testing.T) {
	moved := t.TempDir()
	for _, state := range []string{"", moved} {
		h := testHost(t, "linux", map[string]string{"XDG_STATE_HOME": state})
		profile := []string{h.Home, ".local", "state"}
		if state != "" {
			profile = []string{state}
		}
		program := put(t, "", append(profile, "endstate", "nix-profile", "bin", "uv")...)
		if tool, err := h.FindTool(UV, ""); err != nil || tool.program != program {
			t.Errorf("state %q: %v, %v; want %s", state, tool, err, program)
		}
	}
}

func TestToolsOfPython(t *testing.T) {
	env := map[string]string{"UV_INDEX_URL": "https://" + secret + "@pypi.example.com", "PIP_INDEX_URL": "https://pypi.example.com", "API_TOKEN": secret, "LANG": "C.UTF-8", "UV_TOOL_DIR": ""}
	for _, test := range []struct {
		kind            string
		install, remove []string
		has             string
	}{
		{Pipx, []string{"install", "--index-url", PyPIIndex, "black"}, []string{"uninstall", "black"}, "PIP_CONFIG_FILE="},
		{UV, []string{"tool", "install", "--no-config", "--default-index", PyPIIndex, "black"}, []string{"tool", "uninstall", "--no-config", "black"}, "UV_NO_CONFIG=1"},
	} {
		h := testHost(t, "linux", env)
		if _, err := h.FindTool(test.kind, ""); !errors.Is(err, ErrNoTool) {
			t.Fatalf("%s: %v", test.kind, err)
		}
		runs := &recorder{}
		h.Run = runs.run
		program := put(t, "", h.Home, ".local", "bin", test.kind)
		tool, err := h.FindTool(test.kind, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(tool.Install(context.Background(), "black"), tool.Remove(context.Background(), "black")); err != nil {
			t.Fatal(err)
		}
		if tool.Install(context.Background(), "black & calc") == nil || len(runs.commands) != 2 {
			t.Fatalf("%s: a bad name reached the program: %v", test.kind, runs.commands)
		}
		for i, want := range [][]string{test.install, test.remove} {
			c := runs.commands[i]
			if c.Path != program || !slices.Equal(c.Args, want) {
				t.Errorf("%s: %s %v, want %v", test.kind, c.Path, c.Args, want)
			}
			all := strings.Join(c.Env, "\n")
			if strings.Contains(all, secret) || strings.Contains(all, "example.com") || !strings.Contains(all, test.has) || !strings.Contains(all, "LANG=C.UTF-8") || !strings.Contains(all, "HOME="+h.Home) {
				t.Errorf("%s: environment %q", test.kind, all)
			}
			if _, err := os.Stat(c.Dir); err == nil || c.Dir == "" {
				t.Errorf("%s: the folder %q is still there", test.kind, c.Dir)
			}
		}
		if tool.Commands() != filepath.Join(h.Home, ".local", "bin") {
			t.Errorf("%s: commands in %q", test.kind, tool.Commands())
		}
	}
}

func TestWhatAToolSays(t *testing.T) {
	h := testHost(t, "linux", nil)
	put(t, "", h.Home, ".local", "bin", "uv")
	for _, test := range []struct {
		runs recorder
		want error
	}{
		{recorder{}, nil},
		{recorder{exit: 1, output: "fatal: https://" + secret + "@example.com"}, ErrFailed},
		{recorder{exit: 1, output: "Extension 'example.gone' not found."}, ErrNotInShop},
		{recorder{exit: 1, output: "npm error code E404"}, ErrNotInShop},
		{recorder{exit: 1, output: "ERROR: No matching distribution found for gone"}, ErrNotInShop},
		{recorder{exit: 1, output: "Because gone was not found in the package registry"}, ErrNotInShop},
		{recorder{err: context.DeadlineExceeded}, ErrTooSlow},
		{recorder{err: errors.New("exec " + secret)}, ErrFailed},
	} {
		h.Run = test.runs.run
		tool, err := h.FindTool(UV, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := tool.Install(context.Background(), "gone"); got != test.want { // the very value: its text holds nothing of the output
			t.Errorf("%q: %v, want %v", test.runs.output, got, test.want)
		}
	}
}

func TestNPMOnWindows(t *testing.T) {
	env := map[string]string{"NPM_TOKEN": secret}
	h := testHost(t, "windows", env)
	env["APPDATA"], env["ProgramFiles"] = filepath.Join(h.Home, "roaming"), filepath.Join(h.Root, "programs")
	node := put(t, "", env["ProgramFiles"], "nodejs", "node.exe")
	script := put(t, "", env["ProgramFiles"], "nodejs", "node_modules", "npm", "bin", "npm-cli.js")
	runs := &recorder{}
	h.Run = runs.run
	tool, err := h.FindTool(NPM, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := tool.Install(context.Background(), "@example/tool"); err != nil {
		t.Fatal(err)
	}
	c := runs.commands[0]
	prefix := filepath.Join(env["APPDATA"], "npm")
	want := []string{script, "install", "--global", "--prefix", prefix,
		"--userconfig", filepath.Join(c.Dir, "user"), "--globalconfig", filepath.Join(c.Dir, "global"),
		"--no-audit", "--no-fund", "--no-update-notifier", "--registry=" + NPMRegistry, "--@example:registry=" + NPMRegistry, "@example/tool@latest"}
	if c.Path != node || !slices.Equal(c.Args, want) {
		t.Errorf("%s %v\nwant %v", c.Path, c.Args, want)
	}
	if strings.Contains(strings.Join(c.Env, "\n"), secret) {
		t.Error("the program got a token")
	}
	if tool.Moved || tool.Place != prefix || tool.Commands() != prefix {
		t.Errorf("place %s, moved %v, commands %s", tool.Place, tool.Moved, tool.Commands())
	}
}

func TestEditorOnWindows(t *testing.T) {
	for _, test := range []struct{ name, batch, script string }{
		{"a folder for each version", `"%~dp0..\Code.exe" "%~dp0..\0123abcdef\resources\app\out\cli.js" %*`, "0123abcdef/resources/app/out/cli.js"},
		{"the old form", `"%~dp0..\Code.exe" "%~dp0..\resources\app\out\cli.js" %*`, "resources/app/out/cli.js"},
		{"no batch file that names it", "echo", "resources/app/out/cli.js"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{}
			h := testHost(t, "windows", env)
			env["LOCALAPPDATA"] = filepath.Join(h.Home, "local")
			folder := filepath.Join(env["LOCALAPPDATA"], "Programs", "Microsoft VS Code")
			program := put(t, "", folder, "Code.exe")
			if _, err := h.FindTool(VSCode, ""); !errors.Is(err, ErrNoTool) {
				t.Fatalf("an editor without its script: %v", err)
			}
			put(t, test.batch, folder, "bin", "code.cmd")
			script := put(t, "", folder, filepath.FromSlash(test.script))
			runs := &recorder{}
			h.Run = runs.run
			tool, err := h.FindTool(VSCode, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(tool.Install(context.Background(), "example.linter"), tool.Remove(context.Background(), "example.linter")); err != nil {
				t.Fatal(err)
			}
			for i, option := range []string{"--install-extension", "--uninstall-extension"} {
				c := runs.commands[i]
				if c.Path != program || !slices.Equal(c.Args, []string{script, option, "example.linter"}) || !slices.Contains(c.Env, "ELECTRON_RUN_AS_NODE=1") {
					t.Errorf("%s %v", c.Path, c.Args)
				}
			}
		})
	}
}

func TestEditorOfFlatpak(t *testing.T) {
	env := map[string]string{}
	h := testHost(t, "linux", env)
	runs := &recorder{}
	h.Run = runs.run
	if _, err := h.FindTool(VSCodium, ""); !errors.Is(err, ErrNoTool) {
		t.Fatalf("without the package: %v", err)
	}
	flatpak := put(t, "", h.Root, "usr", "bin", "flatpak")
	put(t, "", h.Home, ".local", "share", "flatpak", "app", "com.vscodium.codium", "current", "active")
	if _, err := h.FindTool(VSCodium, ""); !errors.Is(err, ErrNoDesktop) || !h.NeedsDesktop(VSCodium) {
		t.Fatalf("without a desktop: %v", err)
	}
	env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/run/user/1000/bus"
	tool, err := h.FindTool(VSCodium, "")
	if err != nil {
		t.Fatal(err)
	}
	if h.NeedsDesktop(VSCodium) || h.NeedsDesktop(Cursor) {
		t.Error("the desktop is there, and Cursor is no Flatpak")
	}
	if err := tool.Install(context.Background(), "example.linter"); err != nil {
		t.Fatal(err)
	}
	if c := runs.commands[0]; c.Path != flatpak || !slices.Equal(c.Args, []string{"run", "com.vscodium.codium", "--install-extension", "example.linter"}) {
		t.Errorf("%s %v", c.Path, c.Args)
	}
	put(t, extensions(extension("example.linter", "1.0.0", "gallery")), tool.Place, "extensions.json")
	if !tool.Reads().Has(VSCodium, "example.linter") {
		t.Error("the list of the Flatpak was not read")
	}
}

func TestEditorOnMac(t *testing.T) {
	h := testHost(t, "darwin", nil)
	runs := &recorder{}
	h.Run = runs.run
	code := put(t, "", h.Root, "opt", "homebrew", "bin", "code")
	tool, err := h.FindTool(VSCode, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := tool.Install(context.Background(), "example.linter"); err != nil {
		t.Fatal(err)
	}
	if c := runs.commands[0]; c.Path != code || !slices.Equal(c.Args, []string{"--install-extension", "example.linter"}) {
		t.Errorf("%s %v", c.Path, c.Args)
	}
}

func TestKindsThatAreNamedOnly(t *testing.T) {
	h := testHost(t, "linux", nil)
	for _, name := range Kinds() {
		if Installs(name) {
			continue
		}
		if _, err := h.FindTool(name, ""); !errors.Is(err, ErrNoTool) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if line := h.Line(Cargo, "ripgrep"); line != "cargo install ripgrep" {
		t.Errorf("line = %q", line)
	}
	if line := h.Line(Cargo, "ripgrep & calc"); line != "" {
		t.Errorf("line for a bad name = %q", line)
	}
}

// An undo works in the folder of its run, whatever a variable names today.
func TestToolOfAnEarlierRun(t *testing.T) {
	for kindName, variable := range map[string]string{Pipx: "PIPX_HOME", UV: "UV_TOOL_DIR"} {
		h := testHost(t, "linux", map[string]string{variable: "/today"})
		put(t, "", h.Home, ".local", "bin", kindName)
		for place, want := range map[string]string{"": "/today", "/earlier": "/earlier"} {
			runs := &recorder{}
			h.Run = runs.run
			tool, err := h.FindTool(kindName, place)
			if err != nil {
				t.Fatal(err)
			}
			if err := tool.Remove(context.Background(), "black"); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, one := range runs.commands[0].Env {
				if strings.HasPrefix(one, variable+"=") {
					got = append(got, one)
				}
			}
			if !slices.Equal(got, []string{variable + "=" + want}) {
				t.Errorf("%s, place %q: %v", kindName, place, got)
			}
		}
	}
}

// Without a home folder there is no place for an addition. Each kind has to say so.
func TestNoToolWithoutAHomeFolder(t *testing.T) {
	for _, goos := range []string{"windows", "darwin", "linux"} {
		for _, kind := range []string{NPM, Pipx, UV, VSCode, VSCodium, Cursor} {
			host := testHost(t, goos, nil)
			host.Home = ""
			if tool, err := host.FindTool(kind, ""); err == nil {
				t.Errorf("%s on %s: a tool without a home folder: %+v", kind, goos, tool)
			}
		}
	}
}
