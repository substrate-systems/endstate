// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

// caskNamesFn makes the names of the Homebrew casks once, when a row needs the first one. Tests replace it.
var caskNamesFn = sync.OnceValue(loadCaskNames)

func loadCaskNames() map[string]string {
	root := resolveRepoRootFn()
	packages, _ := packagecatalog.Load(filepath.Join(root, "catalog", "packages"))
	return caskNames(packages, modules.LoadCaskNames(root))
}

// caskNames gives the name of each cask by its token: the one of the package catalogue, else the one of shipped,
// the list that a release has. Of the casks with one name, the one of the package catalogue, else the one with the
// shortest token, has it alone. The others have their token behind it. So no two look alike, and a name does not
// depend on the other rows of an answer.
func caskNames(packages *packagecatalog.Catalog, shipped map[string]string) map[string]string {
	names, taken := map[string]string{}, map[string]bool{}
	for _, entry := range packages.Entries() {
		names[entry.ID] = entry.DisplayName
		if _, isCask := shipped[entry.ID]; isCask {
			taken[strings.ToLower(entry.DisplayName)] = true
		}
	}
	for _, token := range slices.SortedFunc(maps.Keys(shipped), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	}) {
		name := plainLine(shipped[token])
		if names[token] != "" || name == "" {
			continue
		}
		if same := strings.ToLower(name); taken[same] {
			name += " (" + token + ")"
		} else {
			taken[same] = true
		}
		names[token] = name
	}
	return names
}

// shownName is the one place that says which name a person reads for an app with the package ref. For a cask
// it is the name in the save, then the one of caskNames, then the token. A cask or a formula of a tap has the last
// part of its reference instead of the last two. The token, the reference and the ID of the app are no names. Any
// other app has the name saved. The result is for rows, events and messages: Endstate finds an app by its token and
// never by this name.
func shownName(ref, id, saved string) string {
	if name := ownName(ref, id, saved); name != "" {
		return name
	}
	if short := nameOfTap(ref); short != "" {
		return short
	}
	if !isCaskRef(ref) {
		return saved
	}
	token := caskToken(ref)
	if ref = strings.TrimSpace(ref); saved != id || strings.EqualFold(saved, ref) || strings.EqualFold("cask:"+saved, ref) {
		saved = ""
	}
	return cmp.Or(caskNamesFn()[token], saved, token)
}

// ownName is saved when it says more than the package itself: it is not the token, the reference or the ID of the
// app. For a package that is no cask and of no tap it is saved.
func ownName(ref, id, saved string) string {
	ref = strings.TrimSpace(ref)
	switch {
	case !isCaskRef(ref) && nameOfTap(ref) == "":
		return saved
	case saved == id, strings.EqualFold(saved, ref), strings.EqualFold("cask:"+saved, ref), isCaskRef(ref) && saved == caskToken(ref), saved == nameOfTap(ref):
		return ""
	}
	return saved
}

// tapRef is a formula of a tap. No other package manager has such a reference: one of Nix has a # or a colon.
var tapRef = regexp.MustCompile(`^[^/#:\s]+/[^/#:\s]+/[^/#:\s]+$`)

// nameOfTap is the last part of the name of a package of a tap, and empty for any other package.
func nameOfTap(ref string) string {
	if ref = fullName(ref); !tapRef.MatchString(ref) {
		return ""
	}
	return lastPart(ref)
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

// namedPackage is a package, the name that a person reads for it, and whether Endstate may change this name.
type namedPackage struct {
	ref, name string
	free      bool
}

// namesApart gives the new names of the packages of a tap that have the name of another one of apps: the name with
// the whole name of the package behind it. Of two such packages, the one with the shorter reference stays as it is.
func namesApart(apps []namedPackage) map[int]string {
	order := []int{}
	for i, app := range apps {
		if app.free && nameOfTap(app.ref) != "" {
			order = append(order, i)
		}
	}
	if len(order) == 0 {
		return nil
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(len(apps[a].ref), len(apps[b].ref)), cmp.Compare(apps[a].ref, apps[b].ref))
	})
	taken := map[string]string{} // the package that has the name
	for _, app := range apps {
		if !app.free || nameOfTap(app.ref) == "" {
			taken[strings.ToLower(app.name)] = app.ref
		}
	}
	names := map[int]string{}
	for _, i := range order {
		app := apps[i]
		for _, name := range []string{app.name, app.name + " (" + fullName(app.ref) + ")", app.name + " (" + strings.TrimSpace(app.ref) + ")"} {
			if other, is := taken[strings.ToLower(name)]; is && !strings.EqualFold(other, app.ref) {
				continue // a cask and a formula of one tap can have one name
			}
			if taken[strings.ToLower(name)] = app.ref; name != app.name {
				names[i] = name
			}
			break
		}
	}
	return names
}

