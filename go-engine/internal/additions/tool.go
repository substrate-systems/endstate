// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

// Command is one start of a program: a list of arguments, no shell, and the whole environment.
type Command struct {
	Path string
	Args []string
	Env  []string
	Dir  string // an empty folder
}

// Runner starts a command and gives what it wrote and its exit code.
type Runner func(ctx context.Context, command Command) (output string, exit int, err error)

// changeTime limits one installation or removal. A package with native parts is built in that time.
const changeTime = 15 * time.Minute

const maxToolOutput = 1 << 20

func runCommand(ctx context.Context, command Command) (string, int, error) {
	output := &query.Buffer{Max: maxToolOutput}
	cmd := query.Within(ctx, exec.Command)(command.Path, command.Args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = command.Env, command.Dir, output, output
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", 0, ctx.Err()
	}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return string(output.Bytes()), exit.ExitCode(), nil
	}
	return string(output.Bytes()), 0, err
}

var (
	// ErrNoTool says that the program of a kind is not on this computer, or not in a form that the engine starts.
	ErrNoTool = errors.New("the tool is not there")
	// ErrNoDesktop says that the editor is a Flatpak and that nobody is signed in to a desktop.
	ErrNoDesktop = errors.New("there is no desktop session")
	// ErrNotInShop says that the tool did not find the addition in its shop.
	ErrNotInShop = errors.New("the shop does not have it")
	// ErrTooSlow says that the tool did not end in time.
	ErrTooSlow = errors.New("the tool took too long")
	// ErrFailed says that the tool ended with an error. What it wrote can hold an address, so nobody gets it.
	ErrFailed = errors.New("the tool ended with an error")
)

// Tool is the program of one kind, ready to install and to remove.
type Tool struct {
	Kind string
	// Place is the prefix of npm, or the folder with the list of the editor. For pipx and uv it is the folder of an
	// earlier run, and otherwise empty.
	Place string
	// Moved says that Place is not the prefix that npm has, because this account cannot write there.
	Moved bool

	host    Host
	program string
	before  []string // arguments that come first
	env     []string
}

// FindTool finds the program of a kind. place is where an earlier run of npm, pipx or uv put its tools, or "" for an
// installation.
func (h Host) FindTool(kindName, place string) (*Tool, error) {
	tool := &Tool{Kind: kindName, host: h}
	switch kindName {
	case NPM:
		node := h.findNode()
		if node == nil {
			return nil, ErrNoTool
		}
		tool.program, tool.before = node.node, []string{node.script}
		if tool.Place = place; place == "" {
			tool.Place, tool.Moved = h.prefixFor(node)
		}
		if tool.Place == "" {
			return nil, ErrNoTool
		}
		return tool, nil
	case Pipx:
		// pip reads no settings of its own here, so no other index comes in. pipx can have uv do its work.
		tool.env = []string{"PIP_CONFIG_FILE=" + h.nullFile(), "UV_NO_CONFIG=1", "USE_EMOJI=0"}
		if tool.Place = place; place != "" {
			tool.env = append(tool.env, "PIPX_HOME="+place)
		}
		tool.program = h.program(h.programFolders(), "pipx")
	case UV:
		tool.env = []string{"UV_NO_CONFIG=1", "UV_NO_PROGRESS=1"}
		if tool.Place = place; place != "" {
			tool.env = append(tool.env, "UV_TOOL_DIR="+place)
		}
		tool.program = h.program(h.programFolders(), "uv")
	case VSCode, VSCodium, Cursor:
		return h.findEditor(tool)
	}
	if tool.program == "" {
		return nil, ErrNoTool
	}
	return tool, nil
}

func (h Host) nullFile() string {
	if h.windows() {
		return "nul"
	}
	return "/dev/null"
}

