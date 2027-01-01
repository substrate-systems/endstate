// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
)

// ErrListIncomplete comes with the packages that brew named before it failed.
var ErrListIncomplete = errors.New("brew did not finish its list of packages")

// installedPackage is a package that Homebrew has. token is its name without a tap. name is the whole one, with the
// tap unless that is Homebrew's own; it and version are empty when Homebrew does not say them.
type installedPackage struct {
	token, name, version string
	former               []string // the tokens that a cask had before
}

// isFrom says that the package is from the tap that name has, which is Homebrew's own when it has none.
func (p installedPackage) isFrom(name string, cask bool) bool {
	tap := func(name string) string { return name[:len(name)-len(lastPart(name))] }
	return p.name != "" && strings.EqualFold(tap(p.name), tap(withoutOwnTap(name, cask)))
}

// installedList is what Homebrew has of one kind. Homebrew keeps one package of a token, so there is one entry for
// each, under the token in small letters.
type installedList struct {
	packages map[string]installedPackage
	// former has the token of today for each former one, both in small letters.
	former map[string]string
	// complete says that a package that is not in packages is not installed.
	complete bool
}

// of gives the package that Homebrew has under the last part of name, also when that is its former one.
func (l installedList) of(name string) (installedPackage, bool) {
	token := strings.ToLower(lastPart(name))
	one, is := l.packages[cmp.Or(l.former[token], token)]
	return one, is
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

// installed is the one answer to what Homebrew has of a kind. Every command of Endstate takes it from here.
// names and versions say what the caller needs beside the tokens.
//
//   - Only `brew list --cask` says that a cask is there, and only its absence there says that one is not. It names
//     each cask, also one that Homebrew cannot read. For formulae it is `brew list --formula --versions`.
//   - The whole name comes from `brew list --full-name`, which leaves out a cask that Homebrew cannot read.
//   - `brew list --cask --versions` gives nothing at all beside one such cask. It then runs once more for the casks
//     that have a whole name.
//   - `brew list --cask` also names the link that Homebrew leaves under the former token of a renamed cask, and the
//     other two do not. So a token that they leave out is looked up in the folder of the casks. A link that leads to
//     nothing is no cask.
//
// ErrListIncomplete says that the first or the second command failed. The list has what they printed: a package that
// is not in it can be there, and a tap that it does not name is only not known yet. A version that no command gave is
// no error.
func (b *BrewDriver) installed(casks, names, versions bool) (installedList, error) {
	kind, first := "--formula", []string{"list", "--formula", "--versions"} // without the kind, casks can be in it
	if casks {
		kind, first = "--cask", []string{"list", "--cask"}
	}
	var tokens, whole, numbered [][]string
	var err, namesErr, versionsErr error
	askNames := func() { whole, namesErr = b.listRows("list", kind, "--full-name") }
	var calls sync.WaitGroup // these only read, and no one needs the answer of another
	calls.Go(func() { tokens, err = b.listRows(first...) })
	if names {
		calls.Go(askNames)
	}
	if casks && versions {
		calls.Go(func() { numbered, versionsErr = b.listRows("list", "--cask", "--versions") })
	}
	calls.Wait()
	if errors.Is(err, ErrBrewNotAvailable) {
		return installedList{}, err
	}
	if versionsErr != nil {
		if !names {
			askNames()
		}
		again := []string{"list", "--cask", "--versions"}
		for _, row := range whole {
			again = append(again, lastPart(row[0]))
		}
		if len(whole) > 0 {
			more, _ := b.listRows(again...)
			numbered = append(numbered, more...)
		}
	}

	list := installedList{packages: make(map[string]installedPackage, len(tokens)), complete: err == nil}
	for _, row := range tokens {
		list.packages[strings.ToLower(row[0])] = installedPackage{token: row[0], version: versionIn(row)}
	}
	for _, row := range whole {
		name := withoutOwnTap(row[0], casks)
		if one, is := list.of(name); is {
			one.name = name
			list.packages[strings.ToLower(one.token)] = one
		}
	}
	for _, row := range numbered {
		if one, is := list.of(row[0]); is && one.version == "" {
			one.version = versionIn(row)
			list.packages[strings.ToLower(one.token)] = one
		}
	}
	if casks {
		named, versioned := (names || versionsErr != nil) && namesErr == nil, versions && versionsErr == nil
		for _, one := range list.packages {
			if named && one.name == "" || !named && versioned && one.version == "" {
				b.takeFormerTokens(&list)
				break
			}
		}
	}
	if !names {
		namesErr = nil // nobody asked for them
	}
	return list, cmp.Or(err, namesErr)
}

// takeFormerTokens finds the links in the folder of the casks. A link to another cask there is a former token of that
// one, and no cask. One that leads to nothing goes from the list, as `brew cleanup` does with it. Without the folder, and
// with a link to anything else, the list stays as it is.
func (b *BrewDriver) takeFormerTokens(list *installedList) {
	folder, err := caskroom(b.reads("--caskroom").Output())
	if err != nil {
		return
	}
	list.former = map[string]string{}
	for key, one := range list.packages {
		// A cask that got a new name twice has a link to a link.
		at := filepath.Join(folder, one.token)
		if about, err := os.Lstat(at); err == nil && about.Mode()&fs.ModeSymlink != 0 {
			if _, err := os.Stat(at); err != nil && !errors.Is(err, fs.ErrPermission) {
				delete(list.packages, key)
				continue
			}
		}
		target, err := filepath.EvalSymlinks(at)
		now := strings.ToLower(filepath.Base(target))
		if _, is := list.packages[now]; err == nil && is && now != key && filepath.Dir(target) == folder {
			list.former[key] = now
		}
	}
	for _, key := range slices.Sorted(maps.Keys(list.former)) {
		one := list.packages[list.former[key]]
		one.former = append(one.former, list.packages[key].token)
		list.packages[list.former[key]] = one
	}
	for key := range list.former {
		delete(list.packages, key)
	}
}

// caskroom is the folder of the casks, from the answer of Homebrew.
func caskroom(answer []byte, err error) (string, error) {
	folder := strings.TrimSpace(string(answer))
	if err == nil && !filepath.IsAbs(folder) {
		err = errors.New("no answer of Homebrew about the folder of its casks")
	}
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(folder)
}

// inOrder gives the packages by their token.
func (l installedList) inOrder() []installedPackage {
	all := make([]installedPackage, 0, len(l.packages))
	for _, one := range l.packages {
		all = append(all, one)
	}
	slices.SortFunc(all, func(a, b installedPackage) int { return cmp.Compare(a.token, b.token) })
	return all
}

// versionIn is the version in a row of `brew list --versions`, or nothing. Homebrew can keep older versions of a formula
// and names all of them, in the order of their folders. The newest one counts, as in `brew outdated`.
func versionIn(row []string) string {
	if len(row) < 2 {
		return ""
	}
	return slices.MinFunc(row[1:], func(a, b string) int { return cmp.Or(arp.NewerFirst(a, b), strings.Compare(b, a)) }) // 3.5a is newer than 3.5
}

// withoutOwnTap takes the tap of Homebrew itself from the name of a package.
func withoutOwnTap(name string, cask bool) string {
	own := "homebrew/core/"
	if cask {
		own = "homebrew/cask/"
	}
	if len(name) > len(own) && strings.EqualFold(name[:len(own)], own) {
		return name[len(own):]
	}
	return name
}

// listRows runs `brew <args...>` and gives the words of each line that is not empty. The first one is the name of a
// package. A missing brew binary is ErrBrewNotAvailable. Another failure gives the lines that were printed, with
// ErrListIncomplete.
func (b *BrewDriver) listRows(args ...string) (rows [][]string, err error) {
	cmd := b.reads(args...)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	if err = cmd.Run(); errors.Is(err, exec.ErrNotFound) {
		return nil, ErrBrewNotAvailable
	} else if err != nil {
		err = ErrListIncomplete
	}
	for line := range strings.Lines(stdout.String()) {
		if words := strings.Fields(line); len(words) > 0 {
			rows = append(rows, words)
		}
	}
	return rows, err
}

// onlyReads are the settings of a brew command that only reads. The first one keeps Homebrew itself as it is.
var onlyReads = append([]string{"HOMEBREW_NO_AUTO_UPDATE=1"}, notGreedy...)

// notGreedy takes back the settings of a person who wants --greedy on every call.
var notGreedy = []string{"HOMEBREW_UPGRADE_GREEDY=", "HOMEBREW_UPGRADE_GREEDY_CASKS="}

// reads makes a brew command that only reads.
func (b *BrewDriver) reads(args ...string) *exec.Cmd {
	cmd := b.ExecCommand("brew", args...)
	cmd.Env = append(cmd.Environ(), onlyReads...)
	return cmd
}
