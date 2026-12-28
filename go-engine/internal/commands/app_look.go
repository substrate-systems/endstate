// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/base64"
	"maps"
	"slices"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
)

// AppLook is what a screen shows of an installed app beside its name. A part that is
// not known is absent.
type AppLook struct {
	Version string `json:"version,omitempty"`
	Maker   string `json:"maker,omitempty"`
	Icon    string `json:"icon,omitempty"` // a small PNG as a data address
}

// Seams for tests, so that they read no icon of this computer.
var (
	displayIconFn  = appicon.FromDisplayIcon
	flatpakIconFn  = appicon.FromFlatpak
	flatpakMakerFn = appicon.FlatpakMaker
	nixIconFn      = appicon.FromNix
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
	first  *firstLook // has icons that need no second reading
}

func newLookReader(icons bool) *lookReader {
	if !icons {
		return &lookReader{makers: maxMakerBytes}
	}
	return &lookReader{left: maxIconBytes, makers: maxMakerBytes, end: time.Now().Add(bundle.MaxIconTime)}
}

// goOnAfter takes the icons that first has. Both together keep to the time for icons.
func (r *lookReader) goOnAfter(first *firstLook) {
	if first != nil {
		r.first, r.end = first, r.end.Add(-first.spent)
	}
}

func (r *lookReader) mayRead() bool { return r.left > 0 && time.Now().Before(r.end) }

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
	}
	for _, entry := range app.entries {
		if look.Maker == "" {
			look.Maker = bundle.ReadableMaker(entry.Publisher)
		}
		if look.Icon == nil && entry.DisplayIcon != "" {
			icon, read := r.first.icon(entry.DisplayIcon) // which needs no time
			if !read && r.mayRead() {
				icon, _ = displayIconFn(entry.DisplayIcon)
			}
			look.Icon = icon
		}
	}
	look.Icon = r.take(look.Icon)
	return look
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
	reader.goOnAfter(flags.first)
	for _, app := range apps {
		if forOthers && (app.SeenSource == "" || app.SeenSource == "uninstall_list") {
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

// showLooks adds the makers and the icons that a save holds to the rows of its plan.
func (p *PlanResult) showLooks(flags PlanFlags) {
	ids := make([]string, 0, len(p.Actions))
	for _, row := range p.Actions {
		ids = append(ids, row.ID)
	}
	looks, answer := bundle.ReadLooks(flags.Manifest, ids, flags.Icons), newLookReader(flags.Icons)
	for i, row := range p.Actions {
		p.Actions[i].Maker, p.Actions[i].Icon = answer.show(looks[row.ID])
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
	for i, row := range r.Actions {
		look := looks[row.ID]
		if row.Listed != nil && (look.Maker == "" || look.Icon == nil) {
			listed := here.read(capturedApp{entries: []arp.Entry{*row.Listed}})
			look.Maker = cmp.Or(look.Maker, listed.Maker)
			if look.Icon == nil {
				look.Icon = listed.Icon
			}
		}
		r.Actions[i].Maker, r.Actions[i].Icon = answer.show(look)
	}
}

// showLooks does the same for the apps of an inspection.
func (r *ProfileInspectResult) showLooks(path string, icons bool) {
	ids := make([]string, 0, len(r.Apps))
	for _, app := range r.Apps {
		ids = append(ids, app.ManifestAppID)
	}
	looks, answer := bundle.ReadLooks(path, ids, icons), newLookReader(icons)
	for i, app := range r.Apps {
		r.Apps[i].Maker, r.Apps[i].Icon = answer.show(looks[app.ManifestAppID])
	}
}