// program finds a program in folders. On Windows it takes an .exe only: a batch file reads its arguments a second time.
func (h Host) program(folders []string, name string) string {
	if h.windows() {
		name += ".exe"
		folders = append(slices.Clone(folders), below(h.env("LOCALAPPDATA"), "Microsoft", "WinGet", "Links"), below(h.env("ProgramFiles"), "WinGet", "Links"))
	}
	for _, folder := range folders {
		if place := below(folder, name); place != "" && isFile(place) {
			return place
		}
	}
	return ""
}

// windowsEditors are the folder, the program and the batch file of each editor on Windows.
var windowsEditors = map[string]struct{ folder, program, batch string }{
	VSCode:   {"Microsoft VS Code", "Code.exe", "code.cmd"},
	VSCodium: {"VSCodium", "VSCodium.exe", "codium.cmd"},
	Cursor:   {"cursor", "Cursor.exe", "cursor.cmd"},
}

// editorCommand is the command of each editor.
var editorCommand = map[string]string{VSCode: "code", VSCodium: "codium", Cursor: "cursor", Windsurf: "windsurf"}

func (h Host) findEditor(tool *Tool) (*Tool, error) {
	folders := h.editorFolders(tool.Kind)
	if len(folders) == 0 { // the person has no home folder
		return nil, ErrNoTool
	}
	tool.Place = folders[0]
	switch h.GOOS {
	case "windows":
		of := windowsEditors[tool.Kind]
		for _, folder := range h.unique(below(h.env("LOCALAPPDATA"), "Programs", of.folder), below(h.env("ProgramFiles"), of.folder)) {
			program, script := filepath.Join(folder, of.program), editorScript(folder, of.batch)
			if script != "" && isFile(program) {
				tool.program, tool.before, tool.env = program, []string{script}, []string{"ELECTRON_RUN_AS_NODE=1"}
				return tool, nil
			}
		}
	case "darwin":
		tool.program = h.program([]string{h.fixed("/opt/homebrew/bin"), h.fixed("/usr/local/bin")}, editorCommand[tool.Kind])
	case "linux":
		if tool.Kind == Cursor {
			tool.program = h.program(h.nixFolders(), "cursor")
			break
		}
		if !h.hasFlatpak(tool.Kind) {
			break
		}
		tool.program = h.program(h.programFolders(), "flatpak")
		tool.before, tool.Place = []string{"run", flatpaks[tool.Kind].ref}, h.flatpakFolder(tool.Kind)
		if tool.program != "" && !h.hasDesktop() {
			return nil, ErrNoDesktop
		}
	}
	if tool.program == "" {
		return nil, ErrNoTool
	}
	return tool, nil
}

// scriptInBatch is the script in the batch file of an editor. VS Code can keep it in a folder with a new
// name for each version.
var scriptInBatch = regexp.MustCompile(`%~dp0\.\.\\((?:[0-9A-Za-z]{1,64}\\)?resources\\app\\out\\cli\.js)"`)

