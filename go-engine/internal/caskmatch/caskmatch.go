// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package caskmatch finds the Homebrew cask that brought an app of a Mac. Homebrew itself gives the list of the
// casks that it installed.
package caskmatch

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// maxList is several times the size of the list of all casks that Homebrew has.
const maxList = 64 << 20

var errList = errors.New("not a list of casks")

// List is what Homebrew says about the apps of its casks. All paths in it and the names of apps are in small letters,
// because the disk of a Mac does not tell them apart.
type List struct{ casks []*cask }

type cask struct {
	token     string
	title     string   // the name that a person reads
	names     []string // token, and the ones that the cask had before
	files     []string // the file names of its apps
	folders   []string // of a suite: everything in them belongs to it
	deletes   []string // the paths of apps that it removes with itself, with * as in a file name
	quits     []string // identifiers that it ends before it removes itself
	receipts  []string // identifiers of its installer packages, as the cask has them
	brought   []string // the paths of the apps that these packages brought
	installer bool     // it has an installer package
	script    bool     // another program installs it, and nobody knows what
	root      bool     // a script of it runs as an administrator
	removes   []string // the files that it takes away as an administrator when they are there, with * as in a file name
	services  bool     // it ends services, and some of them can belong to an administrator
}

type item struct {
	Token     string
	Name      texts
	OldTokens []string `json:"old_tokens"`
	Artifacts []artifact
}

type artifact struct {
	App, Suite, Pkg json.RawMessage
	Installer       json.RawMessage // a program or a script that brings the app
	Target          string          // where it goes, with the name that the cask gives it
	Uninstall       []step
}

// target is where the app or the suite of a goes. An older Homebrew says it only beside the name.
func (a artifact) target() string {
	name := cmp.Or(string(a.App), string(a.Suite))
	if name == "" || a.Target != "" {
		return a.Target
	}
	var parts []json.RawMessage
	_ = json.Unmarshal([]byte(name), &parts)
	var file string
	for _, part := range parts {
		var renamed struct{ Target string }
		if json.Unmarshal(part, &renamed) == nil && renamed.Target != "" {
			return renamed.Target
		}
		if file == "" {
			_ = json.Unmarshal(part, &file)
		}
	}
	return file
}

type step struct {
	Quit, Trash, Delete, Pkgutil, Launchctl, Kext texts
	Script                                        json.RawMessage
	EarlyScript                                   json.RawMessage `json:"early_script"`
}

// asRoot says that a step runs one of scripts with sudo.
func asRoot(scripts ...json.RawMessage) bool {
	return slices.ContainsFunc(scripts, func(script json.RawMessage) bool {
		return strings.Contains(strings.Join(strings.Fields(string(script)), ""), `"sudo":true`)
	})
}

// texts is one text or a list of them. Anything else is nothing.
type texts []string

func (t *texts) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*t = texts{one}
	} else if json.Unmarshal(data, (*[]string)(t)) != nil {
		*t = nil
	}
	return nil
}

// ReadInstalled reads the answer of "brew info --json=v2 --installed --cask".
func ReadInstalled(answer io.Reader) (*List, error) {
	var all struct{ Casks []item }
	var form *json.UnmarshalTypeError
	if err := json.NewDecoder(io.LimitReader(answer, maxList)).Decode(&all); err != nil && !errors.As(err, &form) {
		return nil, err
	}
	if all.Casks == nil {
		return nil, errList
	}
	list := &List{}
	for _, one := range all.Casks {
		if one.Token != "" {
			list.casks = append(list.casks, read(one))
		}
	}
	return list, nil
}

func read(one item) *cask {
	found := &cask{token: one.Token, names: append(one.OldTokens, one.Token)}
	if len(one.Name) > 0 {
		found.title = one.Name[0]
	}
	for _, artifact := range one.Artifacts {
		found.installer = found.installer || artifact.Pkg != nil
		found.script = found.script || artifact.Installer != nil
		found.root = found.root || asRoot(artifact.Installer)
		if place := strings.ToLower(artifact.target()); artifact.Suite != nil {
			if !path.IsAbs(place) && !filepath.IsAbs(place) {
				place = "/applications/" + place
			}
			if place = path.Clean(place); path.Base(place) != "applications" && path.Dir(place) != "/" {
				found.folders = append(found.folders, place)
			}
		} else if file := path.Base(place); path.Ext(file) == ".app" {
			found.files = append(found.files, file)
		}
		for _, step := range artifact.Uninstall {
			found.root = found.root || asRoot(step.Script, step.EarlyScript)
			found.services = found.services || len(step.Launchctl)+len(step.Kext) > 0
			for _, place := range step.Delete {
				found.removes = append(found.removes, strings.Replace(place, "$APPDIR/", "/Applications/", 1))
			}
			for _, id := range step.Quit {
				found.quits = append(found.quits, strings.ToLower(id))
			}
			for _, place := range slices.Concat(step.Trash, step.Delete) {
				if place = strings.ToLower(place); path.Ext(place) == ".app" {
					found.deletes = append(found.deletes, strings.Replace(place, "$appdir/", "/applications/", 1))
				}
			}
			found.receipts = append(found.receipts, step.Pkgutil...)
		}
	}
	return found
}

