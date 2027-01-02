// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A tool can have come from a private index whose name stands only in the settings of its installer. So a name counts
// as possibly public only when every place that can name an index was read and none names another one. What cannot be
// read, and what this reader does not understand, counts as another index.

// maxSettingsBytes limits one settings file of a tool.
const maxSettingsBytes = 1 << 20

// origins is what the settings on this computer say about where the tools came from.
type origins struct {
	npm npmSettings
	// pipx and uv say that the settings can name another index than PyPI.
	pipx, uv bool
	// golang says that the program with this path can have come from another proxy than the public one.
	golang func(path string) bool
}

// origins reads the settings for these kinds.
func (h Host) origins(names ...string) (o origins) {
	for _, name := range names {
		switch name {
		case NPM:
			o.npm = h.npmSettings()
		case Pipx:
			// pipx can have uv do its work, and its list has only the one that did it last.
			o.pipx = h.pipElsewhere() || h.uvElsewhere()
		case UV:
			o.uv = h.uvElsewhere()
		case Go:
			o.golang = h.goElsewhere()
		}
	}
	return o
}

// errNoText says that a settings file is no text.
var errNoText = errors.New("the settings are no text")

// readSettings reads a settings file of the person or of the system, and follows a link: a collection of settings
// keeps the file somewhere else. It looks at nothing on a network share. The error is fs.ErrNotExist only when
// nothing is there.
func readSettings(place string) ([]byte, error) {
	if share, err := safepath.LeadsToShare("", place); err == nil && share != "" {
		return nil, errNotAFile
	}
	real, err := filepath.EvalSymlinks(place)
	if err != nil {
		if nothingAt(place) {
			return nil, fs.ErrNotExist
		}
		return nil, errNotAFile
	}
	if safepath.NetworkShare(real) != "" {
		return nil, errNotAFile
	}
	data, err := readFile(real, maxSettingsBytes)
	switch {
	case isGone(err): // it went away in between
		return nil, errNotAFile
	case err == nil && !utf8.Valid(data):
		return nil, errNoText
	}
	return data, err
}

// nothingAt says that place is not there. A link to something that is gone, in place itself or in a folder above it,
// is something: its target can be on a disk that is not connected.
func nothingAt(place string) bool {
	if _, err := os.Lstat(place); !isGone(err) {
		return false
	}
	for above := filepath.Dir(place); ; above = filepath.Dir(above) {
		if _, err := os.Lstat(above); err == nil {
			_, err = os.Stat(above)
			return err == nil
		} else if !isGone(err) || above == filepath.Dir(above) {
			return false
		}
	}
}

func settingLines(data []byte) []string {
	return strings.FieldsFunc(strings.TrimPrefix(string(data), "\ufeff"), func(r rune) bool { return r == '\n' || r == '\r' })
}

// setting is one variable or one line of a file.
type setting struct{ name, value string }

// variables are those whose name begins with prefix, in any letter case, without that prefix and without the empty
// ones. ok is false when nobody can list them.
func (h Host) variables(prefix string) (list []setting, ok bool) {
	if h.Environ == nil {
		return nil, false
	}
	for _, one := range h.Environ() {
		name, value, _ := strings.Cut(one, "=")
		if len(name) > len(prefix) && strings.EqualFold(name[:len(prefix)], prefix) && strings.TrimSpace(value) != "" {
			list = append(list, setting{name[len(prefix):], value})
		}
	}
	return list, true
}

// lookup gathers the settings files of one tool.
type lookup struct {
	host   Host
	files  []string
	unsure bool // a file can be at a place that nobody knows or that is on another computer
}

// add adds a file. An unknown folder is "".
func (l *lookup) add(folder string, names ...string) {
	if folder == "" {
		l.unsure = true
		return
	}
	l.files = append(l.files, below(folder, names...))
}

// addFrom adds a file in the folders that a variable names, when it is set.
func (l *lookup) addFrom(variable string, names ...string) {
	for _, folder := range filepath.SplitList(l.host.Getenv(variable)) {
		if strings.TrimSpace(folder) != "" {
			l.add(onThisComputer(folder), names...)
		}
	}
}

// addNamed adds the file that a variable names itself. The null file of the system stands for none.
func (l *lookup) addNamed(variable string) {
	value := strings.TrimSpace(l.host.Getenv(variable))
	if value != "" && !strings.EqualFold(value, l.host.nullFile()) {
		l.add(onThisComputer(value))
	}
}

// elsewhere says that a file can name another index: names says so, or nobody can read it.
func (l *lookup) elsewhere(names func(data []byte) bool) bool {
	return l.unsure || slices.ContainsFunc(l.files, func(file string) bool {
		data, err := readSettings(file)
		return err != nil && !isGone(err) || err == nil && names(data)
	})
}

