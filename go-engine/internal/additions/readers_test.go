// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// secret stands for every login, address and line that no answer may hold.
const secret = "s3cret-token"

// testHost is a computer in a folder of the test, with no variable but the given ones.
func testHost(t *testing.T, goos string, env map[string]string) Host {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := Host{GOOS: goos, Home: filepath.Join(root, "home"), Root: filepath.Join(root, "system"), State: filepath.Join(root, "state")}
	h.Getenv = func(name string) string { return env[name] }
	h.Environ = func() (all []string) {
		for name, value := range env {
			all = append(all, name+"="+value)
		}
		return all
	}
	if err := os.MkdirAll(h.Home, 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

func put(t *testing.T, text string, names ...string) string {
	t.Helper()
	place := filepath.Join(names...)
	if err := os.MkdirAll(filepath.Dir(place), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(place, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return place
}

// extension is one entry of extensions.json as VS Code writes it.
func extension(id, version, source string) string {
	return fmt.Sprintf(`{"identifier":{"id":%q},"version":%q,"location":{"$mid":1,"path":"/c:/Users/%s/x","scheme":"file"},"relativeLocation":"%[1]s-%[2]s","metadata":{"installedTimestamp":1,"source":%[4]q,"publisherDisplayName":"Example","targetPlatform":"universal","private":false}}`, id, version, secret, source)
}

func extensions(entries ...string) string { return "[" + strings.Join(entries, ",") + "]" }

func wantList(t *testing.T, r Reading, want ...manifest.Addition) {
	t.Helper()
	if got := r.Additions(); !reflect.DeepEqual(got, want) {
		t.Errorf("additions = %+v\nwant        %+v", got, want)
	}
	if strings.Contains(fmt.Sprintf("%+v", r.Additions())+strings.Join(r.NotCarried, " "), secret) {
		t.Error("the reading holds a part of an address")
	}
}

func TestReadEditor(t *testing.T) {
	h := testHost(t, "linux", nil)
	put(t, extensions(
		extension("example.linter", "1.2.3", "gallery"),
		extension("example.own", "0.0.1", "vsix"),
		extension("example.silent", "0.0.2", ""),
		extension("tool & calc", "1.0.0", "gallery"),
		extension("example.odd", "1.0.0 && calc", "gallery"),
	), h.Home, ".vscode", "extensions", "extensions.json")
	r := h.Read()
	wantList(t, r,
		manifest.Addition{Kind: VSCode, Name: "example.linter", Version: "1.2.3", Source: FromShop},
		manifest.Addition{Kind: VSCode, Name: "example.odd", Source: FromShop},
		manifest.Addition{Kind: VSCode, Name: "example.own", Version: "0.0.1", Source: FromOther},
		manifest.Addition{Kind: VSCode, Name: "example.silent", Version: "0.0.2", Source: FromUnknown},
	)
	if r.Refused[VSCode] != 1 || len(r.Unread)+len(r.Gone) != 0 {
		t.Errorf("refused %v, unread %v, gone %v", r.Refused, r.Unread, r.Gone)
	}
	if !r.Has(VSCode, "Example.Linter") || r.Has(VSCodium, "example.linter") {
		t.Error("an editor makes no difference between letter cases, and each one has its own list")
	}
}

func TestReadEditorOfFlatpak(t *testing.T) {
	text := extensions(extension("example.linter", "1.2.3", "gallery"))
	h := testHost(t, "linux", nil)
	place := put(t, text, h.Home, ".var", "app", "com.vscodium.codium", "data", "codium", "extensions", "extensions.json")
	r := h.Read()
	wantList(t, r, manifest.Addition{Kind: VSCodium, Name: "example.linter", Version: "1.2.3", Source: FromShop})
	if r.Found[0].Place != filepath.Dir(place) {
		t.Errorf("place = %s", r.Found[0].Place)
	}
}

func TestOneDamagedListStopsNoOther(t *testing.T) {
	h := testHost(t, "linux", nil)
	put(t, `[{"identifier":`+secret, h.Home, ".vscode", "extensions", "extensions.json")
	put(t, `{"installs": []`, h.Home, ".cargo", ".crates2.json")
	if err := os.MkdirAll(filepath.Join(h.Home, ".vscode-oss", "extensions", "extensions.json"), 0o755); err != nil { // no file
		t.Fatal(err)
	}
	put(t, extensions(extension("example.linter", "1.2.3", "gallery")), h.Home, ".cursor", "extensions", "extensions.json")
	r := h.Read()
	wantList(t, r, manifest.Addition{Kind: Cursor, Name: "example.linter", Version: "1.2.3", Source: FromShop})
	if want := []string{VSCode, VSCodium, Cargo}; !slices.Equal(r.Unread, want) {
		t.Errorf("unread = %v, want %v", r.Unread, want)
	}
}

func TestAListThatIsTooLong(t *testing.T) {
	entries := make([]string, MaxEntries+1)
	for i := range entries {
		entries[i] = fmt.Sprintf(`{"identifier":{"id":"example.n%d"},"version":"1.0.0"}`, i)
	}
	if _, err := ParseExtensions(VSCode, []byte(extensions(entries...))); err == nil {
		t.Error("a list with too many entries was read")
	}
	if found, err := ParseExtensions(VSCode, []byte(extensions(entries[1:]...))); err != nil || len(found) != MaxEntries {
		t.Errorf("found %d, %v", len(found), err)
	}
	h := testHost(t, "linux", nil)
	place := put(t, "", h.Home, ".vscode", "extensions", "extensions.json")
	if err := os.Truncate(place, maxListBytes+1); err != nil {
		t.Fatal(err)
	}
	if r := h.Read(); !slices.Equal(r.Unread, []string{VSCode}) {
		t.Errorf("unread = %v", r.Unread)
	}
}

func npmPackage(t *testing.T, name, says, version string, prefix ...string) {
	t.Helper()
	put(t, fmt.Sprintf(`{"name":%q,"version":%q,"_resolved":"https://%s@git.example.com/x"}`, says, version, secret),
		append(append(slices.Clone(prefix), filepath.FromSlash(name)), "package.json")...)
}

func TestReadNPM(t *testing.T) {
	h := testHost(t, "windows", nil)
	roaming := filepath.Join(h.Home, "roaming")
	h.Getenv = func(name string) string { return map[string]string{"APPDATA": roaming}[name] }
	modules := filepath.Join(roaming, "npm", "node_modules")
	npmPackage(t, "typescript", "typescript", "5.0.0", modules)
	npmPackage(t, "@example/tool", "@example/tool", "1.0.0", modules)
	npmPackage(t, "@private/tool", "@private/tool", "2.0.0", modules)
	npmPackage(t, "alias", "other-name", "3.0.0", modules)
	npmPackage(t, "npm", "npm", "11.0.0", modules)
	npmPackage(t, "corepack", "corepack", "0.1.0", modules)
	npmPackage(t, ".hidden", "hidden", "0.1.0", modules)
	put(t, "{", modules, "damaged", "package.json")
	put(t, "", modules, "left-behind", "README")
	put(t, "//registry.example.com/:_authToken="+secret+"\n@private:registry=https://registry.example.com/\n", h.Home, ".npmrc")
	r := h.Read()
	wantList(t, r,
		manifest.Addition{Kind: NPM, Name: "@example/tool", Version: "1.0.0", Source: FromUnknown},
		manifest.Addition{Kind: NPM, Name: "@private/tool", Version: "2.0.0", Source: FromOther},
		manifest.Addition{Kind: NPM, Name: "alias", Version: "3.0.0", Source: FromOther},
		manifest.Addition{Kind: NPM, Name: "typescript", Version: "5.0.0", Source: FromUnknown},
	)
	if r.Refused[NPM] != 1 {
		t.Errorf("refused = %v", r.Refused)
	}
}

func TestNPMSettings(t *testing.T) {
	for _, test := range []struct {
		name, settings string
		env            map[string]string
		source         string
	}{
		{"none", "", nil, FromUnknown},
		{"the public registry", "registry = \"https://registry.npmjs.org/\"", nil, FromUnknown},
		{"a registry for all", "registry=https://registry.example.com/", nil, FromOther},
		{"a comment", "; registry=https://registry.example.com/", nil, FromUnknown},
		{"a variable wins", "registry=https://registry.npmjs.org/", map[string]string{"NPM_CONFIG_REGISTRY": "https://registry.example.com"}, FromOther},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := testHost(t, "linux", test.env)
			put(t, "prefix=~/tools\n"+test.settings+"\n", h.Home, ".npmrc")
			npmPackage(t, "npm", "npm", "11.0.0", h.Home, "tools", "lib", "node_modules")
			npmPackage(t, "typescript", "typescript", "5.0.0", h.Home, "tools", "lib", "node_modules")
			wantList(t, h.Read(), manifest.Addition{Kind: NPM, Name: "typescript", Version: "5.0.0", Source: test.source})
		})
	}
}

func pipxTool(t *testing.T, h Host, name, spec, args, injected string) {
	t.Helper()
	put(t, fmt.Sprintf(`{"main_package":{"package":%q,"package_or_url":%q,"package_version":"1.0.0","pip_args":%s,"suffix":""},"injected_packages":%s,"pipx_metadata_version":"0.5"}`, name, spec, args, injected),
		h.Home, ".local", "share", "pipx", "venvs", name, "pipx_metadata.json")
}

func TestReadPipx(t *testing.T) {
	h := testHost(t, "linux", nil)
	pipxTool(t, h, "black", "black", "[]", "{}")
	pipxTool(t, h, "elsewhere", "elsewhere", `["--index-url=https://`+secret+`@pypi.example.com/simple"]`, "{}")
	pipxTool(t, h, "fetched", "git+https://"+secret+"@git.example.com/fetched", "[]", "{}")
	pipxTool(t, h, "httpie", "httpie[socks]==1.0.0", "[]", `{"httpie-plugin":{}}`)
	pipxTool(t, h, "local", "/home/someone/"+secret, "[]", "{}")
	pipxTool(t, h, "short", "short", `["-ihttps://pypi.example.com/simple"]`, "{}")
	pipxTool(t, h, "usual", "usual", `["--index-url","https://pypi.org/simple/"]`, "{}")
	r := h.Read()
	var got []string
	for _, one := range r.Additions() {
		got = append(got, one.Name+" "+one.Source)
	}
	if want := []string{"black unknown", "elsewhere other", "fetched other", "httpie unknown", "local other", "short other", "usual unknown"}; !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if want := []string{LeftExtras, LeftInjected}; !slices.Equal(r.NotCarried, want) {
		t.Errorf("not carried = %v, want %v", r.NotCarried, want)
	}
	if strings.Contains(fmt.Sprint(r.Additions()), secret) {
		t.Error("the reading holds a part of an address")
	}
}

func TestReadUV(t *testing.T) {
	h := testHost(t, "linux", nil)
	tools := filepath.Join(h.Home, ".local", "share", "uv", "tools")
	put(t, `[tool]
requirements = [{ name = "pycowsay" }]
entrypoints = [{ name = "pycowsay", install-path = "/somewhere" }]
`, tools, "pycowsay", "uv-receipt.toml")
	put(t, "", tools, "pycowsay", "lib", "python3.12", "site-packages", "pycowsay-0.0.0.2.dist-info", "METADATA")
	put(t, `[tool]
requirements = [{ name = "fetched", git = "https://`+secret+`@git.example.com/fetched" }]
`, tools, "fetched", "uv-receipt.toml")
	put(t, `[tool]
requirements = [{ name = "helper" }, { name = "my-tool", extras = ["all"] }]
`, tools, "my-tool", "uv-receipt.toml")
	put(t, `[tool]
requirements = [{ name = "indexed" }]
[tool.options]
index = [{ url = "https://`+secret+`@pypi.example.com/simple" }]
`, tools, "indexed", "uv-receipt.toml")
	put(t, `[tool`, tools, "damaged", "uv-receipt.toml")
	r := h.Read()
	wantList(t, r,
		manifest.Addition{Kind: UV, Name: "fetched", Source: FromOther},
		manifest.Addition{Kind: UV, Name: "indexed", Source: FromOther},
		manifest.Addition{Kind: UV, Name: "my-tool", Source: FromUnknown},
		manifest.Addition{Kind: UV, Name: "pycowsay", Version: "0.0.0.2", Source: FromUnknown},
	)
	if want := []string{LeftWith, LeftUVExtras}; !slices.Equal(r.NotCarried, want) || r.Refused[UV] != 1 {
		t.Errorf("not carried = %v, want %v; refused %v", r.NotCarried, want, r.Refused)
	}
	if !r.Has(UV, "My_Tool") {
		t.Error("PyPI makes no difference between my-tool and My_Tool")
	}
}

func TestReadCargo(t *testing.T) {
	h := testHost(t, "linux", nil)
	put(t, `{"installs":{
		"ripgrep 16.0.0 (registry+https://github.com/rust-lang/crates.io-index)":{"features":["pcre2"],"all_features":false,"no_default_features":false},
		"bat 1.0.0 (sparse+https://index.crates.io/)":{"features":[]},
		"own 0.1.0 (git+https://`+secret+`@git.example.com/own#abc)":{},
		"odd":{}}}`, h.Home, ".cargo", ".crates2.json")
	r := h.Read()
	wantList(t, r,
		manifest.Addition{Kind: Cargo, Name: "bat", Version: "1.0.0", Source: FromShop},
		manifest.Addition{Kind: Cargo, Name: "own", Version: "0.1.0", Source: FromOther},
		manifest.Addition{Kind: Cargo, Name: "ripgrep", Version: "16.0.0", Source: FromShop},
	)
	if !slices.Equal(r.NotCarried, []string{LeftFeatures}) || r.Refused[Cargo] != 1 {
		t.Errorf("not carried %v, refused %v", r.NotCarried, r.Refused)
	}
}

func TestReadDotNet(t *testing.T) {
	h := testHost(t, "windows", nil)
	store := filepath.Join(h.Home, ".dotnet", "tools", ".store")
	put(t, "{}", store, "example-tool", "9.0.1", "example-tool", "9.0.1", ".nupkg.metadata")
	if err := os.MkdirAll(filepath.Join(store, "removed"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantList(t, h.Read(), manifest.Addition{Kind: DotNet, Name: "example-tool", Version: "9.0.1", Source: FromUnknown})
}

// This test program is one that the Go compiler made, out of a folder and not out of a module of the network.
func TestReadGo(t *testing.T) {
	h := testHost(t, "linux", nil)
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	from, err := os.Open(own)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.Create(put(t, "", h.Home, "go", "bin", "program"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	put(t, "#!/bin/sh\n", h.Home, "go", "bin", "script")
	put(t, "\x7fELF\x02\x01\x01", h.Home, "go", "bin", "damaged")
	r := h.Read()
	if len(r.Found) != 1 || r.Found[0].Kind != Go || r.Found[0].Source != FromOther || r.Found[0].Version != "" {
		t.Errorf("found %+v", r.Found)
	}
}

// Most names of tools have a hyphen, and the version must not take a part of the name.
func TestANameWithAHyphenKeepsItsVersion(t *testing.T) {
	const name, version = "example-tool", "1.2.3"
	home := func(names ...string) func(Host) []string {
		return func(h Host) []string { return append([]string{h.Home}, names...) }
	}
	uv := func(folder string) map[string]string {
		return map[string]string{"uv-receipt.toml": "[tool]\nrequirements = [{ name = \"example-tool\" }]\n",
			"lib/python3.12/site-packages/" + folder + ".dist-info/METADATA":         "",
			"lib/python3.12/site-packages/example-9.0.0.dist-info/METADATA":          "",
			"lib/python3.12/site-packages/example_tool_kit-8.0.0.dist-info/METADATA": ""}
	}
	for _, test := range []struct {
		kind, name string
		at         func(Host) []string
		files      map[string]string
	}{
		{VSCode, "example-maker.example-tool", home(".vscode", "extensions"), map[string]string{"extensions.json": extensions(extension("example-maker.example-tool", version, "gallery"))}},
		{NPM, name, home(".local", "lib", "node_modules", name), map[string]string{"package.json": `{"name":"example-tool","version":"1.2.3"}`}},
		{Pipx, name, home(".local", "share", "pipx", "venvs", name), map[string]string{"pipx_metadata.json": `{"main_package":{"package":"example-tool","package_or_url":"example-tool","package_version":"1.2.3","pip_args":[],"suffix":""},"injected_packages":{},"pipx_metadata_version":"0.5"}`}},
		{UV, name, home(".local", "share", "uv", "tools", name), uv("example_tool-1.2.3")},
		{UV, name, home(".local", "share", "uv", "tools", name), uv("example-tool-1.2.3")},
		{Cargo, name, home(".cargo"), map[string]string{".crates2.json": `{"installs":{"example-tool 1.2.3 (registry+https://github.com/rust-lang/crates.io-index)":{"features":[]}}}`}},
		{DotNet, name, home(".dotnet", "tools", ".store", name, version), map[string]string{"example-tool/1.2.3/.nupkg.metadata": "{}"}},
	} {
		h := testHost(t, "linux", nil)
		for file, text := range test.files {
			put(t, text, append(test.at(h), file)...)
		}
		if found := h.Read().Additions(); len(found) != 1 || found[0].Kind != test.kind || found[0].Name != test.name || found[0].Version != version {
			t.Errorf("%s: %+v", test.kind, found)
		}
	}
}

func TestNotCarried(t *testing.T) {
	h := testHost(t, "linux", nil)
	put(t, "{}", h.Home, ".local", "share", "pnpm", "global", "5", "node_modules", "typescript", "package.json")
	put(t, "{}", h.Home, ".bun", "install", "global", "node_modules", "typescript", "package.json")
	put(t, "{}", h.Home, ".config", "yarn", "global", "node_modules", ".yarn-integrity")
	put(t, extensions(extension("example.linter", "1.2.3", "gallery")), h.Home, ".config", "Code", "User", "profiles", "1a2b", "extensions.json")
	if got, want := h.Read().NotCarried, []string{LeftPnpm, LeftBun, LeftProfiles}; !slices.Equal(got, want) {
		t.Errorf("not carried = %v, want %v", got, want)
	}
}

func TestAPlaceThatIsGone(t *testing.T) {
	env := map[string]string{}
	h := testHost(t, "linux", env)
	env["UV_TOOL_DIR"] = filepath.Join(h.Home, "elsewhere")
	tool := filepath.Join(env["UV_TOOL_DIR"], "pycowsay", "uv-receipt.toml")
	put(t, "[tool]\nrequirements = [{ name = \"pycowsay\" }]\n", tool)
	first := h.Read()
	if err := h.KeepPlaces(first); err != nil {
		t.Fatal(err)
	}

	delete(env, "UV_TOOL_DIR") // a run without the variables of a terminal
	second := h.Read()
	wantList(t, second, manifest.Addition{Kind: UV, Name: "pycowsay", Source: FromUnknown})
	if err := h.KeepPlaces(second); err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(filepath.Join(h.Home, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	third := h.Read()
	if len(third.Found) != 0 || !slices.Equal(third.Gone, []string{UV}) {
		t.Errorf("found %v, gone %v", third.Found, third.Gone)
	}
	if err := h.KeepPlaces(third); err != nil {
		t.Fatal(err)
	}
	if fourth := h.Read(); len(fourth.Gone) != 0 {
		t.Errorf("a place that is gone was named twice: %v", fourth.Gone)
	}
}

func TestKeepPlace(t *testing.T) {
	h := testHost(t, "linux", nil)
	prefix := filepath.Join(h.Home, "prefix")
	npmPackage(t, "typescript", "typescript", "5.0.0", prefix, "lib", "node_modules")
	if got := h.Read().Found; len(got) != 0 {
		t.Fatalf("found %v before the place was known", got)
	}
	for range 2 {
		if err := h.KeepPlace(NPM, prefix); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.Read().Found; len(got) != 1 || got[0].Place != prefix {
		t.Errorf("found %v", got)
	}
	put(t, "{damaged", h.State, placesFile)
	if r := h.Read(); len(r.Found)+len(r.Gone) != 0 {
		t.Errorf("a damaged list of places gave %v", r)
	}
}
