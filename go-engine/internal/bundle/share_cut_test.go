// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// shared gives text as a save for others has it, and the counts of the rules.
func shared(text string) (string, map[string]int) {
	cut, logins := cutLogins(text)
	redacted, counts := redactText(cut, "", false)
	counts[RedactRuleLogin] += logins
	return redacted, counts
}

const registryHead = "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Kites]\r\n"

// registryBytes16 writes text as a registry export writes the bytes of a value, some of them in each line.
func registryBytes16(texts ...string) string {
	var out strings.Builder
	for i, unit := range utf16.Encode([]rune(strings.Join(texts, "\x00") + "\x00")) {
		if i > 0 {
			out.WriteString(",")
		}
		if i%12 == 11 {
			out.WriteString("\\\r\n  ")
		}
		fmt.Fprintf(&out, "%02x,%02x", byte(unit), byte(unit>>8))
	}
	return out.String()
}

func TestAShareCutsAnAddressWithALogin(t *testing.T) {
	for name, texts := range map[string][][2]string{
		"list.json": {
			{`{"text":"curl http://ann:kite7@nas\necho done","size":2}`, `{"text":"curl http://redacted","size":2}`},
			{`{"proxy":"http://ann:Ki@te/9lamp@nas:8080/a","mail":"ann@kites.test"}`, `{"proxy":"http://redacted","mail":"redacted@example.invalid"}`},
			{`{"a":"https:\/\/ann:ki\/te7@nas\/a","b":1}`, `{"a":"https:\/\/redacted","b":1}`},
			{`{"a":"https://ann:ki te\"7\u0040nas","b":[1,2]}`, `{"a":"https://redacted","b":[1,2]}`},
			{`{"a":"{\"b\":\"http://ann:ki!te7@nas\"}","c":true}`, `{"a":"{\"b\":\"http://redacted","c":true}`},
			{`{"a":"see http://kites.test, http://ann:ki!te7@nas"}`, `{"a":"see http://redacted"}`},
			{`{"http://ann:ki!te7@nas":"a"}`, `{"http://redacted":"a"}`},
			{"{\n  // http://ann:ki#te7@nas\n  \"a\": \"http://ann:ki%te7@nas\", // x\n  /* http://ann:ki@te7@nas */ \"b\": \"c\",\n}\n",
				"{\n  // http://redacted\n  \"a\": \"http://redacted\", // x\n  /* http://redacted */ \"b\": \"c\",\n}\n"},
			// Not JSON, because a quote of the password has no backslash.
			{`{"a":"http://ann:ki"te7@nas","b":1}`, `{"a":"http://redacted","b":1}`},
		},
		"list.xml": {
			{`<a proxy="http://ann:ki&amp;t@/e7@nas" b="c@kites.test"/>`, `<a proxy="http://redacted" b="redacted@example.invalid"/>`},
			{`<a>http://ann:ki&lt;te7&#64;nas</a><b>1</b>`, `<a>http://redacted</a><b>1</b>`},
			{`<a>http://ann:ki>te7&#x40;nas</a>`, `<a>http://redacted</a>`},
			{`<a><![CDATA[http://ann:ki<te7@nas]]></a>`, `<a><![CDATA[http://redacted]]></a>`},
			{`<a><![CDATA[http://ann:ki]]]]><![CDATA[>te7@nas]]></a>`, `<a><![CDATA[http://redacted]]></a>`},
			{`<a>http://ann:<![CDATA[ki<te7]]>@nas</a>`, `<a>http://redacted</a>`},
			{"<a>http://ann:<![CDATA[ki<te7@nas\nb]]></a>", "<a>http://redacted<![CDATA[\nb]]></a>"},
			{"<!-- http://ann:ki<te7@nas -->\n<a>\n  http://ann:ki!te7@nas\n  b\n</a>", "<!-- http://redacted-->\n<a>\n  http://redacted\n  b\n</a>"},
			{"<!DOCTYPE a [\n<!ENTITY b \"http://ann:ki!te7@nas\">]>\n<a c='http://ann:ki\"te7@nas'/>", "<!DOCTYPE a [\n<!ENTITY b \"http://redacted\">]>\n<a c='http://redacted'/>"},
			{`<!DOCTYPE a PUBLIC "-//a" "http://kites.test/a.dtd"><a c='http://ann:ki"te7@nas'/>`, `<!DOCTYPE a PUBLIC "-//a" "http://kites.test/a.dtd"><a c='http://redacted'/>`},
			// Not XML, because a sign of the password is no entity.
			{`<a>http://ann:ki<te7@nas</a><b>1</b>`, `<a>http://redacted</a><b>1</b>`},
			{`<a proxy="http://ann:ki"te7@nas" b="c"/>`, `<a proxy="http://redacted" b="c"/>`},
		},
		"list.ini": {
			{"[a]\r\nproxy=http://ann:ki@te<\"/9lamp@nas:8080/x\r\nb=1\r\n", "[a]\r\nproxy=http://redacted\r\nb=1\r\n"},
			{"proxy=\"http://ann:ki\"te7@nas\" ; the proxy\nb=1", "proxy=\"http://redacted\" ; the proxy\nb=1"},
			{"proxy=http%3A%2F%2Fann%3Aki%2540te7%40nas\nb=1", "proxy=http%3A%2F%2Fredacted\nb=1"},
			{"; http://ann:ki te7@nas or not\nb=1", "; http://redacted\nb=1"},
		},
		"list.yaml": {
			{"a: 'http://ann:ki''te#7@nas' # b\nc: 1\n", "a: 'http://redacted' # b\nc: 1\n"},
			{"a: \"http://ann:ki\\x40te\\\"7\\u0040nas\"\nc: 1\n", "a: \"http://redacted\"\nc: 1\n"},
			{"a: [\"http://ann:ki!te7@nas\", \"b\"]\n", "a: [\"http://redacted\", \"b\"]\n"},
			{"a: {b: http://ann:ki!te7@nas}\n", "a: {b: http://redacted}\n"},
		},
		"list.properties": {
			{"a=http\\://ann\\:ki\\=te\\#7@nas\\:8080\nb=1\n", "a=http\\://redacted\nb=1\n"},
			{"a=http\\://ann\\:ki\\\n   te7@nas\nb=1\n", "a=http\\://redacted\nb=1\n"},
		},
		"list.reg": {
			{registryHead + `"Proxy"="http://KITES\\ann:ki\"te7@nas:8080"` + "\r\n\"B\"=\"c\"\r\n", registryHead + `"Proxy"="http://redacted"` + "\r\n\"B\"=\"c\"\r\n"},
			{registryHead + "\"A\"=\"b\r\nhttp://ann:ki!te7@nas\r\nc\"\r\n@=\"http://ann:ki!te7@nas\"\r\n", registryHead + "\"A\"=\"b\r\nhttp://redacted\r\nc\"\r\n@=\"http://redacted\"\r\n"},
			{registryHead + "\"A\"=hex(2):" + registryBytes16("http://ann:ki@te/7@nas") + "\r\n\"B\"=dword:00000001\r\n", registryHead + "\"B\"=dword:00000001\r\n"},
			{registryHead + "\"A\"=hex(7):" + registryBytes16("a=b", "http_proxy=http://ann:kite7@nas", "") + "\r\n\r\n[HKEY_CURRENT_USER\\Software\\Kites\\B]\r\n", registryHead + "\r\n[HKEY_CURRENT_USER\\Software\\Kites\\B]\r\n"},
			{registryHead + "@=hex:68,74,74,70,3a,2f,2f,61,3a,62,40,63,00\r\n", registryHead},
			{registryHead + `"http://ann:ki!te7@nas"="b"` + "\r\n" + `"http://ann:ki!te8@nas"=hex:01` + "\r\n[HKEY_CURRENT_USER\\Software\\Kites\\http://ann:ki!te7@nas]\r\n", registryHead + `"http://redacted"="b"` + "\r\n" + `"http://redacted"=hex:01` + "\r\n[HKEY_CURRENT_USER\\Software\\Kites\\http://redacted]\r\n"},
			{registryHead + `"A"="http://ann:ki"te7@nas"` + "\r\n", registryHead + `"A"="http://redacted"` + "\r\n"},
			{registryHead + "; http://ann:ki!te7@nas\r\n", registryHead + "; http://redacted\r\n"},
		},
		"profile.sh": {
			{"export HTTPS_PROXY='http://ann:ki!te7@nas' A='b'\n", "export HTTPS_PROXY='http://redacted' A='b'\n"},
			{"bash -c \"curl 'http://ann:ki!te7@nas'\"\n", "bash -c \"curl 'http://redacted'\"\n"},
			{"curl http://ann:ki!te7@nas \\\n  -o a\n", "curl http://redacted \\\n  -o a\n"},
			{"/* http://ann:ki!te7@nas */ a\n", "/* http://redacted*/ a\n"},
			{"proxy = \"http://ann:kite7@nas\" # office", "proxy = \"http://redacted\" # office"},
			{"proxy = \"http://ann:kite7@nas\" # ask ann@kites.test", "proxy = \"http://redacted\""},
			// The at-sign stands behind the address, and the quotes and the brackets around the address stay.
			{`export DOCS="https://docs.kites.test" # thanks @ann`, `export DOCS="https://redacted"`},
			{`irm "https://docs.kites.test" -Headers @{ Accept = "text/plain" }`, `irm "https://redacted"`},
			{`irm https://docs.kites.test -Headers @{ Accept = "text/plain" }`, `irm https://redacted`},
			{`get("https://docs.kites.test", { by: name("@ann") });`, `get("https://redacted");`},
			{`get("https://docs.kites.test"); // thanks @ann`, `get("https://redacted");`},
			{"a = {\n  docs: \"https://docs.kites.test\", // thanks @ann\n  b: 1 }", "a = {\n  docs: \"https://redacted\",\n  b: 1 }"},
			{`bash -c "open 'https://docs.kites.test' @a"`, `bash -c "open 'https://redacted'"`},
			{`a: [https://docs.kites.test] # thanks @ann`, `a: [https://redacted]`},
			{`[url "https://code.kites.test/"] # thanks @ann`, `[url "https://redacted"]`},
			{"open \"https://docs.kites.test\" @a \\\n  -o b", "open \"https://redacted\" \\\n  -o b"},
			{`/* see https://docs.kites.test */ @import "a";`, `/* see https://redacted*/`},
			{`/* don't http://ann:kite7@nas */ a = 'b'`, `/* don't http://redacted*/ a = 'b'`},
			{`DOCS='https://docs.kites.test' # don't ask @ann`, `DOCS='https://redacted'`},
			{`DOCS="$(open "https://docs.kites.test" -d "@a")"`, `DOCS="$(open "https://redacted")"`},
			{"a = {\n  \"docs\": \"https://docs.kites.test\", \"by\": [\"@ann\", { \"b\": 1 }] };", "a = {\n  \"docs\": \"https://redacted\"};"},
			// A string of several lines.
			{"A=\"b\nhttp://ann:kite7@nas\"\nC=d", "A=\"b\nhttp://redacted\"\nC=d"},
			{"A=\"https://docs.kites.test\" B=\"by @ann\nc\"", "A=\"https://redacted\nc\""},
		},
		".gitconfig": {
			{"[url \"https://ann:ki!te7@code.kites.test/\"]\n\tinsteadOf = git@code.kites.test:\n", "[url \"https://redacted\"]\n\tinsteadOf = redacted@example.invalid:\n"},
		},
		// Everything goes that can be a login, also when it is none.
		"harmless.txt": {
			{"https://kites.test/list@1.2 and more", "https://redacted"},
			{"ssh://git@code.kites.test/kites.git", "ssh://redacted"},
			{"http://$USER:$PASS@nas", "http://redacted"},
		},
	} {
		for _, text := range texts {
			for kind, encoding := range map[string]textEncoding{"UTF-8": encodingUTF8, "UTF-8 with a mark": encodingUTF8BOM, "UTF-16LE": encodingUTF16LE, "UTF-16BE": encodingUTF16BE} {
				root := t.TempDir()
				file := filepath.Join(root, "configs", "kites", name)
				writeCaptureFile(t, file, encodeText(text[0], encoding))
				report, err := redactShareTree(root, "", "")
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, encodeText(text[1], encoding)) {
					decoded, _, _ := decodeText(got)
					t.Errorf("%s in %s: %s\n got %s\nwant %s", name, kind, text[0], decoded, text[1])
				}
				if want := strings.Count(text[1], "redacted") - strings.Count(text[1], "redacted@"); report.Rules[RedactRuleLogin] < max(want, 1) {
					t.Errorf("%s in %s: %s: rules = %v, want %d logins", name, kind, text[0], report.Rules, want)
				}
			}
			if again, count := cutLogins(text[1]); again != text[1] || count != 0 {
				t.Errorf("%s: a second time gives %s", text[1], again)
			}
		}
	}
}

