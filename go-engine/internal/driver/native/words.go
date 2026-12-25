// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// address has a sign-in before the host of a repository, and perhaps a token after it.
var address = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)(?:[^/\s]*@)?([^/\s?#"')\]]*)([^\s"')\]]*)`)

func hostOnly(text string) string {
	return address.ReplaceAllStringFunc(text, func(found string) string {
		parts := address.FindStringSubmatch(found)
		if parts[3] != "" {
			parts[3] = "/..."
		}
		return parts[1] + parts[2] + parts[3]
	})
}

// Said adds the last lines that a package manager printed, because its exit status alone
// does not tell a person what to do. The answer can go to somebody else, so an address keeps
// only its host.
func Said(manager string, err error, printed []byte) error {
	const most, longest = 20, 4000
	lines := strings.FieldsFunc(string(printed), func(r rune) bool { return r == '\n' || r == '\r' })
	words := ""
	for i, kept := len(lines)-1, 0; i >= 0 && kept < most; i-- {
		line := hostOnly(strings.TrimRightFunc(lines[i], unicode.IsSpace))
		if line == "" {
			continue
		}
		if words == "" {
			words = strings.ToValidUTF8(line[max(0, len(line)-longest):], "")
		} else if len(line)+1+len(words) > longest {
			break
		} else {
			words = line + "\n" + words
		}
		kept++
	}
	if words == "" {
		return err
	}
	return fmt.Errorf("%w. %s says:\n%s", err, manager, words)
}

// UpdateFirst means that the installation can only work after an update.
type UpdateFirst struct {
	// Packages are on the system and would get a newer version. Native only installs new ones.
	Packages []string `json:"packages,omitempty"`
	// NoList means that the package manager has not read the list of any repository yet.
	NoList bool `json:"noList,omitempty"`
}

func (u *UpdateFirst) Error() string {
	if u.NoList {
		return "The package manager has no list of the packages in its repositories yet"
	}
	return "This installation would also change packages that the system has to a newer version: " +
		strings.Join(u.Packages, ", ") + ". The engine installs only new packages here, so update first"
}

// NotFound means that no repository of this system has these packages. The package manager has
// read the lists, so asking again does not help.
type NotFound struct {
	Packages []string `json:"packages"`
	// Said has the words of the package manager, or is nil.
	Said error `json:"-"`
}

func (n *NotFound) Error() string {
	return "No repository of this system has " + strings.Join(n.Packages, ", ")
}

func (n *NotFound) Unwrap() error { return n.Said }
