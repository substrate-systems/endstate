// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const private = "https://" + secret + "@index.example.com/simple"

// npmHost is a computer with one package in the prefix ~/.local, which has an npm of its own.
func npmHost(t *testing.T, env map[string]string) Host {
	t.Helper()
	h := testHost(t, "linux", env)
	modules := filepath.Join(h.Home, ".local", "lib", "node_modules")
	npmPackage(t, "npm", "npm", "11.0.0", modules)
	npmPackage(t, "@example/tool", "@example/tool", "1.0.0", modules)
	return h
}

// wantSource reads the one addition of a computer.
func wantSource(t *testing.T, h Host, want string) {
	t.Helper()
	found := h.Read().Additions()
	if len(found) != 1 || found[0].Source != want {
		t.Errorf("found %+v, want the source %s", found, want)
	}
}

// settingsAt is a settings file below the home, or below the system when it begins with a slash.
func settingsAt(h Host, name string) string {
	if strings.HasPrefix(name, "/") {
		return h.fixed(name)
	}
	return h.home(filepath.FromSlash(name))
}

// originTest has one variable, or one settings file, or none.
type originTest struct {
	name           string
	variable       string
	file, settings string
	want           string
}

func testOrigins(t *testing.T, tests []originTest, host func(t *testing.T, env map[string]string) Host) {
	t.Helper()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{}
			if name, value, ok := strings.Cut(test.variable, "="); ok {
				env[name] = value
			}
			h := host(t, env)
			if test.file != "" {
				put(t, test.settings, settingsAt(h, test.file))
			}
			wantSource(t, h, test.want)
		})
	}
}

func TestOriginOfNPM(t *testing.T) {
	testOrigins(t, []originTest{
		{"nothing", "", "", "", FromUnknown},
		{"a login for the public registry", "", ".npmrc", "//registry.npmjs.org/:_authToken=" + secret + "\nfund=false", FromUnknown},
		{"the scope at the public registry", "", ".npmrc", "registry=" + private + "\n@example:registry=https://registry.npmjs.org", FromOther},
		{"the scope and all names at the public registry", "", ".npmrc", "registry=https://registry.npmjs.org\n@example:registry=https://registry.npmjs.org", FromUnknown},
		{"the scope at the public registry in a variable", "npm_config_@example:registry=https://registry.npmjs.org", ".npmrc", "registry=" + private, FromOther},
		{"another scope elsewhere", "", ".npmrc", "@other:registry=" + private, FromUnknown},
		{"the scope elsewhere", "", ".npmrc", "@example:registry=" + private, FromOther},
		{"a variable in small letters", "npm_config_registry=" + private, "", "", FromOther},
		{"a variable in mixed letters", "Npm_Config_Registry=" + private, "", "", FromOther},
		{"a variable for the scope", "npm_config_@example:registry=" + private, "", "", FromOther},
		{"the global file of the prefix", "", ".local/etc/npmrc", "registry=" + private, FromOther},
		{"the file of npm itself", "", ".local/lib/node_modules/npm/npmrc", "registry=" + private, FromOther},
		{"a name in capitals", "", ".npmrc", "\"REGISTRY\" = " + private, FromOther},
		{"a variable in the value", "", ".npmrc", "registry=${MY_REGISTRY}", FromOther},
		{"old line ends", "", ".npmrc", "fund=false\rregistry=" + private, FromOther},
		{"a setting that nobody knows", "", ".npmrc", "fallback-registry=" + private, FromOther},
		{"no text", "", ".npmrc", "r\xffe\xfe", FromOther},
		{"a file that nobody finds", "npm_config_globalconfig=elsewhere/npmrc", "", "", FromOther},
	}, npmHost)

	t.Run("a named global file", func(t *testing.T) {
		env := map[string]string{}
		h := npmHost(t, env)
		env["NPM_CONFIG_GLOBALCONFIG"] = put(t, "registry="+private, h.Root, "global")
		wantSource(t, h, FromOther)
	})
	t.Run("a folder in the place of the file", func(t *testing.T) {
		h := npmHost(t, nil)
		if err := os.Mkdir(h.home(".npmrc"), 0o755); err != nil {
			t.Fatal(err)
		}
		wantSource(t, h, FromOther)
	})
	t.Run("nobody knows which npm", func(t *testing.T) {
		h := npmHost(t, nil)
		if err := os.RemoveAll(h.home(".local", "lib", "node_modules", "npm")); err != nil {
			t.Fatal(err)
		}
		wantSource(t, h, FromOther)
	})
	t.Run("no list of variables", func(t *testing.T) {
		h := npmHost(t, nil)
		h.Environ = nil
		wantSource(t, h, FromOther)
	})
}

