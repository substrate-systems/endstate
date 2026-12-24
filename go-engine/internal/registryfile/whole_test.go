// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// texts lists values that each hold text, by the names in listed.
func texts(text string, listed map[string][]string) map[string][]Value {
	values := map[string][]Value{}
	for below, names := range listed {
		values[below] = nil
		for _, name := range names {
			values[below] = append(values[below], Value{name, textType, encodeWide(text + "\x00")})
		}
	}
	return values
}

// whole checks for the names in listed only: each value counts as the data that export has for it.
func whole(export []byte, key string, listed map[string][]string) error {
	_, err := WholeCopy(export, key, texts("", listed))
	return err
}

// An export passes only with each key and value that Windows lists, whatever their names are. The same
// name stands in many keys here, so a name that is found in another key does not count.
func TestWholeCopyMissesNothing(t *testing.T) {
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
		if err := whole(export(-1), key, listed); err != nil {
			t.Fatalf("seed %d: the whole copy: %v", seed, err)
		}
		for index, item := range items {
			var lack *LackError
			if err := whole(export(index), key, listed); err == nil {
				t.Fatalf("seed %d: the copy lacks %q of %q and passes", seed, item.line, item.below)
			} else if errors.As(err, &lack) && (lack.Key != key+item.below || (lack.Value == nil) != strings.HasPrefix(item.line, "\r\n[")) {
				t.Fatalf("seed %d: the copy lacks %q of %q and the error names %v", seed, item.line, item.below, lack)
			}
		}
	}
}

// Windows keeps no order of its own, so a list in another order passes too.
func TestWholeCopyTakesEachOrder(t *testing.T) {
	export := encodeFile(registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\A]\r\n\"one\"=\"1\"\r\n@=\"2\"\r\n\"three\"=\"3\"\r\n")
	listed := []string{"three", "", "one"}
	for range 3 {
		if err := whole(export, `HKCU\a`, map[string][]string{"": slices.Clone(listed)}); err != nil {
			t.Error(err)
		}
		listed = append(listed[1:], listed[0])
	}
}

// reg.exe cuts a long path off, and the copy then names another key.
func TestWholeCopyRefusesTheCopyOfAnotherKey(t *testing.T) {
	for _, root := range []string{`HKEY_CURRENT_USER\Software\Ap`, `HKEY_CURRENT_USER\Software\App\Sub`, ``} {
		export := encodeFile(fmt.Sprintf("%s\r\n\r\n[%s]\r\n", registryHeader, root))
		if err := whole(export, `HKCU\Software\App`, map[string][]string{"": nil}); err == nil {
			t.Errorf("the copy of %q passes", root)
		}
	}
	if err := whole(nil, `HKCU\Software\App`, map[string][]string{"": nil}); err == nil {
		t.Error("an empty copy passes")
	}
}

// A line of a text can look like a key or a value of the export. It is neither, and many of them take
// no more time than another text of that size.
func TestWholeCopyReadsNoNameInAText(t *testing.T) {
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
		if err := whole(encodeFile(start+text+many.String()), key, map[string][]string{"": names}); err != nil {
			t.Errorf("%s: %v", line, err)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: the check took %v", line, took)
		}
	}
	export := encodeFile(start + "@=\"\r\n\\\"a\\\"=1\r\n[HKEY_CURRENT_USER\\\\Software\\\\App]\r\n\"\r\n\"b\"=\"\"\r\n")
	if err := whole(export, key, map[string][]string{"": {"", "b"}}); err != nil {
		t.Error(err)
	}
	for name, listed := range map[string]map[string][]string{
		"the default value": {"": {"", "text"}},
		"a value":           {"": {"text", "a"}},
		"a key":             {"": {"text"}, `\b`: nil},
	} {
		export := encodeFile(start + "\"text\"=\"\r\n@=\\\"1\\\"\r\n\\\"a\\\"=\\\"1\\\"\r\n[HKEY_CURRENT_USER\\\\Software\\\\App\\\\b]\r\n\"\r\n")
		var lack *LackError
		if err := whole(export, key, listed); !errors.As(err, &lack) {
			t.Errorf("%s in a text: %v", name, err)
		}
	}
}

