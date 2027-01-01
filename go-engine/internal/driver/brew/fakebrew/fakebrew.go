// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package fakebrew is a Homebrew for tests. It has packages, and it answers as Homebrew 7.0.21 did on a Mac, also
// about a cask that it cannot read. No test then needs an answer that Homebrew never gives.
//
// Not compared with a real run: what it says about a formula that it cannot read, what `brew outdated` and
// `brew info --installed --cask` say beside a cask that it cannot read or of a tap that is not trusted, and what
// `brew info NAME` says. That one, and what a former name means without a link, follow Homebrew's source.
package fakebrew

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Package is an installed package. Name has its tap, except for one of Homebrew's own tap.
type Package struct {
	Name, Version string
	Older         string // a version of a formula that stays beside it
	Cask          bool
	Title         string           // the name that a cask gives its app
	App           string           // the file of the app that a cask brings
	OldApp        string           // the file of the installed app, when the new version has another one
	Installer     string           // the identifier of the installer package of a cask
	Strange       []map[string]any // more parts in the receipt of a cask
	Newer         string           // the version that Homebrew can bring
	Dependency    bool             // a formula that nobody asked for
	Unreadable    bool             // its file is damaged or gone, in the tap too
	Untrusted     bool             // a cask of a tap that is not trusted: it has its whole name, and no version of any cask comes
	Former        string           // the token that a cask had before, with a link in the folder of the casks
}

// Homebrew is a Homebrew with packages. A test can change it between two commands.
type Homebrew struct {
	Has []Package
	// Gives has the package that Homebrew installs for a name. Without an entry it installs the one of that name.
	Gives map[string]string
	// Brings has the files of the apps that a cask would put on the Mac, by its name.
	Brings map[string][]string
	// Down has the commands that fail and print nothing, such as "list --cask".
	Down []string
	// Says is what a command that fails says.
	Says string
	// Off means that there is no Homebrew.
	Off bool
	// Renames has the whole name of today for a former whole name. Homebrew knows it also without a link.
	Renames map[string]string
	// Unknown has the names that Homebrew does not know. It knows every other one.
	Unknown []string
	// Distrusts has the taps that the person did not trust. An install that names a package with its tap trusts it.
	Distrusts []string
	// Untapped has the taps that are not on this Mac. An install that names a package with its tap adds it.
	Untapped []string
	// Programs are the names of the programs that run on this Mac, as ps has them.
	Programs []string
	// Open are the paths of the apps that are open, as macOS has them beside the Finder.
	Open []string
	// Blind means that macOS does not say which apps are open.
	Blind bool
	// NoPassword means that sudo asks this person for none.
	NoPassword bool
	// Fetched runs after a download, as what the person does meanwhile.
	Fetched func()
	// Idle means that an install or an upgrade ends well and brings nothing.
	Idle bool
	// Caskroom is the folder of the casks, see MakeCaskroom. Without it Homebrew does not say where it is.
	Caskroom string

	several sync.Mutex
	calls   []string
	trusted []string
}

// Calls gives the commands since the last time that it was called, in their order.
func (h *Homebrew) Calls() []string {
	h.several.Lock()
	defer h.several.Unlock()
	calls := h.calls
	h.calls = nil
	return calls
}

// MakeCaskroom makes the folder of the casks in the empty folder dir.
func (h *Homebrew) MakeCaskroom(dir string) error {
	h.Caskroom = dir
	for _, one := range h.Has {
		if !one.Cask {
			continue
		}
		if err := os.MkdirAll(filepath.Join(dir, one.token(), ".metadata"), 0o755); err != nil {
			return err
		}
		installed := one
		if one.OldApp != "" {
			installed.App = one.OldApp
		}
		parts := append(installed.artifacts(), one.Strange...)
		if len(parts) == 0 {
			parts = []map[string]any{{"font": []string{"Example.ttf"}}}
		}
		note, err := json.Marshal(map[string]any{"uninstall_artifacts": parts})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, one.token(), ".metadata", "INSTALL_RECEIPT.json"), note, 0o600); err != nil {
			return err
		}
		if one.Former != "" {
			if err := os.Symlink(one.token(), filepath.Join(dir, one.Former)); err != nil {
				return err
			}
		}
	}
	return nil
}

