// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The value of a variable is text: a "$" or a "%" in it names nothing.
func TestAValueIsNotExpandedAgain(t *testing.T) {
	const home, windowsHome = "/home/a$ENDSTATE_TEST_BC", `C:\Users\a$ENDSTATE_TEST_BC`
	t.Setenv("ENDSTATE_TEST_BC", "wrong")
	t.Setenv("ENDSTATE_TEST_H", home)
	t.Setenv("ENDSTATE_TEST_W", windowsHome)
	t.Setenv("ENDSTATE_TEST_DOLLAR", "$ENDSTATE_TEST_BC")
	t.Setenv("ENDSTATE_TEST_PERCENT", "%ENDSTATE_TEST_BC%")
	t.Setenv("ENDSTATE_TEST_HALF", "50%")
	for _, test := range []struct{ goos, text, want string }{
		{"linux", "$ENDSTATE_TEST_H/x", home + "/x"},
		{"linux", "${ENDSTATE_TEST_H}/x", home + "/x"},
		{"darwin", "$ENDSTATE_TEST_DOLLAR/x", "$ENDSTATE_TEST_BC/x"},
		{"linux", "%ENDSTATE_TEST_H%/x", "%ENDSTATE_TEST_H%/x"},
		{"windows", `%ENDSTATE_TEST_W%\x`, windowsHome + `\x`},
		{"windows", `$ENDSTATE_TEST_W\x`, windowsHome + `\x`},
		{"windows", `${ENDSTATE_TEST_W}\x`, windowsHome + `\x`},
		{"windows", `%ENDSTATE_TEST_W%\$ENDSTATE_TEST_BC\%ENDSTATE_TEST_BC%`, windowsHome + `\wrong\wrong`},
		{"windows", `%ENDSTATE_TEST_PERCENT%\x`, `%ENDSTATE_TEST_BC%\x`},
		{"windows", `$ENDSTATE_TEST_PERCENT\x`, `%ENDSTATE_TEST_BC%\x`},
		{"windows", `$%ENDSTATE_TEST_BC%`, `$wrong`},
		{"windows", `%ENDSTATE_TEST_HALF%ENDSTATE_TEST_BC%`, `50%ENDSTATE_TEST_BC%`},
	} {
		if got := expandVariablesFor(test.goos, test.text, os.LookupEnv); got != test.want {
			t.Errorf("%s: %q gives %q, want %q", test.goos, test.text, got, test.want)
		}
	}
}

// What is no variable, and a variable without a value, mean what they meant before.
func TestTextAroundVariablesStays(t *testing.T) {
	t.Setenv("ENDSTATE_TEST_A", "value")
	for _, test := range []struct{ goos, text, want string }{
		{"linux", "a$", "a$"}, {"windows", "a$", "a$"},
		{"linux", "$/a", "$/a"}, {"windows", `$\a`, `$\a`},
		{"linux", "$$ENDSTATE_TEST_A", "ENDSTATE_TEST_A"}, {"windows", "$$ENDSTATE_TEST_A", "ENDSTATE_TEST_A"},
		{"linux", "**/~$*", "**/~"}, {"windows", `**\~$*`, `**\~`},
		{"linux", "$ENDSTATE_TEST_UNSET/a", "/a"}, {"windows", `$ENDSTATE_TEST_UNSET\a`, `\a`},
		{"windows", `%ENDSTATE_TEST_UNSET%\$ENDSTATE_TEST_A`, `%ENDSTATE_TEST_UNSET%\value`},
		{"windows", `%ENDSTATE_TEST_UNSET%ENDSTATE_TEST_A%`, `%ENDSTATE_TEST_UNSET%ENDSTATE_TEST_A%`},
		{"linux", "a/~/b", "a/~/b"}, {"windows", `a\~\b`, `a\~\b`}, {"linux", "~alice/a", "~alice/a"},
	} {
		if got := expandVariablesFor(test.goos, test.text, os.LookupEnv); got != test.want {
			t.Errorf("%s: %q gives %q, want %q", test.goos, test.text, got, test.want)
		}
	}

	// With values that hold no sign of a variable, one pass gives what two gave.
	parts := []string{"%ENDSTATE_TEST_A%", "$ENDSTATE_TEST_A", "${ENDSTATE_TEST_A}", "%ENDSTATE_TEST_UNSET%",
		"$ENDSTATE_TEST_UNSET", "$", "$$", "$1", "${}", "%", "%%", "50%", "~", "~alice", "name", "a b"}
	value := func(name string) string { return os.Getenv(name) }
	random := rand.New(rand.NewSource(1))
	for range 100_000 {
		var text []string
		for range random.Intn(6) {
			text = append(text, parts[random.Intn(len(parts))])
		}
		for goos, separator := range map[string]string{"linux": "/", "windows": `\`} {
			path := strings.Join(text, separator)
			want := Expand(expandEnvVarsFor(goos, path), value)
			if got := expandVariablesFor(goos, path, os.LookupEnv); got != want {
				t.Fatalf("%s: %q gives %q, want %q", goos, path, got, want)
			}
		}
	}
}

// Both forms count for one limit, and the text over it is not built.
func TestBothFormsOfVariablesCountForTheLimit(t *testing.T) {
	t.Setenv("ENDSTATE_TEST_A", strings.Repeat("a", 60))
	for _, goos := range []string{"linux", "windows"} {
		values := valueLimit{100}
		text := "$ENDSTATE_TEST_A"
		if goos == "windows" {
			text += "%ENDSTATE_TEST_A%"
		} else {
			text += "$ENDSTATE_TEST_A"
		}
		if got := expandVariablesFor(goos, text, values.lookup); values.left >= 0 || len(got) > 100 {
			t.Errorf("%s: %d bytes with %d left", goos, len(got), values.left)
		}
	}
}

func TestPathsAndPatternsTakeAValueOnce(t *testing.T) {
	home := filepath.Join(t.TempDir(), "a$ENDSTATE_TEST_BC")
	t.Setenv("ENDSTATE_TEST_BC", "wrong")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_TEST_H", home)
	want := home + "/x"
	for _, text := range []string{"$ENDSTATE_TEST_H/x", "${ENDSTATE_TEST_H}/x", "~/x"} {
		if got := ExpandPath(text); got != want {
			t.Errorf("ExpandPath(%q) = %q, want %q", text, got, want)
		}
		if got, ok := ExpandPathWithin(text, len(want)); got != want || !ok {
			t.Errorf("ExpandPathWithin(%q) = %q, %v", text, got, ok)
		}
		if _, ok := ExpandPathWithin(text, len(want)-1); ok {
			t.Errorf("ExpandPathWithin(%q) allows a path over the limit", text)
		}
		if got := filepath.ToSlash(ExpandPattern(text)); got != filepath.ToSlash(want) {
			t.Errorf("ExpandPattern(%q) = %q, want %q", text, got, want)
		}
	}
	t.Setenv("ENDSTATE_TEST_H", "/a[1]$ENDSTATE_TEST_BC")
	if got, want := ExpandPattern("$ENDSTATE_TEST_H/*"), "/a[[]1]$ENDSTATE_TEST_BC/*"; got != want {
		t.Errorf("ExpandPattern = %q, want %q", got, want)
	}
}