// isPyPI says that address is the public index itself, or the place where it takes packages.
func isPyPI(address string) bool {
	address = strings.TrimSuffix(strings.TrimSpace(address), "/")
	return address == PyPIIndex || address == "https://upload.pypi.org/legacy"
}

// allPyPI is isPyPI for a list with spaces between.
func allPyPI(value string) bool {
	return !slices.ContainsFunc(strings.Fields(value), func(one string) bool { return !isPyPI(one) })
}

// pipFile is the name that pip gives its settings.
func (h Host) pipFile() string {
	if h.windows() {
		return "pip.ini"
	}
	return "pip.conf"
}

// pipElsewhere reads the settings of pip for the computer and for the person, with the older place, and its
// variables. Which one wins does not count.
func (h Host) pipElsewhere() bool {
	l, file := lookup{host: h}, h.pipFile()
	switch {
	case h.windows():
		l.add(h.env("ProgramData"), "pip", file)
		l.add(h.env("APPDATA"), "pip", file)
		l.add(h.home("pip"), file)
	case h.GOOS == "darwin":
		for _, folder := range []string{"/Library/Application Support", "/opt/homebrew/share", "/usr/local/share"} { // the last two for a Python of Homebrew
			l.add(h.fixed(folder), "pip", file)
		}
		l.add(h.home("Library", "Application Support"), "pip", file)
		l.add(h.home(".config"), "pip", file)
		l.add(h.home(".pip"), file)
	default:
		l.add(h.fixed("/etc"), file)
		l.add(h.fixed("/etc/xdg"), "pip", file)
		l.addFrom("XDG_CONFIG_DIRS", "pip", file)
		l.addFrom("XDG_CONFIG_HOME", "pip", file)
		l.add(h.home(".config"), "pip", file)
		l.add(h.home(".pip"), file)
	}
	l.addNamed("PIP_CONFIG_FILE")
	list, ok := h.variables("PIP_")
	return !ok || slices.ContainsFunc(list, pipNamesIndex) || l.elsewhere(pipFileNamesIndex)
}

// pipElsewhereIn reads the settings that pip has in the environment of one tool.
func (h Host) pipElsewhereIn(environment string) bool {
	l := lookup{host: h}
	l.add(environment, h.pipFile())
	return l.elsewhere(pipFileNamesIndex)
}

func pipFileNamesIndex(data []byte) bool {
	list, ok := iniSettings(data)
	return !ok || slices.ContainsFunc(list, pipNamesIndex)
}

// iniSettings reads the form of pip.conf, from every section. A line that stands further in than its name belongs to
// the value. ok is false for a file that pip itself refuses.
func iniSettings(data []byte) (list []setting, ok bool) {
	section, open, depth := false, false, 0
	for _, line := range settingLines(data) {
		text := strings.TrimSpace(line)
		in := len(line) - len(strings.TrimLeft(line, " \t"))
		at := strings.IndexAny(text, "=:")
		switch {
		case text == "" || text[0] == '#' || text[0] == ';':
		case open && in > depth:
			list[len(list)-1].value += " " + text
		case text[0] == '[':
			section, open = true, false
		case !section || at <= 0:
			return nil, false
		default:
			list, open, depth = append(list, setting{strings.TrimSpace(text[:at]), strings.TrimSpace(text[at+1:])}), true, in
		}
	}
	return list, true
}

// pipNamesIndex says that a setting of pip sends it to another index than PyPI, or to a file that can.
func pipNamesIndex(one setting) bool {
	name := strings.TrimPrefix(strings.ReplaceAll(strings.ToLower(one.name), "_", "-"), "--")
	switch {
	case one.value == "": // pip passes over it
		return false
	case name == "no-index":
		return !slices.Contains([]string{"0", "false", "no", "off", "n", "f"}, strings.ToLower(strings.TrimSpace(one.value)))
	case slices.Contains([]string{"find-links", "constraint", "requirement", "editable"}, name):
		return true
	}
	return (name == "pypi-url" || strings.Contains(name, "index")) && !allPyPI(one.value)
}

// The options of pip that have an index as their value, and those that always lead elsewhere. pip takes the
// beginning of a long option for the whole one.
var (
	indexOptions = []string{"--index-url", "--extra-index-url", "--pypi-url", "--default-index"}
	otherOptions = []string{"--find-links", "--no-index", "--editable", "--requirement", "--constraint"}
)

