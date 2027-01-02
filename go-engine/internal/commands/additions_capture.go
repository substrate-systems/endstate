// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// Tests have a computer without additions and a shop that answers nothing.
var (
	additionsHostFn  = func() additions.Host { return additions.ThisHost(state.StateDir()) }
	additionsShopsFn = additions.PublicShops
)

// Codes of the warnings about additions.
const (
	WarningAdditionsUnread     = "additions_unread"
	WarningAdditionsGone       = "additions_gone"
	WarningAdditionsNotCarried = "additions_not_carried"
	WarningAdditionsRefused    = "additions_refused"
	WarningAdditionsLimit      = "additions_limit"
)

// modulesOfKinds gives the module whose app has the additions of each kind.
func modulesOfKinds(catalog map[string]*modules.Module) map[string]string {
	owners := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		if m := catalog[id]; m != nil && m.Additions != "" && owners[m.Additions] == "" {
			owners[m.Additions] = id
		}
	}
	return owners
}

// captureAdditions puts into out what the person added to their apps. apps are the ones that --only chose. The
// second result keeps the places of the lists, once the save is there: a place that is gone is named once.
// A file for other people has no list, because a name alone can be private.
func captureAdditions(flags CaptureFlags, selection captureSelection, apps []capturedApp, earlier *manifest.Manifest, out *captureManifestOutput) ([]CommandWarning, func()) {
	if flags.Sanitize || flags.Share || currentValidationMode != nil {
		return nil, func() {}
	}
	host := additionsHostFn()
	reading := host.Read()
	catalog := hostCatalog(nil, resolveRepoRootFn())
	owner := modulesOfKinds(catalog)

	wanted := func(string) bool { return true }
	if selection.active() {
		chosen := map[string]bool{}
		for _, id := range selection.moduleIDs {
			chosen[id] = true
		}
		users := newModuleUsers(catalog, out.Settings)
		for _, app := range buildModuleMatchApps(apps) {
			maps.Copy(chosen, users.of(app))
		}
		wanted = func(kind string) bool { return chosen[owner[kind]] }
	}
	leaves := func(kind string) bool {
		module, e := owner[kind], flags.exclusion
		return module != "" && (e.modules[module] || len(owners(e.leaves, module)) > 0 && len(owners(e.stays, module)) == 0)
	}

	var warnings []CommandWarning
	before, _ := savedAdditions(earlier, flags.Manifest)
	found := slices.DeleteFunc(reading.Additions(), func(a manifest.Addition) bool { return !wanted(a.Kind) })
	all := withEarlier(found, before)
	all = slices.DeleteFunc(all, func(a manifest.Addition) bool { return leaves(a.Kind) })
	if len(all) > additions.MaxSaved {
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsLimit, Message: fmt.Sprintf("This computer has more extensions and tools than a save holds. The save has the first %d.", additions.MaxSaved)})
		all = all[:additions.MaxSaved]
	}
	out.Additions = withOwners(all, owner)

	holds := func(kind string) bool {
		return slices.ContainsFunc(all, func(a manifest.Addition) bool { return a.Kind == kind })
	}
	for _, kind := range reading.Unread {
		if !wanted(kind) || leaves(kind) {
			continue
		}
		text := fmt.Sprintf("The %s are not in this save, because their list could not be read.", additions.Shown(kind))
		if holds(kind) {
			text = fmt.Sprintf("A list with %s could not be read. The save has only those that Endstate knows from elsewhere.", additions.Shown(kind))
		}
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsUnread, Message: text, ModuleID: owner[kind]})
	}
	for _, kind := range reading.Gone {
		if wanted(kind) && !leaves(kind) {
			warnings = append(warnings, CommandWarning{Code: WarningAdditionsGone, ModuleID: owner[kind],
				Message: fmt.Sprintf("A folder in which an earlier save found %s is gone.", additions.Shown(kind))})
		}
	}
	refused := 0
	for kind, count := range reading.Refused {
		if wanted(kind) && !leaves(kind) {
			refused += count
		}
	}
	if refused > 0 { // their names can hold anything, so nobody gets them
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsRefused,
			Message: fmt.Sprintf("The lists of extensions and tools have %d with a name in no known form. They are not in this save.", refused)})
	}
	if len(reading.NotCarried) > 0 && !selection.active() {
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsNotCarried,
			Message: fmt.Sprintf("This computer has some things that a save does not hold: %s. Install them again by hand on the new computer.", strings.Join(reading.NotCarried, "; "))})
	}
	return warnings, func() { _ = host.KeepPlaces(reading) } // the next save looks in the usual places anyway
}

// withEarlier adds to found what an earlier save has besides. An update takes out only what the command names.
func withEarlier(found, earlier []manifest.Addition) []manifest.Addition {
	here := map[string]bool{}
	for _, a := range found {
		here[additions.Identity(a)] = true
	}
	all := slices.Clone(found)
	for _, a := range earlier {
		if id := additions.Identity(a); !here[id] {
			here[id] = true
			all = append(all, a)
		}
	}
	additions.Sort(all)
	return all
}

