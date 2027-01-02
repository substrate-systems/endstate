// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The limits of a manifest. Its text alone does not say what it costs: "{}," has three bytes, and
// the app that it becomes in memory has hundreds. TestTheLimitsHaveRoomForTheLargestSave has a larger
// manifest than a capture can honestly write. Each number of rows, files or folders is ten times what
// that one has, or more, and MaxManifestBytes is four times. maxManifestTexts says its own room.
const (
	MaxManifestBytes  = 32 << 20
	maxManifestValues = 1_500_000 // everything between two commas, at any depth
	maxManifestRows   = 80_000    // of the lists at the top, such as apps and restore, together
)

// The limits of a manifest that comes from a bundle, where each row is work on this computer.
const (
	maxBundleApps     = 30_000
	MaxBundleRestores = 20_000
	maxBundleReads    = 3_000 // what reads a whole file into memory: merges, appends, registry imports, and files and secrets for Home Manager
	maxBundleModules  = 5_000
	maxAdditions      = 20_000 // the engine reads and writes far fewer

	// Each path of a source is compared with each exclude pattern, and both with the target. excludeWork
	// says how this is counted.
	maxExcludeWork = 16 << 30

	maxPathBytes = 32_767 // the longest path of Windows, for a path with its variables expanded
)

// readManifestFile reads a file that the person named, which can be a pipe. A file that a setup or a save
// names goes through ReadOrdinaryFile.
func readManifestFile(path string) ([]byte, error) {
	if IsLockedSave(path) {
		return nil, lockedsave.ErrLocked
	}
	return safepath.ReadAtMost(path, MaxManifestBytes)
}

// overLimit is an error about a manifest that is larger than the limits allow.
type overLimit struct{ error }

func (e overLimit) Unwrap() error { return e.error }

// IsTooLarge says that err is about a manifest over its limits of bytes, values, rows or texts.
func IsTooLarge(err error) bool {
	var over overLimit
	return errors.As(err, &over) || errors.Is(err, safepath.ErrByteLimit)
}

// checkJSONSize refuses text without comments that has too many values, before it is decoded.
func checkJSONSize(text []byte, refused error) error {
	size := configdoc.MeasureJSON(text)
	if size.Values > maxManifestValues || size.Rows > maxManifestRows {
		return overLimit{fmt.Errorf("%w: a list in it has too many rows", refused)}
	}
	return nil
}

func checkBundleLists(m *Manifest) error {
	for name, list := range map[string]struct{ rows, limit int }{
		"apps":              {len(m.Apps), maxBundleApps},
		"restore":           {len(m.Restore), MaxBundleRestores},
		"configCaptures":    {len(m.ConfigCaptures), maxBundleModules},
		"configModules":     {len(m.ConfigModules), maxBundleModules},
		"legacyConfigLanes": {len(m.LegacyConfigLanes), maxBundleModules},
		"additions":         {len(m.Additions), maxAdditions},
	} {
		if list.rows > list.limit {
			return fmt.Errorf("%w: %s has more than %d rows", ErrBundleDamaged, name, list.limit)
		}
	}
	reads := len(homeFiles(m))
	if m.HomeManager != nil {
		reads += len(m.HomeManager.Secrets)
	}
	for _, entry := range m.Restore {
		if changesPart(entry.Type) {
			reads++
		}
	}
	if reads > maxBundleReads {
		return fmt.Errorf("%w: more than %d restore entries, files and secrets for Home Manager are read as a whole", ErrBundleDamaged, maxBundleReads)
	}
	return nil
}

