// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"fmt"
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

func integerTarget(min, max int64) desktopsettings.Target {
	return desktopsettings.Target{File: "kscreenlockerrc", Group: "Daemon", Key: "LockGrace", Type: "integer", Min: &min, Max: &max}
}

// An integer entry is read by its type grammar alone. A value outside the
// declared range still classifies, because a prior snapshot must record exactly
// what is stored, and a spelling KConfig would read differently is unsupported
// rather than normalized.
func TestKConfigClassifiesIntegerEntry(t *testing.T) {
	target := integerTarget(0, 3600)
	for _, test := range []struct{ name, content, want string }{
		{"empty file", "", "absent"},
		{"other key in the group", "[Daemon]\nTimeout=5\n", "absent"},
		{"zero", "[Daemon]\nLockGrace=0\n", "0"},
		{"in range", "[Daemon]\nLockGrace=300\n", "300"},
		{"space around key and value", "[Daemon]\n  LockGrace = 300 \n", "300"},
		{"CRLF endings", "[Daemon]\r\nLockGrace=300\r\n", "300"},
		{"largest 32-bit value", "[Daemon]\nLockGrace=2147483647\n", "2147483647"},
		{"smallest 32-bit value", "[Daemon]\nLockGrace=-2147483648\n", "-2147483648"},
		{"above the declared maximum", "[Daemon]\nLockGrace=99999\n", "99999"},
		{"below the declared minimum", "[Daemon]\nLockGrace=-5\n", "-5"},
		{"leading zero", "[Daemon]\nLockGrace=0300\n", "unsupported"},
		{"leading plus", "[Daemon]\nLockGrace=+5\n", "unsupported"},
		{"negative zero", "[Daemon]\nLockGrace=-0\n", "unsupported"},
		{"decimal point", "[Daemon]\nLockGrace=5.0\n", "unsupported"},
		{"fraction", "[Daemon]\nLockGrace=1.5\n", "unsupported"},
		{"exponent", "[Daemon]\nLockGrace=3e2\n", "unsupported"},
		{"hexadecimal", "[Daemon]\nLockGrace=0x12c\n", "unsupported"},
		{"digit group", "[Daemon]\nLockGrace=3 00\n", "unsupported"},
		{"empty value", "[Daemon]\nLockGrace=\n", "unsupported"},
		{"boolean spelling", "[Daemon]\nLockGrace=true\n", "unsupported"},
		{"one past 32 bits", "[Daemon]\nLockGrace=2147483648\n", "unsupported"},
		{"one below 32 bits", "[Daemon]\nLockGrace=-2147483649\n", "unsupported"},
		{"far past 32 bits", "[Daemon]\nLockGrace=99999999999999999999\n", "unsupported"},
		{"escaped digits", "[Daemon]\nLockGrace=3\\x30\n", "unsupported"},
		{"second entry", "[Daemon]\nLockGrace=1\nLockGrace=2\n", "unsupported"},
		{"locale variant", "[Daemon]\nLockGrace[de]=5\n", "unsupported"},
		{"expansion marker", "[Daemon]\nLockGrace[$e]=5\n", "unsupported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := parse([]byte(test.content), 6, target.Group, target.Key)
			value, err := f.value(target)
			got := "absent"
			switch {
			case err != nil:
				got = "unsupported"
			case value.Present:
				got = fmt.Sprint(*value.Integer)
			}
			if got != test.want {
				t.Fatalf("classified %q as %s, want %s", test.content, got, test.want)
			}
		})
	}
}

// A boolean target keeps its two spellings: a number is not a boolean.
func TestKConfigBooleanTargetRejectsNumbers(t *testing.T) {
	if got := state(6, "[Windows]\n"+borderKey+"=1\n", ""); got != "unsupported" {
		t.Fatalf("a number classified as %s for a boolean target", got)
	}
}

func nestedTarget(subgroups ...string) desktopsettings.Target {
	min, max := int64(0), int64(3600)
	return desktopsettings.Target{File: "powerdevilrc", Group: "AC", Subgroups: subgroups, Key: "TurnOffDisplayIdleTimeoutSec", Type: "integer", Min: &min, Max: &max}
}

const nestedKey = "TurnOffDisplayIdleTimeoutSec"

