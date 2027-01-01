// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var _ driver.InstalledEnumerator = (*BrewDriver)(nil)

// onRequest are the calls that name the formulae which the person asked for. An older
// Homebrew knows only the second one. It leaves out those that another formula needs too.
var onRequest = [][]string{{"list", "--installed-on-request", "--full-name"}, {"leaves", "--installed-on-request"}}

// EnumerateInstalled lists the brew packages to record in a captured manifest:
// the formulae that the person asked for and installed Casks. A Cask of
// another tap has its tap before its token, because Homebrew's own tap can have another app there.
// Every other installed formula comes too, as a Dependency. A package with no exposed version is
// recorded with an empty Version rather than failing the capture.
//
// REAL-OUTPUT ANCHORS ARE ASSUMPTIONS (the winget lesson — see brew.go header):
// both calls of onRequest print one formula per line. The other commands are in installed.
//
// A missing brew binary surfaces as ErrBrewNotAvailable so the
// caller treats it as backend-unavailable rather than per-package. When brew fails
// after it started, the packages that it named come with ErrListIncomplete.
func (b *BrewDriver) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	var chosen [][]string
	var formulae, casks installedList
	var chosenErr, formulaeErr, casksErr error
	var calls sync.WaitGroup // these only read, and no one needs the answer of another
	calls.Go(func() {
		chosen, chosenErr = b.listRows(onRequest[0]...)
		if len(chosen) == 0 && errors.Is(chosenErr, ErrListIncomplete) {
			chosen, chosenErr = b.listRows(onRequest[1]...)
		}
	})
	calls.Go(func() { formulae, formulaeErr = b.installed(false, false, true) })
	calls.Go(func() { casks, casksErr = b.installed(true, true, true) })
	calls.Wait()
	if errors.Is(chosenErr, ErrBrewNotAvailable) || errors.Is(casksErr, ErrBrewNotAvailable) {
		return nil, ErrBrewNotAvailable
	}

	slices.SortFunc(chosen, func(a, b []string) int { return cmp.Compare(a[0], b[0]) })
	apps := make([]driver.InstalledPackage, 0, len(chosen)+len(casks.packages))
	for _, row := range chosen {
		// The versions have the name without its tap, and no two installed formulae share it.
		one, _ := formulae.of(row[0])
		apps = append(apps, driver.InstalledPackage{DisplayName: row[0], Ref: row[0], Version: one.version})
		delete(formulae.packages, strings.ToLower(one.token))
	}
	for _, one := range formulae.inOrder() {
		apps = append(apps, driver.InstalledPackage{DisplayName: one.token, Ref: one.token, Version: one.version, Dependency: true})
	}
	for _, one := range casks.inOrder() {
		if one.name == "" && casksErr != nil {
			continue // nobody knows its tap, and the token alone can be another app
		}
		name := cmp.Or(one.name, one.token)
		var former []string
		for _, token := range one.former {
			former = append(former, caskPrefix+strings.TrimSuffix(name, one.token)+token)
		}
		apps = append(apps, driver.InstalledPackage{DisplayName: name, Ref: caskPrefix + name, Version: one.version, TapUnknown: one.name == "", FormerRefs: former})
	}
	return apps, cmp.Or(chosenErr, casksErr, formulaeErr)
}

// EnumerateInstalledWithin satisfies driver.TimedEnumerator.
func (b *BrewDriver) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	limited := *b
	limited.ExecCommand = query.Within(ctx, b.ExecCommand)
	return limited.EnumerateInstalled()
}

// InstalledCasks gives the installed Casks with the apps that they bring. Without a Homebrew the error is
// ErrBrewNotAvailable. Homebrew leaves out a Cask that it cannot read, and says nothing about it.
func (b *BrewDriver) InstalledCasks(ctx context.Context) (*caskmatch.List, error) {
	answer, err := b.ask(ctx, "info", "--json=v2", "--installed", "--cask")
	if errors.Is(err, exec.ErrNotFound) {
		return nil, ErrBrewNotAvailable
	}
	if err != nil {
		return nil, err
	}
	list, err := caskmatch.ReadInstalled(strings.NewReader(answer))
	if err != nil {
		return nil, err
	}
	folder, err := b.ask(ctx, "--caskroom")
	if folder, err = caskroom([]byte(folder), err); err == nil {
		list.AddInstalled(func(token string) [][]byte { return notesAbout(filepath.Join(folder, token, ".metadata"), token) })
	}
	ctx, cancel := context.WithTimeout(ctx, receiptTime)
	defer cancel()
	left := maxReceipts
	list.AskReceipts(func(ids []string) []string { return b.appsOfReceipts(ctx, ids, &left) })
	return list, nil
}

// notesAbout are the notes of Homebrew in folder about the installed cask with this token: its receipt, and the
// definition that it kept, which counts when the two differ.
func notesAbout(folder, token string) (notes [][]byte) {
	kept, _ := filepath.Glob(filepath.Join(folder, "*", "*", "Casks", token+".json"))
	for _, file := range append(kept, filepath.Join(folder, "INSTALL_RECEIPT.json")) {
		if note, err := os.ReadFile(file); err == nil {
			notes = append(notes, note)
		}
	}
	return notes
}

// macOS keeps a receipt of each installer package. These bound what is asked of all of them together.
const (
	pkgutil     = "/usr/sbin/pkgutil"
	receiptTime = 10 * time.Second
	maxReceipts = 200
)

// appsOfReceipts gives the paths of the apps that the installer packages with ids brought. An ID can be a pattern,
// and macOS says which packages it means, as it does when Homebrew removes them. left is how many more packages may
// be asked for. What gives no answer adds nothing.
func (b *BrewDriver) appsOfReceipts(ctx context.Context, ids []string, left *int) (apps []string) {
	for _, id := range ids {
		packages, err := b.askOther(ctx, pkgutil, "--pkgs="+id)
		if err != nil {
			continue
		}
		for name := range strings.Lines(packages) {
			if *left == 0 || ctx.Err() != nil {
				return apps
			}
			if name = strings.TrimSpace(name); name == "" || name[0] == '-' {
				continue // pkgutil would read the second one as an option
			}
			*left--
			about, err := b.askOther(ctx, pkgutil, "--pkg-info", name)
			if err != nil {
				continue
			}
			folders, err := b.askOther(ctx, pkgutil, "--only-dirs", "--files", name)
			if err != nil {
				continue
			}
			root := "/"
			for _, field := range []string{"volume", "location"} {
				for line := range strings.Lines(about) {
					if value, ok := strings.CutPrefix(line, field+":"); ok {
						root = path.Join(root, strings.TrimSpace(value))
					}
				}
			}
			for folder := range strings.Lines(folders + "\n") {
				if app := outerApp(path.Join(root, strings.TrimSpace(folder))); app != "" && !slices.Contains(apps, app) {
					apps = append(apps, app)
				}
			}
		}
	}
	return apps
}

// outerApp is the app that place is or lies in. An app inside another one belongs to that one.
func outerApp(place string) string {
	for end, r := range place + "/" {
		if r == '/' && strings.EqualFold(path.Ext(place[:end]), ".app") {
			return place[:end]
		}
	}
	return ""
}