// The list cuts a name off at a zero character. Two values then have one name in it, and the copy can
// lack one of them.
func TestWholeCopyRefusesANameThatIsListedTwice(t *testing.T) {
	export := encodeFile(registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\A]\r\n\"a\"=\"1\"\r\n")
	if err := whole(export, `HKCU\A`, map[string][]string{"": {"a", "a"}}); err == nil {
		t.Error("the copy passes")
	}
}

// reg.exe ends a text at its first zero. The copy gets the bytes that Windows holds, with a zero after a
// text that has none, and nothing else in it changes.
func TestWholeCopyHasEachByte(t *testing.T) {
	const key, start = `HKCU\App`, registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\App]\r\n"
	wide := func(text string) []byte { return encodeWide(text) }
	for name, test := range map[string]struct {
		value    Value
		exported string
		want     string // empty: as exported
	}{
		"a text":                             {Value{"", textType, wide("a\nb\x00")}, "\"a\r\nb\"", ""},
		"a text without an end":              {Value{"", textType, wide("a")}, `"a"`, ""},
		"a text that goes on":                {Value{"", textType, wide("a\x00b\x00")}, `"a"`, "hex(1):61,00,00,00,62,00,00,00"},
		"a text of no bytes":                 {Value{"", textType, nil}, `""`, "hex(1):"},
		"a text of an odd length":            {Value{"", textType, append(wide("a\x00"), 1)}, `"a"`, "hex(1):61,00,00,00,01"},
		"a text with a return":               {Value{"", textType, wide("a\r\nb\x00")}, "\"a\r\r\nb\"", ""},
		"a list without an end":              {Value{"", textListType, wide("a")}, "hex(7):61,00,00,00", ""},
		"a text that goes on without an end": {Value{"", textType, wide("a\x00b")}, `"a"`, "hex(1):61,00,00,00,62,00,00,00"},
		"a list as it is held":               {Value{"", textListType, wide("a")}, "hex(7):61,00", "hex(7):61,00,00,00"},
		"half a character":                   {Value{"", textType, []byte{1}}, `""`, "hex(1):01"},
		"a number":                           {Value{"", numberType, []byte{1, 0, 0, 0}}, "dword:00000001", ""},
		"a number of three bytes":            {Value{"", numberType, []byte{1, 0, 0}}, "dword:00000001", "hex(4):01,00,00"},
		"bytes":                              {Value{"", binaryType, []byte{1, 2}}, "hex:01,\\\r\n  02", ""},
		"other bytes":                        {Value{"", binaryType, []byte{1, 3}}, "hex:01,\\\r\n  02", "hex:01,03"},
		"data that cannot be read":           {Value{"", binaryType, []byte{1}}, "what", "hex:01"},
		"a type without a name":              {Value{"", 0x20, []byte{1}}, "hex(20):01", ""},
		"another type":                       {Value{"", binaryType, []byte{1, 0, 0, 0}}, "dword:00000001", "hex:01,00,00,00"},
		"more after the data":                {Value{"", numberType, []byte{1, 0, 0, 0}}, "dword:00000001 a", "dword:00000001"},
	} {
		around := func(data string) []byte {
			return encodeFile(start + "\"first\"=\"1\"\r\n@=" + data + "\r\n\"last\"=\"1\"\r\n\r\n[HKEY_CURRENT_USER\\App\\b]\r\n\r\n")
		}
		one := encodeWide("1\x00")
		listed := map[string][]Value{"": {{"first", textType, one}, test.value, {"last", textType, one}}, `\b`: nil}
		got, err := WholeCopy(around(test.exported), key, listed)
		if err != nil || !bytes.Equal(got, around(cmp.Or(test.want, test.exported))) {
			text, _, _ := decode(got)
			t.Errorf("%s: %v, the copy is %q", name, err, text)
		}
		// The copy that comes out needs no correction.
		if again, err := WholeCopy(got, key, listed); err != nil || !bytes.Equal(again, got) {
			t.Errorf("%s, again: %v", name, err)
		}
	}
}

