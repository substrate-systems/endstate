// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package caskmatch finds the Homebrew cask that brought an app of a Mac. Homebrew itself gives the list of the
// casks that it installed.
package caskmatch

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// maxList is several times the size of the list of all casks that Homebrew has.
const maxList = 64 << 20

var errList = errors.New("not a list of casks")

// List is what Homebrew says about the apps of its casks. All paths in it and the names of apps are in small letters,
// because the disk of a Mac does not tell them apart.
type List struct{ casks []*cask }

type cask struct {
	token     string
	title     string   // the name that a person reads
	names     []string // token, and the ones that the cask had before
	folder    string   // where the person has the apps of Homebrew, when its list says so. The notes never do.
	files     []string // the file names of its apps
	folders   []string // of a suite: everything in them belongs to it
	deletes   []string // the paths of apps that it removes with itself, with * as in a file name
	quits     []string // identifiers that it ends before it removes itself
	receipts  []string // identifiers of its installer packages, as the cask has them
	brought   []string // the paths of the apps that these packages brought
	installer bool     // it has an installer package
	script    bool     // another program installs it, and nobody knows what
	root      bool     // a step of it always runs as an administrator
	first     bool     // one of these steps comes before Homebrew takes a part of it away
	before    bool     // a program or a step that needs nobody comes first too, and can take something away
	firsts    []Place  // the places of such steps, when this account may not change them
	agents    []string // files of its services in the folder of the person. They go before all of these steps.
	removes   []string // the files that it takes away as an administrator when they are there, with * as in a file name
	replaces  []Place  // what Homebrew takes away as an administrator when this account may not
	services  bool     // it ends services, and some of them can belong to an administrator
	strange   bool     // it has a part or a step that Endstate does not know
	loose     bool     // such a part lies where a person starts things, and is no app: a folder or a file of Java
	installed *cask    // the same, only from Homebrew's own notes about what is installed. Without a note it is nil.
}

type item struct {
	Token     string
	Name      texts
	OldTokens []string `json:"old_tokens"`
	Artifacts []artifact
}

// artifact is one part of a cask, or one list of its steps. The key says which kind it is. Beside it is target, where
// Homebrew puts the part.
type artifact map[string]json.RawMessage

// The kinds of parts and steps whose work Endstate knows: Homebrew puts a part in its place, takes one away, changes a
// file of the cask, ends a service or a program, or starts a program of the cask. What such a program does is the matter
// of the cask, as for anybody who uses Homebrew. An update with another kind does not start.
var (
	parts = []string{
		"app", "suite", "artifact", "binary", "font", "zap", "manpage", "service", "dictionary", "colorpicker", "prefpane", "qlplugin", "screen_saver",
		"input_method", "internet_plugin", "audio_unit_plugin", "vst_plugin", "vst3_plugin", "mdimporter", "app_image", "stage_only",
		"bash_completion", "zsh_completion", "fish_completion", "pwsh_completion", "generate_completions_from_executable", "command_wrapper", "generated_script",
		"installer", "pkg", "keyboard_layout", "uninstall", "target",
	}
	lists     = []string{"preflight_steps", "postflight_steps", "uninstall_preflight_steps", "uninstall_postflight_steps"}
	removals  = []string{"quit", "signal", "login_item", "trash", "rmdir", "launchctl", "on_upgrade", "pkgutil", "kext", "delete", "script", "early_script"}
	stepTypes = []string{
		"mkdir", "mkdir_p", "touch", "write", "move", "move_children", "move_contents", "copy", "symlink", "remove", "inreplace", "change_dylib_id", "link_dir",
		"link_children", "run", "set_permissions", "set_ownership", "terminate_process", "delete_keychain_certificate",
	}
)

// target is where the part of a goes. A receipt, and an older Homebrew, say it only beside the name.
func (a artifact) target() string {
	var target string
	if json.Unmarshal(a["target"], &target); target != "" {
		return target
	}
	return a.named()
}

// Apps reads from the parts of a cask where its apps go: a place in the folder for apps, or a whole path elsewhere.
// A cask with an installer of its own says nothing here.
func Apps(parts json.RawMessage) (places []string) {
	var all []artifact
	if json.Unmarshal(parts, &all) != nil {
		return nil
	}
	for _, a := range all {
		if _, app := a["app"]; app {
			places = append(places, strings.TrimPrefix(strings.TrimPrefix(a.target(), "$APPDIR/"), "/Applications/"))
		}
	}
	return places
}