// checkRestores refuses a manifest whose settings together write more than BundleLimits from the
// bundle. Many entries can have one source, so the size of the bundle does not limit what they write.
// It also refuses a source outside the bundle, whose size is not known here.
//
// It also counts each name of a target, because the restore makes every folder on the way to it, and
// limits each path that a run expands. A source in a bundle has no variables.
//
// The count is never below what these sources and targets write, whichever names their files have in
// the file system. A path counts in any letter case and a name that hasOtherNames counts for each file
// that it can stand for. This holds on every system: Linux too can unpack on a disk that Windows made or in a folder
// that ignores letter case.
func (b *Bundle) checkRestores(goos string, m *Manifest) error {
	entries := slices.Clone(m.Restore)
	for index, entry := range entries {
		if SourceLeavesBundle(entry.Source) {
			return fmt.Errorf("%w: restore[%d].source is not a path in the save", ErrBundleDamaged, index)
		}
	}
	// These two have no source. For every other kind, an empty one is the whole bundle.
	folders := 0
	for index, entry := range entries {
		target, err := pathWithin(config.ExpandPathWithin, entry.Target, "restore[%d].target", index)
		if err != nil {
			return err
		}
		entries[index].Target = target
		if entry.Type != "delete-glob" { // it makes nothing
			folders += pathNames(target)
		}
	}
	for index, check := range m.Verify {
		if _, err := pathWithin(config.ExpandEnvWithin, check.Path, "verify[%d].path", index); err != nil {
			return err
		}
	}
	for index, app := range m.Apps {
		if app.Manual == nil {
			continue
		}
		if _, err := pathWithin(config.ExpandPathWithin, app.Manual.VerifyPath, "apps[%d].manual.verifyPath", index); err != nil {
			return err
		}
	}
	entries = slices.DeleteFunc(entries, func(entry RestoreEntry) bool {
		return entry.Source == "" && (entry.Type == "delete-glob" || entry.Type == "registry-set")
	})
	for _, capture := range m.ConfigCaptures {
		entries = append(entries, RestoreEntry{Source: capture.PayloadRoot})
	}
	for target, source := range homeFiles(m) {
		folders += pathNames(target) // Home Manager expands no variables
		entries = append(entries, RestoreEntry{Source: source})
	}
	if folders > BundleLimits.Entries {
		return errSettingsWriteTooMuch()
	}
	if len(entries) == 0 {
		return nil
	}

	objects := b.objects(goos)
	before := make([]extent, len(objects)+1) // the sums of the objects before each one
	odd := map[string]extent{}               // the objects with a name that has others, by plainPart
	for i, object := range objects {
		before[i+1] = before[i].plus(object.extent)
		if object.odd {
			odd[object.plain] = odd[object.plain].plus(object.extent)
		}
	}
	all := before[len(objects)]
	rows, work := len(entries), 0.0
	for _, entry := range entries {
		work += excludeWork(entry, all)
	}
	if all.objects*rows <= BundleLimits.Entries-folders && all.bytes <= BundleLimits.Bytes/uint64(rows) && work <= maxExcludeWork {
		return nil // an ordinary bundle, even when each entry writes all of it
	}

	first := func(path string) int {
		at, _ := slices.BinarySearchFunc(objects, path, func(o bundleObject, path string) int { return strings.Compare(o.path, path) })
		return at
	}
	between := func(from, to string) extent { return before[first(to)].minus(before[first(from)]) }
	left := extent{objects: BundleLimits.Entries - folders, bytes: BundleLimits.Bytes}
	work = 0
	for _, entry := range entries {
		// A name after the plain part can be any object in that folder.
		source := bundleEntryPath(goos, filepath.ToSlash(entry.Source))
		source = plainPart(strings.ToLower(source), firstOddName(source))
		if hasNamelessPart(path.Clean(strings.ReplaceAll(entry.Source, `\`, "/"))) {
			source = "."
		}
		use := all
		if source != "." {
			use = between(source, source+"\x00").plus(between(source+"/", source+"0")) // "0" follows "/"
			// An object that has another name in a folder above can also be in this one.
			for folder, rest, depth := ".", source, 0; len(odd) > 0 && depth <= maxEntryDepth; depth++ {
				use = use.plus(odd[folder])
				_, after, more := strings.Cut(rest, "/")
				if !more {
					break
				}
				folder, rest = source[:len(source)-len(after)-1], after
			}
		}
		if use.objects > left.objects || use.bytes > left.bytes {
			return errSettingsWriteTooMuch()
		}
		if work += excludeWork(entry, use); work > maxExcludeWork {
			return fmt.Errorf("%w: its restore entries have too many exclude patterns", ErrBundleDamaged)
		}
		left = left.minus(extent{objects: use.objects, bytes: use.bytes})
	}
	return nil
}

// pathWithin gives text as expand makes it, or an error that names its field when that has more than
// maxPathBytes.
func pathWithin(expand func(string, int) (string, bool), text, field string, index int) (string, error) {
	expanded, ok := expand(text, maxPathBytes)
	if !ok {
		return "", fmt.Errorf("%w: "+field+" is too long", ErrBundleDamaged, index)
	}
	return expanded, nil
}

func errSettingsWriteTooMuch() error {
	return fmt.Errorf("%w: its settings write more than %d files and folders or %d bytes", ErrBundleDamaged, BundleLimits.Entries, BundleLimits.Bytes)
}

// pathNames counts the names in the path of a target, with "/" and "\" on every system.
func pathNames(target string) int {
	return 1 + strings.Count(target, "/") + strings.Count(target, `\`)
}

// extent is what files and folders cost: their number, their content and the bytes of their paths.
type extent struct {
	objects int
	bytes   uint64
	names   int
}

func (e extent) plus(o extent) extent {
	return extent{e.objects + o.objects, e.bytes + o.bytes, e.names + o.names}
}

func (e extent) minus(o extent) extent {
	return extent{e.objects - o.objects, e.bytes - o.bytes, e.names - o.names}
}

type bundleObject struct {
	path string // with "/", in lower case
	extent
	plain string
	odd   bool // it can have other names after plain
}

// objects gives the files and folders that an extraction makes, sorted by path, with "." for its own
// folder. OpenBundle has limited their number and their content.
func (b *Bundle) objects(goos string) []bundleObject {
	objects := []bundleObject{{path: ".", extent: extent{objects: 1}}}
	add := func(name, lower string, odd int, size uint64) {
		if odd >= len(name) {
			odd = -1 // that name is below this folder
		}
		objects = append(objects, bundleObject{lower, extent{1, size, len(name)}, plainPart(lower, odd), odd >= 0})
	}
	folders := map[string]bool{"": true}
	for _, entry := range b.File {
		if IsBundleLook(entry.Name) {
			continue // no extraction writes it
		}
		name := bundleEntryPath(goos, entry.Name)
		if name == "." {
			continue
		}
		// The folders are parts of these two texts, because a bundle can have many long names.
		lower, odd := strings.ToLower(name), firstOddName(name)
		if !entry.FileInfo().IsDir() {
			add(name, lower, odd, entry.UncompressedSize64)
			name, lower = folderOf(name), folderOf(lower)
		}
		for ; !folders[name]; name, lower = folderOf(name), folderOf(lower) {
			folders[name] = true
			add(name, lower, odd, 0)
		}
	}
	slices.SortFunc(objects, func(a, b bundleObject) int { return strings.Compare(a.path, b.path) })
	return objects
}

// firstOddName gives where the first name that hasOtherNames begins in a path, or -1. It looks at the
// path before it is in lower case, because some letters beyond ASCII have a lower case in ASCII.
func firstOddName(slashed string) int {
	if slashed == "." {
		return -1
	}
	for start := 0; ; {
		name, _, more := strings.Cut(slashed[start:], "/")
		if hasOtherNames(name) {
			return start
		}
		if !more {
			return -1
		}
		start += len(name) + 1
	}
}

// plainPart gives the part of a path before its firstOddName, with "." for nothing. The path is in lower
// case, which changes no length before that name.
func plainPart(lower string, odd int) string {
	switch odd {
	case -1:
		return lower
	case 0:
		return "."
	}
	return lower[:odd-1]
}

// homeFiles gives the files that the manifest has for Home Manager, as target and source.
func homeFiles(m *Manifest) map[string]string {
	if m.HomeManager == nil || m.HomeManager.Settings == nil {
		return nil
	}
	return m.HomeManager.Settings.Files
}

// LeaveOutHomeSources takes each file for Home Manager out of m whose source is outside, and names them in
// HomeOutside. What stays of the homeManager configuration goes on without them.
func (m *Manifest) LeaveOutHomeSources(outside func(source string) bool) {
	if m.HomeManager == nil {
		return
	}
	home := *m.HomeManager
	if home.Config != "" && outside(home.Config) {
		m.HomeOutside = append(m.HomeOutside, RestoreEntry{Target: "homeManager.config", Source: home.Config})
		home.Config = ""
	}
	if files := homeFiles(m); len(files) > 0 {
		settings := *home.Settings
		settings.Files = maps.Clone(files)
		for _, target := range slices.Sorted(maps.Keys(files)) {
			if outside(files[target]) {
				m.HomeOutside = append(m.HomeOutside, RestoreEntry{Target: target, Source: files[target]})
				delete(settings.Files, target)
			}
		}
		if len(settings.Files) == 0 {
			settings.Files = nil
		}
		home.Settings = &settings
		if reflect.ValueOf(settings).IsZero() {
			home.Settings = nil
		}
	}
	m.HomeManager = &home
	if home.Config == "" && home.Settings == nil && home.Flake == "" && len(home.Secrets) == 0 {
		m.HomeManager = nil
	}
}

// SourceLeavesBundle reports whether the source of a restore entry, or of a file for Home Manager, names a file of the computer and not
// one of the bundle: with a variable of the system, with a home folder, as an absolute path or with "..".
// A variable of Windows has two percent signs, so a name such as "50% wide.json" is an ordinary one.
// A manifest that a person writes can have such a source, and a bundle cannot.
func SourceLeavesBundle(source string) bool {
	slashed := strings.ReplaceAll(strings.TrimSpace(source), `\`, "/")
	if strings.Contains(slashed, "$") || strings.Count(slashed, "%") > 1 || strings.HasPrefix(slashed, "~") || strings.HasPrefix(slashed, "/") || windowsVolumePattern.MatchString(slashed) {
		return true
	}
	return strings.HasPrefix(path.Clean(slashed)+"/", "../")
}

// excludeWork is what bundle.ConfigPathMatchesExcludeGlob costs for the exclude patterns of entry and the
// files of use. It compares the bytes of each path with those of each pattern. A pattern can also begin
// with folders of the target, which are its names before the first wildcard. For such a pattern it reads
// the target for each file, and compares once more for each of these folders. The factors are measured:
// no kind of work is much slower than its count. An int has no room for the largest product.
func excludeWork(entry RestoreEntry, use extent) float64 {
	const call, read, copied = 64, 8, 4 // for a file and a pattern, a byte of the target, a byte of the pattern for a folder
	folders, objects, names, work := pathNames(entry.Target), float64(use.objects), float64(use.names), 0.0
	for _, pattern := range entry.Exclude {
		plain := strings.TrimSuffix(strings.TrimPrefix(strings.ReplaceAll(pattern, `\`, "/"), "**/"), "/**")
		if wildcard := strings.IndexAny(plain, "*?["); wildcard >= 0 {
			plain = plain[:wildcard]
		}
		size := float64(2 + len(pattern))
		work += names*size + objects*call
		if begins := float64(min(folders, strings.Count(plain, "/"))); begins > 0 {
			work += begins*size*(names+objects*copied) + objects*read*float64(len(entry.Target))
		}
	}
	return work
}