// otherIndex says that the arguments for pip name another index than PyPI, or that one of them is not understood.
func otherIndex(args []string) bool {
	for i := 0; i < len(args); i++ {
		value := func(joined string) string {
			if joined == "" && i+1 < len(args) {
				i++
				return args[i]
			}
			return joined
		}
		arg := args[i]
		switch {
		case strings.HasPrefix(arg, "--"):
			name, joined, _ := strings.Cut(arg, "=")
			begins := func(option string) bool { return strings.HasPrefix(option, name) }
			switch {
			case slices.ContainsFunc(otherOptions, begins):
				return true
			case slices.ContainsFunc(indexOptions, begins):
				if !isPyPI(value(joined)) {
					return true
				}
			case name == "--proxy":
				value(joined)
			case strings.Contains(joined, "://"):
				return true
			}
		case strings.HasPrefix(arg, "-"):
			short := strings.TrimLeft(arg[1:], "qvUI") // these have no value
			if short != "" && (short[0] != 'i' || !isPyPI(value(short[1:]))) {
				return true
			}
		case strings.Contains(arg, "://"):
			return true
		}
	}
	return false
}

// uvElsewhere reads the settings of uv for the computer and for the person, and its variables. A tool gets none of a
// project. The part for "uv pip" counts too, though uv passes over it for a tool of its own.
func (h Host) uvElsewhere() bool {
	l := lookup{host: h}
	if h.windows() {
		l.add(h.env("ProgramData"), "uv", "uv.toml")
		l.add(h.env("APPDATA"), "uv", "uv.toml")
	} else {
		l.add(h.fixed("/etc"), "uv", "uv.toml")
		l.add(h.fixed("/etc/xdg"), "uv", "uv.toml")
		l.add(h.home(".config"), "uv", "uv.toml")
		l.addFrom("XDG_CONFIG_DIRS", "uv", "uv.toml")
		l.addFrom("XDG_CONFIG_HOME", "uv", "uv.toml")
	}
	l.addNamed("UV_CONFIG_FILE")
	list, ok := h.variables("UV_")
	return !ok || slices.ContainsFunc(list, uvVariableNamesIndex) || l.elsewhere(func(data []byte) bool {
		var all map[string]any
		return toml.Unmarshal(data, &all) != nil || uvNamesIndex(all)
	})
}

func uvVariableNamesIndex(one setting) bool {
	switch name := strings.ToUpper(one.name); name {
	case "INDEX_STRATEGY":
		return false
	case "PUBLISH_URL", "PUBLISH_CHECK_URL":
		return !allPyPI(one.value)
	case "FIND_LINKS", "TORCH_BACKEND", "CONSTRAINT", "OVERRIDE":
		return true
	default:
		return strings.Contains(name, "INDEX") && !allPyPI(one.value)
	}
}

// uvNoIndex are the settings of uv that can hold an address and never that of a package.
// nosemgrep: ep-word-set-hint-go -- uv defines these names of its settings
var uvNoIndex = []string{"index-strategy", "http-proxy", "https-proxy", "no-proxy", "audit",
	"python-install-mirror", "pypy-install-mirror", "graalpy-install-mirror", "pyodide-install-mirror", "python-downloads-json-url"}

// uvNamesIndex says that settings of uv, or the options in the receipt of a tool, name another index than PyPI.
func uvNamesIndex(all map[string]any) bool {
	for name, value := range all {
		name = strings.ReplaceAll(strings.ToLower(name), "_", "-")
		switch {
		case slices.Contains(uvNoIndex, name):
		case name == "pip":
			if inner, ok := value.(map[string]any); !ok || uvNamesIndex(inner) {
				return true
			}
		case strings.Contains(name, "index"), name == "publish-url", name == "check-url", name == "find-links", name == "torch-backend", name == "sources":
			if !onlyPyPI(value) {
				return true
			}
		case namesAddress(value):
			return true
		}
	}
	return false
}

// onlyPyPI says that the value of a setting about an index names none, or PyPI.
func onlyPyPI(value any) bool {
	switch value := value.(type) {
	case string:
		return value == "" || isPyPI(value)
	case bool:
		return !value
	case []any:
		return !slices.ContainsFunc(value, func(one any) bool { return !onlyPyPI(one) })
	case map[string]any:
		for name, inner := range value {
			switch name {
			case "url":
			case "publish-url":
				if !onlyPyPI(inner) {
					return false
				}
			case "format":
				if inner != "simple" {
					return false
				}
			default:
				if namesAddress(inner) {
					return false
				}
			}
		}
		address, _ := value["url"].(string)
		return isPyPI(address)
	}
	return false
}

// namesAddress says that there is an address in value.
func namesAddress(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, "://")
	case []any:
		return slices.ContainsFunc(value, namesAddress)
	case map[string]any:
		for _, inner := range value {
			if namesAddress(inner) {
				return true
			}
		}
	}
	return false
}

