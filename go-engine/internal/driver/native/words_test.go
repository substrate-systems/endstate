// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"errors"
	"strings"
	"testing"
)

// Up to the next space, an address shows its host and nothing else. When the host is not certain,
// it shows none.
func TestSaidShowsOnlyTheHostOfAnAddress(t *testing.T) {
	for printed, want := range map[string]string{
		"https://mirror":                         "https://mirror",
		"https://mirror:8443":                    "https://mirror:8443",
		"https://mirror/":                        "https://mirror/...",
		"https://mirror#word":                    "https://mirror/...",
		"https://me:word@mirror/repo":            "https://mirror/...",
		"https://me:w@rd@mirror/repo":            "https://mirror/...",
		"https://mirror?user=me@word":            "https://...",
		"https://mirror/repo?user=me@word":       "https://...",
		"https://me:w/rd@mirror/repo":            "https://...",
		"https://me:w?rd@mirror/repo":            "https://...",
		"https://me:w#rd@mirror/repo":            "https://...",
		"https://me:word":                        "https://...",
		"https://mirror/it's/word":               "https://mirror/...",
		"https://mirror/a(b)/word":               "https://mirror/...",
		"https://mirror/a]word\"word":            "https://mirror/...",
		"https://mirror'word":                    "https://...",
		"https://me:w'rd@mirror/repo":            "https://mirror/...",
		"https://[2001:db8::1]/word":             "https://[2001:db8::1]/...",
		"https://[2001:db8::1]:8443/word":        "https://[2001:db8::1]:8443/...",
		"https://me:word@[2001:db8::1]:8443":     "https://[2001:db8::1]:8443",
		"https://[2001:db8::1]word":              "https://...",
		"(https://[2001:db8::1])":                "(https://[2001:db8::1])",
		"'https://mirror/word', then":            "'https://mirror/...', then",
		"[https://mirror]: 404":                  "[https://mirror]: 404",
		"https://a/word,https://me:word@b/":      "https://...",
		"mirror+http://me:word@mirror/word x@y":  "mirror+http://mirror/... x@y",
		"see https://mirror/word. Then ftp://b/": "see https://mirror/.... Then ftp://b/...",
	} {
		if got := hostOnly(printed); got != want {
			t.Errorf("%s: got %s, want %s", printed, got, want)
		}
	}
}

func TestSaidKeepsTheEndAndNoSignIn(t *testing.T) {
	failed := errors.New("exit status 1")
	for name, tc := range map[string]struct{ printed, want string }{
		"nothing":       {" \r\n", "exit status 1"},
		"blank lines":   {"\n one\r  \n\ntwo\n", "exit status 1. DNF5 says:\n one\ntwo"},
		"a long log":    {strings.Repeat("progress\n", 100) + "the reason", "exit status 1. DNF5 says:\n" + strings.Repeat("progress\n", 19) + "the reason"},
		"a sign-in":     {"No answer from ftp://name:w@rd@mirror/repo", "exit status 1. DNF5 says:\nNo answer from ftp://mirror/..."},
		"a token":       {"No answer from ftp://mirror:21/key-word/x86_64/, ftp://mirror?token=word [ftp://mirror]", "exit status 1. DNF5 says:\nNo answer from ftp://mirror:21/..., ftp://mirror/... [ftp://mirror]"},
		"whole lines":   {strings.Repeat("a", 3000) + "\n" + strings.Repeat("b", 3000), "exit status 1. DNF5 says:\n" + strings.Repeat("b", 3000)},
		"one long line": {strings.Repeat("é", 2500), "exit status 1. DNF5 says:\n" + strings.Repeat("é", 2000)},
	} {
		t.Run(name, func(t *testing.T) {
			err := Said("DNF5", failed, []byte(tc.printed))
			if err.Error() != tc.want || !errors.Is(err, failed) {
				t.Errorf("got %q", err)
			}
		})
	}
}

// Without the list of every repository, the person still reads which package is missing.
func TestAnUpdateFirstNamesTheMissingPackages(t *testing.T) {
	text := (&UpdateFirst{Missing: []string{"editor", "viewer"}}).Error()
	if !strings.Contains(text, "editor, viewer") || !strings.Contains(text, "the repository that does not answer") {
		t.Error(text)
	}
}
