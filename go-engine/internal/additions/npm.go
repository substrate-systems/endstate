// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// npmSettings is the part of the settings of npm that says where a package comes from and where it goes.
// The same files hold logins, so a reader takes these lines only and nobody writes them anywhere.
type npmSettings struct {
	prefix     string
	registries map[string][]string // by scope, such as @example, and "" for a name without one of its own
	scopes     []string            // the setting scope: npm asks the registry of such a scope for every name
	node       bool                // a Node with its npm was found
	unsure     bool                // something could not be read or has another form, and can name a registry
}

// npmPaths are the places that one source of settings names.
type npmPaths struct{ prefix, userconfig, globalconfig string }

// public says that no settings of npm name another registry for name, and that all of them were read. Which one
// wins in npm does not count, also not that of a scope over that for all names: a package can be there since before
// the setting that wins today. The registry of another scope never had this name.
func (s npmSettings) public(name string) bool {
	if s.unsure {
		return false
	}
	named := slices.Clone(s.registries[""])
	for _, scope := range s.scopes {
		named = append(named, s.registries[scope]...)
	}
	if scope, _, scoped := strings.Cut(strings.ToLower(name), "/"); scoped {
		named = append(named, s.registries[scope]...)
	}
	return !slices.ContainsFunc(named, func(address string) bool { return !isNPMRegistry(address) })
}

func isNPMRegistry(address string) bool {
	address = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(address), "/"))
	return address == "https://"+shopNPM || address == "http://"+shopNPM
}

// npmSettings reads the variables and the files of npm: its own, that of the person and the global one. A project
// has one too, which npm passes over for a global package.
func (h Host) npmSettings() npmSettings {
	s := npmSettings{registries: map[string][]string{}}
	var variables, builtin, user, global npmPaths
	list, ok := h.variables("npm_config_")
	s.unsure = !ok
	for _, one := range list {
		h.takeNPM(&s, &variables, strings.ReplaceAll(strings.ToLower(one.name), "_", "-"), one.value)
	}
	node := h.findNode()
	if s.node = node != nil; s.node {
		builtin = h.readNPMSettings(&s, filepath.Join(filepath.Dir(filepath.Dir(node.script)), "npmrc"))
	}
	var others []string // global files that do not count for the first npm
	own := h.unique(variables.userconfig, builtin.userconfig, h.home(".npmrc"))
	s.unsure = s.unsure || len(own) == 0
	for i, place := range own {
		named := h.readNPMSettings(&s, place)
		if i == 0 {
			user = named
			continue
		}
		others = append(others, named.globalconfig, below(named.prefix, "etc", "npmrc"))
	}
	usual := ""
	if value := h.Getenv("PREFIX"); value != "" { // npm takes its usual prefix from here
		usual = h.npmPath(&s, value)
	}
	for _, place := range h.unique(variables.globalconfig, user.globalconfig, builtin.globalconfig,
		below(variables.prefix, "etc", "npmrc"), below(user.prefix, "etc", "npmrc"), below(builtin.prefix, "etc", "npmrc"),
		below(usual, "etc", "npmrc"), below(h.usualPrefix(node), "etc", "npmrc")) {
		if named := h.readNPMSettings(&s, place); global.prefix == "" {
			global = named
		}
	}
	s.prefix = cmp.Or(variables.prefix, user.prefix, global.prefix, builtin.prefix)
	// Each other npm here can have put a package into the same prefix. What its settings say counts for the
	// registries, and not for where the first npm puts a package.
	for _, folder := range h.npmFolders(s) {
		h.addNPM(&s, folder)
	}
	for _, prefix := range h.nodePrefixes() {
		others = append(others, filepath.Join(prefix, "etc", "npmrc"))
	}
	for _, place := range h.unique(others...) {
		h.readNPMSettings(&s, place)
	}
	return s
}

// addNPM adds the settings that belong to the npm in folder: its built-in file, the files that this one names, and
// the global files that those of the person name.
func (h Host) addNPM(s *npmSettings, folder string) {
	builtin := h.readNPMSettings(s, filepath.Join(folder, "npmrc"))
	var user npmPaths
	if builtin.userconfig != "" {
		user = h.readNPMSettings(s, builtin.userconfig)
	}
	for _, place := range h.unique(builtin.globalconfig, below(builtin.prefix, "etc", "npmrc"), user.globalconfig, below(user.prefix, "etc", "npmrc")) {
		h.readNPMSettings(s, place)
	}
}