// Endstate up to 2.37.0 kept what reg.exe wrote, so its copy can hold less of a text than the key has.
func TestCutTextsNamesATextThatTheKeyHasInFull(t *testing.T) {
	const start = registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\App]\r\n"
	for name, test := range map[string]struct {
		copied, present string
		cut             bool
	}{
		"more after the end":   {`"a"`, "hex(1):61,00,00,00,62,00,00,00", true},
		"a text to expand":     {"hex(2):61,00,00,00", "hex(2):61,00,00,00,62,00,00,00", true},
		"the same text":        {`"a"`, `"a"`, false},
		"another text":         {`"a"`, "hex(1):62,00,00,00,62,00,00,00", false},
		"a longer text":        {`"a"`, `"ab"`, false},
		"one more end":         {`"a"`, "hex(1):61,00,00,00,00,00", false},
		"another type":         {`"a"`, "hex(2):61,00,00,00,62,00,00,00", false},
		"more bytes":           {"hex:61", "hex:61,62", false},
		"a copy that has more": {"hex(1):61,00,00,00,62,00,00,00", `"a"`, false},
		"not there any more":   {`"a"`, "", false},
		"no bytes":             {"hex(2):", "hex(2):61,00,00,00", false},
		"no end":               {"hex(1):61,00", "hex(1):61,00,62,00,00,00", false},
	} {
		file := func(data string) []byte {
			text := start + "\"other\"=\"1\"\r\n\r\n[HKEY_CURRENT_USER\\App\\b]\r\n"
			if data != "" {
				text += "\"Mode\"=" + data + "\r\n"
			}
			return encodeFile(text)
		}
		var want []string
		if test.cut {
			want = []string{`HKEY_CURRENT_USER\App\b\Mode`}
		}
		if got := CutTexts(file(test.copied), file(test.present)); !slices.Equal(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestCutTextsAreInOneOrder(t *testing.T) {
	file := func(data string) []byte {
		text := registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\App]\r\n"
		for _, name := range []string{"d", "b", "e", "a", "c"} {
			text += "\"" + name + "\"=" + data + "\r\n"
		}
		return encodeFile(text)
	}
	const key = `HKEY_CURRENT_USER\App\`
	want := []string{key + "a", key + "b", key + "c", key + "d", key + "e"}
	if got := CutTexts(file(`"x"`), file("hex(1):78,00,00,00,79,00,00,00")); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Each value that reg.exe cut gets its bytes, not only the first, also in another key.
func TestWholeCopyCorrectsEachValue(t *testing.T) {
	const key, start = `HKCU\App`, registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\App]\r\n"
	file := func(data string) []byte {
		return encodeFile(start + "\"a\"=" + data + "\r\n\"b\"=" + data + "\r\n\r\n[HKEY_CURRENT_USER\\App\\c]\r\n@=" + data + "\r\n\r\n")
	}
	full := encodeWide("x\x00y\x00")
	listed := map[string][]Value{"": {{"b", textType, full}, {"a", textType, full}}, `\c`: {{"", textType, full}}}
	got, err := WholeCopy(file(`"x"`), key, listed)
	if err != nil || !bytes.Equal(got, file("hex(1):78,00,00,00,79,00,00,00")) {
		text, _, _ := decode(got)
		t.Errorf("%v, the copy is %q", err, text)
	}
}

// Two names that Windows takes for one get the data of one.
func TestWholeCopyRefusesTwoNamesThatWindowsTakesForOne(t *testing.T) {
	const key = `HKCU\App`
	export := encodeFile(registryHeader + "\r\n\r\n[HKEY_CURRENT_USER\\App]\r\n\"A\"=\"1\"\r\n\"a\"=\"1\"\r\n\r\n")
	one := encodeWide("1\x00")
	if _, err := WholeCopy(export, key, map[string][]Value{"": {{"A", textType, one}, {"a", textType, one}}}); err == nil {
		t.Error("the copy passes")
	}
}
