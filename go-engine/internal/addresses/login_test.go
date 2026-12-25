// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import "testing"

func TestHoldsLogin(t *testing.T) {
	for _, address := range []string{
		"https://user:word@example.com/tool.git",
		"git+https://user:word@example.com/tool?ref=main#default",
		"git+https://user%3Aword@example.com/tool#default",
		"git+https://user:wo/rd@example.com/tool#default",
		"git+https://user:w@rd@example.com/tool#default",
		"https://:word@example.com/tool",
		"https://ghp_example@example.com/tool",
		"https://glpat-exampleexample@example.com/tool",
		"https://abcdefghij0123456789@example.com/tool",
		"https://example.com/tool.tar.gz?access_token=word",
		"https://example.com/tool.tar.gz?narHash=x&private-token=word#default",
		"https://example.com/tool.tar.gz?X-Amz-Signature=word",
		"https://example.com/tool.tar.gz?a=1;key=word",
		"https://example.com/tool.tar.gz?PASSWORD=word",
		"https://example.com/tool#access_token=word",
		"https://example.com/go?to=https%3A%2F%2Fuser%3Aword%40example.org%2F",
		"https://example.com/%67hp_example/tool",
		"github:owner/tool?token=word",
		"ssh://git:word@example.com/tool",
		`text before "https://user:word@example.com/tool" and after`,
		`http:\\user:word@example.com\tool`,
		"tarball+https://user:word@[2001:db8::1]:8443/tool",
	} {
		if !HoldsLogin(address) {
			t.Errorf("%q: want a login", address)
		}
	}
	for _, address := range []string{
		"", "ripgrep", "org.example.App", "cask:python@3.12", "homebrew/core/openssl@3",
		"git@example.com:owner/tool.git",
		"ssh://git@example.com/owner/tool",
		"git+ssh://git@example.com:2222/owner/tool?ref=main&rev=0123456789abcdef0123456789abcdef01234567#default",
		"github:NixOS/nixpkgs/0123456789abcdef0123456789abcdef01234567?narHash=sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA%3D#legacyPackages.x86_64-linux.ripgrep^out",
		"https://example.com:8443/tool.tar.gz?dir=nix&submodules=1&lastModified=1",
		"https://example.com/@scope/tool",
		"https://[2001:db8::1]:8443/@scope/tool",
		"https://example.com/tool?token=",
		"https://example.com/tool?publicKey=word&keytype=ssh-ed25519",
		"nixpkgs#gnome-keyring", "nixpkgs#pass", "/home/example/key=word",
	} {
		if HoldsLogin(address) {
			t.Errorf("%q: want none", address)
		}
	}
}
