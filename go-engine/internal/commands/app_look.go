// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/base64"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// AppLook is what a screen shows of an installed app beside its name. A part that is
// not known is absent.
type AppLook struct {
	Version string `json:"version,omitempty"`
	Maker   string `json:"maker,omitempty"`
	Icon    string `json:"icon,omitempty"` // a small PNG as a data address
	modules.About
}

// Seams for tests, so that they read no icon of this computer.
var (
	displayIconFn   = appicon.FromDisplayIcon
	entryIconFn     = appicon.FromEntry
	storeIconFn     = appicon.FromStorePackage
	flatpakIconFn   = appicon.FromFlatpak
	flatpakMakerFn  = appicon.FlatpakMaker
	nixIconFn       = appicon.FromNix
	desktopIconFn   = appicon.FromDesktopEntry
	catalogueIconFn = appicon.FromCatalogue
	macIconFn       = appicon.FromMacApp
)

// maxIconBytes limits all icons of one answer, and of one save.
const maxIconBytes = bundle.MaxIconBytes

// maxMakerBytes limits all makers of one answer. The index of a save has the same limit, so only
// a file that repeats its apps reaches it.
const maxMakerBytes = 1 << 20

// lookReader reads the maker and the icon of apps from what is on this computer. An app
// without an icon is normal, so a failure is not reported.
type lookReader struct {
	left   int // the bytes that are left for icons
	makers int // and for the makers of an answer
	end    time.Time
	icons  readIcons
	// forOthers keeps to what a package manager or the uninstall list names. A desktop entry or a start menu entry
	// can be one that the person wrote, with a picture of their own.
	forOthers bool
	// later is set while a save goes on beside the reading. The time ends only once the save waits for it.
	later *laterLooks
}

func newLookReader(icons bool) *lookReader {
	reader := &lookReader{makers: maxMakerBytes, icons: readIcons{named: map[string][]byte{}, placed: map[arp.Entry][]byte{}}}
	if icons {
		reader.left, reader.end = maxIconBytes, time.Now().Add(bundle.MaxIconTime)
	}
	return reader
}

// goOnAfter takes the icons that first has. It read them while the package managers worked, so nobody
// waited for them and r has all its time.
func (r *lookReader) goOnAfter(first *firstLook) {
	if first != nil {
		r.icons = first.icons
	}
}

func (r *lookReader) mayRead() bool {
	return r.left > 0 && (time.Now().Before(r.end) || r.later != nil && !r.later.awaited.Load())
}

func (r *lookReader) read(app capturedApp) (look bundle.Look) {
	switch {
	case app.SeenSource == "flatpak":
		ref := leftOutEntry(app).Ref
		maker, _ := flatpakMakerFn(ref)
		look.Maker = bundle.ReadableMaker(maker)
		if r.mayRead() {
			look.Icon, _ = flatpakIconFn(ref)
		}
	case len(app.storePaths) > 0 && r.mayRead():
		look.Icon, _ = nixIconFn(app.storePaths)
	case app.macApp.app.IconFile != "" && r.mayRead():
		look.Icon, _ = macIconFn(app.macApp.app.Path, app.macApp.app.IconFile)
	}
	for _, entry := range app.entries {
		if look.Maker == "" {
			look.Maker = bundle.ReadableMaker(entry.Publisher)
		}
		if look.Icon == nil {
			look.Icon = r.listed(entry)
		}
	}
	if look.Icon == nil && r.mayRead() {
		switch {
		case app.storePackage != "":
			look.Icon, _ = storeIconFn(app.storePackage)
		case captureGOOSFn() == "linux":
			look.Icon = r.linuxIcon(cmp.Or(leftOutEntry(app).Ref, app.Refs["linux"]))
		}
	}
	look.Icon = r.take(look.Icon)
	return look
}

// readIcons has what the places of the uninstall list gave, also nothing. An early look hands it on.
type readIcons struct {
	named  map[string][]byte // by DisplayIcon, which several entries of one program can share
	placed map[arp.Entry][]byte
}

// listed gives the icon of an entry in the uninstall list: the one that it names itself, else one
// from the other places where Windows has it.
func (r *lookReader) listed(entry arp.Entry) (icon []byte) {
	if entry.DisplayIcon != "" {
		icon = readOnce(r, r.icons.named, entry.DisplayIcon, displayIconFn)
	}
	if icon == nil && !r.forOthers {
		icon = readOnce(r, r.icons.placed, entry, entryIconFn)
	}
	return icon
}

// readOnce reads an icon when there is time and nobody read it before.
func readOnce[K comparable](r *lookReader, known map[K][]byte, key K, read func(K) ([]byte, error)) []byte {
	icon, done := known[key]
	if !done && r.mayRead() {
		icon, _ = read(key)
		known[key] = icon
	}
	return icon
}

