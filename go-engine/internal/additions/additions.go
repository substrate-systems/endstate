// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package additions knows what a person added to an app: the extensions of an
// editor and the tools that a package manager of a language installed. It reads
// the lists that those tools keep, asks the public shop, and installs and
// removes through the same tool.
//
// Every list is a file of somebody else. A reader limits its size, its number
// of entries and its depth, follows no link out of its folder, and never gives
// the text of a list to a log, an error or a warning.
package additions

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The kinds. An editor is a kind of its own, because its extensions come from its
// own shop and the same name can be in two editors.
const (
	VSCode   = "vscode"
	VSCodium = "vscodium"
	Cursor   = "cursor"
	Windsurf = "windsurf"
	NPM      = "npm"
	Pipx     = "pipx"
	UV       = "uv"
	Cargo    = "cargo"
	Go       = "go"
	DotNet   = "dotnet"
)

// Where an addition came from, as its list says.
const (
	FromShop    = "shop"    // the public shop of its kind
	FromOther   = "other"   // an address, another index or another registry
	FromUnknown = "unknown" // the list does not say
)

// MaxEntries limits the entries of one list, and MaxSaved those of a save.
const (
	MaxEntries = 5_000
	MaxSaved   = 5_000
)

type kind struct {
	name     string
	shown    string // in a sentence, as in "the extensions of VS Code"
	shop     string // the public shop, by its name
	editor   bool
	installs bool // Endstate starts its tool
	form     *regexp.Regexp
	longest  int
	tool     string // what a person calls the program
}

var (
	extensionForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*\.[A-Za-z0-9][A-Za-z0-9._-]*$`)
	npmForm       = regexp.MustCompile(`^(?:@[A-Za-z0-9][A-Za-z0-9._-]*/)?[A-Za-z0-9][A-Za-z0-9._-]*$`)
	pythonForm    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	cargoForm     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	goForm        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*(?:/[A-Za-z0-9_~][A-Za-z0-9._~-]*)*$`)
	dotnetForm    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	versionForm   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+!_~-]{0,99}$`)
)

// fileEndings are the ends of a name that npm, pipx and uv read as a file and not as a name.
var fileEndings = []string{".tgz", ".tar", ".tar.gz", ".tar.bz2", ".tar.xz", ".zip", ".whl"}

const (
	shopNPM  = "registry.npmjs.org"
	shopPyPI = "pypi.org"
)

var kinds = []kind{
	{name: VSCode, shown: "extensions of VS Code", shop: "Visual Studio Marketplace", editor: true, installs: true, form: extensionForm, longest: 200, tool: "VS Code"},
	{name: VSCodium, shown: "extensions of VSCodium", shop: "Open VSX", editor: true, installs: true, form: extensionForm, longest: 200, tool: "VSCodium"},
	{name: Cursor, shown: "extensions of Cursor", shop: "the shop of Cursor", editor: true, installs: true, form: extensionForm, longest: 200, tool: "Cursor"},
	{name: Windsurf, shown: "extensions of Windsurf", shop: "the shop of Windsurf", editor: true, form: extensionForm, longest: 200, tool: "Windsurf"},
	{name: NPM, shown: "tools of npm", shop: shopNPM, installs: true, form: npmForm, longest: 214, tool: "npm"},
	{name: Pipx, shown: "tools of pipx", shop: shopPyPI, installs: true, form: pythonForm, longest: 200, tool: "pipx"},
	{name: UV, shown: "tools of uv", shop: shopPyPI, installs: true, form: pythonForm, longest: 200, tool: "uv"},
	{name: Cargo, shown: "tools of Cargo", shop: "crates.io", form: cargoForm, longest: 64, tool: "Cargo"},
	{name: Go, shown: "tools of Go", shop: "proxy.golang.org", form: goForm, longest: 300, tool: "Go"},
	{name: DotNet, shown: "tools of .NET", shop: "nuget.org", form: dotnetForm, longest: 128, tool: ".NET"},
}

func kindOf(name string) *kind {
	if i := slices.IndexFunc(kinds, func(k kind) bool { return k.name == name }); i >= 0 {
		return &kinds[i]
	}
	return nil
}

// Kinds gives every kind in the order of a save and of an installation.
func Kinds() (names []string) {
	for _, k := range kinds {
		names = append(names, k.name)
	}
	return names
}

// IsKind says that this engine knows the kind.
func IsKind(name string) bool { return kindOf(name) != nil }

// IsEditor says that an addition of this kind is an extension of an editor.
func IsEditor(name string) bool { k := kindOf(name); return k != nil && k.editor }

// Installs says that Endstate installs additions of this kind. It only names the others.
func Installs(name string) bool { k := kindOf(name); return k != nil && k.installs }

// AsksShop says that the list of this kind does not name the source, so that Endstate asks the public shop.
func AsksShop(name string) bool { return name == NPM || name == Pipx || name == UV }

// Shown is the kind in the middle of a sentence, such as "tools of npm".
func Shown(name string) string {
	if k := kindOf(name); k != nil {
		return k.shown
	}
	return "additions of a kind that this version does not know"
}

// Shop is the public shop of the kind.
func Shop(name string) string {
	if k := kindOf(name); k != nil {
		return k.shop
	}
	return ""
}

// ToolName is what a person calls the program that has the additions.
func ToolName(name string) string {
	if k := kindOf(name); k != nil {
		return k.tool
	}
	return ""
}

// ValidName says that name has the form of its kind. Only such a name goes to a program or to a shop.
func ValidName(kindName, name string) bool {
	k := kindOf(kindName)
	if k == nil || len(name) > k.longest || !k.form.MatchString(name) || strings.Contains(name, "..") {
		return false
	}
	if AsksShop(kindName) {
		lower := strings.ToLower(name)
		return !slices.ContainsFunc(fileEndings, func(end string) bool { return strings.HasSuffix(lower, end) })
	}
	return true
}

// ValidVersion says that version has the form of a version.
func ValidVersion(version string) bool { return versionForm.MatchString(version) }

// Key is the name of an addition on the command line, such as npm:typescript.
func Key(a manifest.Addition) string { return a.Kind + ":" + a.Name }

// Identity is the same text for two entries that are the same addition.
func Identity(a manifest.Addition) string { return seenKey(a.Kind, a.Name) }

var separators = regexp.MustCompile(`[-_.]+`)

// Same says whether two names of one kind are the same addition. PyPI makes no difference between
// "-", "_" and ".", and editors and NuGet make none between letter cases.
func Same(kindName, a, b string) bool { return identity(kindName, a) == identity(kindName, b) }

func identity(kindName, name string) string {
	switch {
	case kindName == Pipx || kindName == UV:
		return strings.ToLower(separators.ReplaceAllString(name, "-"))
	case IsEditor(kindName) || kindName == DotNet:
		return strings.ToLower(name)
	}
	return name
}

// Sort puts a list in the order of a save.
func Sort(list []manifest.Addition) {
	order := Kinds()
	slices.SortStableFunc(list, func(a, b manifest.Addition) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a.Kind), slices.Index(order, b.Kind)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
}