// A nested header names the target only when every segment matches, in order.
// The classifier joins segments as KConfig does, so a value in the parent, a
// sibling or another parent is never read as the target's, and a lock on the
// target's own group locks it while a lock on an ancestor does not.
func TestKConfigClassifiesNestedGroups(t *testing.T) {
	target := nestedTarget("Display")
	for _, test := range []struct {
		name, content, want string
		locked              bool
	}{
		{"nested entry", "[AC][Display]\n" + nestedKey + "=300\n", "300", false},
		{"same key in the parent group", "[AC]\n" + nestedKey + "=300\n", "absent", false},
		{"same key in a sibling group", "[AC][Brightness]\n" + nestedKey + "=300\n", "absent", false},
		{"same nested group under another parent", "[Battery][Display]\n" + nestedKey + "=300\n", "absent", false},
		{"same name as a top-level group", "[Display]\n" + nestedKey + "=300\n", "absent", false},
		{"deeper group", "[AC][Display][Deep]\n" + nestedKey + "=300\n", "absent", false},
		{"nested entry beside the parent's", "[AC]\n" + nestedKey + "=7\n[AC][Display]\n" + nestedKey + "=300\n", "300", false},
		{"escaped segment", "[AC][Disp\\x6cay]\n" + nestedKey + "=300\n", "300", false},
		{"parent entry after the nested header", "[AC][Display]\nOther=1\n[AC]\n" + nestedKey + "=300\n", "absent", false},
		{"second entry under a repeated header", "[AC][Display]\n" + nestedKey + "=1\n[AC][Display]\n" + nestedKey + "=2\n", "unsupported", false},
		{"lock on the target's own group", "[AC][Display][$i]\n" + nestedKey + "=300\n", "300", true},
		{"lock on the parent group", "[AC][$i]\n[AC][Display]\n" + nestedKey + "=300\n", "300", false},
		{"lock on a deeper group", "[AC][Display][Deep][$i]\n[AC][Display]\n" + nestedKey + "=300\n", "300", false},
		{"lock on the file", "[$i]\n[AC][Display]\n" + nestedKey + "=300\n", "300", true},
		{"key lock in the nested group", "[AC][Display]\n" + nestedKey + "[$i]=300\n", "unsupported", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := parse([]byte(test.content), 6, groupName(target), target.Key)
			value, err := f.value(target)
			got := "absent"
			switch {
			case err != nil:
				got = "unsupported"
			case value.Present:
				got = fmt.Sprint(*value.Integer)
			}
			if got != test.want || f.locks(userCopy) != test.locked {
				t.Fatalf("classified %q as %s locked=%v, want %s locked=%v", test.content, got, f.locks(userCopy), test.want, test.locked)
			}
		})
	}
}

func stringTarget(format string) desktopsettings.Target {
	return desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "TerminalService", Type: "string", Format: format}
}

// A string entry is read by the stored grammar alone, so what KConfig would
// decode or trim differently is unsupported, and a stored value outside the
// declared format still classifies: a prior snapshot records exactly what is there.
func TestKConfigClassifiesStringEntry(t *testing.T) {
	target := stringTarget("desktop-file-id")
	for _, test := range []struct{ name, content, want string }{
		{"empty file", "", "absent"},
		{"desktop file id", "[General]\nTerminalService=org.kde.konsole.desktop\n", "org.kde.konsole.desktop"},
		{"space around key and value", "[General]\n  TerminalService = konsole.desktop \n", "konsole.desktop"},
		{"space inside", "[General]\nTerminalService=my app.desktop\n", "my app.desktop"},
		{"stored text outside the format", "[General]\nTerminalService=/usr/bin/xterm -e\n", "/usr/bin/xterm -e"},
		{"longest value", "[General]\nTerminalService=" + strings.Repeat("a", 255) + "\n", strings.Repeat("a", 255)},
		{"one byte too long", "[General]\nTerminalService=" + strings.Repeat("a", 256) + "\n", "unsupported"},
		{"empty value", "[General]\nTerminalService=\n", "unsupported"},
		{"backslash", "[General]\nTerminalService=a\\sb\n", "unsupported"},
		{"escaped letters", "[General]\nTerminalService=\\x6bonsole\n", "unsupported"},
		{"tab inside", "[General]\nTerminalService=a\tb\n", "unsupported"},
		{"non-ASCII", "[General]\nTerminalService=caf\u00e9.desktop\n", "unsupported"},
		{"control character", "[General]\nTerminalService=a\x01b\n", "unsupported"},
		{"deletion marker", "[General]\nTerminalService[$d]\n", "unsupported"},
		{"deletion marker with a value", "[General]\nTerminalService[$d]=x.desktop\n", "unsupported"},
		{"locale variant", "[General]\nTerminalService[de]=x.desktop\n", "unsupported"},
		{"expansion marker", "[General]\nTerminalService[$e]=x.desktop\n", "unsupported"},
		{"second entry", "[General]\nTerminalService=a.desktop\nTerminalService=b.desktop\n", "unsupported"},
		{"same key in another group", "[Other]\nTerminalService=a.desktop\n", "absent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := parse([]byte(test.content), 6, groupName(target), target.Key)
			value, err := f.value(target)
			got := "absent"
			switch {
			case err != nil:
				got = "unsupported"
			case value.Present:
				got = *value.Text
			}
			if got != test.want {
				t.Fatalf("classified %q as %q, want %q", test.content, got, test.want)
			}
		})
	}
}