// linuxIcon gives the icon of a Linux app by its reference: of its desktop entry when it is installed, else
// of the lists of apps that the package managers keep on the computer.
func (r *lookReader) linuxIcon(ref string) []byte {
	if !r.forOthers {
		if icon, err := desktopIconFn(nameOfRef(ref)); err == nil {
			return icon
		}
	}
	icon, _ := catalogueIconFn(nameOfRef(ref))
	return icon
}

// nameOfRef is the name of the package that ref names, without the place that a Nix reference has.
func nameOfRef(ref string) string { return ref[strings.LastIndexByte(ref, '#')+1:] }

// offered gives the icon of a package that this Linux computer can install, and adds those of the
// suggestions in mapping to answer.
func (r *lookReader) offered(driverName, ref string, mapping *modules.PlatformMapping, answer *lookReader) (icon []byte) {
	if hostOSFn() != "linux" {
		return nil
	}
	of := func(ref string) (icon []byte) {
		if ref != "" && r.mayRead() {
			icon, _ = catalogueIconFn(nameOfRef(ref))
		}
		return icon
	}
	if mapping != nil {
		for i, s := range mapping.Suggestions {
			mapping.Suggestions[i].Icon = iconAddress(answer.take(of(s.App.Refs["linux"])))
		}
	}
	if driverName != "flatpak" && driverName != nixDriver {
		return nil
	}
	return of(ref)
}

// take gives the icon when the limit for all has room for it.
func (r *lookReader) take(icon []byte) []byte {
	if len(icon) > r.left {
		r.left = 0 // no later icon either, so that the rows with icons are the first ones
		return nil
	}
	r.left -= len(icon)
	return icon
}

// takeMaker is take for the maker of an answer.
func (r *lookReader) takeMaker(maker string) string {
	if len(maker) > r.makers {
		r.makers = 0
		return ""
	}
	r.makers -= len(maker)
	return maker
}

// show gives what an answer writes of look. The limits count every row, because an answer can have
// many rows of one app.
func (r *lookReader) show(look bundle.Look) (maker, icon string) {
	return r.takeMaker(look.Maker), iconAddress(r.take(look.Icon))
}

func iconAddress(icon []byte) string {
	if len(icon) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(icon)
}

// captureLooks gives what the answer of a capture shows in the row of an app, by its ID, and what its
// save holds. A file for others holds no version of this computer and nothing of an app that no
// package manager knows, and its answer keeps to that. A transfer file has none of it, and a
// validation run may not read the icons of the person.
func captureLooks(flags CaptureFlags, apps []capturedApp) (show func(id string) AppLook, saved map[string]bundle.Look) {
	versions, saved := map[string]string{}, map[string]bundle.Look{}
	answer := newLookReader(flags.Icons)
	show = func(id string) (row AppLook) {
		row.Version = versions[id]
		row.Maker, row.Icon = answer.show(saved[id])
		return row
	}
	if flags.Portable || currentValidationMode != nil {
		return show, saved
	}
	icons, forOthers := flags.Icons || !flags.Sanitize, flags.Share || flags.Sanitize
	reader := newLookReader(icons)
	reader.forOthers, reader.later = forOthers, flags.later
	reader.goOnAfter(flags.first)
	for _, app := range apps {
		if flags.later.isOver() {
			return show, saved
		}
		if forOthers && (app.SeenSource == "" || !isPackageManager(app.SeenSource)) {
			continue
		}
		var look bundle.Look
		if app.Installed {
			look = reader.read(app)
			if !forOthers {
				versions[app.ID] = app.SeenVersion
			}
		}
		saved[app.ID] = look
	}
	if flags.Update && flags.Manifest != "" { // what this computer does not show, the earlier save can know
		var ids []string
		for _, id := range slices.Sorted(maps.Keys(saved)) {
			if saved[id].Maker == "" || saved[id].Icon == nil {
				ids = append(ids, id)
			}
		}
		earlier := bundle.ReadLooksToKeep(flags.Manifest, ids)
		for _, id := range ids {
			look := saved[id]
			look.Maker = cmp.Or(look.Maker, earlier[id].Maker)
			if look.Icon == nil {
				look.Icon = reader.take(earlier[id].Icon)
			}
			saved[id] = look
		}
	}
	return show, saved
}

// laterLooks reads the looks of a capture while the capture goes on. The icon of a program can take long, and
// only the end of a save and its answer need it.
type laterLooks struct {
	over    atomic.Bool
	awaited atomic.Bool // the save has nothing else left to do
	work    sync.WaitGroup
	// Only for use after all.
	show  func(id string) AppLook
	saved map[string]bundle.Look
}

