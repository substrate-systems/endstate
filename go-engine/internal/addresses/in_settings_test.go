// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import (
	"encoding/json"
	"encoding/xml"
	"strings"
	"testing"
	"time"
)

func TestSettingsHoldLogin(t *testing.T) {
	for _, test := range []struct{ name, text string }{
		{"settings.json", `{ "http.proxy": "http://ann:kite7@proxy.kites.test:8080" }`},
		{"settings.json", "{\n  // the proxy\n  \"proxy\": \"http://ann:kite7@proxy.kites.test\", // from home\n}"},
		{"settings.json", `{"feed":"https:\/\/ann:kite7@feed.kites.test\/list"}`},
		{"settings.json", `{"files.exclude":{"**/*.tmp":true},` + "\n" + `"feed":"https://ann:kite7@feed.kites.test/list"}`},
		{".profile", "export HTTPS_PROXY=http://ann:kite7@proxy:8080\n"},
		{".bashrc", "alias kites='curl https://ann:kite7@files.kites.test/list'\n"},
		{"config", "[url \"https://ann:kite7@code.kites.test/\"]\n\tinsteadOf = https://code.kites.test/\n"},
		{"config", "url = https://ghp_a1b2c3d4e5f6a1b2c3d4@code.kites.test/ann/kites.git\n"},
		{"config", "url = https://ghp_a1b2c3d4e5f6a1b2c3d4:x-oauth-basic@code.kites.test/ann/kites.git\n"},
		{"cache.toml", `url = "redis://:kite7@store.kites.test:6379"`},
		{"data.yaml", "url: mongodb+srv://ann:kite7@data.kites.test/list\n"},
		{"data.yaml", "url: postgres://ann:ki%20te@[2001:db8::1]:5432/list\n"},
		{"data.yaml", "url: jdbc:mysql://data.kites.test/list?user=ann&password=kite\n"},
		{"data.yaml", "url: jdbc:sqlserver://data.kites.test;user=ann;password=kite7\n"},
		{"options.xml", `<option value="https://files.kites.test/a?b=1&amp;password=kite7"/>`},
		{"options.xml", "<!-- a proxy --><option value=\"http://ann:kite7@proxy\"/>"},
		{"options.xml", "<!-- one\ntwo --><option value=\"http://ann:kite7@proxy\"/>"},
		{"list.m3u", "https://radio.kites.test/live?token=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?access_token=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?X-Amz-Date=1&X-Amz-Signature=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?sv=1&sig=a1b2c3d4e5%2Bf%3D\n"},
		{"list.m3u", "https://radio.kites.test/live?apikey=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?api-key=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?SharedAccessKey=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?client_secret=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live#id_token=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/go?to=https://ann:kite7@files.kites.test/\n"},
		{"notes.md", "See [the list](https://files.kites.test/list?token=a1b2c3d4e5).\n"},
		{"settings.json", `{"feed":"https://files.kites.test/list?a=1\u0026token=a1b2c3d4e5"}`},
		{"list.m3u", "https://radio.kites.test/go?to=https://files.kites.test/&token=a1b2c3d4e5\n"},
		// Signs with a meaning of their own that nobody escaped.
		{"settings.json", `"http://ann:ki!te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki#te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki%te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki@te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki/te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki?te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki'te7@proxy:8080"`},
		{"settings.json", `"http://ann:ki\"te7@proxy:8080"`},
		{"settings.json", `"http://ann:2468#kite@proxy:8080"`},
		{"settings.json", `"http://KITES\\ann:kite7@proxy:8080"`},
		{"options.xml", `<option value="http://ann:ki&lt;te7@proxy:8080"/>`},
		{"settings.json", `"http://ann:/kite7@proxy/list"`},
		{"settings.json", `"http://ann:?kite7@proxy/list"`},
		{"settings.json", `"http://ann:#kite7@proxy/list"`},
		{"settings.json", `"http://ann:` + strings.Repeat("ki!te7", 60) + `@proxy:8080"`},
		{"options.ini", `proxy=http://ann:ki"te7@proxy:8080`},
		{"options.ini", `proxy=http://ann:ki<te7@proxy:8080`},
		{"options.ini", `proxy=http://ann:ki>te7@proxy:8080`},
		// As XML and a properties file write a sign.
		{"options.xml", `<option>http://ann:ki&quot;te7@proxy:8080</option>`},
		{"options.xml", `<option>http://ann:ki&#34;te7@proxy:8080</option>`},
		{"options.xml", `<option>http://ann:kite7&#64;proxy:8080</option>`},
		{"options.xml", `<option value="http://ann:ki&#x22;te7&#x40;proxy:8080"/>`},
		{"options.properties", `proxy=http\://ann\:ki\=te\#7@proxy\:8080`},
		{"options.properties", `list=https\://files.kites.test/list?a\=1&token\=a1b2c3d4e5`},
		// Passwords that are not strong, but no placeholder either.
		{"settings.json", `"http://ann:Test1234@proxy:8080"`},
		{"settings.json", `"http://ann:secret1@proxy:8080"`},
		{"settings.json", `"http://ann:proxy2024@proxy:8080"`},
		{"settings.json", `"http://ann:password123@proxy:8080"`},
		{"settings.json", `"http://admin:admin@proxy:8080"`},
		{"settings.json", `"http://ann:k7@proxy:8080"`},
		{"settings.json", `"http://ann[:kite7]@proxy:8080"`},
		{"settings.json", `"http://ann:password]@proxy:8080"`},
		{"settings.json", `"http://ann:kite7@$HOST:8080"`},
		// Outside JSON a backslash before a letter is a sign of the name.
		{"options.ini", `proxy=http://KITES\nancy:kite7@proxy:8080`},
		{"options.ini", `proxy=http://KITES\rita:kite7@proxy:8080`},
		{".profile", `export HTTPS_PROXY="http://KITES\tom:kite7@proxy:8080"`},
		{"options.ini", "[view]\nproxy=" + `http://KITES\nancy:kite7@proxy:8080`},
		{".vimrc", "\" the proxy\nlet proxy = " + `"http://KITES\nancy:kite7@proxy:8080"`},
		// Each name that has a clear meaning.
		{"list.m3u", "https://radio.kites.test/live?pass=kite7\n"},
		{"list.m3u", "https://radio.kites.test/live?pw=kite7\n"},
		{"list.m3u", "https://radio.kites.test/live?passcode=kite7\n"},
		{"list.m3u", "https://radio.kites.test/live?credential=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?creds=a1b2c3d4e5\n"},
		{"list.m3u", "https://radio.kites.test/live?authorization=Bearer%20a1b2c3d4e5\n"},
		// A comment is in the save too.
		{"settings.json", `  // "http.proxy": "http://ann:kite7@proxy.kites.test"`},
		{"settings.json", "/* the proxy\n http://ann:kite7@proxy.kites.test\n*/ {}"},
		{"options.xml", "<a/>\n<!-- http://ann:kite7@proxy.kites.test\nhttp://ann:kite7@proxy.kites.test --><b/>"},
		{".bashrc", "\t# export HTTPS_PROXY=http://ann:kite7@proxy.kites.test"},
		{"options.ini", "; proxy=http://ann:kite7@proxy.kites.test"},
		{"init.lua", "-- http://ann:kite7@proxy.kites.test"},
		{".vimrc", `" http://ann:kite7@proxy.kites.test`},
		{"run.cmd", "REM http://ann:kite7@proxy.kites.test\n:: http://ann:kite7@proxy.kites.test\n@rem http://ann:kite7@proxy.kites.test"},
	} {
		if !SettingsHoldLogin(test.text) {
			t.Errorf("%s: no login found in %q", test.name, test.text)
		}
	}
}

