// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

const (
	testTarget = `HKCU\Software\Vendor\App`
	testHeader = "Windows Registry Editor Version 5.00\r\n\r\n"
	testKey    = `[HKEY_CURRENT_USER\Software\Vendor\App]` + "\r\n"
)

// importText gives the text of the file that is imported in place of data.
func importText(t *testing.T, data []byte) string {
	t.Helper()
	file, err := ImportFile(data, testTarget, testTarget)
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	return decodeUTF16LE(t, file)
}

func TestImportFileWritesWhatWasRead(t *testing.T) {
	for name, test := range map[string]struct{ body, want string }{
		"text as bytes":              {`"Mode"="on"`, `"Mode"=hex(1):6f,00,6e,00,00,00`},
		"the default value":          {`@="a"`, `@=hex(1):61,00,00,00`},
		"an empty text":              {`"Mode"=""`, `"Mode"=hex(1):00,00`},
		"text with a section":        {"\"List\"=\"[a]\"", `"List"=hex(1):5b,00,61,00,5d,00,00,00`},
		"text over lines":            {"\"List\"=\"[\r\n]\"", `"List"=hex(1):5b,00,0a,00,5d,00,00,00`},
		"text with a line feed":      {"\"List\"=\"a\nb\"", `"List"=hex(1):61,00,0a,00,62,00,00,00`},
		"text with a return":         {"\"List\"=\"a\rb\"", `"List"=hex(1):61,00,0d,00,62,00,00,00`},
		"a quote and a backslash":    {`"A\"B\\C"="\"\\"`, `"A\"B\\C"=hex(1):22,00,5c,00,00,00`},
		"a bracket in a name":        {`"[A]"=dword:0000000A`, `"[A]"=dword:0000000a`},
		"a short number":             {`"Mode"=dword:1`, `"Mode"=dword:00000001`},
		"blanks round a value":       {"  \"Mode\" = dword:00000001 \t", `"Mode"=dword:00000001`},
		"a comment after a value":    {`"Mode"=dword:00000001 ; one`, `"Mode"=dword:00000001`},
		"comments":                   {"; one\r\n  # two [a]\r\n\"Mode\"=dword:00000001", `"Mode"=dword:00000001`},
		"a removed value":            {`"Mode"=-`, `"Mode"=-`},
		"bytes":                      {`"Blob"=HEX:0,1, ff`, `"Blob"=hex:00,01,ff`},
		"no bytes":                   {`"Blob"=hex(7):`, `"Blob"=hex(7):`},
		"a comma after the bytes":    {`"Blob"=hex(b):01,`, `"Blob"=hex(b):01`},
		"bytes over lines":           {"\"Blob\"=hex(2):61,00,\\\r\n  00,00", `"Blob"=hex(2):61,00,00,00`},
		"bytes from the next line":   {"\"Blob\"=hex:\\\r\n  01,02", `"Blob"=hex:01,02`},
		"bytes without an indent":    {"\"Blob\"=hex:01,\\\n02", `"Blob"=hex:01,02`},
		"a number as bytes":          {`"Mode"=hex(4):2a,00,00,00`, `"Mode"=dword:0000002a`},
		"a number of another length": {`"Mode"=hex(4):2a`, `"Mode"=hex(4):2a`},
		"a type of its own":          {`"Mode"=hex(100000):2a`, `"Mode"=hex(100000):2a`},
	} {
		t.Run(name, func(t *testing.T) {
			want := "Windows Registry Editor Version 5.00\r\n\r\n" + testKey + test.want + "\r\n"
			if got := importText(t, []byte(testHeader+testKey+test.body+"\r\n")); got != want {
				t.Errorf("import file\n got: %q\nwant: %q", got, want)
			}
		})
	}
}

func TestImportFileKeepsTheOrderOfKeys(t *testing.T) {
	source := testHeader + "\"X\"=-\r\n"
	if _, err := ImportFile([]byte(source), testTarget, testTarget); err == nil {
		t.Fatal("a value without a key was read")
	}
	source = testHeader + "[-hkcu\\software\\vendor\\app\\Old]\n[HKCU\\Software\\Vendor\\App\\New\\]\n\"A\"=dword:1\n"
	want := "Windows Registry Editor Version 5.00\r\n" +
		"\r\n[-HKEY_CURRENT_USER\\Software\\Vendor\\App\\Old]\r\n" +
		"\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\New]\r\n\"A\"=dword:00000001\r\n"
	if got := importText(t, []byte(source)); got != want {
		t.Errorf("import file\n got: %q\nwant: %q", got, want)
	}
}

