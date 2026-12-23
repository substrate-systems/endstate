// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The person's own PATH keeps each entry, its variables and its type, whatever its length.
func TestTheUserPathKeepsWhatItHas(t *testing.T) {
	name := fmt.Sprintf(`Software\Endstate PATH Test %d`, os.Getpid())
	previousKey, previousAnnounce := userEnvironmentKey, announceEnvironmentFn
	announced := 0
	userEnvironmentKey, announceEnvironmentFn = name, func() { announced++ }
	t.Cleanup(func() {
		userEnvironmentKey, announceEnvironmentFn = previousKey, previousAnnounce
		_ = registry.DeleteKey(registry.CURRENT_USER, name)
	})
	t.Setenv("PATH", `C:\OnlyThisProcess`)
	t.Setenv("ENDSTATE_PATH_TEST", `C:\Users\Someone`)

	const dir = `C:\Users\Someone\Endstate\bin`
	long := strings.Repeat(`C:\A folder with a long name;`, 100)
	full := strings.Repeat("x", longestUserPath-5)
	for title, test := range map[string]struct {
		kind       uint32 // 0 for no value
		path, want string
		added      bool
	}{
		"no PATH":             {0, "", dir, true},
		"an empty PATH":       {registry.EXPAND_SZ, "", dir, true},
		"a variable":          {registry.EXPAND_SZ, `%USERPROFILE%\bin`, `%USERPROFILE%\bin;` + dir, true},
		"a plain text":        {registry.SZ, `C:\Tools`, `C:\Tools;` + dir, true},
		"a semicolon at end":  {registry.EXPAND_SZ, `C:\Tools;`, `C:\Tools;` + dir, true},
		"more than setx has":  {registry.EXPAND_SZ, long + `C:\Last`, long + `C:\Last;` + dir, true},
		"there already":       {registry.EXPAND_SZ, `C:\Tools;c:\users\someone\endstate\BIN\;D:\x`, `C:\Tools;c:\users\someone\endstate\BIN\;D:\x`, false},
		"there by a variable": {registry.EXPAND_SZ, `%ENDSTATE_PATH_TEST%\Endstate\bin`, `%ENDSTATE_PATH_TEST%\Endstate\bin`, false},
		"a quoted entry":      {registry.EXPAND_SZ, `"C:\a;b";C:\Tools`, `"C:\a;b";C:\Tools;` + dir, true},
		"an open quote":       {registry.EXPAND_SZ, `C:\Tools;"C:\Program Files\App`, dir + `;C:\Tools;"C:\Program Files\App`, true},
		"a long script":       {registry.EXPAND_SZ, strings.Repeat("д", longestUserPath/2), strings.Repeat("д", longestUserPath/2) + ";" + dir, true},
		"no room":             {registry.EXPAND_SZ, full, full, false},
	} {
		t.Run(title, func(t *testing.T) {
			key, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			defer key.Close()
			_ = key.DeleteValue("Path")
			switch test.kind {
			case registry.SZ:
				err = key.SetStringValue("Path", test.path)
			case registry.EXPAND_SZ:
				err = key.SetExpandStringValue("Path", test.path)
			}
			if err != nil {
				t.Fatal(err)
			}
			announced = 0
			added, err := addToUserPath(dir)
			if added != test.added || (announced == 1) != test.added || (err != nil) != (title == "no room") {
				t.Errorf("added = %v, announced %d times, %v", added, announced, err)
			}
			got, kind, err := key.GetStringValue("Path")
			if err != nil || got != test.want {
				t.Errorf("PATH = %q, %v, want %q", got, err, test.want)
			}
			if kind != test.kind && (test.kind != 0 || kind != registry.EXPAND_SZ) {
				t.Errorf("type = %d", kind)
			}
			if again, err := addToUserPath(dir); again || (err != nil) != (title == "no room") {
				t.Errorf("a second time: added = %v, %v", again, err)
			}
		})
	}
}

// A PATH that is not a plain text is not Endstate's to write.
func TestAUserPathThatIsNoPlainTextStaysAsItIs(t *testing.T) {
	name := fmt.Sprintf(`Software\Endstate PATH Test %d`, os.Getpid())
	previous := userEnvironmentKey
	userEnvironmentKey = name
	key, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		userEnvironmentKey = previous
		_ = key.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, name)
	})
	set := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")
	valueName, _ := windows.UTF16PtrFromString("Path")
	for title, test := range map[string]struct {
		kind uint32
		data []byte
	}{
		"bytes":                 {registry.BINARY, []byte{1, 2, 3}},
		"more behind the text":  {registry.EXPAND_SZ, []byte{'a', 0, 0, 0, 'b', 0, 0, 0}},
		"half a surrogate pair": {registry.SZ, []byte{0x3d, 0xd8, 0, 0}},
	} {
		if code, _, _ := set.Call(uintptr(key), uintptr(unsafe.Pointer(valueName)), 0, uintptr(test.kind), uintptr(unsafe.Pointer(&test.data[0])), uintptr(len(test.data))); code != 0 {
			t.Fatalf("%s: RegSetValueExW gives %d", title, code)
		}
		if added, err := addToUserPath(`C:\Endstate`); added || err == nil {
			t.Errorf("%s: added = %v, %v", title, added, err)
		}
		data := make([]byte, 64)
		size, kind, err := key.GetValue("Path", data)
		if err != nil || kind != test.kind || !bytes.Equal(data[:size], test.data) {
			t.Errorf("%s: PATH = %v, %d, %v", title, data[:size], kind, err)
		}
	}
}
