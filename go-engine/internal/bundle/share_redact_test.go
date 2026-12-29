// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestRedactText_ReplacesUserPathSegment(t *testing.T) {
	got, counts := redactText(`{"recent":"C:\\Users\\hugo\\Documents\\x.txt"}`, "", false)

	if strings.Contains(got, "hugo") {
		t.Errorf("username survived: %s", got)
	}
	if !strings.Contains(got, `C:\\Users\\REDACTED\\Documents`) {
		t.Errorf("path shape not preserved: %s", got)
	}
	if counts[RedactRuleUserPath] != 1 {
		t.Errorf("user-path count = %d, want 1", counts[RedactRuleUserPath])
	}
}

func TestAShareHasNoPartOfTheOwnAccountName(t *testing.T) {
	for _, account := range []string{"Ann -Marie", "J .Doe", "Ann Doe (work)", "O'Brien", "50%"} {
		root := t.TempDir()
		file := filepath.Join(root, "configs", "tool", "settings.json")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		text := `{"open":"C:\\Users\\` + account + `\\x.txt","home":"c:/users/` + strings.ToLower(account) + `","shell":"/c/Users/` + account + `/x","tool":"Ann -Marie plays"}`
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := redactShareTree(root, "", account)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(file)
		want := `{"open":"C:\\Users\\REDACTED\\x.txt","home":"c:/users/REDACTED","shell":"/c/Users/REDACTED/x","tool":"Ann -Marie plays"}`
		if string(got) != want || report.Rules[RedactRuleUserPath] != 3 {
			t.Errorf("%s: got %s, %v", account, got, report.Rules)
		}
	}
}

func TestTheOwnAccountNameGoesInEachWayItIsWritten(t *testing.T) {
	for _, tc := range []struct{ account, text, want string }{
		{"Ann Doe", `cd /c/Users/Ann\ Doe/x`, `cd /c/Users/REDACTED/x`},
		{"J\u00fcrgen", `{"dir":"C:\\Users\\J\u00fcrgen\\x"}`, `{"dir":"C:\\Users\\REDACTED\\x"}`},
		{"O'Brien", `{"dir":"C:\\Users\\O\u0027Brien"}`, `{"dir":"C:\\Users\\REDACTED"}`},
		{"Ann", `C:\Users\Anna\x`, `C:\Users\Anna\x`},
	} {
		if got, _ := withoutOwnFolder(tc.text, tc.account); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.account, got, tc.want)
		}
	}
}

func TestRedactText_ReplacesEmailAndHostname(t *testing.T) {
	got, counts := redactText("contact hugo@example.com on DESKTOP-ABC123", "DESKTOP-ABC123", false)

	if strings.Contains(got, "hugo@example.com") {
		t.Error("email survived")
	}
	if strings.Contains(got, "DESKTOP-ABC123") {
		t.Error("hostname survived")
	}
	if counts[RedactRuleEmail] != 1 || counts[RedactRuleHostname] != 1 {
		t.Errorf("counts = %v", counts)
	}
}

// TestRedactText_GitUserFieldsStripped covers the flagship case: a shared
// .gitconfig would otherwise carry the sender's identity into every commit the
// recipient makes.
func TestRedactText_GitUserFieldsStripped(t *testing.T) {
	in := "[user]\n\tname = Hugo Ander\n\temail = hugo@example.com\n\tsigningkey = ABC123\n[core]\n\tautocrlf = true\n"

	got, counts := redactText(in, "", true)

	for _, leak := range []string{"Hugo Ander", "hugo@example.com", "ABC123"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q survived: %s", leak, got)
		}
	}
	// Preferences are the point of sharing and must survive.
	if !strings.Contains(got, "autocrlf = true") {
		t.Errorf("non-identity setting was destroyed: %s", got)
	}
	if counts[RedactRuleGitUser] != 3 {
		t.Errorf("git-user count = %d, want 3", counts[RedactRuleGitUser])
	}
}

