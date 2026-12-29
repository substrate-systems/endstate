// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// RedactionReport records exactly what redaction did and did not do.
//
// The report is the feature, not a nicety. Redaction that silently misses
// things is worse than none, because it invites trust it has not earned. A
// sharer can read this, inspect the local zip, and decide — so every rule hit is
// counted and every file that could not be scanned is named.
type RedactionReport struct {
	// Rules maps rule name to the number of replacements it made.
	Rules map[string]int `json:"rules,omitempty"`
	// FilesScanned is the number of payload files successfully decoded and
	// examined.
	FilesScanned int `json:"filesScanned"`
	// FilesChanged is the number of payload files actually modified.
	FilesChanged int `json:"filesChanged"`
	// Unscanned names bundle-relative payload files that could not be decoded as
	// text — binaries, databases, unlabelled encodings. Their contents were
	// neither examined nor altered, so identity inside them travels as-is.
	Unscanned []string `json:"unscanned,omitempty"`
	// cut has the names in the save of the files that lost an address with a sign of a login.
	cut []string
}

// Redaction rule names, stable for reporting.
const (
	RedactRuleUserPath = "user-path"
	RedactRuleEmail    = "email"
	RedactRuleHostname = "hostname"
	RedactRuleGitUser  = "git-user"
	RedactRuleLogin    = "login"
)

// Parts of the patterns below.
const (
	slash       = `(?:/|\\/|%2[Ff])`
	usersFolder = `[A-Z](?::|%3A)(?:[\\/]{1,2}|%5C|%2F)Users(?:[\\/]{1,2}|%5C|%2F)`
	// A name can be a variable such as %USERNAME%, and its letters can be percent-encoded. A separator, a quote or
	// the end of a line never belongs to it, also not behind a percent sign.
	accountName = `(?:%(?:[G-Zg-z_]|[A-Fa-f][G-Zg-z_])[A-Za-z_]*%|[^\\/"'<>:|?*\s%]|%[^25\\/"'<>:|?*\s]|%2[^F\\/"'<>:|?*\s]|%5[^C\\/"'<>:|?*\s])+`
	// nameStart begins each later word of a name with spaces. An option or a relative path behind a name is none.
	nameStart = `(?:[^\\/"'<>:|?*\s%.-]|%[^25\\/"'<>:|?*\s]|%2[^F\\/"'<>:|?*\s]|%5[^C\\/"'<>:|?*\s])`
)

var (
	// userPathPattern matches a Windows user directory, capturing the username
	// segment. Anchoring on the Users component keeps false positives near zero;
	// a bare username replace would mangle unrelated words.
	//
	// A separator can be doubled, because JSON stores a backslash escaped, and the colon and the
	// separators can be percent-encoded, because editors store the addresses of files.
	userPathPattern = regexp.MustCompile(`(?i)(` + usersFolder + `)(` + accountName + `)`)
	// spacedUserPathPattern is for an account name with spaces. Only a separator behind it tells where it ends.
	spacedUserPathPattern = regexp.MustCompile(`(?i)(` + usersFolder + `)(` + accountName + `(?: +` + nameStart + `(?:` + accountName + `)?)+)([\\/]|%5C|%2F)`)
	// homePathPattern matches a home folder of Linux or macOS at the start of a path or of a file address, or
	// right behind an option of one letter such as -I. A folder of that name inside another path, or in a web
	// address, is none. A separator can be written as \/ or %2F. Git Bash and WSL write C: as /c and /mnt/c.
	homePathPattern = regexp.MustCompile(`((?i:^|file:(?://|\\/\\/|%2F%2F)|file%3A%2F%2F|%3A|%3D|%22|%20|[^A-Za-z0-9_.~/\\%-]|(?:^|[\s"'=,;:(\[])-[A-Z]))` +
		`((?:(?:` + slash + `var)?` + slash + `(?:home|Users)|(?:` + slash + `mnt)?` + slash + `[A-Za-z]` + slash + `Users)` + slash + `)((?:%(?:[G-Zg-z_]|[A-Fa-f][G-Zg-z_])[A-Za-z_]*%|[^\\/"'<>:|?*\s,;)\]}%]|%[^2\\/"'<>:|?*\s,;)\]}]|%2[^Ff\\/"'<>:|?*\s,;)\]}])+)`)
	// emailPattern is deliberately ordinary. Exotic-but-legal addresses are
	// accepted as a documented miss rather than risking corruption of adjacent
	// text.
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	// gitUserLinePattern matches identity assignments in a git config file.
	gitUserLinePattern = regexp.MustCompile(`(?im)^\s*(name|email|signingkey)\s*=.*$`)
)

// notAPerson has the folders beside the home folders that belong to nobody.
var notAPerson = map[string]bool{"linuxbrew": true, "Shared": true, "Public": true}

const (
	redactedUser  = "REDACTED"
	redactedEmail = "redacted@example.invalid"
	redactedHost  = "REDACTED-HOST"
)