const (
	says  = "ENDSTATE_FAKE_BREW_SAYS"
	wrong = "ENDSTATE_FAKE_BREW_WRONG"
	ends  = "ENDSTATE_FAKE_BREW_ENDS"
)

// The program of a test that uses this package is Homebrew too, when it starts with an answer.
func init() {
	code, ok := os.LookupEnv(ends)
	if !ok {
		return
	}
	io.WriteString(os.Stdout, os.Getenv(says))
	io.WriteString(os.Stderr, os.Getenv(wrong))
	exit, _ := strconv.Atoi(code)
	os.Exit(exit)
}

// Command takes the place of exec.Command in a driver.
func (h *Homebrew) Command(name string, args ...string) *exec.Cmd {
	h.several.Lock()
	defer h.several.Unlock()
	line := strings.Join(args, " ")
	h.calls = append(h.calls, line)
	if h.Off {
		return exec.Command("endstate-no-such-brew")
	}
	out, wrongs, code := "", cmp.Or(h.Says, "Error: this command is down")+"\n", 1
	if name == "/bin/ps" && h.Programs != nil {
		out, wrongs, code = strings.Join(h.Programs, "\n")+"\n", "", 0
	} else if name == "/usr/bin/osascript" && !h.Blind {
		out, wrongs, code = strings.Join(append([]string{"/System/Library/CoreServices/Finder.app"}, h.Open...), "\n")+"\n", "", 0
	} else if name == "/usr/bin/sudo" && h.NoPassword {
		out, wrongs, code = "", "", 0
	} else if name != "brew" {
		wrongs = "no such program in a test\n"
	} else if !slices.Contains(h.Down, line) {
		out, wrongs, code = h.answer(args)
	}
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), says+"="+out, wrong+"="+wrongs, ends+"="+strconv.Itoa(code))
	return cmd
}

func (p Package) token() string { return lastPart(p.Name) }

func lastPart(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

// today is the whole name that Homebrew has for name. A name without a tap can be a former one of any tap.
func (h *Homebrew) today(name string) string {
	bare := !strings.Contains(name, "/")
	name = strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(name), "homebrew/cask/"), "homebrew/core/")
	known := map[string]string{}
	for _, one := range h.Has {
		if one.Former != "" {
			known[strings.ToLower(strings.TrimSuffix(one.Name, one.token())+one.Former)] = one.Name
		}
	}
	maps.Copy(known, h.Renames)
	if now := known[name]; now != "" {
		return h.today(now)
	}
	for _, was := range slices.Sorted(maps.Keys(known)) {
		if bare && lastPart(was) == name && known[was] != name {
			return h.today(known[was])
		}
	}
	return name
}

// refuses says that name is from a tap that the person did not trust.
func (h *Homebrew) refuses(name string) bool {
	return !slices.Contains(h.trusted, name) && slices.ContainsFunc(h.Distrusts, func(tap string) bool { return strings.HasPrefix(name, tap+"/") })
}