// npmFolders are the folders of every npm that this reader can find: behind each command npm, and in each prefix
// that can have packages.
func (h Host) npmFolders(s npmSettings) []string {
	var all []string
	folders := h.programFolders()
	if h.windows() {
		for _, folder := range append(folders, below(h.env("ProgramFiles"), "nodejs")) {
			all = append(all, below(folder, "node_modules", "npm"))
		}
	} else {
		for _, folder := range folders {
			if script := npmScript(folder); script != "" {
				all = append(all, filepath.Dir(filepath.Dir(script)))
			}
		}
	}
	prefixes := h.npmPrefixes(s)
	for _, one := range h.knownPlaces() {
		if one.Kind == NPM {
			prefixes = append(prefixes, onThisComputer(one.Path))
		}
	}
	for _, prefix := range prefixes {
		if prefix != "" {
			all = append(all, filepath.Join(h.listFolder(NPM, prefix), "npm"))
		}
	}
	return slices.DeleteFunc(h.unique(all...), func(folder string) bool { return !isFolder(folder) })
}

// nodePrefixes are the usual prefixes of every Node in the program folders.
func (h Host) nodePrefixes() []string {
	if h.windows() {
		return h.unique(h.usualPrefix(nil))
	}
	var all []string
	for _, folder := range h.programFolders() {
		if node := filepath.Join(folder, "node"); isFile(node) {
			all = append(all, h.usualPrefix(&nodeProgram{node: node}))
		}
	}
	return h.unique(all...)
}

// npmSettingsAt adds the settings that belong to one prefix: another Node can have put its packages there.
func (h Host) npmSettingsAt(s npmSettings, prefix string) npmSettings {
	npm := filepath.Join(h.listFolder(NPM, prefix), "npm")
	if !s.node && !isFile(filepath.Join(npm, "package.json")) {
		s.unsure = true // nobody knows which npm made this folder, and so not where its global settings are
		return s
	}
	s.registries = maps.Clone(s.registries)
	h.readNPMSettings(&s, filepath.Join(prefix, "etc", "npmrc"))
	h.addNPM(&s, npm)
	return s
}

func (h Host) readNPMSettings(s *npmSettings, place string) (named npmPaths) {
	data, err := readSettings(place)
	if err != nil {
		s.unsure = s.unsure || !isGone(err)
		return npmPaths{}
	}
	for _, line := range settingLines(data) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") || strings.HasPrefix(key, ";") {
			continue
		}
		key = strings.TrimSuffix(strings.Trim(strings.TrimSpace(key), `"'`), "[]")
		h.takeNPM(s, &named, strings.ToLower(key), strings.Trim(strings.TrimSpace(value), `"'`))
	}
	return named
}

// noRegistry are settings of npm that have the word in their name and lead nowhere.
// nosemgrep: ep-word-set-hint-go -- npm defines these names of its settings
var noRegistry = []string{"metrics-registry", "replace-registry-host", "omit-lockfile-registry-resolved"}

func (h Host) takeNPM(s *npmSettings, named *npmPaths, key, value string) {
	scope, scoped := strings.CutSuffix(key, ":registry")
	switch {
	case strings.HasPrefix(key, "//"): // a login for one address, which sends no package there
	case strings.Contains(key, "${"):
		s.unsure = true
	case value == "":
	case key == "prefix":
		named.prefix = h.npmPath(s, value)
	case key == "userconfig":
		named.userconfig = h.npmPath(s, value)
	case key == "globalconfig":
		named.globalconfig = h.npmPath(s, value)
	case key == "scope":
		s.scopes = append(slices.Clip(s.scopes), "@"+strings.TrimPrefix(strings.ToLower(value), "@"))
	case key == "registry":
		s.registries[""] = append(slices.Clip(s.registries[""]), value)
	case scoped && strings.HasPrefix(scope, "@"):
		s.registries[scope] = append(slices.Clip(s.registries[scope]), value)
	case strings.Contains(key, "registry") && !slices.Contains(noRegistry, key):
		s.unsure = true
	}
}

var npmVariable = regexp.MustCompile(`\$\{([^}]+)\}`)

// npmPath gives the place that a setting names, with what npm fills in: ${NAME}, and ~ at the start. A place that
// this reader does not know can have settings too.
func (h Host) npmPath(s *npmSettings, value string) string {
	value = npmVariable.ReplaceAllStringFunc(value, func(text string) string {
		filled := h.Getenv(text[2 : len(text)-1])
		s.unsure = s.unsure || filled == ""
		return filled
	})
	if rest, ok := strings.CutPrefix(value, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
		value = h.home(rest)
	}
	value = onThisComputer(value)
	s.unsure = s.unsure || value == ""
	return value
}

// nodeProgram is Node with the script of its own npm.
type nodeProgram struct{ node, script string }

