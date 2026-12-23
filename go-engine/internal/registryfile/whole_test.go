// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// An export passes only with each key and value that Windows lists, whatever their names are. The same
// name stands in many keys here, so a name that is found in another key does not count.
func TestCheckWholeMissesNothing(t *testing.T) {
	names := []string{
		"a", "A b", "[a]", "a]", `"a"`, "=", "@", ";a", "a\nb", "a\r\nb", "é", "\U0001f600", "\xed\xa0\x80",
		"HKEY_CURRENT_USER", strings.Repeat("n", 255), "a/b", "%s", " a",
	}
	type item struct{ below, line string }
	const key = `HKCU\Software\Vendor\App`
	for seed := range uint64(400) {
		random := rand.New(rand.NewPCG(seed, 1))
		listed, items := map[string][]string{}, []item{}
		var add func(below string, depth int)
		add = func(below string, depth int) {
			listed[below] = nil
			items = append(items, item{below, "\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App" + strings.ReplaceAll(below, "\n", "\r\n") + "]\r\n"})
			values := append([]string{""}, names...)
			random.Shuffle(len(values), func(a, b int) { values[a], values[b] = values[b], values[a] })
			for _, name := range values[:random.IntN(4)] {
				listed[below] = append(listed[below], name)
				written := `@="v"`
				if name != "" {
					written = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(name) + `"="v"`
				}
				items = append(items, item{below, written + "\r\n"})
			}
			for _, index := range random.Perm(len(names))[:random.IntN(3)] {
				if depth < 3 {
					add(below+`\`+names[index], depth+1)
				}
			}
		}
		add("", 0)
		export := func(without int) []byte {
			text := registryHeader + "\r\n"
			for index, item := range items {
				if index != without {
					text += item.line
				}
			}
			return encodeFile(text)
		}
		if err := CheckWhole(export(-1), key, listed); err != nil {
			t.Fatalf("seed %d: the whole copy: %v", seed, err)
		}
		for index, item := range items {
			if CheckWhole(export(index), key, listed) == nil {
				t.Fatalf("seed %d: the copy lacks %q of %q and passes", seed, item.line, item.below)
			}
		}
	}
}

// Windows keeps no order of its own, so a list in another order passes too.
func TestCheckWholeTakesEachOrder(t *testing.T) {
	export := encodeFile(registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\A]\r\n\"one\"=\"1\"\r\n@=\"2\"\r\n\"three\"=\"3\"\r\n")
	listed := []string{"three", "", "one"}
	for range 3 {
		if err := CheckWhole(export, `HKCU\a`, map[string][]string{"": slices.Clone(listed)}); err != nil {
			t.Error(err)
		}
		listed = append(listed[1:], listed[0])
	}
}

// reg.exe cuts a long path off, and the copy then names another key.
func TestCheckWholeRefusesTheCopyOfAnotherKey(t *testing.T) {
	for _, root := range []string{`HKEY_CURRENT_USER\Software\Ap`, `HKEY_CURRENT_USER\Software\App\Sub`, ``} {
		export := encodeFile(fmt.Sprintf("%s\r\n\r\n[%s]\r\n", registryHeader, root))
		if err := CheckWhole(export, `HKCU\Software\App`, map[string][]string{"": nil}); err == nil {
			t.Errorf("the copy of %q passes", root)
		}
	}
	if err := CheckWhole(nil, `HKCU\Software\App`, map[string][]string{"": nil}); err == nil {
		t.Error("an empty copy passes")
	}
}

// A line of a text can look like a key or a value of the export. It is neither, and many of them take
// no more time than another text of that size.
func TestCheckWholeReadsNoNameInAText(t *testing.T) {
	const key = `HKCU\Software\App`
	start := registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\Software\\App]\r\n"
	for _, line := range []string{"[", "[a", "[HKEY_CURRENT_USER", "@=", `\"a\"=`, "]"} {
		text := `"text"="` + strings.Repeat("\r\n"+line, 1<<20) + "]\r\n\"\r\n"
		var many strings.Builder
		names := []string{"text"}
		for index := range 20000 {
			name := fmt.Sprint("v", index)
			names = append(names, name)
			fmt.Fprintf(&many, "\"%s\"=\"1\"\r\n", name)
		}
		began := time.Now()
		if err := CheckWhole(encodeFile(start+text+many.String()), key, map[string][]string{"": names}); err != nil {
			t.Errorf("%s: %v", line, err)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: the check took %v", line, took)
		}
	}
	export := encodeFile(start + "@=\"\r\n\\\"a\\\"=1\r\n[HKEY_CURRENT_USER\\\\Software\\\\App]\r\n\"\r\n\"b\"=\"\"\r\n")
	if err := CheckWhole(export, key, map[string][]string{"": {"", "b"}}); err != nil {
		t.Error(err)
	}
	for name, listed := range map[string]map[string][]string{
		"the default value": {"": {"", "text"}},
		"a value":           {"": {"text", "a"}},
		"a key":             {"": {"text"}, `\b`: nil},
	} {
		export := encodeFile(start + "\"text\"=\"\r\n@=\\\"1\\\"\r\n\\\"a\\\"=\\\"1\\\"\r\n[HKEY_CURRENT_USER\\\\Software\\\\App\\\\b]\r\n\"\r\n")
		var lack *LackError
		if err := CheckWhole(export, key, listed); !errors.As(err, &lack) {
			t.Errorf("%s in a text: %v", name, err)
		}
	}
}

// The list cuts a name off at a zero character. Two values then have one name in it, and the copy can
// lack one of them.
func TestCheckWholeRefusesANameThatIsListedTwice(t *testing.T) {
	export := encodeFile(registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\A]\r\n\"a\"=\"1\"\r\n")
	if err := CheckWhole(export, `HKCU\A`, map[string][]string{"": {"a", "a"}}); err == nil {
		t.Error("the copy passes")
	}
}
