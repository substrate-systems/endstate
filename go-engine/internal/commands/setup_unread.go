// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

// SaveUnread describes gaps in the capture, independent of the setup run.
type SaveUnread struct {
	Apps                      []UnreadApp     `json:"apps,omitempty"`
	Settings                  []UnreadSetting `json:"settings,omitempty"`
	Sources                   []string        `json:"sources,omitempty"`
	UnmatchedUninstallEntries int             `json:"unmatchedUninstallEntries,omitempty"`
	withSavedApps             []string
}

type UnreadApp struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	Name   string `json:"name,omitempty"`
}

type UnreadSetting struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName,omitempty"`
}

func unreadOf(save *manifest.Manifest, catalog map[string]*modules.Module) *SaveUnread {
	if len(save.UnreadApps)+len(save.UnreadSettings)+len(save.UnreadSources) == 0 {
		return nil
	}
	unread := &SaveUnread{Sources: save.UnreadSources}
	root := resolveRepoRootFn()
	apps, leftOut := save.Apps, save.LeftOut
	if save.Elsewhere != nil {
		apps, leftOut = save.Elsewhere.Apps, save.Elsewhere.LeftOut
	}
	if len(save.UnreadApps) > 0 {
		unread.Apps, unread.UnmatchedUninstallEntries = unreadAppsIn(save.UnreadApps, apps, leftOut, root)
	}
	if len(unread.Sources) > 0 {
		unread.withSavedApps = unreadSourcesWithApps(unread.Sources, apps)
	}
	if len(save.UnreadSettings) > 0 {
		catalog = hostCatalog(catalog, root)
		for _, id := range save.UnreadSettings {
			setting := UnreadSetting{ModuleID: id}
			if mod := catalog[id]; mod != nil {
				setting.DisplayName = mod.DisplayName
			}
			unread.Settings = append(unread.Settings, setting)
		}
	}
	if len(unread.Apps)+len(unread.Settings)+len(unread.Sources)+unread.UnmatchedUninstallEntries == 0 {
		return nil
	}
	return unread
}

// unreadAppsIn excludes identities already held or deliberately left out.
func unreadAppsIn(entries []manifest.LeftOutApp, apps []manifest.App, leftOut []manifest.LeftOutApp, root string) (unread []UnreadApp, unmatched int) {
	var packages *packagecatalog.Catalog
	if root != "" {
		packages, _ = packagecatalog.Load(filepath.Join(root, "catalog", "packages"))
	}
	held, ids := map[string]bool{}, map[string]bool{}
	add := func(p place) {
		if p.ref == "" {
			return
		}
		held[p.key()] = true
		for _, id := range catalogIDs(packages, manifest.LeftOutApp{Source: p.source, Ref: p.ref}) {
			ids[id] = true
		}
	}
	for _, app := range apps {
		saved := savedAppOf(app).capturedApp
		names, _ := savedName(saved)
		for _, name := range names {
			add(name)
		}
		for _, goos := range modules.PlatformOSes() {
			add(installPlaceOn(goos, saved))
		}
		for manager, refs := range app.Equivalents {
			for _, ref := range refs {
				add(place{manager, ref})
			}
		}
		if app.Fingerprint != nil {
			add(place{"uninstall_list", app.Fingerprint.Key})
		}
	}
	for _, entry := range leftOut {
		for _, name := range entry.Names() {
			add(place{name.Source, name.Ref})
			add(place{"uninstall_list", name.Key})
		}
	}
	for _, app := range entries {
		key := (place{app.Source, app.Ref}).key()
		if held[key] || slices.ContainsFunc(catalogIDs(packages, app), func(id string) bool { return ids[id] }) {
			continue
		}
		held[key] = true // report each entry once
		name := strings.TrimSpace(app.Name)
		if app.Source == "uninstall_list" && (app.Unmatched || name == "" || strings.EqualFold(name, app.Ref)) {
			unmatched++
		} else {
			unread = append(unread, UnreadApp{Source: app.Source, Ref: app.Ref, Name: shownName(app.Ref, "", name)})
		}
	}
	return unread, unmatched
}

func unreadSourcesWithApps(sources []string, apps []manifest.App) (held []string) {
	inSave := map[string]bool{}
	for _, app := range apps {
		saved := savedAppOf(app).capturedApp
		if saved.SeenSource != "" {
			inSave[saved.SeenSource] = true
			continue
		}
		names, _ := savedName(saved)
		for _, name := range names {
			inSave[name.source] = true
		}
	}
	for _, source := range sources {
		if inSave[source] {
			held = append(held, source)
		}
	}
	return held
}

func (p *page) unread(saved *SaveUnread) {
	if saved == nil {
		return
	}
	var apps, settings []string
	for _, app := range saved.Apps {
		apps = append(apps, label(cmp.Or(app.Name, app.Ref), app.Source))
	}
	for _, setting := range saved.Settings {
		name := cmp.Or(setting.DisplayName, setting.ModuleID)
		if setting.ModuleID == manifest.AllSettings {
			name = "All settings (the capture had no settings catalogue)"
		}
		settings = append(settings, name)
	}
	p.names("Apps the capture could not read", apps)
	switch n := saved.UnmatchedUninstallEntries; {
	case n == 1:
		p.section("One entry of the Windows uninstall list could not be matched or named.")
	case n > 1:
		p.section(fmt.Sprintf("%d entries of the Windows uninstall list could not be matched or named.", n))
	}
	p.names("Settings the capture could not read completely", settings)
	p.names("Sources the capture could not read completely", saved.Sources)
	if len(saved.withSavedApps) > 0 {
		var sources []string
		for _, source := range saved.withSavedApps {
			sources = append(sources, modules.Quoted(source))
		}
		p.line("The save can still hold apps from an earlier reading of " + strings.Join(sources, ", ") + ".")
	}
}