func startLooks(flags CaptureFlags, apps []capturedApp) *laterLooks {
	looks := &laterLooks{}
	flags.later, apps = looks, slices.Clone(apps) // the capture sorts its apps and changes what they say
	read := func() { looks.show, looks.saved = captureLooks(flags, apps) }
	if currentValidationMode != nil { // it does one thing after the other
		read()
	} else {
		looks.work.Go(read)
	}
	return looks
}

func (l *laterLooks) isOver() bool { return l != nil && l.over.Load() }

// all waits for the looks and gives what the save holds.
func (l *laterLooks) all() map[string]bundle.Look {
	l.awaited.Store(true)
	l.work.Wait()
	return l.saved
}

// end stops the reading and waits for the icon that it reads now. A capture that failed needs no more of them.
func (l *laterLooks) end() {
	l.over.Store(true)
	l.work.Wait()
}

// wordsFor gives the describer of an answer about a save, and none when nobody sends the answer.
func wordsFor(sent bool) *describer {
	if !sent {
		return nil
	}
	return newDescriber(nil)
}

// mappedNames are the names in the catalogue of an app that comes from another system.
func mappedNames(mapping *modules.PlatformMapping) []string {
	if mapping == nil {
		return nil
	}
	return []string{mapping.SourceID, mapping.ModuleID}
}

// showLooks adds the makers and the icons that a save holds to the rows of its plan.
func (p *PlanResult) showLooks(flags PlanFlags) {
	ids := make([]string, 0, len(p.Actions))
	for _, row := range p.Actions {
		ids = append(ids, row.ID)
	}
	looks, answer, here := bundle.ReadLooks(flags.Manifest, ids, flags.Icons), newLookReader(flags.Icons), newLookReader(flags.Icons)
	words := wordsFor(flags.Icons)
	for i, row := range p.Actions {
		look := looks[row.ID]
		if offered := here.offered(row.Driver, row.Ref, row.Mapping, answer); look.Icon == nil {
			look.Icon = offered
		}
		p.Actions[i].Maker, p.Actions[i].Icon = answer.show(look)
		p.Actions[i].Kind = kindOf(row.Driver, row.Ref, row.DisplayName, nil)
		app := appOfRow(cmp.Or(flags.Target, hostOSFn()), row.Driver, row.Ref, row.DisplayName)
		app.Fingerprint = p.entries[row.ID]
		words.describe(&p.Actions[i].About, app, nil, mappedNames(row.Mapping)...)
	}
}

// showLooks does the same for the rows of a preview. What the save does not hold comes from this
// computer when the app is here.
func (r *ApplyResult) showLooks(flags ApplyFlags) {
	ids := make([]string, 0, len(r.Actions))
	for _, row := range r.Actions {
		ids = append(ids, row.ID)
	}
	looks, answer, here := bundle.ReadLooks(flags.Manifest, ids, flags.Icons), newLookReader(flags.Icons), newLookReader(flags.Icons)
	words := wordsFor(flags.Icons)
	for i, row := range r.Actions {
		look := looks[row.ID]
		if row.Listed != nil && (look.Maker == "" || look.Icon == nil) {
			listed := here.read(capturedApp{entries: []arp.Entry{*row.Listed}})
			look.Maker = cmp.Or(look.Maker, listed.Maker)
			if look.Icon == nil {
				look.Icon = listed.Icon
			}
		}
		if offered := here.offered(row.Driver, derefRef(row.Ref), row.Mapping, answer); look.Icon == nil {
			look.Icon = offered
		}
		r.Actions[i].Maker, r.Actions[i].Icon = answer.show(look)
		r.Actions[i].Kind = kindOf(row.Driver, derefRef(row.Ref), row.Name, nil)
		app := appOfRow(hostOSFn(), row.Driver, derefRef(row.Ref), row.Name)
		app.Fingerprint = r.entries[row.ID]
		words.describe(&r.Actions[i].About, app, nil, mappedNames(row.Mapping)...)
	}
}

// showLooks does the same for the apps of an inspection.
func (r *ProfileInspectResult) showLooks(path string, icons bool) {
	ids := make([]string, 0, len(r.Apps))
	for _, app := range r.Apps {
		ids = append(ids, app.ManifestAppID)
	}
	looks, answer := bundle.ReadLooks(path, ids, icons), newLookReader(icons)
	words := wordsFor(icons)
	for i, app := range r.Apps {
		words.describe(&r.Apps[i].About, app.saved, nil)
		r.Apps[i].Maker, r.Apps[i].Icon = answer.show(looks[app.ManifestAppID])
	}
}