func (h *Homebrew) answer(args []string) (out, wrongs string, code int) {
	flag := func(name string) bool { return slices.Contains(args, name) }
	var names []string
	for _, arg := range args[1:] {
		if !strings.HasPrefix(arg, "-") {
			names = append(names, arg)
		}
	}
	bad := func(format string, more ...any) (string, string, int) {
		return "", "Error: " + fmt.Sprintf(format, more...) + "\n", 1
	}
	const damaged = "unexpected character: 'broken' at line 1 column 1"
	const distrust = "Refusing to load cask %s from untrusted tap.\nRun `brew trust` to trust it."

	switch args[0] {
	case "install":
		h.trusted = append(h.trusted, names[0])
		h.Untapped = slices.DeleteFunc(h.Untapped, func(tap string) bool { return strings.HasPrefix(names[0], tap+"/") })
		if h.refuses(h.today(names[0])) {
			return bad(distrust, h.today(names[0]))
		}
		if at := h.find(names[0], flag("--cask")); at >= 0 {
			if lastPart(h.today(names[0])) != strings.ToLower(lastPart(names[0])) {
				return "", "Warning: Not upgrading " + h.Has[at].token() + ", the downloaded artifact has not changed\n", 0
			}
			return "", "Warning: " + h.Has[at].token() + " " + h.Has[at].Version + " is already installed\n", 0
		}
		if h.Idle {
			return "", "Warning: nothing to do\n", 0
		}
		full := h.today(names[0])
		if given := h.Gives[full]; given != "" {
			full = given
		}
		h.Has = append(h.Has, Package{Name: full, Version: "3.4", Cask: flag("--cask")})
		return "installed\n", "", 0
	case "fetch":
		if h.Fetched != nil {
			h.Fetched()
		}
		return "Downloaded\n", "", 0
	case "upgrade":
		at := h.find(names[0], flag("--cask"))
		switch {
		case at < 0:
			return bad("%s not installed", names[0])
		case h.Has[at].Newer == "":
			return "", "Warning: Not upgrading " + h.Has[at].token() + ", the latest version is already installed\n", 0
		case !h.Idle:
			h.Has = slices.Clone(h.Has)
			h.Has[at].Version, h.Has[at].Newer = h.Has[at].Newer, ""
		}
		return "upgraded\n", "", 0
	case "uninstall":
		at := h.find(names[0], flag("--cask"))
		switch {
		case at < 0 && flag("--cask"):
			return bad("Cask '%s' is not installed.", names[0])
		case at < 0:
			return bad("No such keg: %s", names[0])
		case h.Has[at].Unreadable:
			return bad(damaged)
		}
		h.Has = slices.Delete(slices.Clone(h.Has), at, at+1)
		return "Uninstalling\n", "", 0
	case "leaves", "list":
	case "--caskroom":
		if h.Caskroom == "" {
			return bad("no folder")
		}
		return h.Caskroom + "\n", "", 0
	case "info", "outdated":
		if len(names) > 0 {
			var casks, formulae []map[string]any
			var said []string
			for _, name := range names {
				now := h.today(name)
				at := h.find(name, flag("--cask"))
				switch {
				case slices.Contains(h.Unknown, name) && flag("--cask"):
					return bad("Cask '%s' is unavailable: No Cask with this name exists.", name)
				case slices.Contains(h.Unknown, name):
					return bad("No available formula with the name %q.", name)
				case slices.ContainsFunc(h.Untapped, func(tap string) bool { return strings.HasPrefix(name, tap+"/") }):
					if says := "\nThis command requires the tap %s."; flag("--cask") {
						return bad("Cask '%s' is unavailable"+says, name, path.Dir(name))
					} else {
						return bad("No available formula with the name %q."+says, name, path.Dir(name))
					}
				case h.refuses(now):
					return bad(distrust, now)
				case at >= 0 && h.Has[at].Unreadable:
					return bad(damaged)
				case at >= 0 && !strings.Contains(name, "/") && h.Has[at].token() == now:
					now = h.Has[at].Name // it prefers the tap of the installed one
				}
				if slices.Contains(said, now) {
					continue // a second name of one package gets no answer of its own
				}
				said = append(said, now)
				old := []string{}
				for was, is := range h.Renames {
					if is == now {
						old = append(old, lastPart(was))
					}
				}
				about := map[string]any{"token": lastPart(now), "full_token": now, "tap": tapOf(now), "old_tokens": old, "installed": nil}
				if !flag("--cask") {
					about = map[string]any{"name": lastPart(now), "full_name": now, "oldnames": old, "installed": []any{}}
				}
				if at >= 0 && flag("--cask") {
					about["installed"] = h.Has[at].Version
					about["name"] = []string{cmp.Or(h.Has[at].Title, h.Has[at].token())}
				} else if at >= 0 {
					about["installed"] = []any{map[string]string{"version": h.Has[at].Version}}
				}
				if flag("--cask") {
					parts := []map[string]any{{"uninstall": []any{map[string]string{"quit": "org.example.app"}}}}
					for _, app := range h.Brings[now] {
						parts = append(parts, map[string]any{"app": []string{app}, "target": "/Applications/" + app})
					}
					about["artifacts"] = parts
					casks = append(casks, about)
				} else {
					formulae = append(formulae, about)
				}
			}
			text, _ := json.Marshal(map[string]any{"formulae": formulae, "casks": casks})
			return string(text), "", 0
		}
		return h.json(args[0] == "outdated", flag("--cask"), flag("--greedy-auto-updates")), "", 0
	default:
		return bad("Unknown command: %s", args[0])
	}

	var lines []string
	for _, one := range h.Has {
		if len(names) > 0 && !slices.ContainsFunc(names, func(name string) bool {
			return strings.EqualFold(name, one.token()) || strings.EqualFold(h.today(name), one.Name)
		}) ||
			flag("--installed-on-request") && (one.Cask || one.Dependency) ||
			flag("--cask") && !one.Cask || flag("--formula") && one.Cask {
			continue
		}
		line := one.token()
		switch {
		case flag("--versions"):
			if one.Cask && (one.Unreadable || one.Untrusted) {
				return bad(damaged) // and nothing about any other cask
			}
			line += " " + strings.TrimSpace(one.Older+" "+one.Version)
		case flag("--full-name"):
			if one.Unreadable {
				continue
			}
			line = one.Name
		case flag("--cask") && one.Former != "":
			lines = append(lines, one.Former+"\n")
		}
		lines = append(lines, line+"\n")
	}
	if len(lines) < len(names) {
		return bad("no such package: %s", strings.Join(names, " "))
	}
	slices.Sort(lines)
	return strings.Join(lines, ""), "", 0
}

