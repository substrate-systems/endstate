// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"testing"
)

// inventedHome gives a test folders of its own in place of those of the person.
func inventedHome(t *testing.T) {
	t.Helper()
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "ENDSTATE_ROOT", "ENDSTATE_STATE_ROOT"} {
		t.Setenv(name, t.TempDir())
	}
}

func write(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