// noteNames gives each app of a save whose short name another one has too the name that a person reads. It is not
// in the file, because it depends on the other apps.
func noteNames(save *manifest.Manifest) {
	apps := make([]namedPackage, len(save.Apps))
	for i, app := range save.Apps {
		ref := refToName(app.Refs)
		apps[i] = namedPackage{ref, app.DisplayName, ownName(ref, app.ID, app.DisplayName) == ""}
	}
	if !slices.ContainsFunc(apps, func(app namedPackage) bool { return app.free && nameOfTap(app.ref) != "" }) {
		return
	}
	for i, app := range save.Apps {
		apps[i].name = cmp.Or(shownNameOf(app.Refs, app.ID, app.DisplayName), app.ID)
	}
	for i, name := range namesApart(apps) {
		save.Apps[i].ShownName = name
	}
}

// tellTapsApart is namesApart for installed apps. Those that mine says no to have a name that a person can have given.
func tellTapsApart(apps []capturedApp, mine func(capturedApp) bool) {
	all := make([]namedPackage, len(apps))
	for i, app := range apps {
		all[i] = namedPackage{refToName(app.Refs), app.Name, mine(app)}
		if isCaskRef(all[i].ref) {
			all[i].name = app.shown()
		}
	}
	for i, name := range namesApart(all) {
		apps[i].Name = name
	}
}

// fullName is the name that Homebrew has for the package ref, with its tap.
func fullName(ref string) string {
	if ref = strings.TrimSpace(ref); isCaskRef(ref) {
		return caskToken(ref)
	}
	return ref
}

// shownNameOf is shownName for an app of a save.
func shownNameOf(refs map[string]string, id, saved string) string {
	return shownName(refToName(refs), id, saved)
}

// shownNameIn is the name that a person reads for app of a save, and empty when the save has none.
func shownNameIn(app manifest.App) string {
	return cmp.Or(app.ShownName, shownNameOf(app.Refs, app.ID, strings.TrimSpace(app.DisplayName)))
}

// refToName is the package that says how a person knows an app of a save: the one for this system, else the one
// for a Mac.
func refToName(refs map[string]string) string {
	return cmp.Or(strings.TrimSpace(refs[hostOSFn()]), refs["darwin"])
}

func (app capturedApp) shown() string { return shownNameOf(app.Refs, app.ID, app.Name) }

// shown is the name of an app of a save. The package catalogue does not replace the one that a person gave a cask.
func (s savedApp) shown() string {
	if ref := refToName(s.Refs); isCaskRef(ref) || nameOfTap(ref) != "" {
		return cmp.Or(s.nameApart, shownName(ref, s.ID, s.nameInFile))
	}
	return s.Name
}

// nameOfCask is the name that the save has for an app that is a cask now. An app of a folder of apps had the name of
// its file or its place there, and Homebrew brings it under another one.
func (s savedApp) nameOfCask() string {
	if s.SeenSource == "other" && s.Refs["darwin"] == "" {
		return ""
	}
	return s.nameInFile
}

// caskToken is the name that Homebrew has for the cask ref. A cask of another tap has its tap before it.
func caskToken(ref string) string {
	token := strings.TrimSpace(strings.TrimSpace(ref)[len("cask:"):])
	if own := "homebrew/cask/"; len(token) > len(own) && strings.EqualFold(token[:len(own)], own) {
		return token[len(own):]
	}
	return token
}

// bareCaskRef is the reference that an earlier engine saved for the cask ref of another tap, and empty for any
// other package. Homebrew keeps the casks of all taps under their tokens, so only one of a token is installed.
func bareCaskRef(ref string) string {
	if isCaskRef(ref) {
		if token := caskToken(ref); strings.Contains(token, "/") {
			return "cask:" + token[strings.LastIndexByte(token, '/')+1:]
		}
	}
	return ""
}

// otherRefs are the other references that a save can have for a cask, the surest first: the token alone, and what the
// cask was called before.
func (app capturedApp) otherRefs() (refs []string) {
	for _, ref := range append([]string{app.Refs["darwin"]}, app.formerRefs...) {
		if bare := bareCaskRef(ref); bare != "" {
			refs = append(refs, bare)
		}
	}
	return append(slices.Clone(app.formerRefs), refs...)
}

// sameCask says that two references are one cask, also when one has Homebrew's own tap written out.
func sameCask(a, b string) bool {
	return isCaskRef(a) && isCaskRef(b) && strings.EqualFold(caskToken(a), caskToken(b))
}

// resolveItemDisplayName returns the best available human-readable name for an
// app. Resolution order: (1) resolved display name from winget detection,
// (2) manifest displayName, (3) winget ref, (4) manifest id.
// The result is never empty. A Homebrew cask and a package of a tap have the name of shownName.
func resolveItemDisplayName(resolved string, app manifest.App, ref string) string {
	if isCaskRef(ref) || nameOfTap(ref) != "" {
		return cmp.Or(app.ShownName, shownName(ref, app.ID, app.DisplayName))
	}
	if resolved != "" {
		return resolved
	}
	if app.DisplayName != "" {
		return app.DisplayName
	}
	if ref != "" {
		return ref
	}
	return app.ID
}