// A version manager has its Node first in the search path. The package is from the npm of the distribution, whose
// built-in file names the prefix and the global file.
func TestOriginWithASecondNPM(t *testing.T) {
	for _, test := range []struct {
		name string
		// builtin is what the built-in file of the second npm has besides its prefix. SYSTEM stands for its root.
		builtin        string
		file, settings string
		want           string
	}{
		{"no registry", "globalconfig=SYSTEM/etc/npmrc", "", "", FromUnknown},
		{"the public registry in the global file", "globalconfig=SYSTEM/etc/npmrc", "/etc/npmrc", "registry=https://registry.npmjs.org/", FromUnknown},
		{"a registry in the global file", "globalconfig=SYSTEM/etc/npmrc", "/etc/npmrc", "registry=" + private, FromOther},
		{"a registry for the scope in the global file", "globalconfig=SYSTEM/etc/npmrc", "/etc/npmrc", "@example:registry=" + private, FromOther},
		{"a registry in the built-in file", "registry=" + private, "", "", FromOther},
		{"a file of the person that the built-in file names", "userconfig=SYSTEM/etc/mine", "/etc/mine", "registry=" + private, FromOther},
		{"a global file that the file of the person names", "userconfig=SYSTEM/etc/mine", "/etc/mine", "globalconfig=${NOWHERE}/npmrc", FromOther},
		{"a global file beside its Node", "", "/usr/etc/npmrc", "registry=" + private, FromOther},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{}
			h := testHost(t, "linux", env)
			manager, second := h.home(".nvm", "versions", "node", "v24.0.0"), h.fixed("/usr/share/nodejs/npm")
			put(t, "", manager, "bin", "node")
			put(t, "", manager, "lib", "node_modules", "npm", "bin", "npm-cli.js")
			link(t, filepath.Join("..", "lib", "node_modules", "npm", "bin", "npm-cli.js"), manager, "bin", "npm")
			put(t, "", h.fixed("/usr/bin/node"))
			put(t, "", second, "bin", "npm-cli.js")
			link(t, filepath.Join(second, "bin", "npm-cli.js"), h.fixed("/usr/bin/npm"))
			put(t, "prefix="+h.fixed("/usr/local")+"\n"+strings.ReplaceAll(test.builtin, "SYSTEM", h.Root), second, "npmrc")
			npmPackage(t, "@example/tool", "@example/tool", "1.0.0", h.fixed("/usr/local/lib/node_modules"))
			env["PATH"] = filepath.Join(manager, "bin") + string(os.PathListSeparator) + h.fixed("/usr/bin")
			if test.file != "" {
				put(t, test.settings, h.fixed(test.file))
			}
			wantSource(t, h, test.want)
			if prefix := h.npmSettings().prefix; prefix != "" {
				t.Errorf("the prefix of the second npm counts for the first one: %q", prefix)
			}
		})
	}
}

// The same name is in two places, and only one of them says that it came from elsewhere.
func TestElsewhereWinsOverUnknown(t *testing.T) {
	for _, private := range []string{".local/share/uv/tools", "Library/Application Support/uv/tools"} {
		h := testHost(t, "darwin", nil)
		for _, place := range []string{".local/share/uv/tools", "Library/Application Support/uv/tools"} {
			receipt := "[tool]\nrequirements = [{ name = \"example-tool\" }]\n"
			if place == private {
				receipt = "[tool]\nrequirements = [{ name = \"example-tool\", git = \"https://git.example.com/x\" }]\n"
			}
			put(t, receipt, h.home(filepath.FromSlash(place)), "example-tool", "uv-receipt.toml")
		}
		wantSource(t, h, FromOther)
	}
}

// An npm that is in no folder of the search path, in a prefix that an earlier save knew.
func TestOriginWithAnNPMInAnotherPrefix(t *testing.T) {
	h := npmHost(t, nil)
	wantSource(t, h, FromUnknown)
	earlier := h.home("earlier")
	if err := h.KeepPlace(NPM, earlier); err != nil {
		t.Fatal(err)
	}
	put(t, "globalconfig="+h.home("earlier.npmrc"), h.listFolder(NPM, earlier), "npm", "npmrc")
	wantSource(t, h, FromUnknown)
	put(t, "registry="+private, h.home("earlier.npmrc"))
	wantSource(t, h, FromOther)
}

