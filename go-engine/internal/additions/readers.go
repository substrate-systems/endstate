// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The limits of one file. A list of an editor holds a whole record for each extension; the other files
// describe one package.
const (
	maxListBytes  = 16 << 20
	maxEntryBytes = 2 << 20
)

// What a save does not carry, in the words of a warning.
const (
	LeftPnpm     = "global packages of pnpm"
	LeftYarn     = "global packages of Yarn"
	LeftBun      = "global packages of Bun"
	LeftInjected = "packages injected with pipx"
	LeftExtras   = "extras of a tool of pipx"
	LeftWith     = "what uv installed beside a tool with --with"
	LeftUVExtras = "extras of a tool of uv"
	LeftFeatures = "features of a tool of Cargo"
	LeftProfiles = "extensions of other profiles in an editor"
)

// list is what one place of one kind holds.
type list struct {
	found   []manifest.Addition
	refused int      // entries whose name has not the form of the kind, or that nobody can read
	left    []string // what the save does not carry
}

func (l *list) add(kindName, name, version, source string) {
	if len(l.found) >= MaxEntries || !ValidName(kindName, name) {
		l.refused++
		return
	}
	if !ValidVersion(version) {
		version = ""
	}
	l.found = append(l.found, manifest.Addition{Kind: kindName, Name: name, Version: version, Source: source})
}

// readPlace reads the list of one kind at one place. The error says only that the list is not there
// (fs.ErrNotExist) or cannot be read; its text has the name of a file and goes to nobody.
func (h Host) readPlace(kindName, place string, from origins) (l list, err error) {
	root, err := os.OpenRoot(h.listFolder(kindName, place))
	if err != nil {
		return list{}, err
	}
	defer root.Close()
	switch kindName {
	case NPM:
		err = l.readNPM(root, h.npmSettingsAt(from.npm, place))
	case Pipx:
		err = l.readPipx(root, from, func(tool string) bool { return h.pipElsewhereIn(filepath.Join(place, "venvs", tool)) })
	case UV:
		err = l.readUV(root, from.uv)
	case Cargo:
		err = l.readCargo(root, h.cargoElsewhere(place))
	case Go:
		err = l.readGo(root, from.golang)
	case DotNet:
		err = l.readDotNet(root)
	default:
		err = l.readEditor(root, kindName)
	}
	if err != nil {
		return list{}, err
	}
	return l, nil
}

// listFolder is the folder that holds the list. A prefix of npm has it further down.
func (h Host) listFolder(kindName, place string) string {
	switch {
	case kindName == NPM && h.windows():
		return filepath.Join(place, "node_modules")
	case kindName == NPM:
		return filepath.Join(place, "lib", "node_modules")
	case kindName == Pipx:
		return filepath.Join(place, "venvs")
	}
	return place
}

// ParseExtensions reads the text of an extensions.json. A save of an earlier release has that file as it was.
func ParseExtensions(kindName string, data []byte) ([]manifest.Addition, error) {
	var l list
	err := l.parseExtensions(kindName, data)
	return l.found, err
}

func (l *list) readEditor(root *os.Root, kindName string) error {
	data, err := readIn(root, "extensions.json", maxListBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // an editor without an extension
	}
	if err != nil {
		return err
	}
	return l.parseExtensions(kindName, data)
}

func (l *list) parseExtensions(kindName string, data []byte) error {
	var entries []json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	if len(entries) > MaxEntries {
		return errTooMuch
	}
	for _, text := range entries {
		var entry struct {
			Identifier struct {
				ID string `json:"id"`
			} `json:"identifier"`
			Version  string `json:"version"`
			Metadata struct {
				Source string `json:"source"`
			} `json:"metadata"`
		}
		if json.Unmarshal(text, &entry) != nil {
			l.refused++
			continue
		}
		source := FromOther
		switch entry.Metadata.Source {
		case "gallery":
			source = FromShop
		case "":
			source = FromUnknown
		}
		l.add(kindName, entry.Identifier.ID, entry.Version, source)
	}
	return nil
}

