// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	address = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S*`)
	// host can have a port, and lacks the bracket that hostOnly takes for the end of a sentence.
	host = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+(\]:[0-9]+|\])?|[\pL\pN._-]+(:[0-9]+)?)$`)
)

// hostOnly takes everything but the host out of each address, because a sign-in can be before
// the host and a token after it. An address that does not follow the rules shows no host either:
// what looks like one can be a part of the sign-in.
func hostOnly(text string) string {
	return address.ReplaceAllStringFunc(text, func(found string) string {
		scheme, rest, _ := strings.Cut(found, "://")
		place := strings.TrimRight(rest, `"')]>,.;:`)
		end := rest[len(place):]
		name, more := place, ""
		if i := strings.IndexAny(place, "/?#"); i >= 0 {
			name, more = place[:i], place[i:]
		}
		name = name[strings.LastIndex(name, "@")+1:]
		if strings.Contains(more, "@") || !host.MatchString(name) {
			return scheme + "://..." + end
		}
		if more != "" {
			more = "/..."
		}
		return scheme + "://" + name + more + end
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
	// Missing are in no list that the package manager has, and it has not read the list of
	// every repository yet.
	Missing []string `json:"missing,omitempty"`
}

func (u *UpdateFirst) Error() string {
	if u.Missing != nil {
		return "The lists that the package manager has read do not have " + strings.Join(u.Missing, ", ") +
			". It has not read the list of every repository yet. " +
			"When an update does not change that, its words name the repository that does not answer"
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
