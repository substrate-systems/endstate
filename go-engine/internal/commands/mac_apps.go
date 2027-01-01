// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/macapps"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// macAppFolder is a folder that a Mac keeps apps in, with the name that a save has for it.
type macAppFolder struct{ path, saved string }

var macAppFoldersFn = func() []macAppFolder {
	folders := []macAppFolder{{"/Applications", "/Applications"}}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, macAppFolder{filepath.Join(home, "Applications"), "${home}/Applications"})
	}
	return folders
}

// fromAppStore is what a save tells the person about an app that has a receipt of the App Store.
const fromAppStore = "From the App Store."

// foldersOfNix are the ones in which nix-darwin and Home Manager put the apps of their packages.
var foldersOfNix = []string{"Nix Apps", "Home Manager Apps"}

// caskLister is what the brew driver can do beside its list of packages.
type caskLister interface {
	InstalledCasks(context.Context) (*caskmatch.List, error)
}

// macCopy is an app in a folder of a Mac. Several can have one bundle identifier.
type macCopy struct {
	app   macapps.App
	saved string // its path as a verifyPath has it
}

// home says that it lies in the folder of the person.
func (m macCopy) home() bool { return strings.HasPrefix(m.saved, "${home}") }

// id is what every copy of the app has in common: its identifier in small letters, or its file name without one.
func (m macCopy) id() string {
	file := filepath.Base(m.app.Path)
	return cmp.Or(strings.ToLower(m.app.BundleID), strings.TrimSuffix(file, filepath.Ext(file)))
}

