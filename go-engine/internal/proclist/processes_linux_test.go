// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package proclist

import "testing"

func TestParseStat(t *testing.T) {
	const rest = " 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 987654 0 0 0"
	for name, tc := range map[string]struct {
		stat string
		want Process
		runs bool
	}{
		"a name with brackets": {"42 (a) b) S 7" + rest, Process{ID: 42, Parent: 7, Born: 987654, Name: "a) b"}, true},
		"it has ended":         {"42 (tool) Z 7" + rest, Process{}, false},
		"cut off":              {"42 (tool) S 7", Process{}, false},
		"no text":              {"", Process{}, false},
	} {
		if got, runs := parseStat(42, tc.stat); got != tc.want || runs != tc.runs {
			t.Errorf("%s: %+v, %v; want %+v", name, got, runs, tc.want)
		}
	}
}
