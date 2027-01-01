// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// maxSettingsBytes limits one settings file of npm.
const maxSettingsBytes = 1 << 20

// npmSettings is the part of the settings of npm that says where a package comes from and where it goes.
// The same files hold logins, so a reader takes these lines only and nobody writes them anywhere.
type npmSettings struct {
	prefix     string
	registry   string            // for a name without a scope of its own
	registries map[string]string // by scope, such as @example
}

// public says that npm took name from its public registry, as far as its settings tell.
func (s npmSettings) public(name string) bool {
	if scope, _, scoped := strings.Cut(name, "/"); scoped {
		if registry, ok := s.registries[scope]; ok {
			return isNPMRegistry(registry)
		}
	}
	return s.registry == "" || isNPMRegistry(s.registry)
}

func isNPMRegistry(address string) bool {
	address = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(address), "/"))
	return address == "https://"+shopNPM || address == "http://"+shopNPM
}

// npmSettings reads the settings in the order in which npm lets one win over the other.
func (h Host) npmSettings() npmSettings {
	s := npmSettings{registries: map[string]string{}}
	for _, name := range []string{"NPM_CONFIG_PREFIX", "npm_config_prefix"} {
		if s.prefix == "" {
			s.prefix = h.env(name)
		}
	}
	for _, name := range []string{"NPM_CONFIG_REGISTRY", "npm_config_registry"} {
		if s.registry == "" {
			s.registry = strings.TrimSpace(h.Getenv(name))
		}
	}
	own := h.env("NPM_CONFIG_USERCONFIG")
	if own == "" {
		own = h.env("npm_config_userconfig")
	}
	if own == "" {
		own = h.home(".npmrc")
	}
	h.takeNPM(&s, own)
	node := h.findNode()
	prefix := s.prefix
	if prefix == "" {
		prefix = h.usualPrefix(node)
	}
	h.takeNPM(&s, below(prefix, "etc", "npmrc"))
	if node != nil {
		h.takeNPM(&s, filepath.Join(filepath.Dir(filepath.Dir(node.script)), "npmrc")) // what came with npm itself
	}
	return s
}

func (h Host) takeNPM(s *npmSettings, place string) {
	if place == "" {
		return
	}
	data, err := readFile(place, maxSettingsBytes)
	if err != nil {
		return
	}
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") || strings.HasPrefix(key, ";") {
			continue
		}
		key, value = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), `"'`)
		switch scope, scoped := strings.CutSuffix(key, ":registry"); {
		case key == "prefix" && s.prefix == "":
			s.prefix = onThisComputer(h.expand(value))
		case key == "registry" && s.registry == "":
			s.registry = value
		case scoped && strings.HasPrefix(scope, "@"):
			if _, there := s.registries[scope]; !there {
				s.registries[scope] = value
			}
		}
	}
}

var npmVariable = regexp.MustCompile(`\$\{([^}]+)\}`)

// expand fills in what npm allows in a folder: ${NAME} and ~ at the start.
func (h Host) expand(value string) string {
	value = npmVariable.ReplaceAllStringFunc(value, func(text string) string { return h.Getenv(text[2 : len(text)-1]) })
	if rest, ok := strings.CutPrefix(value, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
		return h.home(rest)
	}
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
		command := filepath.Join(folder, "npm")
		script, err := filepath.EvalSymlinks(command)
		if err != nil || filepath.Base(script) != "npm-cli.js" || !isFile(script) {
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