func pipxHost(backend string) func(t *testing.T, env map[string]string) Host {
	return func(t *testing.T, env map[string]string) Host {
		t.Helper()
		h := testHost(t, "linux", env)
		put(t, `{"main_package":{"package":"black","package_or_url":"black","package_version":"1.0.0","pip_args":[]}`+backend+`}`,
			h.home(".local", "share", "pipx", "venvs", "black", "pipx_metadata.json"))
		return h
	}
}

func TestOriginOfPipx(t *testing.T) {
	testOrigins(t, []originTest{
		{"nothing", "", "", "", FromUnknown},
		{"other settings", "", ".config/pip/pip.conf", "# mine\n[global]\n  timeout = 60\n  disable-pip-version-check = true\n", FromUnknown},
		{"PyPI by name", "", ".config/pip/pip.conf", "[global]\nindex-url = https://pypi.org/simple\nno-index = false\n", FromUnknown},
		{"the file of the person", "", ".config/pip/pip.conf", "[global]\nindex-url = " + private, FromOther},
		{"the older file of the person", "", ".pip/pip.conf", "[install]\nextra_index_url: " + private, FromOther},
		{"the file of the computer", "", "/etc/pip.conf", "[install]\nfind-links = /srv/packages", FromOther},
		{"the other file of the computer", "", "/etc/xdg/pip/pip.conf", "[global]\nno-index = true", FromOther},
		{"the file of the environment", "", ".local/share/pipx/venvs/black/pip.conf", "[global]\nindex-url = " + private, FromOther},
		{"a second line", "", ".config/pip/pip.conf", "[global]\nextra-index-url =\n    https://pypi.org/simple\n    " + private, FromOther},
		{"a damaged file", "", ".config/pip/pip.conf", "index-url = https://pypi.org/simple", FromOther},
		{"a variable", "PIP_INDEX_URL=" + private, "", "", FromOther},
		{"a second index", "PIP_EXTRA_INDEX_URL=https://pypi.org/simple " + private, "", "", FromOther},
		{"a folder", "PIP_FIND_LINKS=/srv/packages", "", "", FromOther},
		{"no index", "PIP_NO_INDEX=1", "", "", FromOther},
		{"a file that nobody finds", "PIP_CONFIG_FILE=pip.conf", "", "", FromOther},
		{"no file at all", "PIP_CONFIG_FILE=/dev/null", "", "", FromUnknown},
		{"a variable of uv", "UV_INDEX=" + private, "", "", FromOther},
		{"PyPI in a variable over a file", "PIP_INDEX_URL=https://pypi.org/simple", ".config/pip/pip.conf", "[global]\nindex-url = " + private, FromOther},
		{"PyPI for one command over all", "", ".config/pip/pip.conf", "[global]\nindex-url = " + private + "\n[install]\nindex-url = https://pypi.org/simple", FromOther},
		{"no file over a file", "PIP_CONFIG_FILE=/dev/null", ".config/pip/pip.conf", "[global]\nindex-url = " + private, FromOther},
		{"PyPI in the environment of the tool over a variable", "PIP_INDEX_URL=" + private, ".local/share/pipx/venvs/black/pip.conf", "[global]\nindex-url = https://pypi.org/simple", FromOther},
	}, pipxHost(""))
	testOrigins(t, []originTest{
		{"uv without settings", "", "", "", FromUnknown},
		{"uv with a variable", "UV_INDEX=" + private, "", "", FromOther},
		{"uv with its part for pip", "", ".config/uv/uv.toml", "[pip]\nindex-url = \"" + private + "\"", FromOther},
	}, pipxHost(`,"backend":"uv"`))
	testOrigins(t, []originTest{{"an unknown helper", "", "", "", FromOther}}, pipxHost(`,"backend":"later"`))
}

func TestOriginOfPipxOnWindowsAndMac(t *testing.T) {
	for _, test := range []struct{ goos, file string }{
		{"windows", "program-data/pip/pip.ini"},
		{"windows", "roaming/pip/pip.ini"},
		{"windows", "pip/pip.ini"},
		{"darwin", "/Library/Application Support/pip/pip.conf"},
		{"darwin", "Library/Application Support/pip/pip.conf"},
		{"darwin", ".config/pip/pip.conf"},
	} {
		t.Run(test.goos+" "+test.file, func(t *testing.T) {
			env := map[string]string{}
			h := testHost(t, test.goos, env)
			if test.goos == "windows" {
				env["ProgramData"], env["APPDATA"] = h.home("program-data"), h.home("roaming")
			}
			put(t, `{"main_package":{"package":"black","package_or_url":"black","package_version":"1.0.0"}}`, h.home(".local", "pipx", "venvs", "black", "pipx_metadata.json"))
			wantSource(t, h, FromUnknown)
			put(t, "[global]\nindex-url="+private, settingsAt(h, test.file))
			wantSource(t, h, FromOther)
		})
	}
}

