// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestSecretsOfASave(t *testing.T) {
	module := &modules.Module{ID: "apps.example", Secrets: &modules.SecretsDef{
		Files:          []string{`%APPDATA%\Example\sites.xml`, `%APPDATA%\Example\Sessions\**`, `%APPDATA%\Example\*.key`},
		RegistryValues: []modules.RegistrySecretValue{{Key: `HKCU\Software\Example`, ValueName: "Password"}},
	}}
	secrets := SecretsOfASave(module)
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
	for name, want := range map[string]bool{"sites.xml": true, "old/Sites.XML": true, "Sessions/one": true, "my.key": true, "layout.xml": false, "key": false} {
		if got := secrets.HoldsName(name, none); got != want {
			t.Errorf("%s holds a login: %v", name, got)
		}
	}
	export := func(value string) func() ([]byte, error) {
		return func() ([]byte, error) {
			return []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Example]\r\n\"" + value + "\"=\"x\"\r\n"), nil
		}
	}
	for what, got := range map[string]bool{
		"the value": secrets.HoldsValue(`HKCU\Software\Example`, "password"), "its export": secrets.HoldsKey(`HKCU\Software\Example`, export("Password")), "an export that nobody can read": secrets.HoldsKey(`HKCU\Software\Example`, none),
	} {
		if !got {
			t.Errorf("%s holds no login", what)
		}
	}
	if secrets.HoldsValue(`HKCU\Software\Example`, "Colour") || secrets.HoldsKey(`HKCU\Software\Example`, export("Colour")) || secrets.HoldsKey(`HKCU\Software\Other`, none) {
		t.Error("an ordinary value holds a login")
	}
	if unknown := SecretsOfASave(nil); unknown.HoldsFile(`%APPDATA%\x`, none) || unknown.HoldsName("x", none) || unknown.HoldsKey(`HKCU\x`, none) || unknown.HoldsValue(`HKCU\x`, "x") {
		t.Error("without a module something is a login")
	}
}