func TestSettingsHoldLoginLeavesOutWhatIsNone(t *testing.T) {
	for _, test := range []struct{ name, text string }{
		// Placeholders and examples.
		{"settings.json", `"http://user:password@host:8080"`},
		{"settings.json", `"http://username:your-password@proxy.kites.test"`},
		{"settings.json", `"http://ann:changeme@proxy.kites.test"`},
		{"settings.json", `"http://ann:***@proxy.kites.test"`},
		{"settings.json", `"http://ann:xxxxxx@proxy.kites.test"`},
		{"settings.json", `"http://<user>:<password>@proxy.kites.test"`},
		{"settings.xml", `"http://ann:&lt;password&gt;@proxy.kites.test"`},
		{"settings.json", `"http://${env:USER}:${env:PASS}@proxy.kites.test"`},
		{".profile", `http://$USER:$PASS@proxy.kites.test`},
		{".profile", `http://ann:$(pass show kites)@proxy.kites.test`},
		{"run.cmd", `http://%USER%:%PASS%@proxy.kites.test`},
		{"list.py", `"http://%s:%s@%s:%d"`},
		{"list.py", `"http://{user}:{word}@{host}"`},
		{"list.md", `http://[user]:[word]@proxy.kites.test`},
		{"list.js", `/https?:\/\/[^:]+:[^@]+@/`},
		{"options.ini", "; proxy=[protocol://][user[:password]@]host[:port]"},
		{"options.ini", "# proxy = scheme://[user[:password]@]host[:port]/"},
		{"settings.json", `"https://ann:kite7@example.com/list"`},
		{"settings.json", `"https://ann:kite7@files.example.org/list"`},
		{"settings.json", `"https://ann:kite7@files.example/list"`},
		{"list.m3u", "https://radio.kites.test/live?token=<token>"},
		{"list.m3u", "https://radio.kites.test/live?token=${TOKEN1234}"},
		{"list.m3u", "https://radio.kites.test/live?token=YOUR_API_KEY"},
		{"list.m3u", "https://radio.kites.test/live?token="},
		{"list.m3u", "https://example.com/live?token=a1b2c3d4e5"},
		// Names and values that mean no login.
		{"list.m3u", "https://radio.kites.test/live?key=a1b2c3d4e5"},
		{"list.m3u", "https://radio.kites.test/live?code=a1b2c3d4e5&session=a1b2c3d4e5&auth=a1b2c3d4e5"},
		{"list.m3u", "https://radio.kites.test/live?nextPageToken=a1b2c3d4e5&keyboard=a1b2c3d4e5"},
		{"list.m3u", "https://radio.kites.test/live?compass=kite7&credentials=include&pat=a1b2c3d4e5"},
		{"list.m3u", "https://radio.kites.test/live?forgot_password=true&password=1"},
		{"list.m3u", "https://radio.kites.test/live?token=refresh"},
		{"list.m3u", "https://radio.kites.test/token/a1b2c3d4e5"},
		// A user name alone, and an @ that comes before no host.
		{"config", "ssh://git@code.kites.test/ann/kites.git"},
		{"config", "git@code.kites.test:ann/kites.git"},
		{"config", "https://ann@code.kites.test/ann/kites.git"},
		{"package.json", `"string-width-cjs": "npm:string-width@^4.2.0"`},
		{"list.yaml", "image: docker://kites:1.2@sha256:a1b2c3d4e5"},
		{"list.md", "https://web.kites.test/@ann:kites/list and mailto:ann@kites.test"},
		{"settings.json", `{"$schema": "https://json.kites.test/schema?version=2#definitions"}`},
		{"settings.json", `"http://localhost:8080/@ann/kites"`},
		{"settings.json", `"http://localhost:8080/?mail=ann@kites.test"`},
		{".profile", "http://localhost:$PORT/@ann/kites"},
		{"list.js", "`http://localhost:${port}/@ann/kites`"},
		{"list.md", "http://host:port/@ann/kites"},
		{"list.md", "open 'http://localhost:8080','ann@kites.test'"},
		{"list.html", "<b>http://localhost:8080</b><i>ann@kites.test</i>"},
		{"list.html", "&lt;b&gt;http://localhost:8080&lt;/b&gt;&lt;i&gt;ann@kites.test&lt;/i&gt;"},
		{"list.json", `"see http://localhost:8080\nann@kites.test"`},
		{"settings.jsonc", "// notes\n/* of\n mine */ " + `{"text":"see http://localhost:8080\nann@kites.test"}`},
		{"list.json", "\ufeff [\n\"see http://localhost:8080" + `\nann@kites.test"]`},
		{"list.txt", `file://C:\kites\ann@home\list.txt`},
		{"list.js", `"https://([^:]+):([^@]+)@kites.test/"`},
		{"list.html", `<b>http://localhost:$PORT</b><i>ann@kites.test</i>`},
		{"list.txt", `see "x http://kites","ann@kites.test"`},
		{"list.txt", `app://C:/kites/ann@home`},
		{"list.properties", `list=http\://localhost\:8080/@ann/kites`},
		// The key of a badge is for everyone.
		{"list.md", "[![a](https://web.kites.test/list/badge.svg?token=a1b2c3d4e5)](https://web.kites.test/list)"},
	} {
		if SettingsHoldLogin(test.text) {
			t.Errorf("%s: %q counts as a login", test.name, test.text)
		}
	}
}