// A password, a token or a key in the query goes in the same way.
func TestAShareCutsAnAddressWithASecretInItsQuery(t *testing.T) {
	for text, want := range map[string]string{
		`{"a":"https://nas/a?b=1&access_token=kite7","c":1}`:                                `{"a":"https://redacted","c":1}`,
		`{"a":"https://nas/a?b=1\u0026sig=kite7","c":1}`:                                    `{"a":"https://redacted","c":1}`,
		"https://kites.test/a?creds=kite7":                                                  "https://redacted",
		"https://kites.test/a?authorization=kite7":                                          "https://redacted",
		"https://kites.test/a?bearer=kite7":                                                 "https://redacted",
		`<a b="https://nas/a?b=1&amp;api_key=kite7" c="d"/>`:                                `<a b="https://redacted" c="d"/>`,
		"a: https://nas/#id_token=kite7\nb: 1":                                              "a: https://redacted\nb: 1",
		"a=\"jdbc:mysql://nas/a?password=ki\"te&7\" # b\nc=1":                               "a=\"jdbc:mysql://redacted\"\nc=1",
		"a={ b = \"https://nas/?token=kite7\", c = 1 }":                                     "a={ b = \"https://redacted\"}",
		"a(https://nas/?token=kite7);":                                                      "a(https://redacted);",
		"a([https://nas/?token=ki(7)]),":                                                    "a([https://redacted]),",
		"a=\"https://nas/?token=ki@te\"7\"":                                                 "a=\"https://redacted\"",
		"/* don't https://nas/?token=kite7 it's */":                                         "/* don't https://redacted*/",
		"/* https://nas/?token=kite7 */ a = 1":                                              "/* https://redacted*/",
		"a(\"https://nas/?token=kite7\"); // b":                                             "a(\"https://redacted\");",
		"bash -c \"open 'https://nas/?token=kite7' | jq .\"":                                "bash -c \"open 'https://redacted'\"",
		"open \"https://docs.kites.test\" # &token=kite7":                                   "open \"https://redacted\"",
		"<a>https://nas/?token=ki<te7</a>":                                                  "<a>https://redacted</a>",
		"a=https://nas/?password=ki</te7>":                                                  "a=https://redacted",
		"https://ann@nas/?token=kite7":                                                      "https://redacted",
		registryHead + `"A"="https://nas/?client_secret=kite7"` + "\r\n":                    registryHead + `"A"="https://redacted"` + "\r\n",
		registryHead + "\"A\"=hex(2):" + registryBytes16("https://nas/?pwd=kite7") + "\r\n": registryHead,
	} {
		if got, counts := shared(text); got != want || counts[RedactRuleLogin] != 1 {
			t.Errorf("%s\n got %s (%v)\nwant %s", text, got, counts, want)
		}
	}
}

