// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"maps"
	"slices"
	"strings"
)

// renamed gives the module that took over another one, by the name that saves, setups and
// commands of people still have. A module file cannot say this: a save holds a copy of it, and
// an engine of an earlier release refuses a copy with a field that it does not know.
var renamed = map[string]string{"apps.intellij-idea-ultimate": "apps.intellij-idea"}

// CurrentID gives the name that a module has today, for its earlier name with or without
// "apps.", and every other name as it is.
func CurrentID(id string) string {
	if now, ok := renamed[id]; ok {
		return now
	}
	if now, ok := renamed["apps."+id]; ok {
		return strings.TrimPrefix(now, "apps.")
	}
	return id
}

// Renamed gives the modules that have another name today, with that name.
func Renamed() map[string]string { return maps.Clone(renamed) }

// HoldersOf gives the modules of catalog that have today what the module id of a save had: the one with its
// name of today, and after it each one that took over a target of it. It is empty when nothing is known of id.
func HoldersOf(catalog map[string]*Module, id string) (holders []*Module) {
	if id == "" {
		return nil
	}
	now := catalog[CurrentID(id)]
	if now != nil {
		holders = append(holders, now)
	}
	for _, other := range slices.Sorted(maps.Keys(catalog)) {
		if module := catalog[other]; module != nil && module != now && slices.ContainsFunc(module.Former, func(former FormerTarget) bool { return former.Module == id }) {
			holders = append(holders, module)
		}
	}
	return holders
}
