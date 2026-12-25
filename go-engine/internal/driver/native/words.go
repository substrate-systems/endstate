// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// signIn is the name and password in the address of a repository.
var signIn = regexp.MustCompile(`://[^/\s@]*@`)

// Said adds the last lines that a package manager printed, because its exit status alone
// does not tell a person what to do.
func Said(manager string, err error, printed []byte) error {
	var lines []string
	for _, line := range strings.FieldsFunc(string(printed), func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line = strings.TrimRightFunc(line, unicode.IsSpace); line != "" {
			lines = append(lines, line)
		}
	}
	const most, longest = 20, 2000
	words := signIn.ReplaceAllString(strings.Join(lines[max(0, len(lines)-most):], "\n"), "://")
	if words == "" {
		return err
	}
	words = strings.ToValidUTF8(words[max(0, len(words)-longest):], "")
	return fmt.Errorf("%w. %s says:\n%s", err, manager, words)
}

// UpdateFirst means that the installation can only work after an update of the system.
type UpdateFirst struct {
	// Packages are on the system and would get another version. Native only installs new ones.
	Packages []string `json:"packages,omitempty"`
	// Unknown is a package that the manager's own list, which can be old, does not have.
	Unknown string `json:"unknown,omitempty"`
}

func (u *UpdateFirst) Error() string {
	if u.Unknown != "" {
		return "The package manager's list of packages does not have " + u.Unknown + ". The list can be old"
	}
	return "This installation would also change packages that the system has to a newer version: " +
		strings.Join(u.Packages, ", ") + ". The engine installs only new packages here, so update the system first"
}