func TestArgumentsOfPip(t *testing.T) {
	for args, want := range map[string]bool{
		"":                                      false,
		"--pre --no-cache-dir -qU":              false,
		"-i https://pypi.org/simple":            false,
		"--index-url=https://pypi.org/simple/":  false,
		"--proxy http://proxy.example.com:8080": false,
		"--index-url https://a.example.com":     true,
		"--index https://a.example.com":         true,
		"--extra-index https://a.example.com":   true,
		"-qi https://a.example.com":             true,
		"-ihttps://a.example.com":               true,
		"--no-index":                            true,
		"-f packages":                           true,
		"--find-links=packages":                 true,
		"-r list.txt":                           true,
		"-i":                                    true,
	} {
		if got := otherIndex(strings.Fields(args)); got != want {
			t.Errorf("%q gives %v", args, got)
		}
	}
}

func uvHost(receipt string) func(t *testing.T, env map[string]string) Host {
	return func(t *testing.T, env map[string]string) Host {
		t.Helper()
		h := testHost(t, "linux", env)
		put(t, "[tool]\nrequirements = [{ name = \"example-tool\" }]\n"+receipt, h.home(".local", "share", "uv", "tools", "example-tool", "uv-receipt.toml"))
		return h
	}
}

func TestOriginOfUV(t *testing.T) {
	testOrigins(t, []originTest{
		{"nothing", "", "", "", FromUnknown},
		{"other settings", "", ".config/uv/uv.toml", "index-strategy = \"first-index\"\nhttp-proxy = \"http://proxy.example.com\"\npublish-url = \"https://upload.pypi.org/legacy/\"", FromUnknown},
		{"the part for pip", "", ".config/uv/uv.toml", "index-url = \"https://pypi.org/simple\"\n[pip]\nindex-url = \"" + private + "\"", FromOther},
		{"PyPI in a variable over a file", "UV_DEFAULT_INDEX=https://pypi.org/simple", ".config/uv/uv.toml", "index-url = \"" + private + "\"", FromOther},
		{"no file over a file", "UV_NO_CONFIG=1", ".config/uv/uv.toml", "index-url = \"" + private + "\"", FromOther},
		{"an index for publishing", "", ".config/uv/uv.toml", "check-url = \"" + private + "\"", FromOther},
		{"an index for publishing in a variable", "UV_PUBLISH_URL=" + private, "", "", FromOther},
		{"PyPI by name", "", ".config/uv/uv.toml", "[[index]]\nname = \"pypi\"\nurl = \"https://pypi.org/simple\"\ndefault = true", FromUnknown},
		{"the file of the person", "", ".config/uv/uv.toml", "[[index]]\nurl = \"" + private + "\"", FromOther},
		{"the older setting", "", ".config/uv/uv.toml", "index-url = \"" + private + "\"", FromOther},
		{"the file of the computer", "", "/etc/uv/uv.toml", "extra-index-url = [\"" + private + "\"]", FromOther},
		{"the other file of the computer", "", "/etc/xdg/uv/uv.toml", "find-links = [\"/srv/packages\"]", FromOther},
		{"no index", "", ".config/uv/uv.toml", "no-index = true", FromOther},
		{"a damaged file", "", ".config/uv/uv.toml", "[[index", FromOther},
		{"a variable", "UV_INDEX=internal=" + private, "", "", FromOther},
		{"the default", "UV_DEFAULT_INDEX=" + private, "", "", FromOther},
		{"the older variable", "UV_INDEX_URL=" + private, "", "", FromOther},
		{"the older second one", "UV_EXTRA_INDEX_URL=" + private, "", "", FromOther},
		{"a folder", "UV_FIND_LINKS=/srv/packages", "", "", FromOther},
		{"PyPI in a variable", "UV_DEFAULT_INDEX=https://pypi.org/simple", "", "", FromUnknown},
		{"a file that nobody finds", "UV_CONFIG_FILE=uv.toml", "", "", FromOther},
	}, uvHost(""))
	for name, test := range map[string]struct{ receipt, want string }{
		"PyPI":                  {"[tool.options]\nindex = [{ url = \"https://pypi.org/simple\", explicit = false, default = true, format = \"simple\", authenticate = \"auto\" }]\n", FromUnknown},
		"a folder of wheels":    {"[tool.options]\nfind-links = [\"/srv/packages\"]\n", FromOther},
		"no index":              {"[tool.options]\nno-index = true\n", FromOther},
		"an override":           {"overrides = [{ name = \"example-tool\", path = \"/srv/example-tool\" }]\n", FromOther},
		"a limit for a version": {"constraints = [{ name = \"helper\", specifier = \"<2\" }]\n", FromUnknown},
	} {
		t.Run("the receipt with "+name, func(t *testing.T) { wantSource(t, uvHost(test.receipt)(t, nil), test.want) })
	}
}