func TestAShareKeepsWhatHasNoSignOfALogin(t *testing.T) {
	for text, want := range map[string]string{
		"ann@kites.test":                                                              "redacted@example.invalid",
		"mailto:ann@kites.test":                                                       "mailto:redacted@example.invalid",
		"git@code.kites.test:kites/kites.git":                                         "redacted@example.invalid:kites/kites.git",
		"ann@kites.test or https://kites.test/a":                                      "redacted@example.invalid or https://kites.test/a",
		"https://hooks.kites.test/services/T0/B0/kite7":                               "https://hooks.kites.test/services/T0/B0/kite7",
		"https://kites.test/a?code=kite7&sid=kite8&p=kite9":                           "https://kites.test/a?code=kite7&sid=kite8&p=kite9",
		"https://kites.test/a?b=1&c=2\n@d":                                            "https://kites.test/a?b=1&c=2\n@d",
		`{"a":"https://kites.test/a","b":"@c"}`:                                       `{"a":"https://kites.test/a","b":"@c"}`,
		`<a b="https://kites.test/a" c="@d">e@f</a>`:                                  `<a b="https://kites.test/a" c="@d">e@f</a>`,
		`<a xmlns="http://kites.test/a"><b>c@d</b></a>`:                               `<a xmlns="http://kites.test/a"><b>c@d</b></a>`,
		registryHead + `"A"="https://kites.test/a"` + "\r\n\"B\"=\"@c\"\r\n":          registryHead + `"A"="https://kites.test/a"` + "\r\n\"B\"=\"@c\"\r\n",
		registryHead + "\"A\"=hex(7):" + registryBytes16("https://a", "b@c") + "\r\n": registryHead + "\"A\"=hex(7):" + registryBytes16("https://a", "b@c") + "\r\n",
	} {
		if got, counts := shared(text); got != want || counts[RedactRuleLogin] != 0 {
			t.Errorf("%s\n got %s (%v)\nwant %s", text, got, counts, want)
		}
	}
}