// TestRedactText_IsIdempotent guards against a second pass mangling its own
// output or inflating counts.
func TestRedactText_IsIdempotent(t *testing.T) {
	once, _ := redactText(`C:\Users\hugo\x hugo@example.com`, "HOST", false)
	twice, counts := redactText(once, "HOST", false)

	if once != twice {
		t.Errorf("second pass changed the text:\n  1: %s\n  2: %s", once, twice)
	}
	for rule, n := range counts {
		if n != 0 {
			t.Errorf("second pass counted %d for %s; already-redacted text should be inert", n, rule)
		}
	}
}

// TestRedactText_DocumentedMisses pins the leak boundary. These are known,
// deliberate gaps — a redaction feature that quietly misses things invites trust
// it has not earned, so they are asserted rather than left to discovery.
func TestRedactText_DocumentedMisses(t *testing.T) {
	t.Run("bare username outside a path context is not replaced", func(t *testing.T) {
		got, _ := redactText(`{"lastUser":"hugo"}`, "", false)
		if !strings.Contains(got, "hugo") {
			t.Skip("behaviour tightened; update the documented boundary")
		}
	})

	t.Run("a login outside an address is not replaced", func(t *testing.T) {
		for _, text := range []string{`{"proxyPassword":"kite7"}`, "HTTP_PROXY=ann:kite7@proxyhost:8080"} {
			if got, _ := redactText(text, "", false); got != text {
				t.Errorf("%s became %s: update the documented boundary", text, got)
			}
		}
	})

	t.Run("licence-key shapes are not replaced", func(t *testing.T) {
		key := "XXXXX-YYYYY-ZZZZZ-11111"
		got, _ := redactText("key="+key, "", false)
		if !strings.Contains(got, key) {
			t.Skip("behaviour tightened; update the documented boundary")
		}
	})

	t.Run("paths outside a Users directory are not replaced", func(t *testing.T) {
		p := `D:\clients\acme\notes.txt`
		got, _ := redactText(p, "", false)
		if !strings.Contains(got, "acme") {
			t.Skip("behaviour tightened; update the documented boundary")
		}
	})
}

// ---------------------------------------------------------------------------
// Tree walk
// ---------------------------------------------------------------------------

func TestRedactShareTree_ReportsUnscannedBinaries(t *testing.T) {
	root := t.TempDir()
	stageConfig(t, root, "app/settings.json", `{"path":"C:\\Users\\hugo\\x"}`)

	// A NUL byte marks this as binary in practice; it must be left alone AND
	// reported, so identity inside it is a known unknown rather than a silent one.
	binPath := filepath.Join(root, "configs", "app", "state.db")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 'h', 'u', 'g', 'o'}, 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := redactShareTree(root, "", "")
	if err != nil {
		t.Fatalf("redactShareTree: %v", err)
	}

	if len(report.Unscanned) != 1 || !strings.HasSuffix(report.Unscanned[0], "state.db") {
		t.Errorf("unscanned = %v, want the binary listed", report.Unscanned)
	}
	after, _ := os.ReadFile(binPath)
	if len(after) != 6 || after[0] != 0x00 {
		t.Error("binary payload was modified; unscanned files must be left byte-identical")
	}
	if report.FilesChanged != 1 || report.Rules[RedactRuleUserPath] != 1 {
		t.Errorf("expected the text file redacted; report = %+v", report)
	}
}

