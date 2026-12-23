// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package packagesource

import (
	"net/url"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// Other names every source that is not provably the standard collection of the driver.
func TestOtherNamesASourceThatIsNotStandard(t *testing.T) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		t.Fatal(err)
	}
	pin := inputs.Nixpkgs.FlakeRef
	const earlier = "github:NixOS/nixpkgs/5880666fd9eb563038431edb35c2d0aa595884e6" // v2.35.0
	const unknown = "github:NixOS/nixpkgs/0123456789abcdef0123456789abcdef01234567"
	for _, test := range []struct{ driver, ref, want string }{
		{"nix", "hello", ""},
		{"nix", " python3Packages.black ", ""},
		{"nix", "nixpkgs#hello", ""},
		{"nix", pin + "#hello", ""},
		{"nix", pin + "?narHash=" + url.QueryEscape(inputs.Nixpkgs.NarHash) + "#hello", ""},
		{"nix", pin + "?narHash=" + inputs.Nixpkgs.NarHash + "#hello", ""},
		{"nix", pin + "?narHash=sha256-other#hello", pin + "?narHash=sha256-other"},
		{"nix", pin + "?dir=other#hello", pin + "?dir=other"},
		{"nix", earlier + "#hello", ""},
		{"nix", earlier + "?narHash=" + inputs.Nixpkgs.NarHash + "#hello", earlier + "?narHash=" + inputs.Nixpkgs.NarHash},
		{"nix", unknown + "#hello", unknown},
		{"nix", "github:example/tools#demo", "github:example/tools"},
		{"nix", "github:example/tools", "github:example/tools"},
		{"nix", "./tools#demo", "./tools"},
		{"nix", "./tools", "./tools"},
		{"nix", "/srv/tools", "/srv/tools"},
		{"nix", "#demo", "#demo"},

		{"winget", "Example.Demo", ""},
		{"winget", "9NBLGGH4NNS1", ""},
		{"flatpak", "org.example.Demo", ""},

		{"chocolatey", "demo.install", ""},
		{"chocolatey", "packages.config", "packages.config"},
		{"chocolatey", "demo.1.0.NUPKG", "demo.1.0.NUPKG"},
		{"chocolatey", `\\server\share\demo`, `\\server\share\demo`},

		{"brew", "demo", ""},
		{"brew", "node@20", ""},
		{"brew", "gtk+3", ""},
		{"brew", "cask:demo", ""},
		{"brew", "CASK: demo", ""},
		{"brew", "homebrew/core/demo", ""},
		{"brew", "cask:homebrew/cask/demo", ""},
		{"brew", "example/tools/demo", "example/tools"},
		{"brew", "cask:example/tools/demo", "example/tools"},
		{"brew", "homebrew/other/demo", "homebrew/other"},
		{"brew", "demo.rb", "demo.rb"},
		{"brew", "./demo", "./demo"},
		{"brew", "https://example.org/demo.rb", "https://example.org/demo.rb"},

		{"manual", "", ""},
	} {
		if got := Other(test.driver, test.ref); got != test.want {
			t.Errorf("Other(%q, %q) = %q, want %q", test.driver, test.ref, got, test.want)
		}
	}
}