func editorScript(folder, batch string) string {
	if text, err := readFile(filepath.Join(folder, "bin", batch), maxEntryBytes); err == nil {
		if found := scriptInBatch.FindSubmatch(text); found != nil {
			if script := filepath.Join(folder, filepath.FromSlash(strings.ReplaceAll(string(found[1]), `\`, "/"))); isFile(script) {
				return script
			}
		}
	}
	if script := filepath.Join(folder, "resources", "app", "out", "cli.js"); isFile(script) {
		return script
	}
	return ""
}

func (h Host) hasFlatpak(kindName string) bool {
	pack, ok := flatpaks[kindName]
	return ok && (isFolder(h.home(".local", "share", "flatpak", "app", pack.ref)) || isFolder(h.fixed("/var/lib/flatpak/app/"+pack.ref)))
}

// hasDesktop says that the session bus answers. Without it a Flatpak of an editor ends at once.
func (h Host) hasDesktop() bool {
	address, err := sessionbus.Address([]string{"DBUS_SESSION_BUS_ADDRESS=" + h.Getenv("DBUS_SESSION_BUS_ADDRESS"), "XDG_RUNTIME_DIR=" + h.Getenv("XDG_RUNTIME_DIR")})
	if err != nil || address == "" {
		return false
	}
	if h.Run != nil {
		return true // a test has no bus
	}
	bus, err := sessionbus.Dial(5*time.Second)(context.Background(), address)
	if err != nil {
		return false
	}
	_ = bus.Close()
	return true
}

// Install installs the newest version of an addition. The caller reads the list again: only that says what is there.
func (t *Tool) Install(ctx context.Context, name string) error { return t.change(ctx, name, true) }

// Remove removes an addition through the same tool.
func (t *Tool) Remove(ctx context.Context, name string) error { return t.change(ctx, name, false) }

func (t *Tool) change(ctx context.Context, name string, install bool) error {
	if !ValidName(t.Kind, name) {
		return ErrFailed
	}
	folder, err := os.MkdirTemp("", safepath.Mine("endstate-added-"))
	if err != nil {
		return ErrFailed
	}
	defer os.RemoveAll(folder)
	ctx, cancel := context.WithTimeout(ctx, changeTime)
	defer cancel()
	run := t.host.Run
	if run == nil {
		run = runCommand
	}
	output, exit, err := run(ctx, Command{Path: t.program, Args: append(slices.Clone(t.before), t.arguments(name, install, folder)...), Env: t.environment(), Dir: folder})
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return ErrTooSlow
	case err != nil:
		return ErrFailed
	case missingInShop.MatchString(output):
		return ErrNotInShop
	case exit != 0:
		return ErrFailed
	}
	return nil
}

// missingInShop is how the tools say that their shop does not have a name.
var missingInShop = regexp.MustCompile(`(?i)extension '[^']*' not found|npm (?:ERR!|error) code E404|no matching distribution found for|was not found in the package registry`)

// arguments is what comes behind the program. folder is empty, so the settings files that npm gets do not exist.
func (t *Tool) arguments(name string, install bool, folder string) []string {
	switch t.Kind {
	case NPM:
		args := []string{"install"}
		if !install {
			args = []string{"uninstall"}
		}
		args = append(args, "--global", "--prefix", t.Place,
			"--userconfig", filepath.Join(folder, "user"), "--globalconfig", filepath.Join(folder, "global"),
			"--no-audit", "--no-fund", "--no-update-notifier", "--registry="+NPMRegistry)
		if scope, _, scoped := strings.Cut(name, "/"); scoped {
			args = append(args, "--"+scope+":registry="+NPMRegistry)
		}
		if install {
			name += "@latest"
		}
		return append(args, name)
	case Pipx:
		if install {
			return []string{"install", "--index-url", PyPIIndex, name}
		}
		return []string{"uninstall", name}
	case UV:
		if install {
			return []string{"tool", "install", "--no-config", "--default-index", PyPIIndex, name}
		}
		return []string{"tool", "uninstall", "--no-config", name}
	}
	if install {
		return []string{"--install-extension", name}
	}
	return []string{"--uninstall-extension", name}
}

// What a program needs of the environment. The rest can hold a key of the person, or a setting that leads to
// another shop, so no program gets it.
var (
	neededByAll = []string{
		"USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR", "TMP", "TEMP", "SHELL",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NIX_SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT", "OS", "USERNAME", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
		"ProgramData", "ProgramFiles", "ProgramFiles(x86)", "CommonProgramFiles", "PROCESSOR_ARCHITECTURE", "NUMBER_OF_PROCESSORS",
	}
	neededBy = map[string][]string{
		Pipx:     {"PIPX_HOME", "PIPX_BIN_DIR", "PIPX_MAN_DIR", "PIPX_SHARED_LIBS", "PIPX_DEFAULT_PYTHON"},
		UV:       {"UV_TOOL_DIR", "UV_TOOL_BIN_DIR", "UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR"},
		VSCode:   {"VSCODE_EXTENSIONS", "DBUS_SESSION_BUS_ADDRESS", "DISPLAY", "WAYLAND_DISPLAY", "XDG_DATA_DIRS"},
		VSCodium: {"DBUS_SESSION_BUS_ADDRESS", "DISPLAY", "WAYLAND_DISPLAY", "XDG_DATA_DIRS"},
		Cursor:   {"DISPLAY", "WAYLAND_DISPLAY"},
	}
)

func (t *Tool) environment() []string {
	h := t.host
	path := h.unique(append([]string{filepath.Dir(t.program)}, h.programFolders()...)...)
	env := []string{"PATH=" + strings.Join(path, string(os.PathListSeparator))}
	if h.windows() {
		env = append(env, "USERPROFILE="+h.Home)
	} else {
		env = append(env, "HOME="+h.Home)
	}
	for _, name := range slices.Concat(neededByAll, neededBy[t.Kind]) {
		own := slices.ContainsFunc(t.env, func(one string) bool { return strings.HasPrefix(one, name+"=") })
		if value := h.Getenv(name); value != "" && !own {
			env = append(env, name+"="+value)
		}
	}
	return append(env, t.env...)
}

// Reads gives what the list has that this tool changes.
func (t *Tool) Reads() Reading { return t.host.ReadAt(t.Kind, t.Place) }

// Puts is the folder in which the tool puts what it installs, or "" when only the tool knows it.
func (t *Tool) Puts() string {
	switch {
	case t.Place == "" && t.Kind == Pipx:
		return t.host.env("PIPX_HOME")
	case t.Place == "" && t.Kind == UV:
		return t.host.env("UV_TOOL_DIR")
	}
	return t.Place
}

// PlaceOf finds the folder whose list has an addition, for a record that does not name it. It is "" when no list
// has it.
func (h Host) PlaceOf(kindName, name string) string {
	for _, one := range h.ReadKinds(kindName).Found {
		if Same(kindName, one.Name, name) {
			return one.Place
		}
	}
	return ""
}

// ReadAt reads the list in one place, and without a place those in every place of the kind: pipx and uv say
// themselves where they put a tool.
func (h Host) ReadAt(kindName, folder string) Reading {
	if folder == "" {
		return h.ReadKinds(kindName)
	}
	reading := Reading{Refused: map[string]int{}, seen: map[string]bool{}}
	h.take(&reading, kindName, folder, h.origins(kindName))
	return reading
}

// NeedsDesktop says that the editor comes as a Flatpak, and that nobody is signed in to a desktop now.
func (h Host) NeedsDesktop(kindName string) bool {
	_, flatpak := flatpaks[kindName]
	return h.GOOS == "linux" && flatpak && !h.hasDesktop()
}

// Commands is the folder in which the tool puts its commands, when the search path does not have it. A person then
// has to add it before a command answers.
func (t *Tool) Commands() string {
	h, folder := t.host, ""
	switch t.Kind {
	case NPM:
		folder = h.commands(t.Place)
	case Pipx:
		folder = cmp.Or(h.env("PIPX_BIN_DIR"), h.home(".local", "bin"))
	case UV:
		folder = cmp.Or(h.env("UV_TOOL_BIN_DIR"), h.home(".local", "bin"))
	}
	if folder == "" || h.inPath(folder) {
		return ""
	}
	return folder
}

// Line is what a person can paste in a terminal, or "". The caller makes sure that it brings what the save means.
func (h Host) Line(kindName, name string) string {
	if !ValidName(kindName, name) {
		return ""
	}
	switch kindName {
	case NPM:
		return "npm install -g " + name
	case Pipx:
		return "pipx install " + name
	case UV:
		return "uv tool install " + name
	case Cargo:
		return "cargo install " + name
	case Go:
		return "go install " + name + "@latest"
	case DotNet:
		return "dotnet tool install -g " + name
	}
	if h.GOOS == "linux" && h.hasFlatpak(kindName) {
		return "flatpak run " + flatpaks[kindName].ref + " --install-extension " + name
	}
	return editorCommand[kindName] + " --install-extension " + name
}