// TestRedactShareTree_PreservesUTF16BOM covers Windows registry exports, which
// are UTF-16LE with a BOM and carry user paths. Rewriting one as UTF-8 would
// leave a file the consuming application cannot read.
func TestRedactShareTree_PreservesUTF16BOM(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "configs", "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	regPath := filepath.Join(dir, "export.reg")
	if err := os.WriteFile(regPath, encodeText(`"Path"="C:\\Users\\hugo\\App"`, encodingUTF16LE), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := redactShareTree(root, "", ""); err != nil {
		t.Fatalf("redactShareTree: %v", err)
	}

	raw, err := os.ReadFile(regPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatal("UTF-16LE BOM was not preserved")
	}
	text, _, ok := decodeText(raw)
	if !ok {
		t.Fatal("rewritten file no longer decodes")
	}
	if strings.Contains(text, "hugo") {
		t.Errorf("username survived in UTF-16 payload: %s", text)
	}
}

func TestShareModuleDenied(t *testing.T) {
	if !ShareModuleDenied("apps.thunderbird") {
		t.Error("a mail client's profile is account-bound and must not be shared")
	}
	if !ShareModuleDenied("APPS.ANYDESK") {
		t.Error("deny matching should be case-insensitive")
	}
	if ShareModuleDenied("apps.vscode") {
		t.Error("an ordinary preferences module must not be denied")
	}
	// apps.ssh-config only began attaching when it gained a pathExists matcher.
	// Its payload names remote hosts, bastions and per-host usernames, none of
	// which the redaction pass touches, so it must never reach a share bundle.
	if !ShareModuleDenied("apps.ssh-config") {
		t.Error("an SSH config maps remote infrastructure and must not be shared")
	}
	if !ShareModuleDenied("apps.flux") {
		t.Error("the location of f.lux is the place where a person lives and must not be shared")
	}
}

// TestRedactText_HandlesFileURIs covers percent-encoded drive colons.
//
// Editors store the addresses of files routinely, as in "file:///c%3A/Users/<name>/...".
func TestRedactText_HandlesFileURIs(t *testing.T) {
	in := `{"external":"file:///c%3A/Users/anna/.vscode-oss/extensions/pkg"}`

	got, counts := redactText(in, "", false)

	if strings.Contains(got, "anna") {
		t.Errorf("username survived in a file URI: %s", got)
	}
	if !strings.Contains(got, "c%3A/Users/REDACTED/") {
		t.Errorf("URI shape not preserved: %s", got)
	}
	if counts[RedactRuleUserPath] != 1 {
		t.Errorf("user-path count = %d, want 1", counts[RedactRuleUserPath])
	}
}

// The name of a home folder goes, however the path is written. A folder of that name inside another path stays.
func TestRedactText_ReplacesHomeFolders(t *testing.T) {
	for text, want := range map[string]string{
		"dir=/home/anna/Music":                    "dir=/home/REDACTED/Music",
		`{"a":"/Users/anna/x","b":"/home/anna"}`:  `{"a":"/Users/REDACTED/x","b":"/home/REDACTED"}`,
		"file:///home/anna/a.txt":                 "file:///home/REDACTED/a.txt",
		"PATH=/home/anna/bin:/home/anna/.local":   "PATH=/home/REDACTED/bin:/home/REDACTED/.local",
		"/home/linuxbrew/.linuxbrew":              "/home/linuxbrew/.linuxbrew",
		"/Users/Shared/x":                         "/Users/Shared/x",
		"https://example.com/home/page":           "https://example.com/home/page",
		"/srv/home/page and ./home/page":          "/srv/home/page and ./home/page",
		"/home/REDACTED/Music":                    "/home/REDACTED/Music",
		"/var/home/anna/Music":                    "/var/home/REDACTED/Music",
		"/c/Users/anna/x and /mnt/d/Users/anna":   "/c/Users/REDACTED/x and /mnt/d/Users/REDACTED",
		"/a/home/page.html and /c/Users/Public/x": "/a/home/page.html and /c/Users/Public/x",
		"-I/home/anna/include -L/home/anna/lib":   "-I/home/REDACTED/include -L/home/REDACTED/lib",
		`{"a":"\/home\/anna\/x"}`:                 `{"a":"\/home\/REDACTED\/x"}`,
		"folder=%2Fhome%2Fanna%2Fx":               "folder=%2Fhome%2FREDACTED%2Fx",
		"file%3A%2F%2F%2Fhome%2Fanna%2Fx":         "file%3A%2F%2F%2Fhome%2FREDACTED%2Fx",
		"https%3A%2F%2Fexample.com%2Fhome%2Fa":    "https%3A%2F%2Fexample.com%2Fhome%2Fa",
		"/srv/var/home/page and some-I/home/x":    "/srv/var/home/page and some-I/home/x",
		`C:\Users\Anna Lee\Music`:                 `C:\Users\REDACTED\Music`,
		`"C:\\Users\\Anna Lee\\a b\\c"`:           `"C:\\Users\\REDACTED\\a b\\c"`,
		`c%3A%5CUsers%5Canna%5Cx`:                 `c%3A%5CUsers%5CREDACTED%5Cx`,
		`open C:\Users\anna and "D:\x"`:           `open C:\Users\REDACTED and "D:\x"`,

		// What stands behind a variable or a percent sign stays.
		`{"d": "C:\\Users\\%USERNAME%\\Documents", "x": 1}`: `{"d": "C:\\Users\\REDACTED\\Documents", "x": 1}`,
		`{"d": "C:\\Users\\%USERNAME%", "x": 1}`:            `{"d": "C:\\Users\\REDACTED", "x": 1}`,
		"cd C:\\Users\\%USERNAME%\nstart notepad":           "cd C:\\Users\\REDACTED\nstart notepad",
		`Run, C:\Users\%A_UserName%\Documents\x.exe`:        `Run, C:\Users\REDACTED\Documents\x.exe`,
		`{"d": "/home/%USER%", "x": 1}`:                     `{"d": "/home/REDACTED", "x": 1}`,
		`C:\Users\J%C3%BCrgen\x`:                            `C:\Users\REDACTED\x`,
		`c%3A%5CUsers%5CJ%C3%BCrgen%5CDocuments%5Cx`:        `c%3A%5CUsers%5CREDACTED%5CDocuments%5Cx`,
		"/home/x and %2Fhome%2Fj%C3%BCrgen%2FMusic":         "/home/REDACTED and %2Fhome%2FREDACTED%2FMusic",
		`file:///c%3A/Users/Anna%20Lee/x`:                   `file:///c%3A/Users/REDACTED/x`,
		`copy C:\Users\anna --out ..\build`:                 `copy C:\Users\REDACTED --out ..\build`,
	} {
		got, counts := redactText(text, "", false)
		if got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
		if (counts[RedactRuleUserPath] > 0) != (text != want) {
			t.Errorf("%q: %d replaced", text, counts[RedactRuleUserPath])
		}
	}
}

// A share changes files of a config set, and the save holds the checksums of what it has.
func TestAShareHoldsTheChecksumsOfWhatItHas(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "O'Brien")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(dir, "v2")
	writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte(`{"mail":"anna@example.com","dir":"C:\\Users\\anna\\Music","own":"C:\\Users\\O'Brien\\Music"}`))
	plan := testGenerationCapturePlan(t, "apps.v2", "instance-a", root, false, false)
	request := testCaptureBundleRequest(t, dir, []*modules.Module{plan.Module}, []ConfigSetCapturePlan{plan})
	request.Share = true
	if _, err := CreateCaptureBundle(request); err != nil {
		t.Fatal(err)
	}
	file, err := ExtractBundle(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(file))
	saved, err := manifest.LoadManifest(file)
	if err != nil || len(saved.ConfigCaptures) != 1 {
		t.Fatalf("%+v, %v", saved, err)
	}
	payload := filepath.Join(filepath.Dir(file), filepath.FromSlash(saved.ConfigCaptures[0].PayloadRoot))
	if err := VerifyPayloadManifest(payload, saved.ConfigCaptures[0].PayloadManifest); err != nil {
		t.Error(err)
	}
	if text, _ := os.ReadFile(filepath.Join(payload, "prefs.json")); strings.Contains(string(text), "anna") || strings.Contains(string(text), "Brien") {
		t.Errorf("the share has %s", text)
	}
}
