// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commandpath

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

const list = string(os.PathListSeparator)

// put makes the program name in a new folder, and gives the folder.
func put(t *testing.T, name string) string {
	t.Helper()
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, name+".exe"), []byte("test program"), 0o755); err != nil {
		t.Fatal(err)
	}
	return folder
}

// registryHas stands for the variables of a new process. A name is "machine Path" or "person Path".
func registryHas(t *testing.T, values map[string]string) {
	t.Helper()
	original := ReadValue
	t.Cleanup(func() { ReadValue = original })
	ReadValue = func(key, name string) (registryvalue.Value, bool, bool, error) {
		whose := map[string]string{
			`HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`: "machine ",
			`HKCU\Environment`: "person ",
		}[key]
		if whose == "" {
			t.Errorf("read %s", key)
		}
		for known, text := range values {
			if !strings.EqualFold(known, whose+name) {
				continue
			}
			if text == "denied" {
				return registryvalue.Value{}, false, true, errors.New("access denied")
			}
			if plain, isPlain := strings.CutPrefix(text, "plain:"); isPlain {
				return registryvalue.Value{Type: "REG_SZ", Data: plain}, true, true, nil
			}
			return registryvalue.Value{Type: "REG_EXPAND_SZ", Data: text}, true, true, nil
		}
		return registryvalue.Value{}, false, true, nil
	}
}

func TestLook_FindsACommandThatCameAfterTheStart(t *testing.T) {
	old, tool, other := put(t, "old"), put(t, "tool"), put(t, "tool")
	if err := os.MkdirAll(filepath.Join(other, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", old)
	t.Setenv("PATHEXT", ".EXE")
	t.Setenv("EXAMPLE_HOME", old)
	t.Setenv("EXAMPLE_ONLY_HERE", tool)
	t.Setenv("USERNAME", filepath.Base(tool))
	for name, tc := range map[string]struct {
		values map[string]string
		want   string // the folder, or nothing
	}{
		"nowhere":                       {nil, ""},
		"for the person":                {map[string]string{"person Path": old + list + tool}, tool},
		"for the whole computer":        {map[string]string{"machine Path": tool}, tool},
		"the computer goes first":       {map[string]string{"machine Path": tool, "person Path": other}, tool},
		"one cannot be read":            {map[string]string{"machine Path": "denied", "person Path": tool}, tool},
		"none can be read":              {map[string]string{"machine Path": "denied", "person Path": "denied"}, ""},
		"a variable of this process":    {map[string]string{"person Path": "%EXAMPLE_ONLY_HERE%"}, tool},
		"a new variable":                {map[string]string{"person Path": "%Example_New%", "person EXAMPLE_NEW": tool}, tool},
		"a variable with another value": {map[string]string{"machine Path": "%EXAMPLE_HOME%", "machine EXAMPLE_HOME": tool}, tool},
		"the variable of the person":    {map[string]string{"person Path": "%EXAMPLE_NEW%", "person EXAMPLE_NEW": tool, "machine EXAMPLE_NEW": other}, tool},
		"a variable in a variable":      {map[string]string{"person Path": "%EXAMPLE_NEW%", "person EXAMPLE_NEW": "%EXAMPLE_ONLY_HERE%"}, tool},
		"a variable that names itself":  {map[string]string{"person Path": "%EXAMPLE_NEW%" + list + tool, "person EXAMPLE_NEW": "%EXAMPLE_NEW%"}, tool},
		"two variables in a circle": {map[string]string{"person Path": "%EXAMPLE_A%" + list + tool,
			"person EXAMPLE_A": "%EXAMPLE_B%%EXAMPLE_B%", "person EXAMPLE_B": "%EXAMPLE_A%%EXAMPLE_A%"}, tool},
		"an unknown variable": {map[string]string{"person Path": "%EXAMPLE_NOBODY%" + list + tool}, tool},
		// The value of the computer is the account of the system.
		"the name of the account": {map[string]string{"person Path": filepath.Join(filepath.Dir(tool), "%USERNAME%"), "machine USERNAME": "SYSTEM"}, tool},
		// Windows leaves the variables in such a text alone.
		"a text without variables": {map[string]string{"person Path": "plain:%EXAMPLE_ONLY_HERE%", "machine Path": "plain:" + old}, ""},
		"empty entries":            {map[string]string{"person Path": list + list + tool + list}, tool},
	} {
		t.Run(name, func(t *testing.T) {
			registryHas(t, tc.values)
			command := "tool"
			if runtime.GOOS != "windows" {
				command = "tool.exe" // only Windows tries the endings
			}
			got, err := Look(command)
			if tc.want == "" {
				if !errors.Is(err, exec.ErrNotFound) || got != "" {
					t.Errorf("Look = %q, %v", got, err)
				}
				return
			}
			if err != nil || filepath.Dir(got) != tc.want {
				t.Errorf("Look = %q, %v, want a program in %q", got, err, tc.want)
			}
		})
	}
}

// What the process finds by itself stays the answer, and a path is no name to look for in folders.
func TestLook_LeavesTheRestAsItIs(t *testing.T) {
	first, second := put(t, "tool"), put(t, "tool")
	t.Setenv("PATH", first)
	registryHas(t, map[string]string{"person Path": second})
	if got, err := Look("tool.exe"); err != nil || filepath.Dir(got) != first {
		t.Errorf("Look = %q, %v, want the program of this process in %q", got, err, first)
	}
	t.Setenv("PATH", "")
	for _, command := range []string{"", "./tool.exe", filepath.Join("..", filepath.Base(second), "tool.exe"), filepath.Join(second, "absent.exe")} {
		if got, err := Look(command); err == nil {
			t.Errorf("Look(%q) = %q", command, got)
		}
	}
	// A folder that is not absolute is one of the current folder, which is no place for programs.
	t.Chdir(filepath.Dir(second))
	registryHas(t, map[string]string{"person Path": filepath.Base(second)})
	if got, err := Look("tool.exe"); err == nil {
		t.Errorf("Look = %q from the current folder", got)
	}
}

// exec.LookPath does not find what an installer just brought to Windows. A new place uses Look, or stands
// here with its reason.
func TestEveryPlaceThatLooksForACommandIsKnown(t *testing.T) {
	known := map[string]string{
		"internal/commandpath/commandpath.go":    "Look itself",
		"internal/verifier/verifier.go":          "a validation run sees only its own PATH",
		"internal/bootstrap/chocolatey_setup.go": "Winget, before the setup; the command then runs by its name through the same PATH",
		"internal/schedule/windows.go":           "a program of Windows itself",
		"internal/bootstrap/nix_setup.go":        "Linux and macOS",
		"internal/commands/linux_lanes.go":       "Linux",
		"internal/desktopsettings/command.go":    "Linux",
		"internal/discovery/catalog_evidence.go": "Linux",
		"internal/discovery/runner.go":           "Linux",
		"internal/realizer/nix/nix.go":           "Linux and macOS",
		"internal/schedule/systemd_manager.go":   "Linux",
	}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if name := filepath.ToSlash(relative); err == nil && strings.Contains(string(text), "exec.LookPath") && known[name] == "" {
			t.Errorf("%s uses exec.LookPath", name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
