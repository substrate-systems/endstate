// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestSecretsOfASave(t *testing.T) {
	module := &modules.Module{ID: "apps.example", Secrets: &modules.SecretsDef{
		Files:          []string{`%APPDATA%\Example\sites.xml`, `%APPDATA%\Example\Sessions\**`, `%APPDATA%\Example\*.key`},
		RegistryValues: []modules.RegistrySecretValue{{Key: `HKCU\Software\Example`, ValueName: "Password"}},
	}}
	plain := &modules.Module{ID: "apps.plain"}
	catalog := map[string]*modules.Module{module.ID: module, plain.ID: plain}
	all := SecretsOfCatalog(catalog)
	secrets := all.Of(module.ID)
	none := func() ([]byte, error) { return nil, os.ErrNotExist }
	for place, want := range map[string]bool{
		`%APPDATA%\Example\sites.xml`: true, `%APPDATA%\example\SITES.xml`: true, `%USERPROFILE%\AppData\Roaming\Example\sites.xml`: true,
		`%APPDATA%\Example\Sessions\deep\one`: true, `%APPDATA%\Example\my.key`: true,
		`%APPDATA%\Example\layout.xml`: false, `%APPDATA%\Other\sites.xml`: false,
	} {
		if got := secrets.HoldsFile(place, none); got != want {
			t.Errorf("%s holds a login: %v", place, got)
		}
	}
	export := func(value string) func() ([]byte, error) {
		return func() ([]byte, error) {
			return []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Example]\r\n\"" + value + "\"=\"x\"\r\n"), nil
		}
	}
	for what, got := range map[string]bool{
		"the value": secrets.HoldsValue(`HKCU\Software\Example`, "password"), "its export": secrets.HoldsExport(export("Password")), "an export that nobody can read": secrets.HoldsExport(none),
	} {
		if !got {
			t.Errorf("%s holds no login", what)
		}
	}
	if !secrets.HoldsUnplaced() {
		t.Error("a file without a place cannot be one of the login files")
	}
	if secrets.HoldsValue(`HKCU\Software\Example`, "Colour") || secrets.HoldsExport(export("Colour")) {
		t.Error("an ordinary value holds a login")
	}
	if none := all.Of(plain.ID); none.HoldsUnplaced() || none.HoldsRegistry() || none.HoldsExport(export("Colour")) {
		t.Error("a module without logins holds one")
	} else if !none.HoldsExport(export("Password")) || !none.HoldsFile(`%APPDATA%\Example\sites.xml`, func() ([]byte, error) { return nil, os.ErrNotExist }) {
		t.Error("a login of another module is none")
	}
	// A module that the catalogue does not know can be any of them.
	for _, id := range []string{"", "apps.gone"} {
		unknown := all.Of(id)
		if !unknown.HoldsUnplaced() || !unknown.HoldsRegistry() || !unknown.HoldsFile(`%APPDATA%\Example\sites.xml`, none) || !unknown.HoldsValue(`HKCU\Software\Example`, "Password") || !unknown.HoldsExport(none) {
			t.Errorf("%q holds no login", id)
		}
		if unknown.HoldsFile(`%APPDATA%\Example\layout.xml`, none) || unknown.HoldsExport(export("Colour")) {
			t.Errorf("%q: an ordinary file or value holds a login", id)
		}
	}
}

// Each old name of a module, and each module that gave its targets to another one, is asked by the rules of the
// module that has them today.
func TestSecretsOfARenamedModule(t *testing.T) {
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	none := func() ([]byte, error) { return nil, os.ErrNotExist }
	type change struct{ before, now string }
	var changes []change
	for before, now := range modules.Renamed() {
		changes = append(changes, change{before, now})
	}
	for now, module := range catalog {
		for _, target := range module.Former {
			changes = append(changes, change{target.Module, now})
		}
	}
	all, asked := SecretsOfCatalog(catalog), 0
	for _, c := range changes {
		if c.before == "" {
			continue
		}
		now, before := rulesOfASave(catalog[c.now]), all.Of(c.before)
		if before.unknown {
			t.Errorf("%s is not known as %s", c.before, c.now)
		}
		if now.hasFiles() && !before.HoldsUnplaced() {
			t.Errorf("%s has login files, and %s has none", c.now, c.before)
		}
		for _, pattern := range now.secrets {
			asked++
			if place := strings.NewReplacer("**", "x", "*", "x", "?", "x").Replace(pattern); !before.HoldsFile(place, none) {
				t.Errorf("%s holds back %s, and a save with %s does not", c.now, pattern, c.before)
			}
		}
	}
	if asked == 0 {
		t.Error("no renamed module has a login file, so this test proves nothing")
	}
}