// named is the target as the cask has it: for an app, a place in the folder that the person has for apps.
func (a artifact) named() string {
	var file string
	for kind, value := range a {
		var words []json.RawMessage
		if kind == "uninstall" || kind == "zap" || slices.Contains(lists, kind) || json.Unmarshal(value, &words) != nil {
			continue
		}
		for _, word := range words {
			var renamed struct{ Target string }
			if json.Unmarshal(word, &renamed) == nil && renamed.Target != "" {
				return renamed.Target
			}
			if file == "" {
				_ = json.Unmarshal(word, &file)
			}
		}
	}
	return file
}

// step is one step of a list that a cask describes without a program of its own.
type step struct {
	Type, User, Group string
	Sudo              any // true, or "if_needed"
	Paths             []struct{ Base, Path string }
	Link              string `json:"symlink_target_contains"`
}

// Place is a file, a folder or a link of a cask.
type Place struct {
	Path    string
	Pattern bool   // Path has * and {one,another} as a shell has them
	Link    string // not empty: only a link counts, and only to a path with this text
	Assumed bool   // it counts only when it is there: Homebrew does not say that it puts something at Path
}

// asRoot says that a step runs script with sudo.
func asRoot(script json.RawMessage) bool {
	return strings.Contains(strings.Join(strings.Fields(string(script)), ""), `"sudo":true`)
}

// texts is one text or a list of them. Anything else is nothing.
type texts []string

func (t *texts) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*t = texts{one}
	} else if json.Unmarshal(data, (*[]string)(t)) != nil {
		*t = nil
	}
	return nil
}

// ReadInstalled reads the answer of "brew info --json=v2 --installed --cask".
func ReadInstalled(answer io.Reader) (*List, error) {
	var all struct{ Casks []item }
	var form *json.UnmarshalTypeError
	if err := json.NewDecoder(io.LimitReader(answer, maxList)).Decode(&all); err != nil && !errors.As(err, &form) {
		return nil, err
	}
	if all.Casks == nil {
		return nil, errList
	}
	list := &List{}
	for _, one := range all.Casks {
		if one.Token != "" {
			list.casks = append(list.casks, read(one))
		}
	}
	return list, nil
}

func read(one item) *cask {
	found := &cask{token: one.Token, names: append(one.OldTokens, one.Token)}
	if len(one.Name) > 0 {
		found.title = one.Name[0]
	}
	folder := ""
	for _, artifact := range one.Artifacts {
		found.add(artifact)
		if named := artifact.named(); folder == "" && artifact["app"] != nil && !path.IsAbs(named) {
			for _, place := range []string{named, path.Base(named)} { // without a target, an app keeps its file name alone
				if before, ok := strings.CutSuffix(artifact.target(), "/"+place); ok && path.IsAbs(before) {
					folder = before
					break
				}
			}
		}
	}
	found.folder = folder
	return found
}

// inFolder is a place of the cask, with the folder that the person has for the apps of Homebrew.
func (c *cask) inFolder(place string) string {
	return strings.Replace(place, "$APPDIR/", cmp.Or(c.folder, "/Applications")+"/", 1)
}

// add takes one more part or list of steps into what is known about c.
func (c *cask) add(a artifact) {
	_, app := a["app"]
	_, suite := a["suite"]
	_, plain := a["artifact"] // anything, and for some casks their app
	target := c.inFolder(a.target())
	if rest, usual := strings.CutPrefix(target, "/Applications/"); usual && c.folder != "" {
		target = c.folder + "/" + rest // a note has the usual folder for an app that the person has in another one
	}
	if path.IsAbs(target) {
		c.replaces = append(c.replaces, Place{Path: target})
	} else if app || suite {
		c.replaces = append(c.replaces, Place{Path: c.inFolder("$APPDIR/" + target), Assumed: c.folder == ""})
	}
	if place := strings.ToLower(target); suite {
		if !path.IsAbs(place) && !filepath.IsAbs(place) {
			place = "/applications/" + place
		}
		if place = path.Clean(place); path.Base(place) != "applications" && path.Dir(place) != "/" {
			c.folders = append(c.folders, place)
		}
	} else if file := path.Base(place); (app || plain) && path.Ext(file) == ".app" {
		c.files = append(c.files, file)
	} else if plain && !strings.Contains(place, "/library/") {
		c.loose = c.loose || strings.HasPrefix(place, "/applications/") || strings.Contains(place, "$home/") || strings.HasPrefix(place, "/users/")
	}
	for kind, value := range a {
		switch {
		case kind == "pkg":
			c.installer = true
		case kind == "installer":
			c.script, c.root = true, c.root || asRoot(value)
			// Homebrew leaves such an installer to the person, and updates nothing.
			c.strange = c.strange || strings.Contains(strings.Join(strings.Fields(string(value)), ""), `{"manual":`)
		case kind == "keyboard_layout":
			c.root = true
		case kind == "uninstall":
			c.addRemovals(value)
		case slices.Contains(lists, kind):
			c.addSteps(value, kind == "uninstall_preflight_steps")
		case !slices.Contains(parts, kind):
			c.strange = true
		}
	}
}

