// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"errors"
	"strings"
	"testing"
)

func TestSaidKeepsTheEndAndNoSignIn(t *testing.T) {
	failed := errors.New("exit status 1")
	for name, tc := range map[string]struct{ printed, want string }{
		"nothing":       {" \r\n", "exit status 1"},
		"blank lines":   {"\n one\r  \n\ntwo\n", "exit status 1. DNF5 says:\n one\ntwo"},
		"a long log":    {strings.Repeat("progress\n", 100) + "the reason", "exit status 1. DNF5 says:\n" + strings.Repeat("progress\n", 19) + "the reason"},
		"a sign-in":     {"No answer from ftp://name:word@mirror/repo", "exit status 1. DNF5 says:\nNo answer from ftp://mirror/repo"},
		"one long line": {strings.Repeat("é", 1500), "exit status 1. DNF5 says:\n" + strings.Repeat("é", 1000)},
	} {
		t.Run(name, func(t *testing.T) {
			err := Said("DNF5", failed, []byte(tc.printed))
			if err.Error() != tc.want || !errors.Is(err, failed) {
				t.Errorf("got %q", err)
			}
		})
	}
}
