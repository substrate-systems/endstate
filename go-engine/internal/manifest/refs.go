// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"maps"
	"slices"
)

// ResolveRef returns the package reference for an app on the given operating
// system. It prefers app.Refs[goos]; if that key is absent or blank it falls
// back to the first non-empty ref by the name of its system, so every command
// reads the same one. An app with ByHand has no such fallback: without a ref for
// goos it stays manual. Returns "" when no ref applies.
//
// This is the single, platform-aware ref resolver shared by the planner and the
// command handlers. On Windows with a refs["windows"] entry it is identical to
// the historical Windows-only behavior.
func ResolveRef(app App, goos string) string {
	if ref, ok := app.Refs[goos]; ok && ref != "" {
		return ref
	}
	if app.ByHand() {
		return ""
	}
	for _, system := range slices.Sorted(maps.Keys(app.Refs)) {
		if ref := app.Refs[system]; ref != "" {
			return ref
		}
	}
	return ""
}
