package commands

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// restoreSourceModulePattern extracts a module directory name from a restore
// entry's source path. Both layouts are recognized: `./configs/<id>/...` is the
// capture/bundle layout written by internal/bundle (see rewriteSourcePath), and
// `./payload/apps/<id>/...` is the repo-relative layout used by module
// definitions. The trailing segment is optional so a directory-root source
// (`./configs/vlc`) resolves the same as a file source.
var restoreSourceModulePattern = regexp.MustCompile(`^\./(?:configs|payload/apps)/([^/]+)(?:/.*)?$`)

// resolveRestoreEntryModule maps one restore entry to a qualified module ID.
//
// Precedence (see openspec/changes/fix-setup-flow-honest-reporting/design.md,
// Decision 1):
//  1. The entry's FromModule, when non-empty. Written by capture and the bundle
//     rewrite, so it is authoritative when present.
//  2. Otherwise the ID derived from the source path prefix, but only when that
//     ID names a module in the loaded catalog. Profiles captured before
//     FromModule existed carry no provenance at all, and deriving from the path
//     is the only way they resolve; validating against the catalog keeps the
//     derivation from inventing modules.
//
// Returns "" when the entry cannot be attributed to a catalog module.
func resolveRestoreEntryModule(entry manifest.RestoreEntry, catalog map[string]*modules.Module) string {
	if entry.FromModule != "" {
		return entry.FromModule
	}
	if catalog == nil {
		return ""
	}
	matches := restoreSourceModulePattern.FindStringSubmatch(normalizeRestoreSource(entry.Source))
	if matches == nil {
		return ""
	}
	candidate := "apps." + matches[1]
	if _, ok := catalog[candidate]; ok || formerModule(catalog, candidate) {
		return candidate
	}
	return ""
}

// formerModule reports a module of an earlier release that the catalogue has no more, but
// whose targets another module has.
func formerModule(catalog map[string]*modules.Module, id string) bool {
	for _, module := range catalog {
		if module != nil && slices.ContainsFunc(module.Former, func(former modules.FormerTarget) bool { return former.Module == id }) {
			return true
		}
	}
	return false
}

// normalizeRestoreSource makes a restore source comparable to the path pattern:
// backslashes become forward slashes and a missing "./" prefix is added, so
// `configs\vlc\vlcrc` and `./configs/vlc/vlcrc` resolve identically.
func normalizeRestoreSource(source string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(source), "\\", "/")
	if normalized == "" {
		return ""
	}
	if !strings.HasPrefix(normalized, "./") {
		normalized = "./" + strings.TrimPrefix(normalized, "/")
	}
	return normalized
}

// restoreModuleScope carries the profile-scoped restore modules plus any
// warnings produced while scoping them. It travels to the apply lanes as a
// pointer so the many lane callers that have no scope to supply keep passing
// nil, and every accessor below is nil-safe.
type restoreModuleScope struct {
	Modules  []RestoreModuleRef
	Warnings []CommandWarning
}

// modules returns the scoped module refs, or nil when no scope was supplied.
func (s *restoreModuleScope) modules() []RestoreModuleRef {
	if s == nil {
		return nil
	}
	return s.Modules
}

// warnings returns the scoping warnings, or nil when no scope was supplied.
func (s *restoreModuleScope) warnings() []CommandWarning {
	if s == nil {
		return nil
	}
	return s.Warnings
}

// restoreEntryCounts counts the entries of each module that they resolve to.
func restoreEntryCounts(entries []manifest.RestoreEntry, catalog map[string]*modules.Module) map[string]int {
	counts := make(map[string]int)
	for _, entry := range entries {
		if moduleID := resolveRestoreEntryModule(entry, catalog); moduleID != "" {
			counts[moduleID]++
		}
	}
	return counts
}

// scopeRestoreModules builds restoreModulesAvailable from what the manifest
// actually carries rather than from every catalog module matching the app list.
//
// mf holds only the restore entries that can act on this system
// (projectHostConfig). A module appears only when at least one of them resolves
// to it, and its EntryCount is the number that did. An entry resolves to its
// owner, or without one to the module that it names. owners has the whole
// catalogue: a file in the home folder comes back on every system, also when
// its module has nothing of its own for this one.
//
// When there are entries and none resolves by either tier, the declared
// ConfigModules are the last resort (tier 3), without those of which every
// entry was dropped. That keeps profiles with an unrecognized layout from
// silently offering nothing. Without a declaration the scope carries a warning
// rather than an empty picker, as if the profile simply carried no settings.
//
// allowedModules, when non-nil, restricts the result to those module IDs. It
// carries the --only selection: mf.Restore is not filtered by --only (only
// mf.Apps is), so without this the offered settings would ignore the subset the
// user actually selected. Attribution is decided before the restriction is
// applied, so a subset that excludes every module is not mistaken for a profile
// whose entries could not be attributed.
func scopeRestoreModules(mf *manifest.Manifest, owners *restoreEntryOwners, allowedModules map[string]bool) *restoreModuleScope {
	if mf == nil || owners.catalog == nil || len(mf.Restore) == 0 {
		return nil
	}

	catalog := owners.catalog
	counts, allowed := map[string]int{}, map[string]bool{}
	for _, entry := range mf.Restore {
		names := owners.names(entry)
		if len(names) == 0 {
			names = []string{resolveRestoreEntryModule(entry, catalog)}
		}
		if names[0] == "" {
			continue
		}
		counts[names[0]]++
		if slices.ContainsFunc(names, func(id string) bool { return allowedModules[id] }) {
			allowed[names[0]] = true
		}
	}
	if len(counts) == 0 {
		for _, moduleID := range mf.ConfigModules {
			if _, known := catalog[moduleID]; known && !slices.Contains(mf.DroppedModules, moduleID) {
				counts[moduleID]++
				allowed[moduleID] = allowedModules[moduleID]
			}
		}
	}
	if len(counts) == 0 {
		return &restoreModuleScope{Warnings: []CommandWarning{{
			Code: "restore_entries_unattributed",
			Message: "This profile's saved settings could not be matched to any known app, " +
				"so no settings are offered to restore.",
		}}}
	}

	refs := make([]RestoreModuleRef, 0, len(counts))
	for moduleID, count := range counts {
		if allowedModules != nil && !allowed[moduleID] {
			continue
		}
		mod := catalog[moduleID]
		if mod == nil { // no longer in the catalogue; its files come back all the same
			mod = &modules.Module{ID: moduleID}
		}
		refs = append(refs, RestoreModuleRef{
			ID:          moduleID,
			DisplayName: resolveModuleDisplayName(mod),
			EntryCount:  count,
		})
	}
	if len(refs) == 0 {
		return nil
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].ID < refs[j].ID })
	return &restoreModuleScope{Modules: refs}
}
