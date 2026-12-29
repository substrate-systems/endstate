// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import "testing"

// The warning, the cut of a share and the look at the address of an app know the same names.
func TestTheNamesOfALoginAreOneList(t *testing.T) {
	for _, name := range []string{
		"password", "db_password", "passwd", "passphrase", "passcode", "pass", "pwd", "pw",
		"token", "access_token", "X-Amz-Security-Token", "secret", "client_secret", "signature", "sig", "jwt", "bearer",
		"api_key", "accessKey", "secret-key", "SharedAccessKey", "subscription-key", "private_key", "auth_key",
		"credential", "X-Amz-Credential", "credentials", "creds", "authorization",
	} {
		address := "https://kites.test/a?" + name + "=a1b2c3d4e5"
		if !HoldsLogin(address) || !SettingsHoldLogin(address) || !MayNameLogin(name) {
			t.Errorf("%s: %v, %v, %v", name, HoldsLogin(address), SettingsHoldLogin(address), MayNameLogin(name))
		}
	}
}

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
		"https://word@example.com/tool",
		"git+https://word@example.com:8443/owner/tool?ref=main#default",
		"HTTP://w%6Frd@example.com",
		"https://word@example.com/~words/tool", "https://word@example.com/a~word/tool",
		"https://word@example.com/tool?name=/word",
		`text before "tarball+https://word@example.com/tool.tar.gz" and after`,
		"https://example.com/tool.tar.gz?access_token=word",
		"https://example.com/tool.tar.gz?narHash=x&private-token=word#default",
		"https://example.com/tool.tar.gz?X-Amz-Signature=word",
		"https://example.com/tool.tar.gz?a=1;key=word",
		"https://example.com/tool.tar.gz?PASSWORD=word",
		"https://example.com/tool#access_token=word",
		"https://example.com/go?to=https%3A%2F%2Fuser%3Aword%40example.org%2F",
		"https://example.com/go?to=https%253A%252F%252Fuser%253Aword%2540example.org%252F",
		"git+https://user%25253Aword@example.com/tool#default",
		"https://example.com/%67hp_example/tool",
		"github:owner/tool?token=word",
		"ssh://git:word@example.com/tool",
		`text before "https://user:word@example.com/tool" and after`,
		`http:\\user:word@example.com\tool`,
		"tarball+https://user:word@[2001:db8::1]:8443/tool",
		"https:/user:word@example.com/tool", "https:user:word@example.com/tool", "git+https:/user:word@example.com/tool",
		"https://example.com/tool;token=word",
	} {
		if !HoldsLogin(address) {
			t.Errorf("%q: want a login", address)
		}
	}
	for _, address := range []string{
		"", "ripgrep", "org.example.App", "cask:python@3.12", "homebrew/core/openssl@3",
		"git@example.com:owner/tool.git",
		"ssh://git@example.com/owner/tool",
		"ssh://owner@example.com/tool",
		"https://git@example.com/owner/tool.git",
		"git+https://Owner@example.com/owner/tool#default",
		"https://owner@example.com/area/owner",
		"https://owner@example.com/scm/~Owner/tool.git", "https://owner@example.com/%7Eowner/tool",
		"https://@example.com/tool",
		"sftp://owner@example.com/tool", "//owner@example.com/tool",
		"git+ssh://git@example.com:2222/owner/tool?ref=main&rev=0123456789abcdef0123456789abcdef01234567#default",
		"github:NixOS/nixpkgs/0123456789abcdef0123456789abcdef01234567?narHash=sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA%3D#legacyPackages.x86_64-linux.ripgrep^out",
		"https://example.com:8443/tool.tar.gz?dir=nix&submodules=1&lastModified=1",
		"https://example.com/@scope/tool",
		"https://[2001:db8::1]:8443/@scope/tool",
		"https://example.com/tool?token=",
		"https://example.com/tool?publicKey=word&keytype=ssh-ed25519",
		"https:/example.com/tool", "https://example.com/tool;v=1",
		"nixpkgs#gnome-keyring", "nixpkgs#pass", "/home/example/key=word",
	} {
		if HoldsLogin(address) {
			t.Errorf("%q: want none", address)
		}
	}
}
