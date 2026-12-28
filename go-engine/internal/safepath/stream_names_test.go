// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import "testing"

// A check that compares places does not see that two spellings are one file. So no writer takes the second
// one, and a name with a ":" stays a name where it is one.
func TestASpellingOfAStreamIsRefused(t *testing.T) {
	for _, test := range []struct {
		path             string
		windows, refused bool
	}{
		{`C:\Users\a\file.json::$DATA`, true, true},
		{`C:\Users\a\folder::$INDEX_ALLOCATION\file.json`, true, true},
		{`C:\Users\a\folder:$I30:$INDEX_ALLOCATION\file.json`, true, true},
		{`C:\Users\a\file.json:note`, true, true},
		{`C:/Users/a/file.json:note`, true, true},
		{`\\?\C:\Users\a\file.json:note`, true, true},
		{`\\server\share\file.json::$data`, true, true},
		{`C:\Users\a\file.json`, true, false},
		{`\\?\C:\Users\a\file.json`, true, false},
		{`\\server\share\file.json`, true, false},
		{`C:\`, true, false},
		{"/home/a/file.json::$DATA", false, true},
		{"/home/a/folder::$INDEX_ALLOCATION/file.json", false, true},
		{"/home/a/12:30.json", false, false},
		{"/home/a/$a:b", false, false},
		{"/home/a/file.json", false, false},
	} {
		if err := refuseStream(test.path, test.windows); (err != nil) != test.refused {
			t.Errorf("%s on Windows %v: %v, want it refused %v", test.path, test.windows, err, test.refused)
		}
	}
}
