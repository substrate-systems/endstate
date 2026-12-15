// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package settingscodec contains the deliberately small semantic transforms
// used by curated Linux settings adapters. Unknown codecs fail closed.
package settingscodec

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	BoundedRegularFileV1 = "bounded-regular-file-v1"
	GitConfigSafeV1      = "git-config-safe-v1"
)

// Supported reports whether this engine can execute a frozen settings codec.
// Registry review still decides which codec may own each target.
func Supported(codec string) bool {
	switch codec {
	case BoundedRegularFileV1, GitConfigSafeV1, RipgrepPortableArgumentsV1:
		return true
	default:
		_, typed := Typed(codec)
		return typed
	}
}

// TargetSupported binds semantic codecs to their reviewed live layouts. A
// same-named file elsewhere is not implicitly treated as application config.
func TargetSupported(codec, target string) bool {
	switch codec {
	case BoundedRegularFileV1:
		return true
	case RipgrepPortableArgumentsV1:
		return ripgrepTargetSupported(target)
	case GitConfigSafeV1:
		switch target {
		case "${home}/.gitattributes", "${home}/.gitconfig",
			"${xdg.config}/git/attributes", "${xdg.config}/git/config", "${xdg.config}/git/ignore":
			return true
		default:
			return false
		}
	default:
		typed, ok := Typed(codec)
		return ok && target == typed.Target()
	}
}

var urlUserInfo = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s"']+@`)

func Transform(codec, target string, data []byte) ([]byte, error) {
	if !TargetSupported(codec, target) {
		return nil, fmt.Errorf("settings codec %q does not own target %q", codec, target)
	}
	if typed, ok := Typed(codec); ok {
		value, err := typed.Decode(data)
		if err != nil {
			return nil, err
		}
		return typed.Encode(value)
	}
	switch codec {
	case BoundedRegularFileV1:
		return append([]byte(nil), data...), nil
	case RipgrepPortableArgumentsV1:
		return portableRipgrepArguments(data)
	case GitConfigSafeV1:
		switch target {
		case "${home}/.gitconfig", "${xdg.config}/git/config":
			return sanitizeGitConfig(data)
		case "${home}/.gitattributes", "${xdg.config}/git/attributes", "${xdg.config}/git/ignore":
			return append([]byte(nil), data...), nil
		}
	}
	return nil, fmt.Errorf("settings codec %q is not implemented", codec)
}

func sanitizeGitConfig(data []byte) ([]byte, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, fmt.Errorf("captured Git config is not valid text")
	}
	// Git accepts a dangling continuation at EOF. A truncated capture cannot
	// establish the rest of that value.
	last := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if (len(last)-len(strings.TrimRight(last, "\\")))%2 != 0 {
		return nil, fmt.Errorf("captured Git config ends in a continuation")
	}
	// Only Git can decode its quoted values and continued lines faithfully.
	// Use stdin and disable includes to keep the read inside the captured file.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "config", "--no-includes", "--file", "-", "--null", "--list")
	cmd.Stdin = bytes.NewReader(data)
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("could not parse the captured Git configuration")
	}
	var output strings.Builder
	var previous string
	for _, record := range bytes.Split(raw, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		full, value, hasValue := strings.Cut(string(record), "\n")
		i := strings.LastIndexByte(full, '.')
		if i < 1 || i == len(full)-1 {
			return nil, fmt.Errorf("captured Git config has a key outside a section")
		}
		group, key := full[:i], full[i+1:]
		name, sub, hasSub := strings.Cut(group, ".")
		if blockedGitSection(name) || sensitiveGitSetting(name, key, value) || containsSecretMarker(sub) || urlUserInfo.MatchString(sub) {
			continue
		}
		if group != previous {
			output.WriteString("[" + name)
			if hasSub {
				output.WriteString(" " + gitQuote(sub))
			}
			output.WriteString("]\n")
			previous = group
		}
		output.WriteString(key)
		if hasValue {
			if value != strings.TrimSpace(value) || strings.ContainsAny(value, "\\\"#;\n\t\b") {
				value = gitQuote(value)
			}
			output.WriteString(" = " + value)
		}
		output.WriteByte('\n')
	}
	return []byte(output.String()), nil
}

func gitQuote(value string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\t", "\\t", "\b", "\\b").Replace(value) + "\""
}

func blockedGitSection(section string) bool {
	switch section {
	case "credential", "diff", "difftool", "filter", "imap", "include", "includeif", "merge", "mergetool", "sendemail":
		return true
	default:
		return false
	}
}

func sensitiveGitSetting(section string, key, logical string) bool {
	lower := strings.ToLower(logical)
	for _, fragment := range []string{"password", "passwd", "token", "secret"} {
		if strings.Contains(key, fragment) {
			return true
		}
	}
	if containsSecretMarker(lower) || urlUserInfo.MatchString(logical) {
		return true
	}
	if section == "http" {
		switch key {
		case "extraheader", "cookiefile", "proxy", "sslcert", "sslkey":
			return true
		}
	}
	if section == "alias" && strings.HasPrefix(strings.TrimSpace(logical), "!") {
		return true
	}
	if section == "core" && key == "sshcommand" {
		return true
	}
	if section == "core" {
		switch key {
		case "askpass", "fsmonitor", "gitproxy", "hookspath", "pager":
			return true
		}
	}
	if section == "gpg" && key == "program" {
		return true
	}
	if section == "interactive" && key == "difffilter" {
		return true
	}
	if section == "submodule" && key == "update" && strings.HasPrefix(strings.TrimSpace(logical), "!") {
		return true
	}
	return false
}

func containsSecretMarker(value string) bool {
	lower := strings.ToLower(value)
	for _, marker := range []string{
		"authorization:", "bearer ", "basic ", "ghp_", "github_pat_", "glpat-", "oauth",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