// silent says that c does not name what it installs, as one with an installer.
func (c *cask) silent() bool { return len(c.files) == 0 && len(c.folders) == 0 }

// AskReceipts asks macOS for the apps of each cask that has an installer and does not name them. apps gives the paths
// of the apps that the installer packages with ids brought, and nothing when it does not know.
func (l *List) AskReceipts(apps func(ids []string) []string) {
	for _, one := range l.casks {
		if one.silent() && len(one.receipts) > 0 {
			for _, app := range apps(one.receipts) {
				one.brought = append(one.brought, strings.ToLower(app))
			}
		}
	}
}

// Has says that the list knows the cask with this token, also when it has another one now.
func (l *List) Has(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool { return slices.Contains(one.names, token) })
}

// Name is the name that Homebrew itself has for the cask with this token, or "".
func (l *List) Name(token string) string {
	for _, one := range l.casks {
		if strings.EqualFold(one.token, token) {
			return one.title
		}
	}
	return ""
}

// NeedsRoot says that an update or the removal of the cask with this token certainly needs an administrator: it has
// an installer package, or a script that runs as one, or Homebrew deletes a file that is there, which it always does
// as an administrator. there says whether a file exists that fits a pattern.
func (l *List) NeedsRoot(token string, there func(pattern string) bool) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		return slices.Contains(one.names, token) && (one.installer || one.root || len(one.receipts) > 0 || slices.ContainsFunc(one.removes, there))
	})
}

// EndsServices says that an update or the removal of the cask with this token can need an administrator for a
// service. Homebrew goes on without one.
func (l *List) EndsServices(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool { return slices.Contains(one.names, token) && one.services })
}

// NamesApps says that Token finds each app of the cask with this token, also when it has none.
func (l *List) NamesApps(token string) bool {
	return slices.ContainsFunc(l.casks, func(one *cask) bool {
		known := !one.silent() || len(one.brought)+len(one.deletes) > 0 || !one.installer && !one.script && len(one.receipts)+len(one.quits) == 0
		return slices.Contains(one.names, token) && known
	})
}

// Token gives the cask that brought the app or folder at this path, or "". The app has the bundle identifier
// bundleID, which can be empty. only is not empty when the cask brings one such app and no second copy: every copy
// has the same one then.
//
// What a cask removes when a person wants no trace of an app is no proof, because it can be the settings of
// another app. An identifier is one when it is that of the app itself, and the cask says nothing better.
func (l *List) Token(at, bundleID string) (token, only string) {
	at, id := strings.ToLower(filepath.ToSlash(at)), strings.ToLower(bundleID)
	for _, one := range l.casks {
		if slices.ContainsFunc(one.folders, func(folder string) bool { return at == folder || strings.HasPrefix(at, folder+"/") }) {
			return one.token, ""
		}
	}
	file := path.Base(at)
	for _, one := range l.casks {
		if slices.Contains(one.files, file) {
			return one.token, file
		}
	}
	inHome := at
	if home, err := os.UserHomeDir(); err == nil {
		if below, ok := strings.CutPrefix(at, strings.ToLower(filepath.ToSlash(home))+"/"); ok {
			inHome = "~/" + below
		}
	}
	for _, one := range l.casks {
		if one.silent() && (slices.Contains(one.brought, at) || fits(one.deletes, at) || fits(one.deletes, inHome)) {
			return one.token, ""
		}
	}
	for _, one := range l.casks {
		if one.silent() && len(one.brought) == 0 && len(one.deletes) == 0 && id != "" && slices.Contains(one.quits, id) {
			return one.token, id
		}
	}
	return "", ""
}

// fits says that one of patterns stands for text.
func fits(patterns []string, text string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		match, _ := path.Match(pattern, text)
		return match
	})
}