// addRemovals takes what Homebrew does before it removes the cask.
func (c *cask) addRemovals(value json.RawMessage) {
	var all []map[string]json.RawMessage
	if json.Unmarshal(value, &all) != nil {
		c.strange = true
	}
	for _, one := range all {
		for kind, value := range one {
			var what texts
			_ = json.Unmarshal(value, &what)
			switch kind {
			case "script", "early_script":
				c.root, c.first, c.before = c.root || asRoot(value), c.first || asRoot(value), c.before || !asRoot(value)
			case "kext":
				c.root, c.first = true, true
			case "launchctl":
				c.services = true
				for _, service := range what {
					c.agents = append(c.agents, "~/Library/LaunchAgents/"+service+".plist")
					if strings.Contains(service, "/") { // the file itself
						c.agents = append(c.agents, service)
					}
				}
			case "pkgutil":
				for _, id := range what {
					if !slices.Contains(c.receipts, id) { // the installed definition mostly has the same ones
						c.receipts = append(c.receipts, id)
					}
				}
			case "quit":
				for _, id := range what {
					c.quits = append(c.quits, strings.ToLower(id))
				}
			case "trash", "delete":
				for _, place := range what {
					if kind == "delete" {
						c.removes = append(c.removes, c.inFolder(place))
					}
					if place = strings.ToLower(c.inFolder(place)); path.Ext(place) == ".app" {
						c.deletes = append(c.deletes, place)
					}
				}
			default:
				c.strange = c.strange || !slices.Contains(removals, kind)
			}
		}
	}
}

// addSteps takes the steps before or after the cask comes or goes. first says that they come before anything else.
func (c *cask) addSteps(value json.RawMessage, first bool) {
	var all []struct{ Steps []step }
	if json.Unmarshal(value, &all) != nil {
		c.strange = true
	}
	for _, list := range all {
		for _, step := range list.Steps {
			owns := step.Type == "set_ownership"
			c.strange = c.strange || !slices.Contains(stepTypes, step.Type) || !slices.Contains([]any{nil, false, true, "if_needed"}, step.Sudo)
			if step.Sudo == true || step.Type == "delete_keychain_certificate" || owns && step.User+step.Group != "" {
				c.root, c.first = true, c.first || first
			}
			c.before = c.before || first && step.Sudo != true && !slices.Contains([]string{"set_ownership", "set_permissions", "terminate_process"}, step.Type)
			if !owns && step.Sudo != "if_needed" {
				continue
			}
			for _, place := range step.Paths {
				if place.Base == "" { // the other ones lie in the app or belong to Homebrew
					at := Place{Path: place.Path, Pattern: true, Link: step.Link}
					c.replaces = append(c.replaces, at)
					if first {
						c.firsts = append(c.firsts, at)
					}
				}
			}
		}
	}
}

// AddInstalled takes the notes of Homebrew about what is installed: the receipt of each cask and the definition that it
// kept. The list of ReadInstalled has the newest definitions, and an app can have another name there. notes gives them
// for a token that the cask has or had.
func (l *List) AddInstalled(notes func(token string) [][]byte) {
	for _, one := range l.casks {
		for _, name := range one.names {
			for _, note := range notes(name) {
				var said struct {
					Artifacts          []artifact
					UninstallArtifacts []artifact `json:"uninstall_artifacts"`
				}
				if json.Unmarshal(note, &said) != nil {
					continue
				}
				for _, artifact := range append(said.Artifacts, said.UninstallArtifacts...) {
					if one.installed == nil {
						one.installed = &cask{folder: one.folder}
					}
					known := len(one.replaces)
					one.add(artifact)
					one.installed.add(artifact)
					for i := range one.replaces[known:] { // what was there and is gone needs nobody's password
						one.replaces[known+i].Assumed = true
					}
				}
			}
		}
	}
}

// silent says that c does not name what it installs, as one with an installer.
func (c *cask) silent() bool { return len(c.files) == 0 && len(c.folders) == 0 }