// writtenIn has each kind of file. It writes one line with the address, as a program writes it or as a person types
// it. Each kind has a begin and an end of the file.
var writtenIn = []struct {
	name, begin, end string
	line             func(i int, address string) string
}{
	{"ini", "[a]\n", "", func(i int, address string) string { return "proxy=" + address }},
	{"ini in quotes", "[a]\n", "", func(i int, address string) string { return `proxy="` + address + `"` }},
	{"env", "", "", func(i int, address string) string {
		return "export HTTPS_PROXY='" + strings.ReplaceAll(address, "'", `'\''`) + "'"
	}},
	{"env in double quotes", "", "", func(i int, address string) string {
		return `HTTPS_PROXY="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(address) + `"`
	}},
	{"yaml", "", "", func(i int, address string) string { return "a: " + address }},
	{"yaml in quotes", "", "", func(i int, address string) string { return "- '" + strings.ReplaceAll(address, "'", "''") + "'" }},
	{"yaml in double quotes", "", "", func(i int, address string) string { return "a: " + inJSON(address) }},
	{"json", "{\n", "  \"z\": 1\n}\n", func(i int, address string) string { return fmt.Sprintf(`  "a%d": %s,`, i, inJSON(address)) }},
	{"json with numbers for all signs", "{\n", "  \"z\": 1\n}\n", func(i int, address string) string {
		return fmt.Sprintf(`  "a%d": "%s",`, i, strings.ReplaceAll(inNumbers(address), inNumbers(cutAddress), cutAddress))
	}},
	{"json as it was typed", "{\n", "  \"z\": 1\n}\n", func(i int, address string) string { return fmt.Sprintf(`  "a%d" = "%s",`, i, address) }},
	{"xml text", "<a>\n", "</a>\n", func(i int, address string) string { return "<b>" + inXML(address) + "</b>" }},
	{"xml attribute", "<a>\n", "</a>\n", func(i int, address string) string { return `<b c="` + inXML(address) + `" d="e"/>` }},
	{"xml section", "<a>\n", "</a>\n", func(i int, address string) string {
		return "<b><![CDATA[" + strings.ReplaceAll(address, "]]>", "]]]]><![CDATA[>") + "]]></b>"
	}},
	{"xml as it was typed", "<a>\n&\n", "</a>\n", func(i int, address string) string { return "<b>" + address + "</b>" }},
	{"properties", "", "", func(i int, address string) string {
		return "a=" + strings.NewReplacer(`\`, `\\`, ":", `\:`, "=", `\=`, "#", `\#`, "!", `\!`).Replace(address)
	}},
	{"registry text", registryHead, "", func(i int, address string) string {
		return fmt.Sprintf(`"a%d"="%s"`, i, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(address))
	}},
	{"registry hex(2)", registryHead, "", func(i int, address string) string {
		return fmt.Sprintf(`"a%d"=hex(2):%s`, i, registryBytes16(address))
	}},
	{"registry hex(7)", registryHead, "", func(i int, address string) string {
		return fmt.Sprintf(`"a%d"=hex(7):%s`, i, registryBytes16("a=b", "c="+address, ""))
	}},
}

func inJSON(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}

func inNumbers(text string) string {
	var out strings.Builder
	for _, unit := range utf16.Encode([]rune(text)) {
		fmt.Fprintf(&out, `\u%04x`, unit)
	}
	return out.String()
}

func inXML(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text))
	return out.String()
}