func withOwners(list []manifest.Addition, owner map[string]string) []manifest.Addition {
	for i, a := range list {
		if module := owner[a.Kind]; module != "" {
			list[i].App = module
		}
	}
	return list
}

// The save of an earlier engine has the list of an editor as a file among its settings.
var (
	// nosemgrep: ep-word-search-go -- the engine itself gave the folders of a save these names
	extensionFolder = regexp.MustCompile(`^(?:apps[.-])?(vscode|vscodium|cursor|windsurf)(?:-[0-9a-f]+)?$`)
	maxSavedList    = int64(20 << 20)
)

const savedExtensions = "extensions.json"

// savedAdditions gives the additions of a save, and the kinds of which it has a list that nobody can read. file is
// the save, or the manifest in an unpacked one. A list without an entry is a list: only a save that has none can be
// of an earlier engine.
func savedAdditions(mf *manifest.Manifest, file string) (list []manifest.Addition, unread []string) {
	if mf == nil || mf.Additions != nil || file == "" {
		if mf != nil {
			list = mf.Additions
		}
		return list, nil
	}
	var files fs.FS
	if manifest.IsBundlePath(file) {
		save, err := manifest.OpenBundle(file)
		if err != nil {
			return nil, nil // whoever needs the save says so
		}
		defer save.Close()
		files = save.Reader
	} else {
		root, err := os.OpenRoot(filepath.Dir(file)) // follows no link out of the save
		if err != nil {
			return nil, nil
		}
		defer root.Close()
		files = root.FS()
	}
	folders, err := fs.ReadDir(files, "configs")
	if err != nil {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		editor := extensionFolder.FindStringSubmatch(folder.Name())
		if editor == nil {
			continue
		}
		kind := editor[1]
		data, err := readSaved(files, path.Join("configs", folder.Name(), savedExtensions))
		if os.IsNotExist(err) {
			continue
		}
		found, parseErr := additions.ParseExtensions(kind, data)
		if err != nil || parseErr != nil {
			if !slices.Contains(unread, kind) {
				unread = append(unread, kind)
			}
			continue
		}
		for _, a := range found {
			if id := additions.Identity(a); !seen[id] && len(list) < additions.MaxSaved {
				seen[id] = true
				list = append(list, a)
			}
		}
	}
	additions.Sort(list)
	return list, unread
}

func readSaved(files fs.FS, name string) ([]byte, error) {
	file, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSavedList {
		return nil, fs.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSavedList+1))
	if err == nil && int64(len(data)) > maxSavedList {
		err = fs.ErrInvalid
	}
	return data, err
}

// refreshedAdditions gives what the daily look writes into the list of a save, or nil when nothing came or went.
// A new version alone is no reason for a new save. What a list said before stays when nobody can read that list now
// or when its place is gone. The next save that a person makes says so.
func refreshedAdditions(save keptSave) ([]byte, error) {
	if currentValidationMode != nil {
		return nil, nil
	}
	host := additionsHostFn()
	reading := host.Read()
	before, _ := savedAdditions(save.save, save.path)
	stays := slices.DeleteFunc(slices.Clone(before), func(a manifest.Addition) bool {
		return additions.IsKind(a.Kind) && !slices.Contains(reading.Unread, a.Kind) && !slices.Contains(reading.Gone, a.Kind)
	})
	if len(reading.Gone) == 0 {
		_ = host.KeepPlaces(reading)
	}
	catalog := hostCatalog(nil, resolveRepoRootFn())
	owner, out := modulesOfKinds(catalog), leftOutKinds(save.save, catalog)
	now := withEarlier(slices.DeleteFunc(reading.Additions(), func(a manifest.Addition) bool { return out[a.Kind] }), stays)
	now = now[:min(len(now), additions.MaxSaved)]
	same := func(a, b manifest.Addition) bool {
		return additions.Identity(a) == additions.Identity(b) && a.Source == b.Source
	}
	was := withEarlier(nil, before)
	if slices.EqualFunc(was, now, same) {
		return nil, nil
	}
	if len(now) == 0 {
		return []byte("[]"), nil // without a list, the one of an earlier engine would count again
	}
	return jsontext.Marshal(withOwners(now, owner))
}

// leftOutKinds gives the kinds whose app the person left out of the save. Its additions stay out too.
func leftOutKinds(save *manifest.Manifest, catalog map[string]*modules.Module) map[string]bool {
	out := map[string]bool{}
	if len(save.LeftOut) == 0 {
		return out
	}
	users := newModuleUsers(catalog, nil)
	for kind, module := range modulesOfKinds(catalog) {
		out[kind] = users.noPackage(manifest.App{StandsFor: module}, module, &manifest.Manifest{CaptureRecord: manifest.CaptureRecord{LeftOut: save.LeftOut}}) != ""
	}
	return out
}
