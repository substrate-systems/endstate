// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package terminal

import "testing"

func TestClean(t *testing.T) {
	for text, want := range map[string]string{
		"Demo ÄÖ 日本 😀\n\tnext":            "Demo ÄÖ 日本 😀\n\tnext",
		"a\x1b[31mb\x07\x7f\rc":           "a\uFFFD[31mb\uFFFD\uFFFD\uFFFDc",
		"a\u009bb\u202ec\u2066d\x00":      "a\uFFFDb\uFFFDc\uFFFDd\uFFFD",
		"a raw byte \x9b is no character": "a raw byte \uFFFD is no character",
	} {
		if got := Clean(text); got != want {
			t.Errorf("Clean(%q) = %q, want %q", text, got, want)
		}
	}
}
