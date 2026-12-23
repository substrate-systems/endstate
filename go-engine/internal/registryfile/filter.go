// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"fmt"
	"strings"
)

// SecretRules decides which keys and values a filtered export drops. A key
// arrives as the export writes it, for example
// HKEY_CURRENT_USER\Software\Vendor\App; an empty value name is the key's
// default value.
type SecretRules interface {
	ExcludesKey(key string) bool
	ExcludesValue(key, valueName string) bool
}

// FilterReport counts what FilterSecrets removed. A value inside a removed key
// counts only as part of that key.
type FilterReport struct {
	KeysRemoved   int
	ValuesRemoved int
}

// Removed is the number of secret registry items that left the export.
func (report FilterReport) Removed() int {
	return report.KeysRemoved + report.ValuesRemoved
}

// MatchKey folds a registry key into the form that secret rules match: its
// CanonicalKey, lower-cased. Lower-casing merges every pair of names that the
// registry merges and a few that it keeps apart, such as İ and i, so a secret
// rule can match too much but never too little. SameKey compares keys exactly
// as the registry does. It does not validate the key.
func MatchKey(key string) string {
	return strings.ToLower(CanonicalKey(key))
}

// CanonicalKey returns the one spelling of key that Endstate opens and
// compares. "/" becomes "\", because module coordinates accept "/" as a
// separator, and the hive is spelled HKCU or HKLM without a PowerShell drive
// colon. The subkey keeps its case. It does not validate the key.
//
// A secret check and a registry read must both use this spelling: a check on
// the authored text would miss a secret that the read then opens. The "/"
// rule means that a key whose name contains "/", such as a MIME type key,
// cannot be addressed.
func CanonicalKey(key string) string {
	key = strings.ReplaceAll(key, "/", `\`)
	// The hive names are fixed by Windows.
	for _, hive := range []struct{ name, short string }{
		{"HKEY_CURRENT_USER", "HKCU"}, {"HKEY_LOCAL_MACHINE", "HKLM"}, {"HKCU", "HKCU"}, {"HKLM", "HKLM"},
	} {
		if len(key) < len(hive.name) || !strings.EqualFold(key[:len(hive.name)], hive.name) {
			continue
		}
		if rest := strings.TrimPrefix(key[len(hive.name):], ":"); rest == "" || rest[0] == '\\' {
			return hive.short + rest
		}
	}
	return key
}

// SplitKey splits the CanonicalKey of key at its first separator into the hive
// and the subkey. The registry value reader and restore open keys through it,
// so they open the key that the secret check compared.
func SplitKey(key string) (hive, subkey string, found bool) {
	return strings.Cut(CanonicalKey(key), `\`)
}

// FilterSecrets removes every key and value that rules exclude from a reg.exe
// export of root and returns UTF-16LE bytes for reg import. Kept sections and
// values are re-emitted byte-for-byte, so ordinary settings survive exactly.
//
// It takes what reg.exe really writes and refuses every other file, also one
// with removals, comments or keys outside root. The output is parsed again
// and must contain nothing rules exclude, so a defect of the parser fails the
// export instead of leaking it.
func FilterSecrets(data []byte, root string, rules SecretRules) ([]byte, FilterReport, error) {
	if rules == nil {
		return nil, FilterReport{}, fmt.Errorf("registry filter has no secret rules")
	}
	text, err := exportText(data)
	if err != nil {
		return nil, FilterReport{}, err
	}
	read, err := parseExportOf(text, root)
	if err != nil {
		return nil, FilterReport{}, err
	}
	if len(read.entries) == 0 {
		return nil, FilterReport{}, fmt.Errorf("registry file contains no registry key sections")
	}

	var report FilterReport
	var output strings.Builder
	output.WriteString(read.header)
	dropSection := false
	for _, entry := range read.entries {
		if !entry.value {
			dropSection = rules.ExcludesKey(entry.key)
			if dropSection {
				report.KeysRemoved++
				continue
			}
		} else if dropSection {
			continue
		} else if rules.ExcludesValue(entry.key, entry.name) {
			report.ValuesRemoved++
			continue
		}
		output.WriteString(entry.lead)
		output.WriteString(entry.raw)
	}
	output.WriteString(read.trailer)

	filtered := output.String()
	recheck, err := parseExportOf(filtered, root)
	if err != nil {
		return nil, FilterReport{}, fmt.Errorf("filtered registry file does not parse: %w", err)
	}
	for _, entry := range recheck.entries {
		if !entry.value && rules.ExcludesKey(entry.key) || entry.value && rules.ExcludesValue(entry.key, entry.name) {
			return nil, FilterReport{}, fmt.Errorf("filtered registry file still contains secret material")
		}
	}
	return encodeFile(filtered), report, nil
}

// parseExportOf reads an export of root. It takes no removals and no keys
// outside root, and no comments, because rules do not see what they say.
func parseExportOf(text, root string) (document, error) {
	read, err := parseExport(text)
	if err != nil {
		return document{}, err
	}
	if read.commented {
		return document{}, fmt.Errorf("registry file has a comment")
	}
	rootKey := MatchKey(root)
	for _, entry := range read.entries {
		if entry.remove {
			return document{}, fmt.Errorf("registry file removes %q", entry.key)
		}
		if key := MatchKey(entry.key); key != rootKey && !strings.HasPrefix(key, rootKey+`\`) {
			return document{}, fmt.Errorf("registry file key %q is outside the expected root", entry.key)
		}
	}
	return read, nil
}