func (p Package) artifacts() []map[string]any {
	all := []map[string]any{}
	if p.App != "" {
		all = append(all, map[string]any{"app": []string{p.App}, "target": "/Applications/" + p.App})
	}
	if p.Installer != "" {
		all = append(all, map[string]any{"uninstall": []map[string]any{{"pkgutil": p.Installer}}}, map[string]any{"pkg": []string{"installer.pkg"}})
	}
	return all
}

func (h *Homebrew) find(name string, cask bool) int {
	return slices.IndexFunc(h.Has, func(one Package) bool {
		return one.Cask == cask && (strings.EqualFold(one.token(), lastPart(name)) || strings.EqualFold(one.token(), lastPart(h.today(name))))
	})
}

// json is the answer about the installed packages, or about those with a newer version. byThemselves adds the casks
// that update themselves; this Homebrew has none.
// tapOf is the source of a cask, by its whole name.
func tapOf(name string) string {
	if at := strings.LastIndex(name, "/"); at >= 0 {
		return name[:at]
	}
	return "homebrew/cask"
}

func (h *Homebrew) json(outdated, casksOnly, byThemselves bool) string {
	formulae, casks := []map[string]any{}, []map[string]any{}
	for _, one := range h.Has {
		if one.Unreadable || casksOnly && !one.Cask || outdated && one.Newer == "" {
			continue
		}
		about := map[string]any{"token": one.token(), "full_token": one.Name, "tap": tapOf(one.Name), "name": []string{one.Title}, "artifacts": one.artifacts()}
		if outdated {
			about = map[string]any{"name": one.token(), "installed_versions": strings.Fields(one.Older + " " + one.Version), "current_version": one.Newer}
		}
		if one.Cask {
			casks = append(casks, about)
			continue
		}
		about["name"] = one.Name
		formulae = append(formulae, about)
	}
	text, _ := json.Marshal(map[string]any{"formulae": formulae, "casks": casks})
	return string(text)
}