// shareDenyModules are config modules whose payloads are inherently bound to an
// account or device rather than to preferences worth sharing. In share mode they
// are dropped whole rather than scrubbed: their value to a recipient is near
// zero, and partial redaction of a credential-shaped store is a bad trade.
//
// Kept small and explicit. A module absent here is still subject to the pattern
// pass below.
var shareDenyModules = map[string]bool{
	"apps.betterbird":  true,
	"apps.claws-mail":  true,
	"apps.thunderbird": true,
	"apps.anydesk":     true,
	"apps.teamviewer":  true,
	"apps.rustdesk":    true,
	// An SSH config is a map of someone's infrastructure: HostName values,
	// ProxyJump bastions, per-host User directives and ports. The pattern pass
	// cannot help here — it replaces the capturing machine's hostname, not the
	// remote ones, and deliberately leaves usernames outside path contexts
	// alone. Denied whole for the same reason as the account-bound modules
	// above.
	"apps.ssh-config": true,
	// Two of the three values that f.lux saves are the place where a person lives.
	"apps.flux": true,
}

// ShareModuleDenied reports whether a module is excluded from share bundles.
func ShareModuleDenied(moduleID string) bool {
	return shareDenyModules[strings.ToLower(strings.TrimSpace(moduleID))]
}

// redactShareTree rewrites identity-bearing values in a share bundle's staged
// configs/ tree and reports what it did.
//
// hostname is the capturing machine's name, replaced wherever it appears in
// payload text. account is the name of the person's own home folder.
//
// What this deliberately does NOT do, and must be stated wherever share mode is
// surfaced:
//   - usernames outside a path context, because a bare token replace mangles
//     unrelated words
//   - passwords and keys outside an address, and a login in the path of an address
//   - licence keys and product-key shapes, because GUID-like regexes corrupt
//     functional identifiers at an unacceptable rate
//   - anything inside a file that does not decode as text; those are reported as
//     unscanned rather than silently passed
//   - paths on drives that do not use a Users directory
func redactShareTree(stagingRoot, hostname, account string) (RedactionReport, error) {
	report := RedactionReport{Rules: map[string]int{}}
	configsRoot := filepath.Join(stagingRoot, "configs")
	if _, err := os.Stat(configsRoot); err != nil {
		return report, nil
	}

	var unscanned []string
	walkErr := filepath.Walk(configsRoot, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(stagingRoot, p)
		if relErr != nil {
			return relErr
		}
		relSlash := path.Join("configs", filepath.ToSlash(strings.TrimPrefix(rel, "configs"+string(filepath.Separator))))

		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		text, encoding, ok := decodeText(raw)
		if !ok {
			unscanned = append(unscanned, relSlash)
			return nil
		}
		report.FilesScanned++

		// The logins first, because each other rule can find something in a password.
		redacted, logins := cutLogins(text)
		redacted, own := withoutOwnFolder(redacted, account)
		redacted, counts := redactText(redacted, hostname, isGitConfigPath(relSlash))
		if logins > 0 {
			counts[RedactRuleLogin] = logins
			report.cut = append(report.cut, relSlash)
		}
		if own > 0 {
			counts[RedactRuleUserPath] += own
		}
		if redacted == text {
			return nil
		}
		for rule, n := range counts {
			report.Rules[rule] += n
		}
		report.FilesChanged++
		return os.WriteFile(p, encodeText(redacted, encoding), info.Mode().Perm())
	})
	if walkErr != nil {
		return report, walkErr
	}
	sort.Strings(unscanned)
	report.Unscanned = unscanned
	return report, nil
}

// redactText applies the rules behind cutLogins to one decoded payload, returning the result and
// per-rule replacement counts.
func redactText(text, hostname string, gitConfig bool) (string, map[string]int) {
	counts := map[string]int{}

	if gitConfig {
		text = gitUserLinePattern.ReplaceAllStringFunc(text, func(line string) string {
			counts[RedactRuleGitUser]++
			key := strings.TrimSpace(strings.SplitN(strings.TrimSpace(line), "=", 2)[0])
			return "\t" + key + " = " + redactedUser
		})
	}

	text = spacedUserPathPattern.ReplaceAllStringFunc(text, func(match string) string {
		counts[RedactRuleUserPath]++
		groups := spacedUserPathPattern.FindStringSubmatch(match)
		return groups[1] + redactedUser + groups[3]
	})

	text = userPathPattern.ReplaceAllStringFunc(text, func(match string) string {
		groups := userPathPattern.FindStringSubmatch(match)
		if len(groups) != 3 || strings.EqualFold(groups[2], redactedUser) {
			return match
		}
		counts[RedactRuleUserPath]++
		return groups[1] + redactedUser
	})

	text = homePathPattern.ReplaceAllStringFunc(text, func(match string) string {
		groups := homePathPattern.FindStringSubmatch(match)
		if groups[3] == redactedUser || notAPerson[groups[3]] {
			return match
		}
		counts[RedactRuleUserPath]++
		return groups[1] + groups[2] + redactedUser
	})

	text = emailPattern.ReplaceAllStringFunc(text, func(match string) string {
		if match == redactedEmail {
			return match
		}
		counts[RedactRuleEmail]++
		return redactedEmail
	})

	if host := strings.TrimSpace(hostname); host != "" && host != redactedHost {
		if n := strings.Count(text, host); n > 0 {
			counts[RedactRuleHostname] += n
			text = strings.ReplaceAll(text, host, redactedHost)
		}
	}

	return text, counts
}