func TestImportFileBreaksLongLines(t *testing.T) {
	data := strings.TrimSuffix(strings.Repeat("ab,", 200), ",")
	for _, name := range []string{"Blob", strings.Repeat("n", 200)} {
		text := importText(t, []byte(testHeader+testKey+`"`+name+`"=hex:`+data+"\r\n"))
		lines := strings.Split(text, "\r\n")
		for _, line := range lines[4:] {
			if len(line) > 80 {
				t.Errorf("a line with %d characters: %q", len(line), line)
			}
		}
		if strings.Count(text, "ab") != 200 {
			t.Errorf("the bytes changed: %q", text)
		}
	}
}

func TestImportFileReadsTheOlderFormat(t *testing.T) {
	source := "REGEDIT4\r\n\r\n" + testKey + "\"Text\"=\"a\"\r\n\"Path\"=hex(2):61,00\r\n\"Blob\"=hex:61,00\r\n"
	text := importText(t, []byte(source))
	for _, want := range []string{`"Text"=hex(1):61,00,00,00`, `"Path"=hex(2):61,00,00,00`, `"Blob"=hex:61,00`} {
		if !strings.Contains(text, want+"\r\n") {
			t.Errorf("import file has no %s: %q", want, text)
		}
	}
	for name, data := range map[string][]byte{
		"text of a code page":  []byte("REGEDIT4\r\n\r\n" + testKey + "\"Text\"=\"é\"\r\n"),
		"bytes of a code page": []byte("REGEDIT4\r\n\r\n" + testKey + "\"Text\"=hex(2):e9,00\r\n"),
		"UTF-16":               testEncodeUTF16LE("REGEDIT4\r\n\r\n" + testKey),
	} {
		if _, err := ImportFile(data, testTarget, testTarget); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// reg.exe exports each key below the target that has a name of 254 characters, at any depth.
func TestImportFileTakesTheLongestNameThatIsExported(t *testing.T) {
	key := `[HKEY_CURRENT_USER\Software\Vendor\App\` + strings.Repeat("n", 254) + `\` + strings.Repeat("m", 254) + `]`
	got, err := ImportFile([]byte(testHeader+testKey+key+"\r\n"), testTarget, testTarget)
	if err != nil || !strings.Contains(decodeUTF16LE(t, got), key) {
		t.Fatalf("the file to import = %q, %v", got, err)
	}
}

func TestImportFileRefusesWhatHasMoreThanOneReading(t *testing.T) {
	other := `[HKEY_CURRENT_USER\Software\Other]`
	file := func(body string) []byte { return []byte(testHeader + testKey + body + "\r\n") }
	for name, data := range map[string][]byte{
		"UTF-16 without its mark":           encodeUTF16LENoBOM(testHeader + testKey),
		"UTF-16 with the other mark":        {0xfe, 0xff, 0, 'W'},
		"half a character":                  append(testEncodeUTF16LE(testHeader+testKey), 'a'),
		"a zero in UTF-8":                   file("\"A\"=\"b\x00c\""),
		"a zero in a comment":               file("; one\r[HK\x00EY_CURRENT_USER\\Software\\Other]"),
		"bytes that are no UTF-8":           file("\"A\"=\"\xe9\""),
		"no header":                         []byte(testKey),
		"another header":                    []byte("REGEDIT\r\n\r\n" + testKey),
		"a second header":                   file(testHeader + testKey),
		"no key":                            []byte(testHeader),
		"a value without a key":             []byte(testHeader + `"A"="b"` + "\r\n" + testKey),
		"a value of a removed key":          []byte(testHeader + "[-HKCU\\Software\\Vendor\\App\\Old]\r\n\"A\"=\"b\"\r\n"),
		"a return alone in a comment":       file("; one\r" + other),
		"a return alone after a key":        []byte(testHeader + strings.TrimSpace(testKey) + "\r" + other + "\r\n"),
		"a return alone after a value":      file("\"A\"=\"b\"\r" + other),
		"a return alone after bytes":        file("\"A\"=hex:01\r" + other),
		"a return alone in continued bytes": file("\"A\"=hex:01,\\\r" + other),
		"a key in continued bytes":          file("\"A\"=hex:01,\\\r\n" + other),
		"a comment in continued bytes":      file("\"A\"=hex:01,\\\r\n; two\r\n  02"),
		"a blank line in continued bytes":   file("\"A\"=hex:01,\\\r\n\r\n  02"),
		"continued bytes at the end":        file("\"A\"=hex:01,\\"),
		"a key over two lines":              file("[\r\nHKEY_CURRENT_USER\\Software\\Vendor\\App]"),
		"a key without its bracket":         file(`[HKEY_CURRENT_USER\Software\Vendor\App`),
		"text after a key":                  file(`[HKEY_CURRENT_USER\Software\Vendor\App] one`),
		"two keys in a line":                file(strings.TrimSpace(testKey) + " " + other),
		"a bracket in a key":                file(`[HKEY_CURRENT_USER\Software\Vendor\App\[a]]`),
		"a long name below the target":      file(`[HKEY_CURRENT_USER\Software\Vendor\App\` + strings.Repeat("n", 255) + `]`),
		"a long name in the middle":         file(`[HKEY_CURRENT_USER\Software\Vendor\App\` + strings.Repeat("n", 255) + `\Sub]`),
		"a long name in a removed key":      file(`[-HKEY_CURRENT_USER\Software\Vendor\App\` + strings.Repeat("n", 255) + `]`),
		"a blank before the hive":           file(`[ HKEY_CURRENT_USER\Software\Vendor\App]`),
		"slashes between the names":         file(`[HKEY_CURRENT_USER/Software/Vendor/App]`),
		"an empty name in a key":            file(`[HKEY_CURRENT_USER\Software\Vendor\App\\Sub]`),
		"a key on another computer":         file(`[\\computer\HKEY_CURRENT_USER\Software\Vendor\App]`),
		"no closing quote":                  file(`"A"="b`),
		"text after a text":                 file(`"A"="b" "c"`),
		"a backslash alone in a text":       file(`"A"="C:\dir"`),
		"a backslash alone in a name":       file(`"A\B"="c"`),
		"a name over two lines":             file("\"A\r\nB\"=\"c\""),
		"a name with a return":              file("\"A\rB\"=\"c\""),
		"a name with a vertical tab":        file("\"A\vB\"=\"c\""),
		"a name with a form feed":           file("\"A\fB\"=\"c\""),
		"a name with a next line":           file("\"A\u0085B\"=\"c\""),
		"a name with a line separator":      file("\"A\u2028B\"=\"c\""),
		"a name with an end of file":        file("\"A\x1aB\"=\"c\""),
		"a name with a zero":                testEncodeUTF16LE(testHeader + testKey + "\"A\x00B\"=\"c\"\r\n"),
		"a key with a paragraph separator":  file("[HKEY_CURRENT_USER\\Software\\Vendor\\App\\A\u2029B]"),
		"an unknown form of data":           file(`"A"=text:b`),
		"a long number":                     file(`"A"=dword:123456789`),
		"a number that is not one":          file(`"A"=dword:`),
		"an empty byte":                     file(`"A"=hex:01,,02`),
		"a byte that is not one":            file(`"A"=hex:0g`),
		"bytes without commas":              file(`"A"=hex:01 02`),
		"bytes of a type that is not one":   file(`"A"=hex(z):01`),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := ImportFile(data, testTarget, testTarget); err == nil {
				t.Fatalf("want an error, got %q", decodeUTF16LE(t, got))
			}
		})
	}
}