// moreThanAVersion says that a requirement of uv has more than a name and a version, such as an address.
func moreThanAVersion(requirement map[string]any) bool {
	for key := range requirement {
		if !slices.Contains([]string{"name", "specifier", "marker", "extras"}, key) {
			return true
		}
	}
	return false
}

// cargoElsewhere says that the settings of Cargo can put another source in the place of crates.io. They are in
// CARGO_HOME, and Cargo reads those in the home too. A file of an older Cargo has no ending.
func (h Host) cargoElsewhere(place string) bool {
	l := lookup{host: h}
	for _, file := range []string{"config.toml", "config"} {
		l.add(place, file)
		l.addFrom("CARGO_HOME", file)
		l.add(h.home(".cargo"), file)
	}
	list, ok := h.variables("CARGO_")
	return !ok || slices.ContainsFunc(list, func(one setting) bool {
		name := strings.ToUpper(one.name)
		return strings.HasPrefix(name, "SOURCE_") || name == "REGISTRIES_CRATES_IO_INDEX" || name == "REGISTRY_INDEX"
	}) || l.elsewhere(cargoReplaces)
}

func cargoReplaces(data []byte) bool {
	var all struct {
		Include    any                       `toml:"include"`
		Source     map[string]any            `toml:"source"`
		Registry   map[string]any            `toml:"registry"`
		Registries map[string]map[string]any `toml:"registries"`
	}
	if toml.Unmarshal(data, &all) != nil || all.Include != nil { // include names more files
		return true
	}
	source := false
	for name, one := range all.Source {
		about, ok := one.(map[string]any)
		_, replaced := about["replace-with"] // also under another name: that one can have the address of crates.io
		source = source || !ok || replaced || name == "crates-io"
	}
	_, index := all.Registry["index"]
	_, public := all.Registries["crates-io"]["index"]
	return source || index || public
}

// goProxies are the values of GOPROXY that lead to no private proxy.
var goProxies = []string{"", "direct", "off", "https://proxy.golang.org"}

// goElsewhere reads GOPROXY and the paths that are private, from the variables and from the files of "go env". The
// path of a program is its address, and a private proxy can have another program under it.
func (h Host) goElsewhere() func(path string) bool {
	everything := func(string) bool { return true }
	named, ok := h.variables("GO")
	if !ok {
		return everything
	}
	l := lookup{host: h}
	switch {
	case h.windows():
		l.add(h.env("APPDATA"), "go", "env")
	case h.GOOS == "darwin":
		l.add(h.home("Library", "Application Support"), "go", "env")
	default:
		l.add(h.home(".config"), "go", "env")
		l.addFrom("XDG_CONFIG_HOME", "go", "env")
	}
	if h.Getenv("GOENV") != "off" {
		l.addNamed("GOENV")
	}
	l.addFrom("GOROOT", "go.env")
	if program := h.program(h.programFolders(), "go"); program != "" {
		real, err := filepath.EvalSymlinks(program)
		if err != nil {
			return everything
		}
		root := filepath.Dir(filepath.Dir(real))
		l.add(root, "go.env")
		l.add(root, "share", "go", "go.env") // as Nix has it
	}
	if l.elsewhere(func(data []byte) bool {
		for _, line := range settingLines(data) {
			if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.HasPrefix(name, "GO") {
				named = append(named, setting{name[len("GO"):], value})
			}
		}
		return false
	}) {
		return everything
	}
	var private []string
	for _, one := range named {
		switch strings.ToUpper(one.name) {
		case "PROXY":
			for _, proxy := range strings.FieldsFunc(one.value, func(r rune) bool { return r == ',' || r == '|' }) {
				if !slices.Contains(goProxies, strings.TrimSuffix(strings.TrimSpace(proxy), "/")) {
					return everything
				}
			}
		case "PRIVATE", "NOPROXY", "NOSUMDB", "INSECURE":
			private = append(private, strings.Split(one.value, ",")...)
		}
	}
	return func(path string) bool {
		return slices.ContainsFunc(private, func(pattern string) bool { return beginsWith(path, pattern) })
	}
}

// beginsWith says that the first parts of a path have the form of pattern, as Go compares them.
func beginsWith(name, pattern string) bool {
	pattern = strings.TrimSuffix(strings.TrimSpace(pattern), "/")
	if pattern == "" {
		return false
	}
	parts, count := strings.Split(name, "/"), strings.Count(pattern, "/")+1
	if len(parts) < count {
		return false
	}
	same, err := path.Match(pattern, strings.Join(parts[:count], "/"))
	return same || err != nil
}
