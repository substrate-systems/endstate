// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestUserDirFor_IsOneFixedFolderOnEachSystem(t *testing.T) {
	for _, tt := range []struct{ goos, home, localAppData, want string }{
		{"windows", `C:\Users\someone`, `D:\Local`, `D:\Local\Endstate`},
		{"windows", `C:\Users\someone`, "", `C:\Users\someone\AppData\Local\Endstate`},
		{"darwin", "/Users/someone", "", "/Users/someone/.local/share/endstate"},
		{"linux", "/home/someone", `C:\ignored`, "/home/someone/.local/share/endstate"},
	} {
		if got := userDirFor(tt.goos, tt.home, tt.localAppData); got != tt.want {
			t.Errorf("userDirFor(%s, %q) = %q, want %q", tt.goos, tt.localAppData, got, tt.want)
		}
	}
}

// A terminal, the app and the scheduler start the engine with different variables.
// Their runs must still find the same files.
func TestUserDir_NoSettingMovesIt(t *testing.T) {
	home := t.TempDir()
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home, "LOCALAPPDATA": ""} {
		t.Setenv(name, value)
	}
	variables := []string{"ENDSTATE_STATE_ROOT", "ENDSTATE_ROOT", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"}
	for _, name := range variables {
		t.Setenv(name, "")
	}
	want := UserDir()
	if want == "" {
		t.Fatal("no folder")
	}
	for _, name := range variables {
		t.Setenv(name, t.TempDir())
		if got := UserDir(); got != want {
			t.Errorf("%s moves the folder from %q to %q", name, want, got)
		}
	}
}
