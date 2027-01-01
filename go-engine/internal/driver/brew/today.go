// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
)

// ErrNoAnswer means that Homebrew did not say which package a name means now.
var ErrNoAnswer = errors.New("brew did not say whether it has this package under another name")

var (
	// errNoName means that Homebrew knows no package of this name.
	errNoName = errors.New("brew knows no such package")
	// errTapNotRead means that Homebrew reads nothing of the tap, because it is not there or not trusted. An install
	// that names the package with its tap adds and trusts it, so this is no reason to stop one.
	errTapNotRead = errors.New("brew does not read the tap")
)

var (
	noNamePattern  = regexp.MustCompile(`(?i)is unavailable|no available (formula|cask)`)
	damagedPattern = regexp.MustCompile(`(?i)is not readable|in formula file`)
	// A formula of a tap that is not there counts as unknown, as `brew uninstall` takes it.
	tapNotReadPattern = regexp.MustCompile(`(?is)from untrusted tap|cask '.*requires the tap`)
)

// oneByOne is the largest number of missing names that DetectBatch asks for one by one.
const oneByOne = 5

// found is the installed package that a name means.
type found struct {
	installedPackage
	there  bool   // Homebrew has a package under the name, from any tap
	here   bool   // it is the one that the name means
	byHand bool   // Homebrew does not have it, and the apps of the cask are in a folder for apps
	means  string // the name, or for one with a tap its whole name of today
	// unsure means that Homebrew reads nothing of the tap, so the package can be there under another name.
	unsure bool
	list   installedList
	// listErr is the error of the list. err says that nobody knows whether the package is here.
	listErr, err error
}

func withTap(name string) bool { return strings.Contains(name, "/") }

// find looks for the packages that names, which are all of one kind, mean. A name without a tap means the package from
// any tap. What the list of installed packages lacks can be there under another name, so Homebrew is asked for it: with
// one question for all of them, and one by one when that has no answer and they are few. Of more names nobody then
// knows it, and they count as missing.
func (b *BrewDriver) find(casks bool, names []string, taps, versions bool) (map[string]found, error) {
	list, listErr := b.installed(casks, taps || slices.ContainsFunc(names, withTap), versions)
	if errors.Is(listErr, ErrBrewNotAvailable) {
		return nil, listErr
	}
	all := make(map[string]found, len(names))
	var ask []string
	look := func(name string, f found) {
		f.here = f.there && (!withTap(name) || f.isFrom(f.means, casks))
		all[name] = f
	}
	for _, name := range names {
		one, there := list.of(name)
		f := found{installedPackage: one, there: there, means: name, list: list, listErr: listErr}
		switch {
		case !there && !list.complete, there && withTap(name) && one.name == "":
			f.err = listErr
		case !there || withTap(name) && !one.isFrom(name, casks):
			ask = append(ask, name)
		}
		look(name, f)
	}
	for name, now := range b.today(casks, ask) {
		f := all[name]
		if now.err != nil {
			f.unsure = errors.Is(now.err, errTapNotRead)
			if !f.there && errors.Is(now.err, ErrNoAnswer) {
				f.err = now.err
			}
			all[name] = f
			continue
		}
		for i, token := range now.tokens {
			// A former token counts only in the tap of the package. Without the whole name nobody knows the tap.
			if one, is := list.of(token); is && (i == 0 || one.name == "" || one.isFrom(now.name, casks)) {
				f.installedPackage, f.there = one, true
				break
			}
		}
		if withTap(name) {
			f.means = now.name
		}
		f.byHand = !f.there && f.err == nil && allThere(now.apps)
		look(name, f)
	}
	return all, nil
}

// appFolders are the folders that a person puts an app in by hand.
var appFolders = func() []string {
	folders := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, "Applications"))
	}
	return folders
}

// allThere says that there are apps, and that each of them is in a folder for apps. The cask can name another
// folder with the whole path of its app. A name alone is never looked for in the current folder.
func allThere(apps []string) bool {
	there := func(at string) bool { _, err := os.Stat(at); return err == nil }
	for _, app := range apps {
		if app == "" || !(filepath.IsAbs(app) && there(app)) && !slices.ContainsFunc(appFolders(), func(folder string) bool { return there(filepath.Join(folder, app)) }) {
			return false
		}
	}
	return len(apps) > 0
}

// findOne is find for one name, with its tap.
func (b *BrewDriver) findOne(name string, cask bool) (found, error) {
	all, err := b.find(cask, []string{name}, true, false)
	return all[name], err
}

// named is a package as Homebrew names it today. tokens are the name without its tap, and those that it had before.
type named struct {
	name   string
	tokens []string
	apps   []string // where a cask puts its apps, see caskmatch.Apps
	err    error
}

// today asks Homebrew what each of names is called now. A name that has no entry was not asked for alone.
func (b *BrewDriver) today(casks bool, names []string) map[string]named {
	all := make(map[string]named, len(names))
	if len(names) == 0 {
		return all
	}
	// Homebrew leaves out a second name of one package. Without one answer for each name, nobody knows whose they are.
	if answers, err := b.info(casks, names); err == nil && len(answers) == len(names) {
		for i, name := range names {
			all[name] = answers[i]
		}
	} else if len(names) == 1 {
		all[names[0]] = named{err: cmp.Or(err, ErrNoAnswer)}
	} else if len(names) <= oneByOne {
		for _, name := range names {
			all[name] = b.today(casks, []string{name})[name]
		}
	}
	return all
}

// info runs `brew info --json=v2` for names. Homebrew then follows a new name and a move to another tap.
func (b *BrewDriver) info(casks bool, names []string) (all []named, err error) {
	kind := "--formula"
	if casks {
		kind = "--cask"
	}
	cmd := b.reads(append([]string{"info", kind, "--json=v2"}, names...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		switch says := stderr.String(); {
		case !errors.As(err, &exit), damagedPattern.MatchString(says):
			return nil, ErrNoAnswer
		case tapNotReadPattern.MatchString(says):
			return nil, errTapNotRead
		case noNamePattern.MatchString(says):
			return nil, errNoName
		}
		return nil, ErrNoAnswer
	}
	var answer struct {
		Formulae []struct {
			Name     string   `json:"name"`
			FullName string   `json:"full_name"`
			OldNames []string `json:"oldnames"`
		} `json:"formulae"`
		Casks []struct {
			Token     string          `json:"token"`
			FullToken string          `json:"full_token"`
			OldTokens []string        `json:"old_tokens"`
			Artifacts json.RawMessage `json:"artifacts"`
		} `json:"casks"`
	}
	if json.Unmarshal([]byte(stdout.String()), &answer) != nil {
		return nil, ErrNoAnswer
	}
	for _, one := range answer.Formulae {
		all = append(all, named{name: one.FullName, tokens: append([]string{one.Name}, one.OldNames...)})
	}
	for _, one := range answer.Casks {
		all = append(all, named{name: one.FullToken, tokens: append([]string{one.Token}, one.OldTokens...), apps: caskmatch.Apps(one.Artifacts)})
	}
	if slices.ContainsFunc(all, func(one named) bool { return one.name == "" || one.tokens[0] == "" }) {
		return nil, ErrNoAnswer
	}
	return all, nil
}