// The list of Cargo names crates.io also for a program that came from the source in its place.
func TestOriginOfCargo(t *testing.T) {
	testOrigins(t, []originTest{
		{"nothing", "", "", "", FromShop},
		{"other settings", "", ".cargo/config.toml", "[build]\njobs = 2\n[registries.internal]\nindex = \"" + private + "\"\n[registries.crates-io]\nprotocol = \"sparse\"", FromShop},
		{"another source", "", ".cargo/config.toml", "[source.crates-io]\nreplace-with = \"internal\"\n[source.internal]\nregistry = \"" + private + "\"", FromOther},
		{"the older file", "", ".cargo/config", "[source]\ncrates-io = { replace-with = \"internal\" }", FromOther},
		{"another name for crates.io", "", ".cargo/config.toml", "[source.public]\nregistry = \"https://github.com/rust-lang/crates.io-index\"\nreplace-with = \"internal\"", FromOther},
		{"more files", "", ".cargo/config.toml", "include = [\"internal.toml\"]", FromOther},
		{"a damaged file", "", ".cargo/config.toml", "[source", FromOther},
		{"a variable", "CARGO_REGISTRIES_CRATES_IO_INDEX=" + private, "", "", FromOther},
	}, func(t *testing.T, env map[string]string) Host {
		h := testHost(t, "linux", env)
		put(t, `{"installs":{"example-tool 1.0.0 (registry+https://github.com/rust-lang/crates.io-index)":{}}}`, h.home(".cargo", ".crates2.json"))
		return h
	})
}

func TestOriginOfGo(t *testing.T) {
	for _, test := range []struct {
		name, variable, file, settings string
		elsewhere                      bool
	}{
		{"nothing", "", "", "", false},
		{"the usual proxy", "GOPROXY=https://proxy.golang.org,direct", "", "", false},
		{"another proxy", "GOPROXY=" + private + "|direct", "", "", true},
		{"another proxy in the file", "", ".config/go/env", "GOPROXY=" + private + "\n", true},
		{"the usual proxy over another one", "GOPROXY=https://proxy.golang.org,direct", ".config/go/env", "GOPROXY=" + private, true},
		{"the usual proxy before another one", "GOPROXY=https://proxy.golang.org," + private, "", "", true},
		{"no exception over a private path", "GONOPROXY=none", ".config/go/env", "GOPRIVATE=example.com/group", true},
		{"a private path", "GOPRIVATE=*.example.org,example.com/group", "", "", true},
		{"another private path", "GONOSUMDB=example.com/other", "", "", false},
		{"a private path in the file", "", ".config/go/env", "GONOPROXY=example.com/*\n", true},
		{"the file of Go", "", ".local/go.env", "GOPROXY=" + private, true},
		{"a file that nobody finds", "GOENV=env", "", "", true},
		{"no file", "GOENV=off", "", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{}
			if name, value, ok := strings.Cut(test.variable, "="); ok {
				env[name] = value
			}
			h := testHost(t, "linux", env)
			put(t, "", h.home(".local", "bin", "go"))
			if test.file != "" {
				put(t, test.settings, settingsAt(h, test.file))
			}
			if got := h.goElsewhere()("example.com/group/tool"); got != test.elsewhere {
				t.Errorf("elsewhere = %v", got)
			}
		})
	}
}

// The command named PyPI itself, and the settings name another index.
func TestPyPIInTheListOverTheSettings(t *testing.T) {
	h := testHost(t, "linux", map[string]string{"PIP_INDEX_URL": private})
	pipxTool(t, h, "black", "black", `["--index-url","https://pypi.org/simple"]`, "{}")
	wantSource(t, h, FromOther)
	h = uvHost("[tool.options]\nindex-url = \"https://pypi.org/simple\"\n")(t, map[string]string{"UV_INDEX": private})
	wantSource(t, h, FromOther)
}