// AskReceipts asks macOS for the apps of each cask that has an installer and does not name them. apps gives the paths
// of the apps that the installer packages with ids brought, and nothing when it does not know.
func (l *List) AskReceipts(apps func(ids []string) []string) {
	for _, one := range l.casks {
		if one.silent() && len(one.receipts) > 0 {
			for _, app := range apps(one.receipts) {
				one.brought = append(one.brought, strings.ToLower(app))
			}
		}
	}
}

// Has says that the list knows the cask with this token, also when it has another one now.
func (l *List) Has(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool { return slices.Contains(one.names, token) })
}

// Name is the name that Homebrew itself has for the cask with this token, or "".
func (l *List) Name(token string) string {
	for _, one := range l.casks {
		if strings.EqualFold(one.token, token) {
			return one.title
		}
	}
	return ""
}

// NeedsRoot says that an update or the removal of the cask with this token certainly needs an administrator: it has
// an installer package or another step that always runs as one, or there is a file to delete, which Homebrew does as
// one, or this account may not replace a part of it. there says whether a file exists that fits a pattern, and locked
// whether this account may not take away what is at a place.
func (l *List) NeedsRoot(token string, there func(pattern string) bool, locked func(Place) bool) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		return slices.Contains(one.names, token) &&
			(one.installer || one.root || len(one.receipts) > 0 || slices.ContainsFunc(one.removes, there) || slices.ContainsFunc(one.replaces, locked))
	})
}

// AsksLate says that Homebrew can have taken something of the cask with this token away before it asks for an
// administrator. A person who then says no would lose it: Homebrew puts nothing back there. Only what is installed
// counts, because Homebrew removes that one first. NeedsRoot has to say that it asks at all.
func (l *List) AsksLate(token string, there func(pattern string) bool, locked func(Place) bool) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		old := one.installed
		return slices.Contains(one.names, token) && (old == nil || old.before || slices.ContainsFunc(old.agents, there) ||
			!old.first && len(old.receipts) == 0 && !slices.ContainsFunc(old.removes, there) && !slices.ContainsFunc(old.firsts, locked))
	})
}

// MayNeedRoot says that an update or the removal of the cask with this token can need an administrator, for a service.
// Homebrew goes on without one.
func (l *List) MayNeedRoot(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool { return slices.Contains(one.names, token) && one.services })
}

// KnowsSteps says that Endstate knows what Homebrew does in an update of the cask with this token. Homebrew removes
// what its own note names, and a cask can have a step that Homebrew does not show.
func (l *List) KnowsSteps(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		return slices.Contains(one.names, token) && one.installed != nil && !one.strange
	})
}

// NamesApps says that Token finds each app of the cask with this token, also when it has none. A cask with a loose part
// can have one that nobody names.
func (l *List) NamesApps(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		known := !one.silent() || len(one.brought)+len(one.deletes) > 0 ||
			!one.loose && !one.installer && !one.script && len(one.receipts)+len(one.quits) == 0
		return slices.Contains(one.names, token) && known
	})
}

// Token gives the cask that brought the app or folder at this path, or "". The app has the bundle identifier
// bundleID, which can be empty. only is not empty when the cask brings one such app and no second copy: every copy
// has the same one then.
//
// What a cask removes when a person wants no trace of an app is no proof, because it can be the settings of
// another app. An identifier is one when it is that of the app itself, and the cask says nothing better.
func (l *List) Token(at, bundleID string) (token, only string) {
	at, id := strings.ToLower(filepath.ToSlash(at)), strings.ToLower(bundleID)
	for _, one := range l.casks {
		if slices.ContainsFunc(one.folders, func(folder string) bool { return at == folder || strings.HasPrefix(at, folder+"/") }) {
			return one.token, ""
		}
	}
	file := path.Base(at)
	for _, one := range l.casks {
		if slices.Contains(one.files, file) {
			return one.token, file
		}
	}
	inHome := at
	if home, err := os.UserHomeDir(); err == nil {
		if below, ok := strings.CutPrefix(at, strings.ToLower(filepath.ToSlash(home))+"/"); ok {
			inHome = "~/" + below
		}
	}
	for _, one := range l.casks {
		if one.silent() && (slices.Contains(one.brought, at) || fits(one.deletes, at) || fits(one.deletes, inHome)) {
			return one.token, ""
		}
	}
	for _, one := range l.casks {
		if one.silent() && len(one.brought) == 0 && len(one.deletes) == 0 && id != "" && slices.Contains(one.quits, id) {
			return one.token, id
		}
	}
	return "", ""
}

// fits says that one of patterns stands for text.
func fits(patterns []string, text string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		match, _ := path.Match(pattern, text)
		return match
	})
}