func TestImportFileTakesOnlyKeysInTheTarget(t *testing.T) {
	for key, inside := range map[string]bool{
		`HKEY_CURRENT_USER\Software\Vendor\App`:          true,
		`hkcu\SOFTWARE\vendor\APP\Sub`:                   true,
		`-HKEY_CURRENT_USER\Software\Vendor\App\Sub`:     true,
		`HKEY_CURRENT_USER\Software\Vendor\App\a/b`:      true,
		`HKEY_CURRENT_USER\Software\Vendor`:              false,
		`-HKEY_CURRENT_USER\Software\Vendor`:             false,
		`HKEY_CURRENT_USER\Software\Vendor\App2`:         false,
		`HKEY_CURRENT_USER\Software\Vendor\App/Sub`:      false,
		`HKEY_CURRENT_USER\Software\Vendor\App `:         false,
		`HKEY_CURRENT_USER`:                              false,
		`HKEY_LOCAL_MACHINE\Software\Vendor\App`:         false,
		`HKUST\Software\Vendor\App`:                      false,
		`HKEY_USERS\S-1-5-21-1\Software\Vendor\App`:      false,
		`HKEY_CURRENT_USER\Software\Vendor\Other\..\App`: false,
	} {
		_, err := ImportFile([]byte(testHeader+testKey+"["+key+"]\r\n"), testTarget, testTarget)
		if (err == nil) != inside {
			t.Errorf("[%s]: error = %v, want inside = %v", key, err, inside)
		}
	}
	for _, target := range []string{
		`HKLM\Software\Vendor\App`, `HKCU`, `HKCU\`, ``, `HKCU\Software`, `HKEY_CURRENT_USER\software/`, `HKCU\Software\Classes`,
		`HKCU:\Software\Vendor\App`, `HKCU/Software/Vendor/App`, `HKCU/Software\Vendor\App`, `HKEY_CURRENT_USER/Software/Vendor/App`,
		` HKCU\Software\Vendor\App`,
	} {
		if _, err := ImportFile([]byte(testHeader+testKey), target, testTarget); err == nil {
			t.Errorf("target %q: want an error", target)
		}
		if _, err := ImportFile([]byte(testHeader+testKey), testTarget, target); err == nil {
			t.Errorf("destination %q: want an error", target)
		}
	}
	_, err := ImportFile([]byte(testHeader+"[HKEY_CURRENT_USER\\Software\\a/b]\r\n"), `HKCU\Software\a/b`, testTarget)
	if want := `is outside declared target "HKCU\\Software\\a\\b": a slash in a target separates two names`; err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("a name with a slash: %v, want %s", err, want)
	}
}

func TestPutBackFileMovesACopyWithoutChangingItsValues(t *testing.T) {
	copied := testEncodeUTF16LE(testHeader + testKey + "\"List\"=\"[a]\r\n[HKEY_CURRENT_USER\\\\Software\\\\Other]\"\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\Vendor\\App\\With [brackets]]\r\n\"Mode\"=dword:00000001\r\n\r\n")
	file, err := PutBackFile(copied, testTarget, `HKCU\Software\Vendor\.App-stage`)
	if err != nil {
		t.Fatal(err)
	}
	read, err := parseFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []entry{
		{key: `HKEY_CURRENT_USER\Software\Vendor\.App-stage`},
		{key: `HKEY_CURRENT_USER\Software\Vendor\.App-stage`, value: true, name: "List", kind: textType,
			data: encodeWide("[a]\n[HKEY_CURRENT_USER\\Software\\Other]\x00")},
		{key: `HKEY_CURRENT_USER\Software\Vendor\.App-stage\With [brackets]`},
		{key: `HKEY_CURRENT_USER\Software\Vendor\.App-stage\With [brackets]`, value: true, name: "Mode", kind: numberType, data: []byte{1, 0, 0, 0}},
	}
	if difference := entriesDiffer(want, read.entries); difference != "" {
		t.Error(difference)
	}
	exported, err := MoveExport(copied, testTarget, `HKCU\Software\Vendor\.App-stage`)
	if err != nil {
		t.Fatal(err)
	}
	if text, want := decodeUTF16LE(t, exported), strings.ReplaceAll(strings.TrimSuffix(decodeUTF16LE(t, copied), "\r\n"), `Vendor\App`, `Vendor\.App-stage`); text != want {
		t.Errorf("moved export\n got: %q\nwant: %q", text, want)
	}
}

// reg.exe writes a line feed of a text as a return and a line feed. Each reader of its export gets the
// text that the registry had, also from a file whose line ends were changed to line feeds.
func TestATextHasTheLineBreaksThatTheRegistryHad(t *testing.T) {
	const place = `HKCU\Software\Vendor\.App-stage`
	for _, text := range []string{
		"a\nb", "a\r\nb", "a\rb", "a\r\r\nb", "a\n\nb", "a\n\rb", "a\r\n\r\nb", "a\tb",
		"\na", "\r\na", "\ra", "\r\r\na", "a\n", "a\r\n", "a\r", "a\r\r\n", "\n", "\r\n", "\r", `\` + "\n\"\r\n" + `\`,
	} {
		t.Run(fmt.Sprintf("%q", text), func(t *testing.T) {
			export := func(key, lineEnd string) []byte {
				written := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(text)
				return testEncodeUTF16LE(strings.ReplaceAll(testHeader+"[HKEY_CURRENT_USER"+strings.TrimPrefix(key, "HKCU")+"]\r\n\"A\"=\""+written+"\"\r\n", "\r\n", lineEnd))
			}
			want, err := ImportFile([]byte(testHeader+testKey+writtenBytes(`"A"=hex(1):`, encodeWide(text+"\x00"))), testTarget, testTarget)
			if err != nil {
				t.Fatal(err)
			}
			content, err := Content(want, testTarget)
			if err != nil {
				t.Fatal(err)
			}
			for _, lineEnd := range []string{"\r\n", "\n"} {
				file := export(testTarget, lineEnd)
				imported, importErr := ImportFile(file, testTarget, testTarget)
				putBack, putBackErr := PutBackFile(file, testTarget, testTarget)
				if err := errors.Join(importErr, putBackErr); err != nil || !bytes.Equal(imported, want) || !bytes.Equal(putBack, want) {
					t.Errorf("line end %q: the import file is %q, and the one that puts back is %q, %v, want %q",
						lineEnd, decodeUTF16LE(t, imported), decodeUTF16LE(t, putBack), err, decodeUTF16LE(t, want))
				}
				if got, err := Content(file, testTarget); err != nil || got != content {
					t.Errorf("line end %q: the content is %q, %v, want %q", lineEnd, got, err, content)
				}
				if moved, err := MoveExport(file, testTarget, place); err != nil || !bytes.Equal(moved, export(place, "\r\n")) {
					t.Errorf("line end %q: the moved export is %q, %v", lineEnd, decodeUTF16LE(t, moved), err)
				}
			}
		})
	}
}

// Two exports have the same content when they have the same keys and values, whatever their form.
func TestContentHasEveryCharacterOfAValueAndNothingElse(t *testing.T) {
	const sub, last = "[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Sub]\r\n", "[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Zoom]\r\n"
	const text = "one\r\n; two\r\n\r\n  three  \r\nh\u00e9"
	content := func(data []byte) string {
		t.Helper()
		got, err := Content(data, testTarget)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	export := func(value string) []byte {
		return testEncodeUTF16LE(testHeader + testKey + "\"A\"=\"" + value + "\"\r\n\"B\"=dword:0000000a\r\n\r\n" + sub + "\"A\"=hex:01\r\n\r\n" + last)
	}
	want := content(export(text))
	for name, same := range map[string][]byte{
		"the values in another order": testEncodeUTF16LE(testHeader + testKey + "\"B\"=dword:0000000a\r\n\"A\"=\"" + text + "\"\r\n" + sub + "\"A\"=hex:01\r\n" + last),
		"the keys in another order":   testEncodeUTF16LE(testHeader + testKey + "\"A\"=\"" + text + "\"\r\n\"B\"=dword:0000000a\r\n" + last + sub + "\"A\"=hex:01\r\n"),
		"the keys in another case":    testEncodeUTF16LE(testHeader + strings.ToUpper(testKey) + "\"A\"=\"" + text + "\"\r\n\"B\"=dword:0000000a\r\n" + strings.ToLower(sub) + "\"A\"=hex:01\r\n" + strings.Replace(last, "App", "aPP", 1)),
		"another form": []byte("\ufeff\n" + strings.TrimRight(testHeader, "\r\n") + "\n; a comment\n[hkcu\\software\\vendor\\APP]\n\"A\"=\"" + strings.ReplaceAll(text, "\r\n", "\n") + "\"\n\"B\" = dword:A ; ten\n" +
			strings.TrimSpace(sub) + "\n\"A\"=hex:1\n" + strings.TrimSpace(last)),
	} {
		if got := content(same); got != want {
			t.Errorf("%s:\n got: %q\nwant: %q", name, got, want)
		}
	}
	for name, other := range map[string]string{
		"a line with a semicolon":     "one\r\n; 2\r\n\r\n  three  \r\nh\u00e9",
		"an empty line":               "one\r\n; two\r\n  three  \r\nh\u00e9",
		"an indentation":              "one\r\n; two\r\n\r\nthree  \r\nh\u00e9",
		"blanks at the end of a line": "one\r\n; two\r\n\r\n  three\r\nh\u00e9",
		"a line end":                  "one\r\r\n; two\r\n\r\n  three  \r\nh\u00e9",
		"the order of the lines":      "; two\r\none\r\n\r\n  three  \r\nh\u00e9",
		"a letter":                    "one\r\n; two\r\n\r\n  three  \r\nh\u00e8",
	} {
		if content(export(other)) == want {
			t.Errorf("%s makes no difference", name)
		}
	}
	if content(bytes.ReplaceAll(export(text), []byte("\"\x00B\x00"), []byte("\"\x00b\x00"))) == want {
		t.Error("another case in the name of a value makes no difference")
	}
	halves := bytes.ReplaceAll(export("?"), []byte{'?', 0}, []byte{0x3d, 0xd8})
	if content(halves) == content(bytes.ReplaceAll(halves, []byte{0x3d, 0xd8}, []byte{0x3e, 0xd8})) {
		t.Error("two halves of a pair count as one")
	}
	below := testEncodeUTF16LE(testHeader + testKey + "\"A\"=\"" + text + "\"\r\n\"B\"=dword:0000000a\r\n\r\n" + sub + "\r\n" + last + "\"A\"=hex:01\r\n")
	if content(below) == want {
		t.Error("a value in another key makes no difference")
	}
	if _, err := Content(export(text), `HKCU\Software\Vendor\Other`); err == nil {
		t.Error("the export of another key: want an error")
	}
}

func TestPutBackFileRefusesWhatIsNoCopyOfTheKey(t *testing.T) {
	for name, body := range map[string]string{
		"nothing":                       "",
		"a key below first":             "[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Sub]\r\n",
		"another key first":             "[HKEY_CURRENT_USER\\Software\\Vendor]\r\n" + testKey,
		"another key later":             testKey + "[HKEY_CURRENT_USER\\Software\\Vendor]\r\n",
		"a removed key":                 testKey + "[-HKEY_CURRENT_USER\\Software\\Vendor\\App\\Sub]\r\n",
		"a removed value":               testKey + "\"A\"=-\r\n",
		"a file that ends in a text":    testKey + "\"A\"=\"b",
		"a value name with a line feed": testKey + "\"A\nB\"=\"c\"\r\n",
		"a key name with a line feed":   testKey + "\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\A\nB]\r\n",
		"a key name with a return":      testKey + "\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\A\rB]\r\n",
	} {
		if _, err := PutBackFile(testEncodeUTF16LE(testHeader+body), testTarget, testTarget); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// Half of a surrogate pair is no character, but the registry holds it.
func TestImportFileKeepsHalfOfASurrogatePair(t *testing.T) {
	source := testEncodeUTF16LE(testHeader + testKey + `"A?"="b?😀"` + "\r\n")
	half := []byte{0x3d, 0xd8}
	source = bytes.ReplaceAll(source, []byte{'?', 0}, half)
	file, err := ImportFile(source, testTarget, testTarget)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(file, append([]byte{'A', 0}, half...)) {
		t.Error("the name of the value changed")
	}
	if text := string(utf16.Decode(units(file))); !strings.Contains(text, "=hex(1):62,00,3d,d8,3d,d8,00,de,00,00\r\n") {
		t.Errorf("the text of the value changed: %q", text)
	}
}

func units(file []byte) []uint16 {
	result := make([]uint16, 0, len(file)/2)
	for at := 2; at+1 < len(file); at += 2 {
		result = append(result, binary.LittleEndian.Uint16(file[at:]))
	}
	return result
}

// entriesDiffer compares what two files say, not how they say it.
func entriesDiffer(want, got []entry) string {
	if len(want) != len(got) {
		return fmt.Sprintf("%d entries, want %d", len(got), len(want))
	}
	key := func(item entry) string {
		hive, path, _ := strings.Cut(strings.TrimSuffix(item.key, `\`), `\`)
		if strings.EqualFold(hive, "HKCU") {
			hive = currentUser
		}
		return hive + `\` + path
	}
	for index, first := range want {
		second := got[index]
		if !strings.EqualFold(key(first), key(second)) || first.value != second.value || first.remove != second.remove ||
			first.name != second.name || first.kind != second.kind || !bytes.Equal(first.data, second.data) {
			return fmt.Sprintf("entry %d is %+v, want %+v", index, second, first)
		}
	}
	return ""
}

// A line of a file to import is one of these, whatever a program takes for the end of a line.
var (
	anyLineEnd  = regexp.MustCompile("[\\x00\n\v\f\r\\x1a\\x1c-\\x1e\u0085\u2028\u2029]+")
	keyLine     = regexp.MustCompile(`(?i)^\[-?HKEY_CURRENT_USER\\Software\\Vendor\\App(\\.*)?\]$`)
	valueLine   = regexp.MustCompile(`^(@|"([^"\\]|\\["\\])*")=(-|dword:[0-9a-f]{8}|hex(\([0-9a-f]+\))?:([0-9a-f]{2}(,[0-9a-f]{2})*)?(,?\\)?)$`)
	furtherLine = regexp.MustCompile(`^  [0-9a-f]{2}(,[0-9a-f]{2})*(,\\)?$`)
)

// checkImportFile checks the file that is imported in place of data. It gives false when data is refused.
func checkImportFile(t *testing.T, data []byte) bool {
	t.Helper()
	file, err := ImportFile(data, testTarget, testTarget)
	if err != nil {
		return false
	}
	source, err := parseFile(data)
	if err != nil {
		t.Fatalf("the source is refused after its import file was written: %v", err)
	}
	read, err := parseFile(file)
	if err != nil {
		t.Fatalf("the import file does not parse: %v\nsource: %q", err, data)
	}
	if difference := entriesDiffer(source.entries, read.entries); difference != "" {
		t.Fatalf("the import file says something else: %s\nsource: %q", difference, data)
	}
	keys := 0
	for _, item := range source.entries {
		if !item.value {
			keys++
		}
	}
	lines := anyLineEnd.Split(strings.TrimRight(string(utf16.Decode(units(file))), "\r\n"), -1)
	if lines[0] != registryHeader {
		t.Fatalf("the import file begins with %q", lines[0])
	}
	for _, line := range lines[1:] {
		switch {
		case keyLine.MatchString(line):
			keys--
			if strings.Count(line, "[") != 1 {
				t.Fatalf("a second bracket in the key %q", line)
			}
		case !valueLine.MatchString(line) && !furtherLine.MatchString(line):
			t.Fatalf("the import file has the line %q\nsource: %q", line, data)
		}
	}
	if keys != 0 {
		t.Fatalf("the import file has %d keys too few\nsource: %q", keys, data)
	}
	return true
}

func TestEachImportFileHoldsWhatWasRead(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	read, files := 0, 20000
	for range files {
		if checkImportFile(t, randomFile(random)) {
			read++
		}
	}
	if read < files/4 || read > files*3/4 {
		t.Errorf("%d of %d files were read, so the test does not see enough of both kinds", read, files)
	}
}

// randomFile writes a registry file with unusual contents. Many such files are valid.
func randomFile(random *rand.Rand) []byte {
	pick := func(from ...string) string { return from[random.Intn(len(from))] }
	some := func(most int, part func() string) string {
		text := ""
		for range random.Intn(most + 1) {
			text += part()
		}
		return text
	}
	part := func() string {
		return pick("a", "B", "é", "\u4e2d", "😀", "[", "]", "[two]", "[HKEY_CURRENT_USER\\\\Software\\\\Other]", "-", "=", ";", "#", "@",
			" ", "\t", `\\`, `\"`, "/", "dword:1", "hex:")
	}
	textPart := func() string {
		if random.Intn(3) > 0 {
			return part()
		}
		return pick("\r", "\n", "\r\n", "\x00", "\v", "\f", "\x1a", "\u0085", "\u2028", "\u2029", "\ufeff", "\r\n[a]\r\nb=c\r\n")
	}
	namePart := func() string {
		if random.Intn(40) > 0 {
			return part()
		}
		return textPart()
	}
	end := func() string {
		if random.Intn(60) == 0 {
			return pick("\r", "\r\r\n", " ")
		}
		return pick("\r\n", "\r\n", "\n")
	}
	number := func() string { return fmt.Sprintf("%0*x", 1+random.Intn(2), random.Intn(16)) }
	bytesOf := func() string {
		text := pick("", "", "\\\r\n  ") + number()
		return text + some(6, func() string { return pick(",", ",", ", ", ",\\\r\n  ", ",\\\n") + number() }) + pick("", "", "", ",")
	}
	value := func() string {
		name := pick("@", `"`+some(4, namePart)+`"`, `"`+some(4, namePart)+`"`)
		data := pick("-", "dword:"+number(), `"`+some(5, textPart)+`"`, `"`+some(5, textPart)+`"`,
			"hex:"+bytesOf(), "hex("+pick("0", "1", "2", "4", "7", "b", "ffff0011")+"):"+bytesOf())
		return pick("", "", " ") + name + pick("=", "=", "=", " = ") + data + pick("", "", "", " ; one")
	}
	key := func() string {
		path := pick(`HKEY_CURRENT_USER\Software\Vendor\App`, `HKEY_CURRENT_USER\Software\Vendor\App`, `hkcu\software\VENDOR\app`)
		if random.Intn(40) == 0 {
			path = pick(`HKEY_CURRENT_USER\Software\Vendor`, `HKLM\Software\Vendor\App`, `HKUST`)
		}
		path += some(2, func() string { return `\` + pick("Sub", "a/b", "é", "Sub "+pick("a", "[b]", "\r")) })
		return "[" + pick("", "", "", "-") + path + pick("", "", "", `\`) + "]"
	}
	text := pick(testHeader, testHeader, testHeader, "REGEDIT4\n") + "[" + `HKEY_CURRENT_USER\Software\Vendor\App` + "]" + end()
	text += some(8, func() string {
		switch random.Intn(8) {
		case 0:
			return end()
		case 1:
			return pick(";", "#", " ;") + some(4, part) + end()
		case 2:
			return key() + end()
		}
		return value() + end()
	})
	if random.Intn(20) == 0 { // damage the file
		at := random.Intn(len(text))
		text = text[:at] + pick("", "\r", "\n", `"`, "[", "\x00") + text[min(len(text), at+random.Intn(3)):]
	}
	switch random.Intn(5) {
	case 0:
		return []byte(text)
	case 1:
		return []byte("\ufeff" + text)
	case 2:
		return encodeUTF16LENoBOM(text)
	default:
		return testEncodeUTF16LE(text)
	}
}

func FuzzImportFile(f *testing.F) {
	for _, body := range []string{
		"\"List\"=\"[one]\r\nMode=1\r\n[two]\"\r\n",
		"\"List\"=\"one\r[HKEY_CURRENT_USER\\\\Software\\\\Other]\"\r\n",
		"\"Blob\"=hex(2):61,00,\\\r\n  00,00\r\n\"Other\"=-\r\n",
		"; one\r\n[-HKCU\\Software\\Vendor\\App\\Old]\r\n",
	} {
		f.Add([]byte(testHeader + testKey + body))
		f.Add(testEncodeUTF16LE(testHeader + testKey + body))
		f.Add(encodeUTF16LENoBOM(testHeader + testKey + body))
	}
	f.Add([]byte("REGEDIT4\r\n\r\n" + testKey + "\"Path\"=hex(2):61,00\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) { checkImportFile(t, data) })
}

// Windows keeps İ and i apart, so a key whose name differs in such a letter is another key.
func TestContentKeepsNamesApartThatWindowsKeepsApart(t *testing.T) {
	content := func(name string) string {
		t.Helper()
		got, err := Content(testEncodeUTF16LE(testHeader+testKey+strings.Replace(testKey, "]", `\`+name+"]", 1)), testTarget)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if content("Settings") != content("SETTINGS") {
		t.Error("two cases of A to Z are one name")
	}
	for _, names := range [][2]string{{"Settings", "Settİngs"}, {"Link", "Lin\u212a"}, {"å", "\u212b"}} {
		if content(names[0]) == content(names[1]) {
			t.Errorf("%q and %q are two names", names[0], names[1])
		}
	}
	if halves := [2]string{asciiLower("A\xed\xa0\x80"), asciiLower("A\xed\xa0\x81")}; halves != [2]string{"a\xed\xa0\x80", "a\xed\xa0\x81"} {
		t.Errorf("the halves of a surrogate pair became %q", halves)
	}
}

// A key that is left out stays behind with its values and the keys below it, in each spelling that
// Windows takes for the same key. A key that only starts with the same letters stays in.
func TestImportFileWithoutLeavesAKeyOut(t *testing.T) {
	const (
		kept = testKey + "\"One\"=dword:00000001\r\n" + "\r\n" + `[HKEY_CURRENT_USER\Software\Vendor\App\Known2]` + "\r\n\"Two\"=dword:00000002\r\n"
		gone = "\r\n" + `[HKEY_CURRENT_USER\software\vendor\APP\known]` + "\r\n\"Host\"=dword:00000003\r\n" +
			"\r\n" + `[HKEY_CURRENT_USER\Software\Vendor\App\Known\Below]` + "\r\n\"Host\"=dword:00000004\r\n"
	)
	keys := []string{testTarget + `\Known`, testTarget + `\Other`}
	want, err := ImportFile([]byte(testHeader+kept), testTarget, testTarget)
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := ImportFileWithout([]byte(testHeader+kept+gone), testTarget, testTarget, keys)
	if err != nil || !bytes.Equal(got, want) || !slices.Equal(found, keys[:1]) {
		t.Errorf("found %q, error %v, file:\n%s", found, err, got)
	}
	got, found, err = ImportFileWithout([]byte(testHeader+kept), testTarget, testTarget, keys)
	if err != nil || !bytes.Equal(got, want) || len(found) > 0 {
		t.Errorf("a file without the key: found %q, error %v, file:\n%s", found, err, got)
	}
}

// Windows removes a key with everything below it, so a file that removes a key above one that
// stays alone is refused. Any other removal goes on.
func TestImportFileWithoutRefusesToRemoveAKeyAboveOne(t *testing.T) {
	keys := []string{testTarget + `\Deep\Known`}
	for removed, refused := range map[string]bool{
		`HKEY_CURRENT_USER\Software\Vendor\App`:                  true,
		`HKCU\software\VENDOR\app\`:                              true,
		`HKEY_CURRENT_USER\Software\Vendor\App\deep`:             true,
		`HKEY_CURRENT_USER\Software\Vendor\App\Deep\Known`:       false,
		`HKEY_CURRENT_USER\Software\Vendor\App\Deep\Known\Below`: false,
		`HKEY_CURRENT_USER\Software\Vendor\App\Deep\Known2`:      false,
		`HKEY_CURRENT_USER\Software\Vendor\App\Other`:            false,
	} {
		data := []byte(testHeader + "[-" + removed + "]\r\n\r\n" + testKey + "\"One\"=dword:00000001\r\n")
		if _, err := ImportFile(data, testTarget, testTarget); err != nil {
			t.Errorf("without keys that stay: %s: %v", removed, err)
		}
		_, _, err := ImportFileWithout(data, testTarget, testTarget, keys)
		if (err != nil) != refused || refused && !strings.Contains(err.Error(), "removes the key") {
			t.Errorf("%s: %v, refused = %v", removed, err, refused)
		}
	}
}