// ownOfNode are the packages that come with Node.
var ownOfNode = []string{"npm", "corepack"}

func (l *list) readNPM(root *os.Root, rules npmSettings) error {
	entries, err := listIn(root, ".")
	if err != nil {
		return err
	}
	budget := MaxEntries
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || slices.Contains(ownOfNode, name) {
			continue
		}
		if !strings.HasPrefix(name, "@") {
			l.npmPackage(root, name, entry, rules)
			continue
		}
		if !entry.IsDir() {
			continue
		}
		scoped, err := listIn(root, name)
		if budget -= len(scoped); err != nil || budget < 0 {
			l.refused++
			continue
		}
		for _, inner := range scoped {
			if !strings.HasPrefix(inner.Name(), ".") {
				l.npmPackage(root, name+"/"+inner.Name(), inner, rules)
			}
		}
	}
	return nil
}

func (l *list) npmPackage(root *os.Root, name string, entry fs.DirEntry, rules npmSettings) {
	if !entry.IsDir() {
		if entry.Type().IsRegular() {
			return // a stray file is no package
		}
		l.add(NPM, name, "", FromOther) // a link to a folder of the person, as npm link makes it
		return
	}
	var about struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	data, err := readIn(root, name+"/package.json", maxEntryBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return // what a removed package left behind
	}
	if err != nil || json.Unmarshal(data, &about) != nil {
		l.refused++
		return
	}
	source := FromUnknown
	if about.Name != name || !rules.public(name) {
		source = FromOther // a name that npm gave to another package, or another registry
	}
	l.add(NPM, name, about.Version, source)
}

