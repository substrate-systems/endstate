// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

var electricBorder = desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}

// state names what the engine concludes about the user's copy of a file when a
// system directory holds a copy of the same file with the system content.
func state(tier int, content, system string) string {
	if system != "" && parse([]byte(system), tier, electricBorder.Group, electricBorder.Key).locks(systemCopy) {
		return "locked"
	}
	f := parse([]byte(content), tier, electricBorder.Group, electricBorder.Key)
	if f.locks(userCopy) {
		return "locked"
	}
	value, err := f.value(electricBorder)
	switch {
	case err != nil:
		return "unsupported"
	case !value.Present:
		return "absent"
	}
	return map[bool]string{true: "true", false: "false"}[*value.Value]
}

const borderKey = "ElectricBorderMaximize"

// classifierCase is one user file and what the engine must conclude from it.
// "unsupported" and "locked" are refusals: the engine may refuse a file KDE
// reads, but it must never state a value that KDE reads differently.
type classifierCase struct {
	name, content, want string
	tier                int
	// system is the content of a copy of the file in a system directory.
	system string
}

var classifierCases = func() []classifierCase {
	broken := strings.Repeat("no equals sign\n", parseErrorLimit)
	return []classifierCase{
		{"empty file", "", "absent", 6, ""},
		{"same key in another group", "[Other]\n" + borderKey + "=false\n", "absent", 6, ""},
		{"explicit false", "[Windows]\n" + borderKey + "=false\n", "false", 6, ""},
		{"explicit true with CRLF endings", "[Windows]\r\n" + borderKey + "=true\r\n", "true", 6, ""},
		{"space around key and value", "[Windows]\n  " + borderKey + " = false \n", "false", 6, ""},
		{"key in the default group", borderKey + "=false\n", "absent", 6, ""},
		{"hash comment", "[Windows]\n#" + borderKey + "=false\n", "absent", 6, ""},
		{"semicolon is not a comment", "[Windows]\n" + borderKey + "=false ; note\n", "unsupported", 6, ""},
		{"escaped group header", "[Wind\\x6fws]\n" + borderKey + "=false\n", "false", 6, ""},
		// KConfig drops a trailing backslash in a name, and joins a segment to the
		// name with 0x1d only when the name so far is not empty.
		{"group header that ends in a backslash", "[Windows\\]\n" + borderKey + "=false\n", "false", 6, ""},
		{"empty segment before the group", "[][Windows]\n" + borderKey + "=false\n", "false", 6, ""},
		{"nested group", "[Windows][Sub]\n" + borderKey + "=false\n", "absent", 6, ""},
		{"unterminated header keeps the previous group", "[Windows]\n[Broken\n" + borderKey + "=false\n", "false", 6, ""},
		{"byte order mark before the header", "\xef\xbb\xbf[Windows]\n" + borderKey + "=false\n", "absent", 6, ""},
		{"no-break space is not trimmed", "[Windows]\n" + borderKey + "=false \n", "unsupported", 6, ""},
		{"empty value", "[Windows]\n" + borderKey + "=\n", "unsupported", 6, ""},
		{"capitalised value", "[Windows]\n" + borderKey + "=True\n", "unsupported", 6, ""},
		{"key in another case", "[Windows]\nelectricbordermaximize=false\n", "absent", 6, ""},
		{"second entry", "[Windows]\n" + borderKey + "=false\n" + borderKey + "=true\n", "unsupported", 6, ""},
		{"locale variant", "[Windows]\n" + borderKey + "[de]=false\n", "unsupported", 6, ""},
		{"expansion marker", "[Windows]\n" + borderKey + "[$e]=false\n", "unsupported", 6, ""},
		{"deletion marker without a value", "[Windows]\n" + borderKey + "[$d]\n", "unsupported", 6, ""},
		{"key lock", "[Windows]\n" + borderKey + "[$i]=false\n", "locked", 6, ""},
		{"group lock", "[Windows][$i]\n" + borderKey + "=false\n", "locked", 6, ""},
		{"file lock", "[$i]\n[Windows]\n" + borderKey + "=false\n", "locked", 6, ""},
		{"escaped key in the group", "[Windows]\nOther\\sKey=1\n" + borderKey + "=false\n", "unsupported", 6, ""},
		{"entry after the KF6 parse limit", "[Windows]\n" + broken + borderKey + "=false\n", "unsupported", 6, ""},
		{"entry after the same lines in KF5", "[Windows]\n" + broken + borderKey + "=false\n", "false", 5, ""},
		{"entry before the KF6 parse limit", "[Windows]\n" + borderKey + "=false\n" + broken, "false", 6, ""},
		// The rows below are KF6's accounting. A missing "]" counts, so the entry is
		// out of reach. An unterminated header and a trailing backslash do not
		// count, so a system lock after them still outranks the user's value.
		{"entry after keys that miss their closing bracket", "[Windows]\n" + strings.Repeat("Foo[bar=1\n", parseErrorLimit) + borderKey + "=false\n", "unsupported", 6, ""},
		{"system lock after unterminated headers", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("[broken\n", parseErrorLimit) + "[Windows][$i]\n"},
		{"system lock after trailing backslashes", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("Path=C:\\\n", parseErrorLimit) + "[Windows][$i]\n"},
		{"entry after deletion markers with other options", "[Windows]\n" + strings.Repeat("Foo[$ed]\n", parseErrorLimit) + borderKey + "=false\n", "false", 6, ""},
		{"entry after unknown escape letters", "[Windows]\n" + strings.Repeat("Path=\\q\n", parseErrorLimit) + borderKey + "=false\n", "unsupported", 6, ""},
		// KConfig reads key blocks from the last "[" backward, so the "]" must follow
		// that "[". A deletion block ends the line before any other check.
		{"entry after keys whose first bracket never closes", "[Windows]\n" + strings.Repeat("Foo[a[b]=1\n", parseErrorLimit) + borderKey + "=false\n", "unsupported", 6, ""},
		{"entry after keys whose last bracket never closes", "[Windows]\n" + strings.Repeat("Foo[a]x[b=1\n", parseErrorLimit) + borderKey + "=false\n", "unsupported", 6, ""},
		{"system lock after deletion blocks inside a locale block", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("Foo[x[$d]\n", parseErrorLimit) + "[Windows][$i]\n"},
		{"system lock after hex escapes of non-hex bytes", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("Path=\\x\\q\n", parseErrorLimit) + "[Windows][$i]\n"},
		{"system lock after deletions with unknown escapes", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("Foo[$d]=\\q\n", parseErrorLimit) + "[Windows][$i]\n"},
		// KConfig keeps the space before a key block, so this names another key.
		{"space before an empty option block", "[Windows]\n" + borderKey + " [$]=false\n", "absent", 6, ""},
		// A reader skips the value of an entry in a locale it does not use, so only
		// the writer is sure to count its escape: it hides an entry, never a lock.
		{"system lock after unknown escapes in localized entries", "[Windows]\n" + borderKey + "=false\n", "locked", 6, strings.Repeat("Foo[de]=\\q\n", parseErrorLimit) + "[Windows][$i]\n"},
		{"entry after unknown escapes in localized entries", "[Windows]\n" + strings.Repeat("Foo[de]=\\q\n", parseErrorLimit) + borderKey + "=false\n", "unsupported", 6, ""},
	}
}()