// ownID also has the place of the copy, such as org.example.notes@old-notes for the app in the folder Old.
func (m macCopy) ownID() string {
	words := strings.FieldsFunc(strings.ToLower(m.app.Place), func(r rune) bool { return r != '.' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if m.home() {
		words = slices.Insert(words, 0, "home")
	}
	return m.id() + "@" + strings.Join(words, "-")
}

// place is the name of the copy for a person when another app has its name too.
func (m macCopy) place() string {
	if m.home() {
		return "~/Applications/" + m.app.Place
	}
	return m.app.Place
}

var scanMacFolderFn = macapps.Scan

// macReading has the apps in the folders of a Mac, without those that Nix put there. closed are the apps and folders
// inside them that nobody could read, and unread the folders of apps that can hold more than was read.
type macReading struct {
	found, closed []macCopy
	unread        []place
	failed        error
}

// macLook is what a pass over the apps of a save asks a Mac: the apps in its folders, and which of them Homebrew
// brings. It asks each at most once, and only for an app that is not at its path. A later pass has one of its own,
// because an install can add an app.
type macLook struct {
	copies func() macReading
	casks  func() (*caskmatch.List, error)
}

func newMacLook() macLook {
	return macLook{sync.OnceValue(macCopies), sync.OnceValues(func() (*caskmatch.List, error) {
		homebrew, err := newBrewDriverFn()
		lister, ok := homebrew.(caskLister)
		if err != nil || !ok {
			return nil, brew.ErrBrewNotAvailable
		}
		ctx, cancel := context.WithTimeout(context.Background(), sourceTimeout)
		defer cancel()
		return lister.InstalledCasks(ctx)
	})}
}

// ofCasks gives the tokens of the casks that brought apps of found, by the path of the app.
func ofCasks(found []macCopy, casks *caskmatch.List) map[string]string {
	tokens, brought := map[string]string{}, map[string]bool{}
	if casks == nil {
		return tokens
	}
	// A cask puts its app directly into a folder of apps, so a copy below another folder is not the one of the cask.
	found = slices.Clone(found)
	slices.SortStableFunc(found, func(a, b macCopy) int { return strings.Count(a.app.Place, "/") - strings.Count(b.app.Place, "/") })
	for _, one := range found {
		if token, only := casks.Token(one.app.Path, one.app.BundleID); token != "" && !brought[only] {
			brought[only], tokens[one.app.Path] = only != "", token
		}
	}
	return tokens
}

// macCopies reads the folders.
func macCopies() (all macReading) {
	ofNix := func(path string) bool { return slices.Contains(foldersOfNix, filepath.Base(filepath.Dir(path))) }
	for _, folder := range macAppFoldersFn() {
		saved := func(path string) string { return folder.saved + savedMacPath(path[len(folder.path):]) }
		apps, shut, err := scanMacFolderFn(folder.path)
		if err != nil {
			all.failed, all.unread = errors.Join(all.failed, err), append(all.unread, place{"other", folder.saved})
		}
		for _, path := range shut {
			if !ofNix(path) { // the save has its package
				all.closed = append(all.closed, macCopy{macapps.App{Path: path}, saved(path)})
			}
		}
		for _, one := range apps {
			if !ofNix(one.Path) {
				all.found = append(all.found, macCopy{one, saved(one.Path)})
			}
		}
	}
	all.found = withoutSecondLinks(all.found)
	return all
}

// withoutSecondLinks leaves out each link to an app that found has already, so that one installation is one app.
func withoutSecondLinks(found []macCopy) []macCopy {
	isLink := func(one macCopy) bool { return one.app.Linked }
	if !slices.ContainsFunc(found, isLink) {
		return found
	}
	var here []os.FileInfo
	isSecond := func(one macCopy) bool {
		info, err := os.Stat(one.app.Path)
		if err != nil {
			return false
		}
		second := slices.ContainsFunc(here, func(other os.FileInfo) bool { return os.SameFile(info, other) })
		here = append(here, info)
		return second
	}
	for _, one := range found { // the app itself stays, whatever the order is
		if !isLink(one) {
			isSecond(one)
		}
	}
	return slices.DeleteFunc(found, func(one macCopy) bool { return isLink(one) && isSecond(one) })
}

// macIdentifier is the bundle identifier in the ID of an app of a save. A copy has its place after it.
func macIdentifier(id string) string {
	id, _, _ = strings.Cut(id, "@")
	return id
}

// noteCopies tells each app of a save without a package which copies of it the save has, also left-out ones.
func noteCopies(save *manifest.Manifest) {
	copies := map[string][]manifest.MacCopy{}
	add := func(id, path string) {
		key := strings.ToLower(macIdentifier(id))
		copies[key] = append(copies[key], manifest.MacCopy{ID: id, Path: path})
	}
	byHand := func(app manifest.App) bool { return app.Manual != nil && app.Refs["darwin"] == "" }
	for _, app := range save.Apps {
		if byHand(app) {
			add(app.ID, app.Manual.VerifyPath)
		}
	}
	for _, left := range save.LeftOut {
		if left.Source == "other" {
			add(left.Ref, left.Key)
		}
	}
	for _, app := range save.Apps {
		if byHand(app) {
			app.Manual.Copies = copies[strings.ToLower(macIdentifier(app.ID))] // they share it, so a large save stays small
		}
	}
}

// movedMacApp gives the place of app when it is not at path any more, and "" when that is not certain. As in
// nameMacApps, one copy here and one in the save that are left with the same identifier are one app that moved, and
// the app of a cask is never the one that moved.
func movedMacApp(app manifest.App, path string, mac macLook) string {
	inFolder := func(folder macAppFolder) bool {
		return strings.HasPrefix(filepath.ToSlash(path), filepath.ToSlash(folder.path)+"/")
	}
	if !strings.EqualFold(filepath.Ext(path), ".app") || !slices.ContainsFunc(macAppFoldersFn(), inFolder) {
		return ""
	}
	here := mac.copies()
	if here.failed != nil || slices.ContainsFunc(here.closed, func(one macCopy) bool { return place{"other", one.saved}.holds(app.Manual.VerifyPath) }) {
		return ""
	}
	var found []macCopy // of its own, because the next app has the same reading
	for _, one := range here.found {
		if strings.EqualFold(one.app.BundleID, macIdentifier(app.ID)) {
			found = append(found, one)
		}
	}
	for _, other := range app.Manual.Copies {
		if strings.EqualFold(other.ID, app.ID) {
			continue
		}
		at := slices.IndexFunc(found, func(one macCopy) bool { return one.saved == other.Path })
		if at < 0 {
			return "" // the copy that is left can be this one too
		}
		found = slices.Delete(found, at, at+1)
	}
	if len(found) == 0 {
		return ""
	}
	casks, err := mac.casks()
	if err != nil && !errors.Is(err, brew.ErrBrewNotAvailable) {
		return "" // each one that is left can be the app of a cask
	}
	byCask := ofCasks(here.found, casks)
	found = slices.DeleteFunc(found, func(one macCopy) bool { return byCask[one.app.Path] != "" })
	if len(found) != 1 {
		return ""
	}
	return found[0].app.Path
}

// readMacApps adds the apps in the folders of a Mac that no package manager brings to captured, and notes at the
// casks there which apps they bring. unread are the apps and folders that nobody could read. Without the list of
// casks nobody could tell which apps Homebrew brings, so an error of casks adds no app. silent are the casks that
// the list does not have: an app of theirs stands beside them.
func readMacApps(mac macLook, captured []capturedApp) (all []capturedApp, unread []place, silent []string, failed error) {
	casks, err := mac.casks()
	if err != nil && !errors.Is(err, brew.ErrBrewNotAvailable) {
		return captured, nil, nil, err
	}
	byBrew := cmp.Or(casks, &caskmatch.List{})
	for _, app := range captured {
		if ref := cmp.Or(app.bareRef, app.Refs["darwin"]); casks != nil && app.Driver == "brew" && isCaskRef(ref) && !casks.Has(caskToken(ref)) {
			silent = append(silent, app.shown())
		}
	}
	here := mac.copies()
	found, unread, failed := slices.Clone(here.found), slices.Clone(here.unread), here.failed
	for _, one := range here.closed {
		if token, _ := byBrew.Token(one.app.Path, ""); token == "" { // the save has its package
			unread = append(unread, place{"other", one.saved})
		}
	}
	slices.SortStableFunc(found, func(a, b macCopy) int { return strings.Count(a.app.Place, "/") - strings.Count(b.app.Place, "/") })
	all, names, byCask := slices.Clone(captured), map[string]int{}, ofCasks(found, casks)
	for _, one := range found {
		if token := byCask[one.app.Path]; token != "" {
			at := slices.IndexFunc(all, func(app capturedApp) bool {
				return app.Driver == "brew" && strings.EqualFold(cmp.Or(app.bareRef, app.Refs["darwin"]), "cask:"+token)
			})
			if at >= 0 {
				all[at].macCask = append(all[at].macCask, one)
			}
			continue
		}
		names[strings.ToLower(one.app.Name)]++
		app := capturedApp{
			Refs:             map[string]string{},
			Name:             one.app.Name,
			Installed:        true,
			InstalledVersion: one.app.Version,
			Backend:          "other",
			Manual:           &manifest.ManualApp{VerifyPath: one.saved},
			macApp:           one,
		}
		if one.app.AppStore {
			app.Manual.Instructions = fromAppStore
		}
		app.saw(one.app.Version, "other")
		all = append(all, app)
	}
	if len(names) > 0 {
		for _, app := range captured {
			if ref := app.Refs["darwin"]; isCaskRef(ref) {
				name := caskNamesFn()[caskToken(ref)]
				if nameOfTap(ref) != "" {
					name = app.Name
				}
				names[strings.ToLower(name)]++
			}
		}
	}
	for i, app := range all {
		if app.macApp.saved != "" && names[strings.ToLower(app.Name)] > 1 {
			all[i].Name = app.macApp.place()
		}
	}
	return nameMacApps(all, &manifest.Manifest{}, unread), unread, silent, failed
}

// nameMacApps gives each app of a folder of this Mac its ID beside save, so that a row and a left-out app of the
// save stay with their own copy. The order of the copies plays no part:
//
//   - The copy that lies where the save has it takes the ID of the save.
//   - Of the others, one copy here and one in the save with the same identifier are one app that moved.
//     The app of a cask is never the one that moved.
//   - Every other app is new. Its ID is its identifier, and also its place when another copy has that ID or is here.
//
// The app of a cask keeps the ID of the package. An ID that the save has for the app at its place goes to its macNames.
func nameMacApps(apps []capturedApp, save *manifest.Manifest, unread []place) []capturedApp {
	type copyHere struct {
		macCopy
		at   int
		cask bool
	}
	var here []copyHere
	apps, taken, copies := slices.Clone(apps), map[string]bool{}, map[string]int{}
	for i, app := range apps {
		apps[i].macNames = nil
		for _, one := range app.macCask {
			here = append(here, copyHere{one, i, true})
		}
		if app.macApp.saved == "" {
			taken[strings.ToLower(app.ID)] = true
			continue
		}
		here = append(here, copyHere{app.macApp, i, false})
		copies[strings.ToLower(app.macApp.id())]++
	}
	if len(here) == 0 {
		return apps
	}

	type inSave struct {
		id, path string
		byHand   bool // a person wrote it, or it is from another Mac, so the ID can be any
	}
	var known []inSave
	for _, app := range save.Apps {
		taken[strings.ToLower(app.ID)] = true
		if app.Manual != nil && app.Refs["darwin"] == "" && (app.SeenSource == "other" || app.SeenSource == "") {
			known = append(known, inSave{app.ID, app.Manual.VerifyPath, app.SeenSource == ""})
		}
	}
	for _, left := range save.LeftOut {
		if left.Source == "other" {
			taken[strings.ToLower(left.Ref)] = true
			known = append(known, inSave{left.Ref, left.Key, false})
		}
	}
	isOf := func(was inSave, one copyHere) bool {
		id, own := strings.ToLower(was.id), strings.ToLower(one.id())
		return id == own || strings.HasPrefix(id, own+"@")
	}
	name := func(one copyHere, id string) {
		app := &apps[one.at]
		if one.cask {
			app.macNames = append(app.macNames, id)
			return
		}
		if app.ID = id; app.detectedID != "" {
			app.detectedID = id
		}
	}
	here = slices.DeleteFunc(here, func(one copyHere) bool {
		at := slices.IndexFunc(known, func(was inSave) bool { return was.path == one.saved && (was.byHand || isOf(was, one)) })
		if at >= 0 {
			name(one, known[at].id)
			known = slices.Delete(known, at, at+1)
		}
		return at >= 0 || one.cask
	})
	others := slices.Clone(here)
	here = slices.DeleteFunc(here, func(one copyHere) bool {
		var could []inSave
		for _, was := range known {
			if isOf(was, one) {
				could = append(could, was)
			}
		}
		if len(could) != 1 || slices.ContainsFunc(others, func(other copyHere) bool { return other != one && isOf(could[0], other) }) ||
			slices.ContainsFunc(unread, func(p place) bool { return p.holds(could[0].path) }) {
			return false
		}
		name(one, could[0].id)
		return true
	})
	for _, one := range here {
		id := one.id()
		if copies[strings.ToLower(id)] > 1 || taken[strings.ToLower(id)] {
			id = one.ownID()
		}
		name(one, deterministicCaptureID(id, "other", taken))
	}
	return apps
}

// forgetMacFolders takes out of a file for others the folder that a person put an app in, which can have any name.
// The app gets the place where an installer puts it. Every command looks there and then for its bundle identifier, so
// it finds the app in another folder too. Copies that only their folder told apart become one row.
func forgetMacFolders(apps []capturedApp) (left []capturedApp) {
	names, taken := map[string]int{}, map[string]bool{}
	for _, app := range apps {
		if app.macApp.saved == "" {
			taken[strings.ToLower(app.ID)] = true
			names[strings.ToLower(app.shown())]++
		}
	}
	places := map[string]bool{}
	for _, app := range apps {
		if app.macApp.saved != "" {
			one := app.macApp
			one.saved = "/Applications" + one.saved[strings.LastIndex(one.saved, "/"):]
			one.app.Place = one.app.Place[strings.LastIndex(one.app.Place, "/")+1:]
			if key := strings.ToLower(one.id() + " " + one.saved); places[key] {
				continue
			} else {
				places[key] = true
			}
			app.macApp, app.Manual = one, &manifest.ManualApp{VerifyPath: one.saved, Instructions: app.Manual.Instructions}
			app.ID, app.Name = one.id(), one.app.Name
			if taken[strings.ToLower(app.ID)] {
				app.ID = one.ownID()
			}
			app.ID = deterministicCaptureID(app.ID, "other", taken)
			names[strings.ToLower(app.Name)]++
		}
		left = append(left, app)
	}
	for i, app := range left {
		if app.macApp.saved != "" && names[strings.ToLower(app.Name)] > 1 {
			left[i].Name = app.macApp.place()
		}
	}
	return left
}

// holds says that p, which nobody could read, is the app with this path or a folder that it lies in.
func (p place) holds(path string) bool {
	return p.source == "other" && path != "" && (p.ref == path || strings.HasPrefix(path, p.ref+"/"))
}

// isFolderOf says that p is a folder of apps that nobody could read, and that app lies in it.
func (p place) isFolderOf(app capturedApp) bool {
	return app.Manual != nil && p.holds(app.Manual.VerifyPath) && p.ref != app.Manual.VerifyPath
}

func (p place) isMacApp() bool { return strings.HasSuffix(strings.ToLower(p.ref), ".app") }

// canBePackage says that p, which nobody could read, can be a package. An app in a folder of a Mac is none.
func (p place) canBePackage() bool { return p.source != "other" }

// savedMacPath gives the end of a path as a verifyPath can have it. A character that means something there
// becomes the wildcard for one character.
func savedMacPath(path string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("$%{}[*\\`:", r) {
			return '?'
		}
		return r
	}, filepath.ToSlash(path))
}