// plainSpec is a name of PyPI with extras and versions behind it, and no address.
var plainSpec = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(\[[A-Za-z0-9._,\s-]*\])?\s*(?:[=<>!~][=<>!~0-9A-Za-z.*+,\s-]*)?$`)

// readPipx reads the tools of pipx. elsewhere says that the settings in the folder of one tool can name another index.
func (l *list) readPipx(root *os.Root, from origins, elsewhere func(tool string) bool) error {
	entries, err := listIn(root, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		var about struct {
			Main struct {
				Package string   `json:"package"`
				Spec    string   `json:"package_or_url"`
				Version string   `json:"package_version"`
				PipArgs []string `json:"pip_args"`
			} `json:"main_package"`
			Backend  string                     `json:"backend"`
			Injected map[string]json.RawMessage `json:"injected_packages"`
		}
		data, err := readIn(root, entry.Name()+"/pipx_metadata.json", maxEntryBytes)
		if errors.Is(err, fs.ErrNotExist) {
			continue // what a removed tool left behind
		}
		if err != nil || json.Unmarshal(data, &about) != nil {
			l.refused++
			continue
		}
		main := about.Main
		public := !from.pip && !otherIndex(main.PipArgs) && !elsewhere(entry.Name())
		switch about.Backend {
		case "", "pip":
		case "uv": // pipx gave the work to uv, which has settings of its own
			public = public && !from.uvPip
		default:
			public = false
		}
		source := FromOther
		if spec := plainSpec.FindStringSubmatch(strings.TrimSpace(main.Spec)); spec != nil && Same(Pipx, spec[1], main.Package) && public {
			source = FromUnknown
			if spec[2] != "" {
				l.leave(LeftExtras)
			}
		}
		l.add(Pipx, main.Package, main.Version, source)
		if len(about.Injected) > 0 {
			l.leave(LeftInjected)
		}
	}
	return nil
}

func (l *list) leave(what string) {
	if !slices.Contains(l.left, what) {
		l.left = append(l.left, what)
	}
}

// readUV reads the tools of uv. elsewhere says that the settings of uv can name another index.
func (l *list) readUV(root *os.Root, elsewhere bool) error {
	entries, err := listIn(root, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		folder := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(folder, ".") {
			continue
		}
		var receipt struct {
			Tool struct {
				Requirements []map[string]any `toml:"requirements"`
				Constraints  []map[string]any `toml:"constraints"`
				Overrides    []map[string]any `toml:"overrides"`
				Options      map[string]any   `toml:"options"`
			} `toml:"tool"`
		}
		data, err := readIn(root, folder+"/uv-receipt.toml", maxEntryBytes)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || toml.Unmarshal(data, &receipt) != nil || len(receipt.Tool.Requirements) == 0 {
			l.refused++
			continue
		}
		all := receipt.Tool.Requirements
		if len(all) > 1 {
			l.leave(LeftWith)
		}
		at := max(0, slices.IndexFunc(all, func(one map[string]any) bool {
			name, _ := one["name"].(string)
			return Same(UV, name, folder)
		}))
		name, _ := all[at]["name"].(string)
		source := FromUnknown
		for key, value := range all[at] {
			switch key {
			case "name", "specifier", "marker":
			case "extras":
				if extras, ok := value.([]any); !ok || len(extras) > 0 {
					l.leave(LeftUVExtras)
				}
			default:
				source = FromOther // git, url, path, index and what a later version of uv adds
			}
		}
		if elsewhere || uvNamesIndex(receipt.Tool.Options, false) || slices.ContainsFunc(slices.Concat(receipt.Tool.Constraints, receipt.Tool.Overrides), moreThanAVersion) {
			source = FromOther
		}
		l.add(UV, name, versionIn(root, folder, name), source)
	}
	return nil
}

// versionIn reads the version of a tool from the name of its .dist-info folder. uv keeps it nowhere else. The name
// of the tool can have a hyphen there, as old packages write it, and a version has none.
func versionIn(root *os.Root, tool, name string) string {
	folders := []string{tool + "/Lib/site-packages"}
	if inner, err := listIn(root, tool+"/lib"); err == nil {
		for _, entry := range inner {
			if strings.HasPrefix(entry.Name(), "python") {
				folders = append(folders, tool+"/lib/"+entry.Name()+"/site-packages")
			}
		}
	}
	for _, folder := range folders {
		entries, err := listIn(root, folder)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if about, ok := strings.CutSuffix(entry.Name(), ".dist-info"); ok {
				if at := strings.LastIndex(about, "-"); at > 0 && Same(UV, about[:at], name) {
					return about[at+1:]
				}
			}
		}
	}
	return ""
}

// cargoEntry is a key of .crates2.json: the name, the version and the source in brackets.
var cargoEntry = regexp.MustCompile(`^(\S+) (\S+) \((.*)\)$`)

// cratesIO are the two names that Cargo has for the public registry.
var cratesIO = []string{"registry+https://github.com/rust-lang/crates.io-index", "sparse+https://index.crates.io/"}

// readCargo reads the tools of Cargo. elsewhere says that the settings of Cargo can put another source in the place
// of the public one: its list names the public one then too.
func (l *list) readCargo(root *os.Root, elsewhere bool) error {
	data, err := readIn(root, ".crates2.json", maxListBytes)
	if err != nil {
		return err
	}
	var all struct {
		Installs map[string]json.RawMessage `json:"installs"`
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	if len(all.Installs) > MaxEntries {
		return errTooMuch
	}
	for key, text := range all.Installs {
		parts := cargoEntry.FindStringSubmatch(key)
		if parts == nil {
			l.refused++
			continue
		}
		source := FromOther
		if slices.Contains(cratesIO, parts[3]) && !elsewhere {
			source = FromShop
		}
		l.add(Cargo, parts[1], parts[2], source)
		var built struct {
			Features  []string `json:"features"`
			All       bool     `json:"all_features"`
			NoDefault bool     `json:"no_default_features"`
		}
		if json.Unmarshal(text, &built) == nil && (len(built.Features) > 0 || built.All || built.NoDefault) {
			l.leave(LeftFeatures)
		}
	}
	return nil
}

// readGo reads the programs of Go. elsewhere says that a path can have come from another proxy than the public one.
func (l *list) readGo(root *os.Root, elsewhere func(path string) bool) error {
	entries, err := listIn(root, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		file, err := root.Open(entry.Name())
		if err != nil {
			continue
		}
		about, err := readBuild(file)
		file.Close()
		if err != nil || about.Path == "" || about.Path == "command-line-arguments" {
			continue // a program of another language, or of one file
		}
		// A program out of a folder of the person has no checksum: nobody can install it from its name.
		if about.Main.Sum == "" {
			l.add(Go, about.Path, "", FromOther)
			continue
		}
		source := FromUnknown
		if elsewhere == nil || elsewhere(about.Path) {
			source = FromOther
		}
		l.add(Go, about.Path, about.Main.Version, source)
	}
	return nil
}

// readBuild reads what the Go compiler wrote into a program. A damaged program must not end the run.
func readBuild(file *os.File) (about *buildinfo.BuildInfo, err error) {
	defer func() {
		if recover() != nil {
			about, err = nil, errors.New("the program is damaged")
		}
	}()
	return buildinfo.Read(file)
}

func (l *list) readDotNet(root *os.Root) error {
	entries, err := listIn(root, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		version := ""
		if versions, err := listIn(root, entry.Name()); err == nil {
			for _, one := range versions {
				if one.IsDir() && !strings.HasPrefix(one.Name(), ".") {
					version = one.Name()
				}
			}
		}
		if version == "" {
			continue // what a removed tool left behind
		}
		l.add(DotNet, entry.Name(), version, FromUnknown)
	}
	return nil
}

// places are the folders where the additions of a kind can be, the most certain one first.
func (h Host) places(kindName string, npm npmSettings) []string {
	data := h.env("XDG_DATA_HOME")
	local, roaming := h.env("LOCALAPPDATA"), h.env("APPDATA")
	switch kindName {
	case VSCode, VSCodium, Cursor, Windsurf:
		return h.editorFolders(kindName)
	case NPM:
		return h.npmPrefixes(npm)
	case Pipx:
		return h.unique(h.env("PIPX_HOME"), h.home(".local", "pipx"), below(data, "pipx"), h.home(".local", "share", "pipx"),
			h.home("Library", "Application Support", "pipx"), h.home("pipx"), below(local, "pipx", "pipx"), below(local, "pipx"))
	case UV:
		return h.unique(h.env("UV_TOOL_DIR"), below(data, "uv", "tools"), h.home(".local", "share", "uv", "tools"),
			h.home("Library", "Application Support", "uv", "tools"), below(roaming, "uv", "tools"), below(roaming, "uv", "data", "tools"))
	case Cargo:
		return h.unique(h.env("CARGO_INSTALL_ROOT"), h.env("CARGO_HOME"), h.home(".cargo"))
	case Go:
		places := []string{h.env("GOBIN")}
		for _, folder := range filepath.SplitList(h.Getenv("GOPATH")) {
			places = append(places, below(onThisComputer(folder), "bin"))
		}
		return h.unique(append(places, h.home("go", "bin"))...)
	case DotNet:
		return h.unique(below(h.env("DOTNET_CLI_HOME"), ".dotnet", "tools", ".store"), h.home(".dotnet", "tools", ".store"))
	}
	return nil
}

// flatpaks are the packages of Flathub that have an editor, with the place of its extensions.
var flatpaks = map[string]struct{ ref, extensions, profiles string }{
	VSCode:   {"com.visualstudio.code", "data/vscode/extensions", "config/Code/User/profiles"},
	VSCodium: {"com.vscodium.codium", "data/codium/extensions", "config/VSCodium/User/profiles"},
}

// editorFolder is the folder in the home of the person, and product that of the settings.
var editorFolder = map[string]struct{ folder, product string }{
	VSCode: {".vscode", "Code"}, VSCodium: {".vscode-oss", "VSCodium"}, Cursor: {".cursor", "Cursor"}, Windsurf: {".windsurf", "Windsurf"},
}

func (h Host) editorFolders(kindName string) []string {
	places := []string{h.home(editorFolder[kindName].folder, "extensions")}
	if kindName == VSCode {
		places = append([]string{h.env("VSCODE_EXTENSIONS")}, places...)
	}
	if flatpak := h.flatpakFolder(kindName); flatpak != "" {
		places = append(places, flatpak)
	}
	return h.unique(places...)
}

func (h Host) flatpakFolder(kindName string) string {
	pack, ok := flatpaks[kindName]
	if !ok || h.GOOS != "linux" {
		return ""
	}
	return h.home(".var", "app", pack.ref, filepath.FromSlash(pack.extensions))
}

// profiles are the folders that hold the other profiles of an editor.
func (h Host) profiles(kindName string) []string {
	product := editorFolder[kindName].product
	var places []string
	switch h.GOOS {
	case "windows":
		places = []string{below(h.env("APPDATA"), product, "User", "profiles")}
	case "darwin":
		places = []string{h.home("Library", "Application Support", product, "User", "profiles")}
	default:
		places = []string{h.home(".config", product, "User", "profiles")}
		if pack, ok := flatpaks[kindName]; ok {
			places = append(places, h.home(".var", "app", pack.ref, filepath.FromSlash(pack.profiles)))
		}
	}
	return places
}

// notCarried names what is on this computer and what no reader takes.
func (h Host) notCarried() (left []string) {
	local := h.env("LOCALAPPDATA")
	for _, one := range []struct {
		what    string
		folders []string
	}{
		{LeftPnpm, h.unique(below(h.env("PNPM_HOME"), "global"), h.home(".local", "share", "pnpm", "global"), h.home("Library", "pnpm", "global"), below(local, "pnpm", "global"))},
		{LeftYarn, h.unique(h.home(".config", "yarn", "global"), below(local, "Yarn", "Data", "global"))},
		{LeftBun, h.unique(below(h.env("BUN_INSTALL"), "install", "global"), h.home(".bun", "install", "global"))},
	} {
		if slices.ContainsFunc(one.folders, holdsPackages) {
			left = append(left, one.what)
		}
	}
	for _, k := range kinds {
		if k.editor && slices.ContainsFunc(h.profiles(k.name), holdsExtensions) {
			return append(left, LeftProfiles)
		}
	}
	return left
}

// holdsPackages says that folder, or a folder in it, has packages in node_modules. pnpm has one folder for
// each version of its form.
func holdsPackages(folder string) bool {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return false
	}
	defer root.Close()
	at := []string{"."}
	if inner, err := listIn(root, "."); err == nil {
		for _, entry := range inner {
			if entry.IsDir() && entry.Name() != "node_modules" && len(at) < 20 {
				at = append(at, entry.Name())
			}
		}
	}
	return slices.ContainsFunc(at, func(place string) bool {
		entries, err := listIn(root, path.Join(place, "node_modules"))
		return errors.Is(err, errTooMuch) || slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return !strings.HasPrefix(entry.Name(), ".") })
	})
}

// holdsExtensions says that one of the profiles in folder has extensions of its own.
func holdsExtensions(folder string) bool {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return false
	}
	defer root.Close()
	profiles, err := listIn(root, ".")
	if err != nil {
		return false
	}
	return slices.ContainsFunc(profiles, func(profile fs.DirEntry) bool {
		if !profile.IsDir() {
			return false
		}
		data, err := readIn(root, profile.Name()+"/extensions.json", maxListBytes)
		var entries []json.RawMessage
		return err == nil && json.Unmarshal(data, &entries) == nil && len(entries) > 0
	})
}
