// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// disposableKeyName gives a name that no other key has. After the test, no key with it is left directly
// under the hive or in Software, also none that a revert put beside it.
func disposableKeyName(t *testing.T) string {
	t.Helper()
	name := fmt.Sprintf("EndstateTest-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		for _, key := range keysWithName(t, name) {
			_ = exec.Command("reg", "delete", `HKCU\`+key, "/f").Run()
		}
	})
	return name
}

func keysWithName(t *testing.T, name string) (found []string) {
	t.Helper()
	for _, parent := range []string{"", "Software"} {
		for _, child := range keysIn(t, parent) {
			if strings.Contains(child, name) {
				found = append(found, strings.TrimPrefix(parent+`\`+child, `\`))
			}
		}
	}
	return found
}

func keysIn(t *testing.T, parent string) []string {
	t.Helper()
	key, err := registry.OpenKey(registry.CURRENT_USER, parent, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		t.Fatal(err)
	}
	children, err := key.ReadSubKeyNames(-1)
	_ = key.Close()
	if err != nil {
		t.Fatal(err)
	}
	return children
}

func nativeKeyDigest(t *testing.T, key string) durableLegacyRevertState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key.reg")
	if output, err := exec.Command("reg", "export", `HKCU\`+key, path, "/y").CombinedOutput(); err != nil {
		t.Fatalf("export %s: %v: %s", key, err, output)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return digestDurableRegistryExport(data)
}

// Windows itself restores a disposable key, puts it back and compares it: directly under the hive, where
// a rename has the hive as its parent, in other spellings, and with the longest name that fits.
func TestWindowsPutsAKeyBackWhereverItLies(t *testing.T) {
	for name, place := range map[string]func(string) (target, key string){
		"directly under the hive":   func(name string) (string, string) { return `HKCU\` + name, name },
		"the other name, backslash": func(name string) (string, string) { return `HKEY_CURRENT_USER\` + name + `\`, name },
		"a slash":                   func(name string) (string, string) { return `HKCU\Software/` + name, `Software\` + name },
		"214 characters": func(name string) (string, string) {
			name += strings.Repeat("n", 214-len(name))
			return `HKCU\Software\` + name, `Software\` + name
		},
		"a path of 255 characters": func(name string) (string, string) {
			key := `Software\` + name + strings.Repeat("p", 100) + `\`
			key += strings.Repeat("n", 255-len(`HKEY_CURRENT_USER\`+key))
			return `HKCU\` + key, key
		},
	} {
		for _, existed := range []bool{true, false} {
			for _, stops := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, earlier key: %v, a revert stops: %v", name, existed, stops), func(t *testing.T) {
					target, key := place(disposableKeyName(t))
					var before durableLegacyRevertState
					if existed {
						path := filepath.Join(t.TempDir(), "before.reg")
						if err := os.WriteFile(path, registryTestFile(registryTestExport(key, "before")), 0o600); err != nil {
							t.Fatal(err)
						}
						if output, err := exec.Command("reg", "import", path).CombinedOutput(); err != nil {
							t.Fatalf("import: %v: %s", err, output)
						}
						before = nativeKeyDigest(t, key)
					}
					var journals []*Journal
					for _, value := range []string{"one", "two"} {
						preview := restoreKey(t, target, key, value, true)
						result := restoreKey(t, target, key, value, false)
						if preview.Status != "restored" || result.Status != "restored" {
							t.Fatalf("preview = %+v, restore = %+v", preview, result)
						}
						journals = append(journals, &Journal{Entries: []JournalEntry{NewJournalEntry(*result)}})
					}
					for index := len(journals) - 1; index >= 0; index-- {
						workRoot := t.TempDir()
						if stops {
							checkpoint := durableRevertCheckpoint
							durableRevertCheckpoint = func(string, int) error { return errors.New("simulated stop") }
							_, err := RunRevertDurable(journals[index], "", workRoot)
							durableRevertCheckpoint = checkpoint
							if err == nil {
								t.Fatal("the revert did not stop")
							}
						}
						want := "reverted"
						if index == 0 && !existed {
							want = "deleted"
						}
						results, err := RunRevertDurable(journals[index], "", workRoot)
						if err != nil || len(results) != 1 || results[0].Action != want {
							t.Fatalf("revert %d = %+v, %v, want %s", index, results, err, want)
						}
					}
					// The restore made the parent of a deep key, which stays.
					if parent := filepath.Dir(key); filepath.Base(parent) != "Software" && parent != "." {
						children := keysIn(t, parent)
						if existed && !slices.Equal(children, []string{filepath.Base(key)}) || !existed && len(children) != 0 ||
							existed && nativeKeyDigest(t, key) != before {
							t.Errorf("the parent has %q, or the key differs from the earlier one", children)
						}
						return
					}
					left := keysWithName(t, filepath.Base(key))
					if existed && (len(left) != 1 || nativeKeyDigest(t, key) != before) || !existed && len(left) != 0 {
						t.Errorf("the registry has %q, or the key differs from the earlier one", left)
					}
				})
			}
		}
	}
}

// reg.exe writes a line feed of a text as a return and a line feed, and each other character as it is.
// So the copy has each character of the text. A key in which only one line of a text differs is not the
// earlier one, and the revert puts each character back.
func TestWindowsPutsBackEveryCharacterOfAText(t *testing.T) {
	for _, texts := range [][2]string{
		{"[a]\r\n; one\r\n\r\n  b  \r\nc", "[a]\r\n; two\r\n\r\n  b  \r\nc"},
		{"[a]\r\n; one\r\n\r\n  b  \r\nc", "[a]\r\n; one\r\nb\r\nc"},
		{"[a]\n; one\n\n  b  \nc\n", "[a]\n\n  b  \nc\n"},
		{"[a]\r; one\rb \r", "[a]\r; one\rb"},
	} {
		t.Run(fmt.Sprintf("%q", texts), func(t *testing.T) {
			key := `Software\` + disposableKeyName(t)
			opened := func() registry.Key {
				t.Helper()
				made, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
				if err != nil {
					t.Fatal(err)
				}
				return made
			}
			write := func(text string) {
				t.Helper()
				made := opened()
				defer made.Close()
				if err := made.SetStringValue("Text", text); err != nil {
					t.Fatal(err)
				}
			}
			write(texts[0])
			result := restoreKey(t, `HKCU\`+key, key, "after", false)
			if result.Status != "restored" {
				t.Fatalf("restore = %+v", result)
			}
			if output, err := exec.Command("reg", "delete", `HKCU\`+key, "/f").CombinedOutput(); err != nil {
				t.Fatalf("delete: %v: %s", err, output)
			}
			write(texts[1])
			results, err := RunRevertDurable(&Journal{Entries: []JournalEntry{NewJournalEntry(*result)}}, "", t.TempDir())
			if err != nil || len(results) != 1 || results[0].Action != "reverted" || results[0].Unchanged || len(results[0].MovedAside) != 0 {
				t.Fatalf("revert = %+v, %v", results, err)
			}
			made := opened()
			defer made.Close()
			if got, _, err := made.GetStringValue("Text"); err != nil || got != texts[0] {
				t.Errorf("the text is %q, %v, want %q", got, err, texts[0])
			}
		})
	}
}

// A target that a restore refuses is refused before Windows has any part of it.
func TestWindowsHasNothingOfARefusedTarget(t *testing.T) {
	name := disposableKeyName(t)
	for _, target := range []string{
		`HKCU:\Software\` + name, `HKCU:/Software/` + name, `HKCU/Software/` + name, `HKCU/Software\` + name,
		`HKEY_CURRENT_USER/Software/` + name, `HKEY_CURRENT_USER:\Software\` + name, `HKCU/` + name, `HKCU:\` + name,
	} {
		_, key, _ := registryfile.SplitKey(target)
		for _, preview := range []bool{true, false} {
			if result := restoreKey(t, target, key, "after", preview); result.Status != "failed" {
				t.Errorf("%s, preview %v: %+v", target, preview, result)
			}
		}
		if found := keysWithName(t, name); len(found) != 0 {
			t.Fatalf("%s: Windows has %q", target, found)
		}
	}
	for _, target := range []string{`HKCU\Software`, `HKCU\Software\Classes`} {
		if result := restoreKey(t, target, strings.TrimPrefix(target, `HKCU\`), "after", true); result.Status != "failed" {
			t.Errorf("%s: %+v", target, result)
		}
	}
}

// A registry-set keeps its own reading of a target. Whatever it writes directly under the hive or in
// another spelling, a revert puts back.
func TestWindowsPutsAValueBackInEachSpelling(t *testing.T) {
	name := disposableKeyName(t)
	for _, spelled := range []string{
		`HKCU\` + name, `hkey_current_user\` + name, `HKCU\` + name + `\`, `HKCU\Software/` + name, `HKCU\Software\` + name,
	} {
		for _, prior := range []string{"", "before"} {
			options := RestoreOptions{BackupDir: t.TempDir()}
			entry := RestoreAction{Type: "registry-set", Key: spelled, ValueName: "Mode", ValueType: "REG_SZ", Data: "before"}
			if prior != "" {
				if result, err := RestoreRegistrySet(entry, options); err != nil || result.Status != "restored" && !strings.HasSuffix(spelled, `\`) {
					t.Fatalf("%s: first value = %+v, %v", spelled, result, err)
				}
			}
			entry.Data = "after"
			result, err := RestoreRegistrySet(entry, options)
			if strings.HasSuffix(spelled, `\`) && err == nil && result.Status == "failed" {
				continue // Windows does not take it
			}
			if err != nil || result.Status != "restored" {
				t.Fatalf("%s: restore = %+v, %v", spelled, result, err)
			}
			journal := &Journal{Entries: []JournalEntry{NewJournalEntry(*result)}}
			if results, err := RunRevertDurable(journal, "", t.TempDir()); err != nil || len(results) != 1 {
				t.Fatalf("%s: revert = %+v, %v", spelled, results, err)
			}
			existed, _, data, _, err := registrySetReadNative(spelled, "Mode")
			if err != nil || existed != (prior != "") || data != prior {
				t.Errorf("%s: value = %q, found %v, %v, want %q", spelled, data, existed, err, prior)
			}
			if prior != "" {
				if err := registrySetDeleteNative(spelled, "Mode"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// Windows takes a name of 255 characters, which reg.exe leaves out of the copy of the key above it, and a
// path far longer than the one that reg.exe exports by itself. A key that has such keys below it comes back with all of them, or
// the restore and its preview refuse it.
func TestWindowsPutsBackTheLongKeysBelowATarget(t *testing.T) {
	for name, below := range map[string]string{
		"254 characters": strings.Repeat("c", 254),
		"255 characters": strings.Repeat("c", 255),
		"a deep path":    strings.Repeat(strings.Repeat("d", 200)+`\`, 9) + "last",
	} {
		t.Run(name, func(t *testing.T) {
			key := `Software\` + disposableKeyName(t)
			made, _, err := registry.CreateKey(registry.CURRENT_USER, key+`\`+below, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(made.SetStringValue("Mode", "before"), made.Close()); err != nil {
				t.Fatal(err)
			}
			preview := restoreKey(t, `HKCU\`+key, key, "after", true)
			result := restoreKey(t, `HKCU\`+key, key, "after", false)
			if preview.Status != result.Status {
				t.Errorf("preview = %+v, restore = %+v", preview, result)
			}
			if want := map[bool]string{true: "failed", false: "restored"}[name == "255 characters"]; result.Status != want {
				t.Errorf("restore = %+v, want %s", result, want)
			}
			if result.Status == "restored" {
				results, err := RunRevertDurable(&Journal{Entries: []JournalEntry{NewJournalEntry(*result)}}, "", t.TempDir())
				if err != nil || len(results) != 1 || results[0].Action != "reverted" {
					t.Fatalf("revert = %+v, %v", results, err)
				}
			}
			kept, err := registry.OpenKey(registry.CURRENT_USER, key+`\`+below, registry.QUERY_VALUE)
			if err != nil {
				t.Fatalf("the key below the target is gone: %v", err)
			}
			defer kept.Close()
			if got, _, err := kept.GetStringValue("Mode"); err != nil || got != "before" {
				t.Errorf("the value below the target is %q, %v", got, err)
			}
			if children := keysIn(t, key); len(children) != 1 {
				t.Errorf("the target has %d keys, want the earlier one", len(children))
			}
		})
	}
}

// Windows itself copies a key whose names reg.exe writes in a special way, so the check of the copy knows
// how each of them is written.
func TestWindowsCopiesAKeyWithEachName(t *testing.T) {
	for _, name := range []string{
		"[a]", "a]", `"a"`, "=", "@", ";a", "a\nb", "a\r\nb", "a\rb", "a\tb", "é", "İ", "\U0001f600", "\xed\xa0\x80", "a/b", " a ", "%s",
	} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			key := disposableKeyName(t)
			below, _, err := registry.CreateKey(registry.CURRENT_USER, key+`\`+name, registry.ALL_ACCESS)
			if err != nil {
				t.Skipf("Windows takes no key of this name: %v", err)
			}
			err = errors.Join(below.SetStringValue(name, "a"), below.SetStringValue("", "b"), below.SetStringValue("Mode", "c"))
			if err := errors.Join(err, below.Close()); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "copy.reg")
			if err := registryImportExportNative(registryfile.RecordedPlace(`HKCU\`+key), path); err != nil {
				data, _ := os.ReadFile(path)
				t.Errorf("export: %v, the copy is %x", err, data)
			}
		})
	}
}

// An app can make a key since the restore that reg.exe leaves out. A revert then changes nothing, and
// goes on once that key is gone.
func TestWindowsRevertsNoKeyWhoseCopyLacksAKey(t *testing.T) {
	key := `Software\` + disposableKeyName(t)
	target, long := `HKCU\`+key, key+`\`+strings.Repeat("c", 255)
	for _, value := range []string{"before", "after"} {
		if result := restoreKey(t, target, key, value, false); result.Status != "restored" {
			t.Fatalf("restore %s = %+v", value, result)
		} else if value == "after" {
			made, _, err := registry.CreateKey(registry.CURRENT_USER, long, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			_ = made.Close()
			journal, workRoot := &Journal{Entries: []JournalEntry{NewJournalEntry(*result)}}, t.TempDir()
			before := nativeKeyDigest(t, key)
			if results, err := RunRevertDurable(journal, "", workRoot); err == nil {
				t.Fatalf("revert = %+v, want an error", results)
			}
			if nativeKeyDigest(t, key) != before {
				t.Error("the revert changed the key")
			}
			if err := registry.DeleteKey(registry.CURRENT_USER, long); err != nil {
				t.Fatalf("the key that reg.exe leaves out is gone: %v", err)
			}
			if results, err := RunRevertDurable(journal, "", workRoot); err != nil || len(results) != 1 || results[0].Action != "reverted" {
				t.Fatalf("the next revert = %+v, %v", results, err)
			}
		}
	}
}

// An app can write bytes that do not fit the type of a value. A revert gives back each byte, and a
// zero after a text or a list that has none.
func TestWindowsPutsBackBytesThatDoNotFitTheirType(t *testing.T) {
	wide := func(units ...uint16) (data []byte) {
		for _, unit := range units {
			data = append(data, byte(unit), byte(unit>>8))
		}
		return data
	}
	write := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")
	for name, value := range map[string]struct {
		kind uint32
		data []byte
	}{
		"a text without an end":           {registry.SZ, wide('a', 'b')},
		"a text that goes on":             {registry.SZ, wide('a', 0, 'b', 0)},
		"a text that goes on, no end":     {registry.SZ, wide('a', 0, 'b')},
		"a text to expand without an end": {registry.EXPAND_SZ, wide('%', 'a')},
		"a text with two ends":            {registry.SZ, wide('a', 0, 0)},
		"a text of no bytes":              {registry.SZ, nil},
		"a text of an odd length":         {registry.SZ, append(wide('a', 0), 'b')},
		"a text to expand that goes on":   {registry.EXPAND_SZ, wide('%', 'a', '%', 0, 'b', 0)},
		"a list without an end":           {registry.MULTI_SZ, wide('a', 0, 'b')},
		"a list that goes on":             {registry.MULTI_SZ, wide('a', 0, 0, 'b', 0, 0)},
		"a number of three bytes":         {registry.DWORD, []byte{1, 2, 3}},
		"a number of five bytes":          {registry.DWORD, []byte{1, 2, 3, 4, 5}},
		"a number of no bytes":            {registry.DWORD, nil},
		"a long number of three bytes":    {registry.QWORD, []byte{1, 2, 3}},
		"a type that Windows has no name": {0x20, []byte{1, 2, 3}},
	} {
		t.Run(name, func(t *testing.T) {
			key := `Software\` + disposableKeyName(t)
			made, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			pointer, _ := windows.UTF16PtrFromString("Value")
			// Windows adds a zero to a text without one when memory has it there.
			memory := append(slices.Clone(value.data), 'x', 'x')
			data := unsafe.Pointer(&memory[0])
			code, _, _ := write.Call(uintptr(made), uintptr(unsafe.Pointer(pointer)), 0, uintptr(value.kind), uintptr(data), uintptr(len(value.data)))
			_ = made.Close()
			if code != 0 {
				t.Fatalf("write the value: %v", syscall.Errno(code))
			}
			holds := func(when string, data []byte) {
				t.Helper()
				opened, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
				if err != nil {
					t.Fatalf("%s: %v", when, err)
				}
				defer opened.Close()
				got := make([]byte, 64)
				size, kind, err := opened.GetValue("Value", got)
				if err != nil || kind != value.kind || !bytes.Equal(got[:size], data) {
					t.Errorf("%s: the value has type %d and the bytes %x, %v, want type %d and %x", when, kind, got[:size], err, value.kind, data)
				}
			}
			holds("before the restore", value.data)
			result := restoreKey(t, `HKCU\`+key, key, "after", false)
			if result.Status != "restored" {
				t.Fatalf("the restore is refused: %s", result.Error)
			}
			if results, err := RunRevertDurable(&Journal{Entries: []JournalEntry{NewJournalEntry(*result)}}, "", t.TempDir()); err != nil || len(results) != 1 || results[0].Action != "reverted" {
				copied, _ := os.ReadFile(result.BackupPath)
				t.Fatalf("revert = %+v, %v, the copy is %q", results, err, copied)
			}
			want := value.data
			if strings.HasSuffix(name, " end") {
				want = append(slices.Clone(want), 0, 0)
			}
			holds("after the revert", want)
		})
	}
}