// The classifier must read an entry as KDE does. A wrong "false" or "absent" is
// a value KDE ignores that Endstate reports as applied, or restores over.
func TestKConfigClassifiesUserEntry(t *testing.T) {
	for _, test := range classifierCases {
		t.Run(test.name, func(t *testing.T) {
			if got := state(test.tier, test.content, test.system); got != test.want {
				t.Fatalf("classified %q as %s, want %s", test.content, got, test.want)
			}
		})
	}
}

// A lock or a localized key in a file that KDE reads before the user's copy
// makes it ignore the user's value; the same localized key in the user's own
// copy is unsupported state instead.
func TestKConfigCascadeFileLocksTheUserValue(t *testing.T) {
	for _, test := range []struct {
		name    string
		kind    fileKind
		content string
		locked  bool
	}{
		{"lock on the file in a copy of the target file", systemCopy, "[$i]\n", true},
		{"lock on the file in kdeglobals that defines no group of the target", globalFile, "[$i]\n[General]\nx=1\n", false},
		{"lock on the file in kdeglobals that defines the group", globalFile, "[$i]\n[Windows]\nx=1\n", true},
		{"lock on the group in kdeglobals", globalFile, "[Windows][$i]\n", true},
		{"lock on the key in a copy of the target file", systemCopy, "[Windows]\nElectricBorderMaximize[$i]=true\n", true},
		{"lock on an escaped spelling of the key in a copy of the target file", systemCopy, "[Windows]\nElectricBorderMaxim\\x61ze[$i]=true\n", true},
		{"localized key in a copy of the target file", systemCopy, "[Windows]\nElectricBorderMaximize[de]=false\n", true},
		{"localized key in the user's copy", userCopy, "[Windows]\nElectricBorderMaximize[de]=false\n", false},
		{"plain key in a system file", systemCopy, "[Windows]\nElectricBorderMaximize=false\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parse([]byte(test.content), 6, "Windows", "ElectricBorderMaximize").locks(test.kind); got != test.locked {
				t.Fatalf("locks = %v, want %v", got, test.locked)
			}
		})
	}
}

// KConfig keeps the backslash of "\;" and "\," in a group name, so such a header
// names a different group than its unescaped text does.
func TestKConfigHeaderKeepsEscapedSeparators(t *testing.T) {
	data := []byte("[a\\;b]\nK=false\n")
	if got := len(parse(data, 6, "a;b", "K").entries); got != 0 {
		t.Fatalf("the header matched the unescaped group: %d entries", got)
	}
	if got := len(parse(data, 6, `a\;b`, "K").entries); got != 1 {
		t.Fatalf("the header did not keep its backslash: %d entries", got)
	}
}