// findNode finds Node and the script behind the command npm. A copy that hides npm behind a program of its
// own, as some version managers do, is none.
func (h Host) findNode() *nodeProgram {
	folders := h.programFolders()
	if h.windows() {
		for _, folder := range h.unique(append(folders, below(h.env("ProgramFiles"), "nodejs"))...) {
			found := nodeProgram{filepath.Join(folder, "node.exe"), filepath.Join(folder, "node_modules", "npm", "bin", "npm-cli.js")}
			if isFile(found.node) && isFile(found.script) {
				return &found
			}
		}
		return nil
	}
	for _, folder := range folders {
		script := npmScript(folder)
		if script == "" {
			continue
		}
		for _, beside := range append([]string{folder}, folders...) {
			if node := filepath.Join(beside, "node"); isFile(node) {
				return &nodeProgram{node, script}
			}
		}
	}
	return nil
}

// npmScript is the script behind the command npm in folder, or "" when there is none or the command is another program.
func npmScript(folder string) string {
	script, err := filepath.EvalSymlinks(filepath.Join(folder, "npm"))
	if err != nil || filepath.Base(script) != "npm-cli.js" || !isFile(script) {
		return ""
	}
	return script
}

// programFolders are the folders that can have a command: those of the search path, and those of the package
// managers. A package that the same run installed is not in the search path of this process yet.
func (h Host) programFolders() []string {
	folders := h.pathFolders()
	if !h.windows() {
		folders = append(folders, h.nixFolders()...)
		folders = append(folders, h.fixed("/opt/homebrew/bin"), h.fixed("/usr/local/bin"), h.fixed("/usr/bin"))
	}
	return h.unique(append(folders, h.home(".local", "bin"))...)
}

func (h Host) nixFolders() []string {
	state := h.env("XDG_STATE_HOME")
	if state == "" {
		state = h.home(".local", "state")
	}
	// The first one is where Endstate installs.
	return h.unique(below(state, "endstate", "nix-profile", "bin"), h.home(".nix-profile", "bin"), h.home(".local", "state", "nix", "profile", "bin"),
		h.fixed("/nix/var/nix/profiles/default/bin"))
}

// usualPrefix is the prefix of npm when no settings name one.
func (h Host) usualPrefix(node *nodeProgram) string {
	if h.windows() {
		return below(h.env("APPDATA"), "npm")
	}
	if node == nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(node.node)
	if err != nil {
		return ""
	}
	return filepath.Dir(filepath.Dir(real))
}

// npmPrefixes are the prefixes that can have packages. A prefix can be named nowhere but in the search path.
func (h Host) npmPrefixes(s npmSettings) (places []string) {
	all := []string{s.prefix, h.usualPrefix(h.findNode()), h.home(".local"), h.home(".npm-global")}
	for _, folder := range h.pathFolders() {
		switch {
		case h.windows():
			all = append(all, folder)
		case filepath.Base(folder) == "bin":
			all = append(all, filepath.Dir(folder))
		}
	}
	if !h.windows() {
		all = append(all, h.fixed("/opt/homebrew"), h.fixed("/usr/local"))
	}
	for _, place := range h.unique(all...) {
		if !inNixStore(h.listFolder(NPM, place)) {
			places = append(places, place)
		}
	}
	return places
}

// prefixFor is the prefix for an installation, and says whether it is another one than npm has, because this
// account cannot write to that one.
func (h Host) prefixFor(node *nodeProgram) (prefix string, moved bool) {
	prefix = h.npmSettings().prefix
	if prefix == "" {
		prefix = h.usualPrefix(node)
	}
	if prefix != "" && canWrite(h.listFolder(NPM, prefix)) && (h.windows() || canWrite(filepath.Join(prefix, "bin"))) {
		return prefix, false
	}
	return h.home(".local"), true
}

// commands is the folder of a prefix that has the commands.
func (h Host) commands(prefix string) string {
	if h.windows() {
		return prefix
	}
	return filepath.Join(prefix, "bin")
}

// inPath says that the search path has folder.
func (h Host) inPath(folder string) bool {
	for _, one := range h.pathFolders() {
		if h.samePlace(one, filepath.Clean(folder)) {
			return true
		}
	}
	return false
}

// canWrite says that this account can make something in folder, or in the nearest folder above it that is
// there. Only an attempt tells it on every system.
func canWrite(folder string) bool {
	for !isFolder(folder) {
		above := filepath.Dir(folder)
		if above == folder {
			return false
		}
		folder = above
	}
	try, err := os.MkdirTemp(folder, ".endstate-")
	if err != nil {
		return false
	}
	_ = os.Remove(try)
	return true
}