// A password can have each sign at each place, and each kind of file writes it in its own way.
func TestSettingsHoldLoginWithEachSignOfAPassword(t *testing.T) {
	kinds := map[string]func(string) string{
		"json": func(address string) string {
			text, _ := json.Marshal(map[string]string{"a": address, "b": "c"})
			return string(text)
		},
		"xml": func(address string) string {
			var text strings.Builder
			_ = xml.EscapeText(&text, []byte(address))
			return `<a b="` + text.String() + `" c="d">` + text.String() + `</a>`
		},
		"xml text": func(address string) string {
			var text strings.Builder
			_ = xml.EscapeText(&text, []byte(address))
			return `<a>` + text.String() + `</a>`
		},
		"registry": func(address string) string {
			return `"a"="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(address) + `"`
		},
		"properties": func(address string) string {
			return "a=" + strings.NewReplacer(`\`, `\\`, ":", `\:`, "=", `\=`, "#", `\#`, "!", `\!`).Replace(address)
		},
		"ini": func(address string) string { return "a=" + address + "\nb=c" },
	}
	for kind, write := range kinds {
		for sign := '!'; sign <= '~'; sign++ {
			for _, password := range []string{string(sign) + "Kite9", "Ki" + string(sign) + "te9", "Kite9" + string(sign)} {
				for _, host := range []string{"proxy.kites.test:8080/a", "proxy/a"} {
					if text := write("http://ann:" + password + "@" + host); !SettingsHoldLogin(text) {
						t.Errorf("%s: no login found in %s", kind, text)
					}
				}
			}
		}
	}
}

// A file of addresses, without an end of a line, takes no longer than a file of words.
func TestSettingsHoldLoginEndsInTime(t *testing.T) {
	const size = 1 << 20
	for _, piece := range []string{
		"http://a", "://", "://?", "http://a:b@example.com", "http://a?token=", "&password=x://a", "//", "/*", "<!--", "\n# http://ann:kite7@proxy", `\/`, "&amp;://",
		"http://a:" + strings.Repeat("pass", 64) + "@b ", "http://a:b", "http://a:b'", "http://a:b@", `:\/\/`, `a:\/\/`, `a\://`, `"http://a:b\"`,
		"http://a?password=b#", "&password=k!", "#password=", "&amp;", "&#64;", "@", "a", `<`,
	} {
		start := time.Now()
		many := strings.Repeat(piece, size/len(piece))
		SettingsHoldLogin("http://a " + many + "http://a:b?password=" + many)
		SettingsHoldLogin(`"` + many)
		SettingsHoldLogin("/*" + many)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("a file of %q takes %v", piece[:min(len(piece), 30)], took)
		}
	}
}
