// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

type SkipNotice struct {
	Code, Message string
}

type skipRow struct {
	name, target, class string
	chosen, selected    bool
	reason, note        string
	also                []string // the system packages that the row itself names
}

type skipChoices struct {
	apps      []skipRow
	inventory map[string]*skipRow
	byTarget  map[string][]*skipRow
	notices   []SkipNotice
}

func (p Preferences) HasSkips() bool {
	for _, choice := range p.Choices {
		if choice.Skip {
			return true
		}
	}
	return false
}

func installIdentity(p *PlatformVariant, goos string) string {
	if p == nil || p.Install == nil {
		return ""
	}
	return PackageIdentity(goos, p.Install.Driver, p.Install.Ref)
}

// declaredNames uses the installs and distribution packages of a module.
// Windows matches only count when hostPlatform uses one as the install.
func declaredNames(mod *Module) (names []string) {
	for _, os := range PlatformOSes() {
		if p := hostPlatform(mod, os); p != nil {
			if id := installIdentity(p, os); id != "" {
				names = append(names, id)
			}
			for manager, refs := range p.Equivalents {
				for _, ref := range refs {
					names = append(names, InventoryIdentity(manager, ref))
				}
			}
		}
	}
	return names
}

// findSkips checks the rows before consent and package deduplication can hide
// them. It uses the same installer selection as placement, without asking the host.
func (p Preferences) findSkips(catalog map[string]*Module, byIdentity map[string][]*Module, apps []manifest.App, inventory map[string][]string, goos string) skipChoices {
	if !p.HasSkips() {
		return skipChoices{}
	}
	selected := map[string]bool{}
	selectedPackages := map[string]bool{}
	if p.SkipScope != nil {
		for _, app := range apps {
			selected[app.ID] = true
		}
		for manager, names := range inventory {
			for _, name := range names {
				selectedPackages[InventoryIdentity(manager, name)] = true
			}
		}
		apps, inventory = p.SkipScope.Apps, p.SkipScope.SourceInventory
	}
	s := skipChoices{apps: make([]skipRow, len(apps)), inventory: map[string]*skipRow{}, byTarget: map[string][]*skipRow{}}
	unused := map[string]bool{}
	for id, choice := range p.Choices {
		if choice.Skip {
			unused[id] = true
		}
	}
	exactNames := map[string][]string{}
	for _, mod := range catalog {
		if variant := hostPlatform(mod, goos); variant != nil && variant.Class == ClassExact {
			if id := installIdentity(variant, goos); id != "" {
				exactNames[id] = append(exactNames[id], declaredNames(mod)...)
			}
		}
	}
	if goos == PlatformLinux {
		for _, entry := range p.packages.Entries() {
			target := PackageIdentity(goos, "", entry.Nix.Attribute)
			for _, manager := range distro.Managers() {
				for _, ref := range entry.Aliases[manager.AliasSource()] {
					name := InventoryIdentity(string(manager), ref)
					if !declaresInstall(byIdentity[name], goos) {
						exactNames[target] = append(exactNames[target], name)
					}
				}
			}
		}
	}
	add := func(row *skipRow, ids []string, name, target string, direct bool, choice Choice, options []Alternative) {
		names := append(slices.Clone(ids), row.also...)
		row.name, row.target = name, target
		mod, _ := pickInstaller(byIdentity, ids, goos)
		if direct {
			row.class = ClassExact
		} else {
			if mod != nil {
				variant := hostPlatform(mod, goos)
				row.target, row.class = installIdentity(variant, goos), variant.Class
				names = append(names, declaredNames(mod)...)
				row.name = cmp.Or(row.name, mod.DisplayName)
			} else {
				for _, id := range ids {
					for _, matched := range byIdentity[id] {
						names = append(names, declaredNames(matched)...)
					}
				}
			}
			choice = dropPromotedAlternative(choice, options, byIdentity, ids, goos)
			if choice.Alternative != "" {
				row.target, row.class = "", ""
				for _, option := range options {
					if option.ID == choice.Alternative {
						row.target = PackageIdentity(goos, option.Install.Driver, option.Install.Ref)
						row.class, row.chosen = ClassLossy, true
						for manager, refs := range option.Equivalents {
							for _, ref := range refs {
								names = append(names, InventoryIdentity(manager, ref))
							}
						}
						break
					}
				}
			}
		}
		if row.target != "" {
			names = append(names, row.target)
			if row.class == ClassExact {
				names = append(names, exactNames[row.target]...)
			}
			s.byTarget[row.target] = append(s.byTarget[row.target], row)
		}
		for _, id := range names {
			if p.Choices[id].Skip {
				row.reason = ReasonExcluded
				delete(unused, id)
			}
		}
	}
	for i, app := range apps {
		ids := AppIdentities(app)
		for manager, refs := range app.Equivalents {
			for _, ref := range refs {
				s.apps[i].also = append(s.apps[i].also, InventoryIdentity(manager, ref))
			}
		}
		if app.LanguagePackage != "" {
			s.apps[i].also = append(s.apps[i].also, app.LanguagePackage)
		}
		// Read replacement intent independently of skips under another name.
		choice, options := p.forApp(app)
		facts := p.factsOf(byIdentity, ids, goos)
		name := cmp.Or(app.DisplayName, facts.name)
		if name == "" && len(ids) == 1 {
			_, name, _ = strings.Cut(ids[0], ":")
		}
		add(&s.apps[i], ids, name, PackageIdentity(goos, app.Driver, app.Refs[goos]),
			strings.TrimSpace(app.Refs[goos]) != "" || app.Manual != nil && app.OwnPackage == "", choice, options)
		s.apps[i].name = cmp.Or(s.apps[i].name, app.ID)
		s.apps[i].selected = p.SkipScope == nil || selected[app.ID]
	}
	for _, manager := range slices.Sorted(maps.Keys(inventory)) {
		for _, name := range inventory[manager] {
			id := InventoryIdentity(manager, name)
			if s.inventory[id] != nil {
				continue
			}
			row := &skipRow{selected: p.SkipScope == nil || selectedPackages[id]}
			s.inventory[id] = row
			app, ok := p.packageApp(manager, name, goos)
			fallback := ok && !declaresInstall(byIdentity[id], goos) && p.Choices[id].Alternative == ""
			moduleID, _ := firstMatchedModule(byIdentity, []string{id}, goos)
			add(row, []string{id}, p.packageName(catalog[moduleID], p.factsOf(byIdentity, []string{id}, goos).name, id),
				PackageIdentity(goos, app.Driver, app.Refs[goos]), fallback, p.Choices[id], p.Alternatives[id])
		}
	}
	for _, target := range slices.Sorted(maps.Keys(s.byTarget)) {
		rows := s.byTarget[target]
		var exact, held *skipRow
		for _, row := range rows {
			if row.reason == ReasonExcluded {
				if !row.chosen && held == nil {
					held = row
				}
				if row.class == ClassExact {
					exact = row
				}
			}
		}
		for _, row := range rows {
			switch {
			case exact != nil && row.class == ClassExact:
				if row.reason == "" {
					row.reason, row.note = ReasonExcluded, fmt.Sprintf("You left out %s, and this is the same package.", Quoted(exact.name))
				}
			case held != nil && row.chosen:
				row.reason = ReasonConflictingChoices
				if row.selected {
					s.say("skip_replacement_conflict", fmt.Sprintf("You left out %s, and the replacement that you chose for %s is the same package. So Endstate installed neither. Take %s back in, or choose another replacement for %s.", Quoted(held.name), Quoted(row.name), Quoted(held.name), Quoted(row.name)))
				}
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(unused)) {
		s.say("skip_name_unused", fmt.Sprintf("Your choices file leaves out %s, but Endstate found no app with that name in this setup. So this choice leaves out nothing.", Quoted(id)))
	}
	// Keep the full set of target relationships for shared-package notices.
	// Copy the selected rows so their positions match the placement input.
	if p.SkipScope != nil {
		var selectedRows []skipRow
		for _, row := range s.apps {
			if row.selected {
				selectedRows = append(selectedRows, row)
			}
		}
		s.apps = selectedRows
	}
	return s
}

func (s *skipChoices) say(code, message string) {
	note := SkipNotice{code, message}
	if !slices.Contains(s.notices, note) {
		s.notices = append(s.notices, note)
	}
}

func (s *skipChoices) shared(apps []manifest.App, goos string) {
	for _, app := range apps {
		rows := s.byTarget[PackageIdentity(goos, app.Driver, app.Refs[goos])]
		name := cmp.Or(app.DisplayName, app.ID)
		for _, row := range rows {
			if row.reason == ReasonExcluded {
				s.say("skip_package_shared", fmt.Sprintf("You left out %s, but %s needs the same package, so the package stays.", Quoted(row.name), Quoted(name)))
			}
		}
	}
}

// Quoted marks a name from a save, so that no name reads as Endstate's own words.
func Quoted(name string) string {
	runes := []rune(strings.ReplaceAll(name, `"`, "'"))
	if len(runes) > 80 {
		runes = append(runes[:79], '…')
	}
	return `"` + string(runes) + `"`
}
