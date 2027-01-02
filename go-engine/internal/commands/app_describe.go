// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Seams for tests, so that they read no description of this computer.
var (
	desktopCommentFn = appicon.CommentOfDesktopEntry
	flatpakCommentFn = appicon.CommentOfFlatpak
	nixCommentFn     = appicon.CommentOfNix
	// flatpakSummariesFn reads the lists of Flatpak on this computer once.
	flatpakSummariesFn = sync.OnceValue(appicon.FlatpakSummaries)
	// chocolateySummaryFn looks for the folder of Chocolatey once.
	chocolateySummaryFn = sync.OnceValue(func() func(string) string { return chocolatey.New().Summary })
)

// maxDescription is the number of letters that a description has at most.
const maxDescription = 160

// describer says in the rows of one answer what the apps are. It reads the catalogue once, and nothing
// goes over the network. Without one, no row gets a description.
type describer struct {
	texts modules.Descriptions
	// ofModule gives the names under which the module of an app can have a description: its own ID and its only
	// Winget package. It gives none when more than one module could be the one of the app.
	ofModule func(manifest.App) []string
}

// newDescriber takes the modules from catalog, or loads them when an app needs one.
func newDescriber(catalog map[string]*modules.Module) *describer {
	root := resolveRepoRootFn()
	users := sync.OnceValue(func() moduleUsers {
		if catalog == nil {
			catalog, _, _ = modules.GetCatalogWithDiagnostics(root)
		}
		return newModuleUsers(catalog, nil).withPublishers(root).atLeast(arp.Named)
	})
	return &describer{texts: modules.LoadDescriptions(root), ofModule: func(app manifest.App) []string {
		of := users().of(app)
		if len(of) != 1 {
			return nil
		}
		var names, packages []string
		for id := range of {
			names = []string{id}
			languages := catalog[id].LanguagePackages() // the own package has the line for all of them
			for _, identity := range catalog[id].SourceIdentities() {
				if strings.HasPrefix(identity, "winget:") && !slices.Contains(packages, identity) && languages[identity[strings.LastIndex(identity, ".")+1:]] != identity {
					packages = append(packages, identity)
				}
			}
		}
		if len(packages) == 1 {
			names = append(names, packages[0])
		}
		return names
	}}
}

// describe writes the description of app into about. here is what the computer says about it, or nil.
// names are more names of the app in the catalogue.
func (d *describer) describe(about *modules.About, app manifest.App, here func() string, names ...string) {
	if d == nil {
		return
	}
	names = append(modules.AppIdentities(app), names...)
	text, by := d.texts.Of(names...)
	standIn := ""
	if by != modules.ByEndstate {
		if ofModule, whose := d.texts.Of(d.ofModule(app)...); whose == modules.ByEndstate {
			text, by = ofModule, whose
		} else if !slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "winget:") }) {
			standIn = ofModule
		}
	}
	if text = plainLine(text); text == "" && here != nil {
		// The whole text counts. Its first part can hold a login that nobody recognises without the rest.
		if whole := here(); !holdsLogin(nil, strings.Join(strings.Fields(whole), " ")) {
			text, by = plainLine(whole), modules.ByPackage
		}
	}
	if ref, ok := strings.CutPrefix(modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs["linux"]), "linux:flatpak:"); ok && text == "" && hostOSFn() == "linux" {
		if summary := flatpakSummariesFn()[ref]; !saysNothing(summary, app.DisplayName, ref) {
			text, by = plainLine(summary), modules.ByPackage
		}
	}
	if text == "" { // the line of the Winget package of its module, which can fit by the name alone
		text, by = plainLine(standIn), modules.ByPackage
	}
	if text != "" {
		about.Description, about.DescriptionBy = text, by
	}
}

// saysHere gives what this computer says about an installed app.
func saysHere(app capturedApp) func() string {
	if !app.Installed {
		return nil
	}
	return func() string {
		ref := leftOutEntry(app).Ref
		var text string
		switch {
		case app.SeenSource == "chocolatey":
			text = chocolateySummaryFn()(ref)
		case app.SeenSource == "flatpak":
			text = flatpakCommentFn(ref)
		case len(app.storePaths) > 0:
			text = nixCommentFn(app.storePaths)
		case captureGOOSFn() == "linux" && ref != "":
			text = desktopCommentFn(nameOfRef(ref))
		}
		if saysNothing(text, app.Name, nameOfRef(ref)) {
			return ""
		}
		return text
	}
}

// emptyWords stand where a description should. scripts/app-descriptions.mjs has the same ones for the list that a
// release makes.
var emptyWords = []string{"", "none", "na", "null", "tbd", "todo", "nodescription"}

// Package metadata that says nothing would otherwise hide a description from the next source.
func saysNothing(text, name, ref string) bool {
	key := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, text)
	}
	said := key(text)
	if slices.Contains(emptyWords, said) || said == key(name) {
		return true
	}
	for ref != "" {
		if said == key(ref) {
			return true
		}
		_, ref, _ = strings.Cut(ref, ".")
	}
	return false
}

// plainLine makes one line of a text that somebody else wrote. A text that a screen cannot show as it is
// gives none.
func plainLine(text string) string {
	line := strings.Join(strings.Fields(text), " ")
	if strings.ContainsFunc(line, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	if letters := []rune(line); len(letters) > maxDescription {
		line = strings.TrimSpace(string(letters[:maxDescription-1])) + "…"
	}
	return line
}

// appOfRow is an app of which a row has only the package.
func appOfRow(goos, driver, ref, name string) manifest.App {
	return manifest.App{DisplayName: name, Driver: driver, Refs: map[string]string{goos: ref}}
}

// entriesByID are the uninstall entries of apps, by the ID of the app.
func entriesByID(apps []manifest.App) map[string]*manifest.InstallFingerprint {
	entries := map[string]*manifest.InstallFingerprint{}
	for _, app := range apps {
		entries[app.ID] = app.Fingerprint
	}
	return entries
}
