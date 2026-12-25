// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The record of an earlier value is its text. A value that has more is left alone, also when it is looked at.
func TestAPreferenceWithMoreThanItsTextStaysAsItIs(t *testing.T) {
	name := fmt.Sprintf(`Software\Endstate Preference Test %d`, os.Getpid())
	key, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = key.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, name)
	})
	set := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")
	store := func(text string) {
		var data []byte
		for _, unit := range utf16.Encode([]rune(text)) {
			data = binary.LittleEndian.AppendUint16(data, unit)
		}
		value, _ := windows.UTF16PtrFromString("Mode")
		if code, _, _ := set.Call(uintptr(key), uintptr(unsafe.Pointer(value)), 0, registry.SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))); code != 0 {
			t.Fatalf("RegSetValueExW gives %d", code)
		}
	}
	target := modules.SettingTarget{Format: "registry-string", RegistryKey: `HKCU\` + name, Key: "Mode"}
	for text, whole := range map[string]bool{"a\x00": true, "a": true, "a\x00\x00": true, "a\x00b\x00": false} {
		store(text)
		if _, _, _, err := readPreference(target.RegistryKey, target.Key); (err == nil) != whole || !whole && !errors.Is(err, errUnsupportedValue) {
			t.Errorf("%q: read gives %v", text, err)
		}
		if err := writeRegistry(target, "REG_SZ", json.RawMessage("a"), json.RawMessage("b")); (err == nil) != whole {
			t.Errorf("%q: write gives %v", text, err)
		}
		want := text
		if whole {
			want = "b\x00"
		}
		data := make([]byte, 64)
		size, _, err := key.GetValue("Mode", data)
		if err != nil || size != 2*len(want) {
			t.Errorf("%q: the value has %d bytes, %v", text, size, err)
		}
	}
}