// withoutOwnFolder replaces the account of this computer behind the Users folder. The patterns must guess where a
// name with spaces ends and stop at an apostrophe. This one is known: "Ann -Marie" and "O'Brien" too. A shell writes
// a sign of it behind a backslash, and JSON can write each as \u0027.
func withoutOwnFolder(text, account string) (string, int) {
	var name strings.Builder
	for _, r := range account {
		letter := `\\{0,2}` + regexp.QuoteMeta(string(r))
		if r <= 0xFFFF {
			letter = `(?:` + letter + `|` + fmt.Sprintf(`\\{1,2}u%04x`, r) + `)`
		}
		name.WriteString(letter)
	}
	own, err := regexp.Compile(`(?i)(` + usersFolder + `|` + slash + `[A-Z]` + slash + `Users` + slash + `)` + name.String() + `([\\/"'<>|\r\n]|%5C|%2F|$)`)
	if account == "" || err != nil { // without a name there is nothing to find
		return text, 0
	}
	return own.ReplaceAllString(text, "${1}"+redactedUser+"${2}"), len(own.FindAllStringIndex(text, -1))
}

// isGitConfigPath reports whether a bundle-relative payload path is a git config
// file, which gets the field-level identity strip in addition to the patterns.
func isGitConfigPath(relSlash string) bool {
	base := strings.ToLower(path.Base(relSlash))
	return base == ".gitconfig" || base == "gitconfig" || base == "config" && strings.Contains(strings.ToLower(relSlash), "/git/")
}

// textEncoding identifies how a payload was decoded, so it can be written back
// in the same form.
type textEncoding int

const (
	encodingUTF8 textEncoding = iota
	encodingUTF8BOM
	encodingUTF16LE
	encodingUTF16BE
)

var (
	bomUTF8    = []byte{0xEF, 0xBB, 0xBF}
	bomUTF16LE = []byte{0xFF, 0xFE}
	bomUTF16BE = []byte{0xFE, 0xFF}
)

// decodeText decodes a payload to a string, reporting its encoding.
//
// UTF-16 is handled because Windows registry exports are UTF-16LE with a BOM and
// carry user paths. A file that does not decode cleanly is refused rather than
// guessed at: a bad guess writes corruption into someone else's config.
func decodeText(raw []byte) (string, textEncoding, bool) {
	switch {
	case bytes.HasPrefix(raw, bomUTF16LE):
		s, ok := decodeUTF16(raw[2:], true)
		return s, encodingUTF16LE, ok
	case bytes.HasPrefix(raw, bomUTF16BE):
		s, ok := decodeUTF16(raw[2:], false)
		return s, encodingUTF16BE, ok
	case bytes.HasPrefix(raw, bomUTF8):
		body := raw[3:]
		if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
			return "", encodingUTF8BOM, false
		}
		return string(body), encodingUTF8BOM, true
	}
	// A NUL byte means binary in practice; scanning it as text risks corruption.
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return "", encodingUTF8, false
	}
	return string(raw), encodingUTF8, true
}

func decodeUTF16(body []byte, little bool) (string, bool) {
	if len(body)%2 != 0 {
		return "", false
	}
	units := make([]uint16, 0, len(body)/2)
	for i := 0; i < len(body); i += 2 {
		if little {
			units = append(units, uint16(body[i])|uint16(body[i+1])<<8)
		} else {
			units = append(units, uint16(body[i])<<8|uint16(body[i+1]))
		}
	}
	return string(utf16.Decode(units)), true
}

// encodeText writes a decoded string back in its original encoding, preserving
// the BOM so the consuming application still reads the file.
func encodeText(s string, encoding textEncoding) []byte {
	switch encoding {
	case encodingUTF8BOM:
		return append(append([]byte{}, bomUTF8...), []byte(s)...)
	case encodingUTF16LE, encodingUTF16BE:
		units := utf16.Encode([]rune(s))
		out := make([]byte, 0, 2+len(units)*2)
		if encoding == encodingUTF16LE {
			out = append(out, bomUTF16LE...)
			for _, u := range units {
				out = append(out, byte(u), byte(u>>8))
			}
			return out
		}
		out = append(out, bomUTF16BE...)
		for _, u := range units {
			out = append(out, byte(u>>8), byte(u))
		}
		return out
	default:
		return []byte(s)
	}
}