// randomPasswords gives passwords of 4 to 20 signs, from all signs that a keyboard has and some other letters.
func randomPasswords(count int) []string {
	signs := []rune("éßøжд漢字😀")
	for sign := ' '; sign <= '~'; sign++ {
		signs = append(signs, sign)
	}
	random := rand.New(rand.NewSource(20261229))
	passwords := make([]string, count)
	for i := range passwords {
		password := make([]rune, 4+random.Intn(17))
		for at := range password {
			password[at] = signs[random.Intn(len(signs))]
		}
		passwords[i] = string(password)
	}
	return passwords
}

// Whatever a password is, a share has nothing of it. In each kind of file, the line of a login is the same with each
// password. A comma or a semicolon can stay from the end of a line.
func TestAShareHasNothingOfAPassword(t *testing.T) {
	const inAFile = 500
	passwords := randomPasswords(100_000)
	addresses := []func(string) string{
		func(password string) string { return "http://ann:" + password + "@nas:8080/a" },
		func(password string) string { return "http://nas:8080/a?password=" + password },
		func(password string) string { return "http://ann:" + url.QueryEscape(password) + "@nas:8080/a" },
		func(password string) string { return "http://nas:8080/a?password=" + password + "&b=1" },
	}
	for _, kind := range writtenIn {
		t.Run(kind.name, func(t *testing.T) {
			bytesOnly := strings.HasPrefix(kind.name, "registry hex")
			for from := 0; from < len(passwords); from += inAFile {
				var before, want strings.Builder
				before.WriteString(kind.begin)
				want.WriteString(kind.begin)
				for i, password := range passwords[from : from+inAFile] {
					address := addresses[(from+i+from/inAFile)%len(addresses)](password)
					if strings.HasSuffix(address, `\`) {
						address += "&b=1" // at the end of a line it takes the next line along
					}
					before.WriteString(kind.line(i, address) + "\r\n")
					if line := kind.line(i, "http://"+cutAddress); !bytesOnly {
						want.WriteString(line + "\r\n")
					}
				}
				before.WriteString(kind.end)
				want.WriteString(kind.end)
				got, count := cutLogins(before.String())
				if count != inAFile {
					t.Fatalf("%d logins of %d", count, inAFile)
				}
				if got == want.String() {
					continue
				}
				lines, wanted := strings.Split(got, "\r\n"), strings.Split(want.String(), "\r\n")
				for i, password := range passwords[from : from+inAFile] {
					at := i + strings.Count(kind.begin, "\n")
					if at >= len(wanted) || at >= len(lines) {
						break
					}
					if left := partOf(password, lines[at], wanted[at]); left != "" {
						t.Fatalf("%q is left of %q in %s", left, password, lines[at])
					}
					if strings.TrimRight(lines[at], ",; ") != strings.TrimRight(wanted[at], ",; ") {
						t.Fatalf("%q gives %q, want %q", password, lines[at], wanted[at])
					}
				}
			}
		})
	}
}

// partOf gives four signs of password that line has and that are not in its surroundings.
func partOf(password, line, surroundings string) string {
	signs := []rune(password)
	for at := 0; at+4 <= len(signs); at++ {
		if part := string(signs[at : at+4]); strings.Contains(line, part) && !strings.Contains(surroundings, part) {
			return part
		}
	}
	return ""
}

// A program can store a text of a program that stores a text, each with its own escapes.
func TestAShareReadsEscapesInEscapes(t *testing.T) {
	const address = "http://ann:kite7@nas"
	for name, escape := range map[string]func(text string) string{
		"an address in an address": url.QueryEscape,
		"JSON in JSON": func(text string) string {
			data, _ := json.Marshal(text)
			return strings.Trim(strings.ReplaceAll(string(data), "@", `\u0040`), `"`)
		},
		"XML in XML": func(text string) string {
			return strings.NewReplacer("&", "&amp;", "@", "&#64;", ":", "&#58;").Replace(text)
		},
	} {
		text := address
		for times := 1; times <= 8; times++ {
			text = escape(text)
			cut, logins := cutLogins("proxy=" + text)
			if logins != 1 || strings.Contains(cut, "kite7") || !strings.HasSuffix(cut, "redacted") {
				t.Errorf("%s, %d times: %q becomes %q", name, times, text, cut)
			}
		}
	}
}

func TestAShareEndsInTime(t *testing.T) {
	const size = 1 << 20
	for _, piece := range []string{
		"http://a:b", "http://a:b@c\n", "http://a:b@c\\\n", "://", `:\/\/`, `"http://a:b\"`, `"http://a:b@c",`, "?token=", "%25", `\\`, "&amp;", "<", "<a>", "<![CDATA[", "<!--", "\"", "'", "@", "[", "\"a\"=\"", "\"a\"=hex:00,\\\n", "/*", "a", "(", "[(", ")]", "<a", "x<!---->", `\"'`,
	} {
		for _, begin := range []string{"http://a:b@c ", "{\"a\":\"http://a:b@c\",\n", "<a>http://a:b@c", registryHead + "\"a\"=\"http://a:b@c\"\r\n"} {
			start := time.Now()
			cutLogins(begin + strings.Repeat(piece, size/len(piece)))
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("a file of %q behind %q takes %v", piece, begin, took)
			}
		}
	}
	const brackets = size / 32
	for _, sign := range []string{"@", "?token="} {
		start := time.Now()
		cutLogins(strings.Repeat("([{<", brackets) + "https://a" + sign + strings.Repeat(">}])", brackets))
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%d brackets around %q take %v", 8*brackets, sign, took)
		}
	}
}
