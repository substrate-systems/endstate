// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// shippedRule gives the rule that a module of the catalogue has for the file with this name.
func shippedRule(t *testing.T, id, name string) *modules.FileWithoutLogin {
	t.Helper()
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for i, rule := range catalog[id].Secrets.WithoutLogin {
		if strings.HasSuffix(rule.File, `\`+name) {
			return &catalog[id].Secrets.WithoutLogin[i]
		}
	}
	t.Fatalf("%s has no rule for %s", id, name)
	return nil
}

// session is a last session with one folder pair. More goes in front of the second side.
func session(left, right, more string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<FreeFileSync XmlType="GUI" XmlFormat="23">
    <Notes/>
    <Compare>
        <Variant>TimeAndSize</Variant>
        <Symlinks>Exclude</Symlinks>
        <IgnoreTimeShift/>
    </Compare>
    <Synchronize>
        <Differences LeftOnly="right" LeftNewer="right" RightNewer="none" RightOnly="none"/>
        <DeletionPolicy>RecycleBin</DeletionPolicy>
        <VersioningFolder Style="Replace"/>
    </Synchronize>
    <Filter>
        <Include>
            <Item>*</Item>
        </Include>
        <Exclude>
            <Item>\System Volume Information\</Item>
            <Item>*.tmp &amp; more</Item>
        </Exclude>
        <SizeMin Unit="None">0</SizeMin>
    </Filter>
    <FolderPairs>
        <Pair>
            <Left>` + left + `</Left>` + more + `
            <Right>` + right + `</Right>
        </Pair>
        <Pair>
            <Left>C:\Letters</Left>
            <Right>E:\Letters</Right>
        </Pair>
    </FolderPairs>
    <Errors Ignore="false" Retry="0" Delay="5"/>
    <PostSyncCommand Condition="Completion"/>
    <LogFolder/>
    <EmailNotification Condition="Always"/>
</FreeFileSync>
`
}

// Folder pairs without a login come as they are, down to the last sign.
func TestFolderPairsWithoutALoginComeAsTheyAre(t *testing.T) {
	rule := shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	for _, right := range []string{
		`E:\Photos`, `\\server\share\Photos`, `[Backup disk]\Photos`, `%UserProfile%\Photos &amp; more`, ``,
		`sftp://ann@files.example.com:222/photos|timeout=20|chan=2|zlib|keyfile=C:\Keys\ann@home.ppk`,
		`sftp://ann@files.example.com/photos@home|pwprompt`,
		`sftp://ann@[::1]:80/photos|agent`, `ftp://files.example.com/photos|ssl`, `ftp://files.example.com:2121/photos`,
		`gdrive:\ann@example.com:Family\Photos|timeout=20`, `gdrive:\ann@example.com\Photos: 2024`, `gdrive:\ann@example.com:Family\Photos: 2024|timeout=20`,
		`D:\Mail\ann@example.com`, `\\?\D:\Mail\ann@example.com`, `%UserProfile%\Mail\ann@example.com`, `C:\Photos\@old; D:\Photos\@old`,
		`sftp://ann@[2001:db8::1]:22/photos`, `sftp://ann@files.example.com:222/photos@home`, `ftp:ann@files.example.com/photos`,
		`sftp://%UserName%@files.example.com:222/photos`,
	} {
		content := session(`C:\Photos`, right, "")
		if right == "" {
			content = strings.Replace(content, "<Right></Right>", "<Right/>", 1)
		}
		saved, words, err := savedWithout(rule, []byte("\xef\xbb\xbf"+strings.ReplaceAll(content, "\n", "\r\n")))
		if err != nil || len(words) != 0 || string(saved) != content {
			t.Errorf("%q: %v, without %q:\n%s", right, err, words, saved)
		}
	}
}

// passwordOf reads an address as FreeFileSync does and gives the password in it.
func passwordOf(address string) (password string) {
	address = strings.TrimSpace(address)
	kind, rest, _ := strings.Cut(address, ":")
	if !strings.EqualFold(kind, "sftp") && !strings.EqualFold(kind, "ftp") {
		return ""
	}
	if login, server, found := strings.Cut(strings.TrimLeft(rest, `/\`), "@"); found {
		_, password, _ = strings.Cut(login, ":")
		rest = server
	}
	_, options, _ := strings.Cut(rest, "|")
	for _, option := range strings.Split(options, "|") {
		if text, is := strings.CutPrefix(strings.ToLower(strings.TrimSpace(option)), "pass64="); is && text != "" {
			password = text
		}
	}
	return password
}

func TestALoginInAFolderPairStaysOut(t *testing.T) {
	const password = "Kite9lamp"
	encoded := base64.StdEncoding.EncodeToString([]byte(password))
	entities := ""
	for _, sign := range encoded {
		entities += fmt.Sprintf("&#x%02X;", sign)
	}
	rule := shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	for address, want := range map[string]string{
		"sftp://ann@files.example.com:222/photos|timeout=20|pass64=" + encoded + "|zlib": "sftp://ann@files.example.com:222/photos|timeout=20|pwprompt|zlib",
		"ftp://ann@files.example.com/photos|ssl|pass64=" + encoded:                       "ftp://ann@files.example.com/photos|ssl|pwprompt",
		"ftp://files.example.com/photos|pass64=" + encoded:                               "ftp://files.example.com/photos|pwprompt",
		"sftp://ann@files.example.com/photos| PASS64 = " + encoded:                       "sftp://ann@files.example.com/photos|pwprompt",
		"SFTP:\\\\ann@files.example.com\\photos|Pass64=" + encoded:                       "SFTP:\\\\ann@files.example.com\\photos|pwprompt",
		"sftp://ann@files.example.com/photos|pass64=" + entities:                         "sftp://ann@files.example.com/photos|pwprompt",
		"sftp://ann@files.example.com/photos|pa<!-- a -->ss64=" + encoded:                "sftp://ann@files.example.com/photos|pwprompt",
		"<![CDATA[sftp://ann@files.example.com/photos|pass64=" + encoded + "]]>":         "sftp://ann@files.example.com/photos|pwprompt",
		"sftp://ann:" + password + "@files.example.com/photos":                           "sftp://ann@files.example.com/photos|pwprompt",
		"  Ftp:ann:" + password + "@files.example.com:21":                                "  Ftp:ann@files.example.com:21|pwprompt",
		"ftp://ann:a/b@" + password + "@files.example.com/photos|ssl":                    "ftp://ann@files.example.com/photos|pwprompt|ssl",
		"ftp://ann:2024/" + password + "@files.example.com/photos":                       "ftp://ann@files.example.com/photos|pwprompt",
		"ftp://ann:a|" + password + "@files.example.com/photos":                          "ftp://ann@files.example.com/photos|pwprompt",
		"ftp://:" + password + "@files.example.com/photos":                               "ftp://@files.example.com/photos|pwprompt",
	} {
		for _, content := range []string{session(address, `C:\Photos`, ""), session(`C:\Photos`, address, "")} {
			saved, words, err := savedWithout(rule, []byte(content))
			if err != nil || !slices.Equal(words, []string{"the passwords of servers"}) {
				t.Errorf("%s: %v, without %q", address, err, words)
				continue
			}
			var left struct {
				Pairs []struct{ Left, Right string } `xml:"FolderPairs>Pair"`
				Rows  []string                       `xml:"Filter>Exclude>Item"`
			}
			if err := xml.Unmarshal(saved, &left); err != nil {
				t.Fatal(err)
			}
			pair := left.Pairs[0]
			if pair.Left == `C:\Photos` {
				pair.Left, pair.Right = pair.Right, pair.Left
			}
			if pair.Left != want || pair.Right != `C:\Photos` || len(left.Pairs) != 2 || len(left.Rows) != 2 || passwordOf(pair.Left) != "" {
				t.Errorf("%s became %+v", address, left)
			}
			noLoginIn(t, saved, password, encoded)
		}
	}
}

func noLoginIn(t *testing.T, saved []byte, logins ...string) {
	t.Helper()
	for _, login := range logins {
		if strings.Contains(strings.ToLower(string(saved)), strings.ToLower(login)) {
			t.Errorf("%q is in\n%s", login, saved)
		}
	}
}

// Whatever the parts of an address are, the save has none in which FreeFileSync finds a password.
func TestNoAddressKeepsAPassword(t *testing.T) {
	rule := shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	comes := 0
	for _, scheme := range []string{"sftp://", "ftp:", "FTP:\\", " sftp:///"} {
		for _, login := range []string{"", "ann@", "ann:kite@", "ann:12@", "ann:12/kite@", "ann:ki@te@", "ann:ki/@te@", "ann:|kite@", "ann:|zlib@", ":kite@", "home\\ann:kite@", "ann:a:kite@", "ann:%PW%@"} {
			for _, server := range []string{"files.example.com", "files.example.com:22", "::1", "[::1]:22", ""} {
				for _, folder := range []string{"", "/a", "/a@b", "\\a:kite@b"} {
					for _, options := range []string{"", "|pass64=a2l0ZQ==", "|zlib|pass64=a2l0ZQ==|con=2", "||pass64=a2l0ZQ==", "|pass64:kite", "|keyfile=C:\\a@b|pass64 = a2l0ZQ==", "|token=kite", "|pass64=x@kite"} {
						address := scheme + login + server + folder + options
						saved, _, err := savedWithout(rule, []byte(session("C:\\Photos", address, "")))
						if err != nil {
							continue
						}
						comes++
						var left struct {
							Right string `xml:"FolderPairs>Pair>Right"`
						}
						if err := xml.Unmarshal(saved, &left); err != nil {
							t.Fatal(err)
						}
						if password := passwordOf(left.Right); password != "" || strings.Contains(left.Right, "a2l0") || strings.Contains(left.Right, "kite") && !strings.Contains(folder, "kite") {
							t.Errorf("%q came as %q with %q", address, left.Right, password)
						}
					}
				}
			}
		}
	}
	if comes < 1000 {
		t.Errorf("only %d addresses came", comes)
	}
}

func TestAFileThatCanStillHoldALoginStaysOut(t *testing.T) {
	const address = `sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w`
	good := session(address, `C:\Photos`, "")
	rule := shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	if _, _, err := savedWithout(rule, []byte(good)); err != nil {
		t.Fatal(err)
	}
	wide := []byte{0xff, 0xfe}
	for _, sign := range []byte(good) {
		wide = append(wide, sign, 0)
	}
	for name, content := range map[string]string{
		"empty":                               "",
		"cut in the login":                    good[:strings.Index(good, "S2l0")+4],
		"cut at the end":                      good[:len(good)-3],
		"two files in one":                    good + good,
		"text after it":                       good + address,
		"another encoding":                    strings.Replace(good, "utf-8", "windows-1252", 1),
		"wide signs":                          string(wide),
		"a broken sign":                       strings.Replace(good, "photos", "ph\xffotos", 1),
		"a named text":                        strings.Replace(good, "<FreeFileSync", "<!DOCTYPE FreeFileSync [<!ENTITY a \""+address+"\">]>\n<FreeFileSync", 1),
		"an unknown name":                     strings.Replace(good, "\n    <Notes/>", "\n    <Servers>kite</Servers>", 1),
		"an unknown attribute":                strings.Replace(good, `Retry="0"`, `Retry="0" Login="kite"`, 1),
		"another kind of name":                strings.Replace(good, "<Notes/>", `<x:Notes xmlns:x="urn:a"/>`, 1),
		"another root":                        `<Other>` + address + `</Other>`,
		"text beside elements":                strings.Replace(good, "<Pair>", "<Pair>"+address, 1),
		"an unknown option":                   session("sftp://ann@files.example.com/photos|key=kite", `C:\Photos`, ""),
		"a login of the web":                  session("https://ann:kite@files.example.com/photos", `C:\Photos`, ""),
		"an @ in a typed path":                session("ftp://ann:kite@files.example.com/a@b", `C:\Photos`, ""),
		"a login in a sentence":               session("see ftp://ann:kite@files.example.com", `C:\Photos`, ""),
		"a kind in a variable":                session("%REMOTE%ann:kite@files.example.com/photos", `C:\Photos`, ""),
		"a server in it":                      session("%REMOTE%files.example.com/ann@home:kite", `C:\Photos`, ""),
		"a login after it":                    session(`C:\Photos\%PLACE%\ann:kite@files.example.com`, `C:\Photos`, ""),
		"a login of no kind":                  session("ann:kite@files.example.com", `C:\Photos`, ""),
		"an @ in the name":                    session("ann@example.com:kite@files.example.com", `C:\Photos`, ""),
		"a number in the login":               session("ann@example.com:22/kite@files.example.com", `C:\Photos`, ""),
		"a folder in the login":               session(`ann:\kite@files.example.com`, `C:\Photos`, ""),
		"a login in a filter":                 strings.Replace(good, `<Item>*.tmp`, `<Item>ann:kite@files.example.com</Item><Item>*.tmp`, 1),
		"a login in an address":               session("gdrive:\\ann:kite@example.com/photos", `C:\Photos`, ""),
		"a login in a folder of Google Drive": session("gdrive:\\ann@example.com\\ann:kite@example.com", `C:\Photos`, ""),
		"too deep":                            strings.Replace(good, "<Notes/>", strings.Repeat("<Filter>", 200)+strings.Repeat("</Filter>", 200), 1),
		"too large":                           strings.Replace(good, "<Notes/>", "<Notes>"+strings.Repeat("a", int(configdoc.SavedLines.Bytes))+"</Notes>", 1),
	} {
		if saved, _, err := savedWithout(rule, []byte(content)); err == nil {
			t.Errorf("%s: the save has\n%s", name, saved)
		} else if strings.Contains(err.Error(), "ann") || strings.Contains(err.Error(), "kite") {
			t.Errorf("%s: the error quotes the file: %v", name, err)
		}
	}
}

// A rule that takes out one part can bring two others together. Then nobody has proved that the result is free of
// a login.
func TestARuleHasToChangeNothingInItsOwnResult(t *testing.T) {
	for format, content := range map[string]string{modules.FormatXML: "<a>%s</a>", modules.FormatJSON: `{"a":"%s"}`} {
		rule := &modules.FileWithoutLogin{What: "the notes", Format: format, Names: []string{"a"}, Replace: []modules.ReplacedText{{Match: "<kite7>|kite7", Words: "a word"}}}
		saved, words, err := savedWithout(rule, fmt.Appendf(nil, content, "lamp kite7 lamp"))
		if err != nil || !slices.Equal(words, []string{"a word"}) || strings.Contains(string(saved), "kite7") {
			t.Errorf("%s: %v, without %q: %s", format, err, words, saved)
		}
		if saved, _, err := savedWithout(rule, fmt.Appendf(nil, content, "lamp kitkite7e7 lamp")); err == nil {
			t.Errorf("%s: the save has %s", format, saved)
		}
	}
}

// No form judges these values, and none of them has a name, a colon and an at-sign in a row.
func TestAValueWithALoginInItsQueryStaysOut(t *testing.T) {
	const address = "https://files.example.com/photos?access_token=kite7"
	pairs := shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	for name, test := range map[string]struct {
		rule    *modules.FileWithoutLogin
		content string
	}{
		"a folder":       {pairs, session(address, `C:\Photos`, "")},
		"a filter":       {pairs, strings.Replace(session(`D:\Photos`, `C:\Photos`, ""), `<Item>*</Item>`, "<Item>"+address+"</Item>", 1)},
		"a text of JSON": {&modules.FileWithoutLogin{Format: modules.FormatJSON, Names: []string{"list"}}, `{"list":["` + address + `"]}`},
	} {
		if saved, _, err := savedWithout(test.rule, []byte(test.content)); err == nil {
			t.Errorf("%s: the save has %s", name, saved)
		}
		harmless := strings.ReplaceAll(test.content, "?access_token=kite7", "")
		if _, _, err := savedWithout(test.rule, []byte(harmless)); err != nil {
			t.Errorf("%s without the login: %v", name, err)
		}
	}
}

// A text in many pieces takes time in proportion to its size.
func TestARuleEndsInTime(t *testing.T) {
	rule := &modules.FileWithoutLogin{What: "the notes", Format: modules.FormatXML, Names: []string{"a"}}
	for _, piece := range []string{"x<!---->", "x<?a?>", "<a>x</a>", "&lt;", "x\n", "a:b@"} {
		content := "<a>" + strings.Repeat(piece, 3<<20/len(piece)) + "</a>"
		start := time.Now()
		_, _, _ = applyWithoutLogin(rule, []byte(content))
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("a file of %q takes %v", piece, took)
		}
	}
}

// The texts in which a person can write anything stay out, with the reason in words.
func TestFreeTextOfAFolderPairStaysOut(t *testing.T) {
	content := session(`C:\Photos`, `E:\Photos`, "<!-- the login is kite -->")
	content = strings.Replace(content, "<Notes/>", "<Notes>the login is kite</Notes>", 1)
	content = strings.Replace(content, `<PostSyncCommand Condition="Completion"/>`, `<PostSyncCommand Condition="Errors">copy.cmd /password kite</PostSyncCommand>`, 1)
	saved, words, err := savedWithout(shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui"), []byte(content))
	if err != nil || !slices.Equal(words, []string{"the command after a sync", "the notes"}) {
		t.Fatalf("%v, without %q", err, words)
	}
	noLoginIn(t, saved, "kite")
	if !strings.Contains(string(saved), `<PostSyncCommand Condition="Errors"/>`) || !strings.Contains(string(saved), "<Notes/>") {
		t.Errorf("FreeFileSync misses an element in\n%s", saved)
	}
}

func TestTheOptionsOfFreeFileSyncComeWithoutLogins(t *testing.T) {
	const options = `<?xml version="1.0" encoding="utf-8"?>
<FreeFileSync XmlType="GLOBAL" XmlFormat="28">
    <Language Code="en_US"/>
    <VerifyCopiedFiles Enabled="true"/>
    <OptionalDialogs>
        <ConfirmStartSync Show="false"/>
        <WarnSignificantDifference Show="false"/>
        <WarnFolderNotExisting Show="true"/>
    </OptionalDialogs>
    <MainDialog>
        <ConfigPanel ScrollPos="0">
            <Configurations MaxSize="100">
                <LastSelected/>
                <Item LastSync="1" Result="0" Config="C:\Jobs\photos.ffs_gui" Log="C:\Logs\a.html"/>
            </Configurations>
        </ConfigPanel>
        <FolderHistoryLeft>
            <Item>C:\Photos</Item>
            <Item>sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w</Item>
            <Item>ftp://ann:Kite9lamp@files.example.com/photos</Item>
        </FolderHistoryLeft>
    </MainDialog>
    <CommandHistory>
        <Item>net use \\server /user:ann Kite9lamp</Item>
    </CommandHistory>
    <ExternalApps>
        <Item Label="Show in file manager">explorer /select, &quot;%local_path%&quot;</Item>
        <Item Label="Open with default application">%local_path%</Item>
        <Item Label="Mine">tool.exe --token Kite9lamp</Item>
        <Item Label="the login is Kite9lamp">%local_path%</Item>
    </ExternalApps>
    <ServerLogins Key="Kite9lamp">
        <Item>Kite9lamp</Item>
    </ServerLogins>
</FreeFileSync>
`
	saved, words, err := savedWithout(shippedRule(t, "apps.freefilesync", "GlobalSettings.xml"), []byte(options))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"the passwords of servers", "the choice to hide its questions and warnings", "the commands that you typed", unlistedWords}; !slices.Equal(words, want) {
		t.Errorf("without %q, want %q", words, want)
	}
	noLoginIn(t, saved, "Kite9lamp", "S2l0ZTlsYW1w", "ServerLogins", `Show="false"`)
	for _, stays := range []string{
		`<Language Code="en_US"/>`, `<VerifyCopiedFiles Enabled="true"/>`, `<ConfirmStartSync Show="true"/>`, `Config="C:\Jobs\photos.ffs_gui"`,
		`<Item>C:\Photos</Item>`, `<Item>sftp://ann@files.example.com/photos|pwprompt</Item>`, `<CommandHistory/>`,
		`<Item Label="Show in file manager">explorer /select, &quot;%local_path%&quot;</Item>`, `<Item Label="Open with default application">%local_path%</Item>`,
	} {
		if !strings.Contains(string(saved), stays) {
			t.Errorf("%s is not in\n%s", stays, saved)
		}
	}
}

func TestTheOptionsOfScoopComeWithoutLogins(t *testing.T) {
	rule := shippedRule(t, "apps.scoop", "config.json")
	saved, words, err := savedWithout(rule, []byte(`{
  "last_update": "2026-01-02T10:00:00Z", "hold_update_until": "2026-01-03", "cat_style": "the login is Kite9lamp", "debug": false, "aria2-split": 8, "show_manifest": true, "scoop_branch": "develop",
  "Proxy": "ann:Kite9lamp@proxy.example.com:8080", "GH_TOKEN": "Kite9lamp", "private_hosts": [{"match": "example.com", "headers": "Authorization=Kite9lamp"}],
  "aria2-options": ["--all-proxy=http://ann:Kite9lamp@proxy.example.com"], "alias": {"up": "scoop-up"}, "root_path": "D:\\Tools",
  "scoop_repo": "https://ann:Kite9lamp@github.com/ScoopInstaller/Scoop", "use_isolated_path": false, "use_sqlite_cache": true, "my_key": "Kite9lamp"
}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\n  \"aria2-split\": 8,\n  \"debug\": false,\n  \"scoop_branch\": \"develop\",\n  \"show_manifest\": true\n}\n"; string(saved) != want {
		t.Errorf("the save has\n%s", saved)
	}
	if want := []string{"the proxy", "the tokens", "the extra options of aria2", "the aliases", "the folders of Scoop", "the address of your own Scoop", "the options that only Scoop can set", "the style of \"scoop cat\"", "the date until which Scoop does not update itself", unlistedWords}; !slices.Equal(words, want) {
		t.Errorf("without %q, want %q", words, want)
	}
	for _, style := range []string{"plain", "full,-grid", "numbers,changes,header-filename"} {
		content := "{\n  \"cat_style\": \"" + style + "\"\n}\n"
		if saved, words, err := savedWithout(rule, []byte(content)); err != nil || string(saved) != content || len(words) != 0 {
			t.Errorf("%s: %v, without %q:\n%s", style, err, words, saved)
		}
	}
	// The time that Scoop writes itself is no setting of a person, so nothing is said about it.
	if saved, words, err := savedWithout(rule, []byte(`{"debug": true, "last_update": "2026-01-02T10:00:00Z"}`)); err != nil || len(words) != 0 || strings.Contains(string(saved), "last_update") {
		t.Errorf("%v, without %q:\n%s", err, words, saved)
	}
	for _, content := range []string{`[]`, `"Kite9lamp"`, `{"debug": true`, `{"debug": true} {"gh_token": "Kite9lamp"}`, ``} {
		if saved, _, err := savedWithout(rule, []byte(content)); err == nil {
			t.Errorf("%s came as %s", content, saved)
		}
	}
}

// What a rule takes out has words, so the save says it. Only the time that Scoop writes itself has none.
func TestEachPartOfARuleHasWords(t *testing.T) {
	for id, files := range map[string][]string{"apps.freefilesync": {"LastRun.ffs_gui", "GlobalSettings.xml"}, "apps.scoop": {"config.json"}} {
		for _, file := range files {
			rule := shippedRule(t, id, file)
			for _, empty := range rule.Empty {
				if empty.Words == "" && empty.Name != "last_update" {
					t.Errorf("%s says nothing about %s", file, empty.Name)
				}
			}
			for _, replace := range rule.Replace {
				if replace.Words == "" {
					t.Errorf("%s says nothing about %s", file, replace.Match)
				}
			}
		}
	}
}

// pairsModule is FreeFileSync with its last session in dir, and with an entry for the whole folder.
func pairsModule(t *testing.T, dir string) *modules.Module {
	t.Helper()
	rule := *shippedRule(t, "apps.freefilesync", "LastRun.ffs_gui")
	rule.File = filepath.Join(dir, "LastRun.ffs_gui")
	return &modules.Module{ID: "apps.demo", DisplayName: "Example",
		Matches: modules.MatchCriteria{Winget: []string{"Example.Demo"}},
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{
			{Source: rule.File, Dest: "apps/demo/LastRun.ffs_gui", Optional: true},
			{Source: dir, Dest: "apps/demo/all", Optional: true},
		}},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/LastRun.ffs_gui", Target: rule.File}},
		Secrets: &modules.SecretsDef{Files: []string{rule.File}, WithoutLogin: []modules.FileWithoutLogin{rule}},
	}
}

// Only the entry with the rule gets something of the file. Every other way to it stays closed.
func TestCaptureTakesAWithheldFileOnlyThroughItsRule(t *testing.T) {
	const address = `sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w`
	dir := t.TempDir()
	mod := pairsModule(t, dir)
	file, content := mod.Capture.Files[0].Source, session(address, `C:\Photos`, "")
	writeCaptureFile(t, file, []byte(content))
	writeCaptureFile(t, filepath.Join(dir, "layout.json"), []byte("{}"))
	if err := os.Link(file, filepath.Join(dir, "second.xml")); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink("LastRun.ffs_gui", filepath.Join(dir, "third.xml")) == nil

	saved, excluded := savedSettings(t, mod)
	wantSettings(t, saved, "LastRun.ffs_gui", "all/layout.json")
	noLoginIn(t, []byte(saved["LastRun.ffs_gui"]), "S2l0ZTlsYW1w")
	if !strings.Contains(saved["LastRun.ffs_gui"], "<Left>sftp://ann@files.example.com/photos|pwprompt</Left>") {
		t.Errorf("the save has\n%s", saved["LastRun.ffs_gui"])
	}
	if want := map[bool]int{false: 2, true: 3}[linked]; excluded != want {
		t.Errorf("%d withheld, want %d", excluded, want)
	}
	if now, _ := os.ReadFile(file); string(now) != content {
		t.Errorf("the file of the app is now\n%s", now)
	}
}

// The person reads what came and what did not.
func TestASaveSaysWhatItHasWithoutALogin(t *testing.T) {
	const address = `sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w`
	for name, test := range map[string]struct {
		content, status, reason string
		warnings                []string
	}{
		"no login": {session(`C:\Photos`, `E:\Photos`, ""), LegacyCaptureStatusCaptured, "", nil},
		"a login": {session(address, `C:\Photos`, ""), LegacyCaptureStatusCaptured, CaptureReasonWithheld,
			[]string{"The save holds the folder pairs of Example, without the passwords of servers."}},
		"a login and notes": {strings.Replace(session(address, `C:\Photos`, ""), "<Notes/>", "<Notes>mine</Notes>", 1), LegacyCaptureStatusCaptured, CaptureReasonWithheld,
			[]string{"The save holds the folder pairs of Example, without the passwords of servers and the notes."}},
		"a cut file": {session(address, `C:\Photos`, "")[:900], LegacyCaptureStatusSkipped, CaptureReasonWithheld,
			[]string{"The save does not hold LastRun.ffs_gui of Example, because it can hold a login that Endstate cannot take out."}},
		"no file": {"", LegacyCaptureStatusSkipped, CaptureReasonNotFound, nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			mod := pairsModule(t, dir)
			mod.Capture.Files = mod.Capture.Files[:1]
			if test.content != "" {
				writeCaptureFile(t, mod.Capture.Files[0].Source, []byte(test.content))
			}
			got := captureResults(t, mod)[mod.ID]
			if got.Status != test.status || got.Reason != test.reason || !slices.Equal(got.Warnings, test.warnings) {
				t.Errorf("%s, %q, %q; want %s, %q, %q", got.Status, got.Reason, got.Warnings, test.status, test.reason, test.warnings)
			}
		})
	}
}

// An update takes over a file that the rule made, and no other one of the same name.
func TestAnUpdateKeepsOnlyASessionWithoutALogin(t *testing.T) {
	const address = `sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w`
	for name, test := range map[string]struct {
		earlier func(t *testing.T, mod *modules.Module) // changes the module that makes the earlier save
		stays   bool
	}{
		"made by the rule":     {func(*testing.T, *modules.Module) {}, true},
		"made before the rule": {func(_ *testing.T, mod *modules.Module) { mod.Secrets = nil }, false},
		"made by a rule with a gap": {func(_ *testing.T, mod *modules.Module) {
			mod.Secrets.WithoutLogin[0].Names = append(mod.Secrets.WithoutLogin[0].Names, "Server")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, app := t.TempDir(), t.TempDir()
			now := func() *modules.Module {
				mod := pairsModule(t, app)
				mod.Capture.Files = mod.Capture.Files[:1]
				return mod
			}
			content := session(address, `C:\Photos`, "")
			if strings.Contains(name, "gap") {
				content = strings.Replace(content, "<Notes/>", "<Server>kite</Server>", 1)
			}
			mod := now()
			file := mod.Capture.Files[0].Source
			writeCaptureFile(t, file, []byte(content))
			test.earlier(t, mod)
			request := testCaptureBundleRequest(t, dir, []*modules.Module{mod}, nil)
			if _, err := CreateCaptureBundle(request); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}

			request.Modules = nil
			request.Keep = &KeptSettings{Save: request.OutputPath, Catalog: map[string]*modules.Module{mod.ID: now()}, LeaveOut: true}
			if _, err := CreateCaptureBundle(request); err != nil {
				t.Fatal(err)
			}
			save, err := manifest.LoadManifestOrBundle(request.OutputPath)
			if err != nil {
				t.Fatal(err)
			}
			if stays := len(save.Restore) > 0; stays != test.stays {
				t.Errorf("stays: %v, want %v", stays, test.stays)
			}
		})
	}
}

// A save for another person has the pairs without the password, and the address of the server goes too.
func TestAShareHasFolderPairsWithoutALogin(t *testing.T) {
	dir := t.TempDir()
	mod := pairsModule(t, t.TempDir())
	writeCaptureFile(t, mod.Capture.Files[0].Source, []byte(session(`sftp://ann@files.example.com/photos|pass64=S2l0ZTlsYW1w`, `D:\Photos`, "")))
	request := testCaptureBundleRequest(t, dir, []*modules.Module{mod}, nil)
	request.Share = true
	if _, err := CreateCaptureBundle(request); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(filepath.Dir(extractCaptureBundle(t, request.OutputPath)), "configs", "demo", "LastRun.ffs_gui"))
	if err != nil {
		t.Fatal(err)
	}
	noLoginIn(t, saved, "S2l0ZTlsYW1w", "files.example.com")
	if !strings.Contains(string(saved), `<Right>D:\Photos</Right>`) {
		t.Errorf("the share has\n%s", saved)
	}
}
