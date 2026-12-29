// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// KeptOnlyFolder locates a declared directory in the save's legacy module
// layout. Each legacy capture destination is stored by its final component.
func KeptOnlyFolder(moduleFolder string, rule modules.KeptOnlyDef) string {
	return path.Join(moduleFolder, path.Base(PortableSource(rule.Dest)))
}

// KeptOnlyRelative matches a saved file and gives its name below the rule's
// directory. Windows folder and file names are matched without regard to case.
func KeptOnlyRelative(folder, file string, rule modules.KeptOnlyDef) (string, bool) {
	rel, inside := belowPlace(folder, file)
	rel = strings.TrimPrefix(rel, "/")
	return rel, inside && excludedBelow(folder, rel, []string{rule.Files})
}

// WithoutKeptOnly makes what mod only keeps an exclude of entry, one of its
// entries in a save. An exclude leaves out files below a folder, so restores is
// false for an entry that is such a file itself.
func WithoutKeptOnly(entry manifest.RestoreEntry, mod *modules.Module) (_ manifest.RestoreEntry, restores bool) {
	if mod == nil {
		return entry, true
	}
	restores = true
	for _, rule := range mod.KeptOnly {
		if excludedBelow("", PortableSource(entry.Source), []string{rule.Files}) {
			restores = false
		}
		if !slices.ContainsFunc(entry.Exclude, func(glob string) bool { return strings.EqualFold(catalogPath(glob), catalogPath(rule.Files)) }) {
			entry.Exclude = append(slices.Clone(entry.Exclude), rule.Files)
		}
	}
	return entry, restores
}

// keptOnlyCollector knows the kept-only files while a capture reads the module.
// Another name never brings one into a save. omit also leaves out its own name.
type keptOnlyCollector struct {
	omit    bool
	rules   []modules.KeptOnlyDef
	sources map[string][]int
	aliases map[string][]int
	omitted map[int]bool
}

func (c *keptOnlyCollector) addSource(dest, source string) {
	if c == nil {
		return
	}
	var indices []int
	for i, rule := range c.rules {
		if strings.EqualFold(PortableSource(dest), PortableSource(rule.Dest)) {
			indices = append(indices, i)
		}
	}
	if len(indices) > 0 {
		c.sources[filepath.Clean(source)] = indices
	}
}

// omits gives the rules that leave out file, which lies below the captured folder root.
func (c *keptOnlyCollector) omits(root, file string) (rules []int) {
	if c == nil || !c.omit || root == "" {
		return nil
	}
	for _, i := range c.sources[filepath.Clean(root)] {
		if _, matched := KeptOnlyRelative(root, file, c.rules[i]); matched {
			rules = append(rules, i)
		}
	}
	return rules
}

// omitFile notes the rules that left out file.
func (c *keptOnlyCollector) omitFile(root, file string) {
	for _, i := range c.omits(root, file) {
		c.omitted[i] = true
	}
}

func (c *keptOnlyCollector) omitAlias(root, file, resolved string) bool {
	if c == nil || strings.EqualFold(file, resolved) {
		return false
	}
	for folder, indices := range c.aliases {
		for _, i := range indices {
			if _, matched := KeptOnlyRelative(folder, resolved, c.rules[i]); matched {
				// Let omitFile record a file named in the declared directory.
				_, direct := KeptOnlyRelative(root, file, c.rules[i])
				return root == "" || !direct || !slices.Contains(c.sources[filepath.Clean(root)], i)
			}
		}
	}
	return false
}

// KeptOnlyCapture is one notice in the capture answer. It is not written to
// either the manifest or the archive metadata.
type KeptOnlyCapture struct {
	Message string `json:"message"`
	Saved   bool   `json:"saved"`
}

func keptOnlyInBundle(stagingRoot string, legacy *legacyCaptureCollection, request CaptureBundleRequest, earlier *keptSettings) (map[string][]KeptOnlyCapture, []EarlierSettings) {
	if request.Share {
		return nil, nil
	}
	current := map[string]map[string]string{}
	saved := map[string]map[int]bool{}
	for _, stage := range legacy.stages {
		for i, rule := range stage.mod.KeptOnly {
			moduleDir := path.Join("configs", stage.layoutID)
			folder := KeptOnlyFolder(moduleDir, rule)
			root := filepath.Join(stagingRoot, filepath.FromSlash(folder))
			_ = filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
				if err != nil || !entry.Type().IsRegular() {
					return nil
				}
				if rel, matched := KeptOnlyRelative(root, file, rule); matched {
					if saved[stage.mod.ID] == nil {
						saved[stage.mod.ID] = map[int]bool{}
						current[stage.mod.ID] = map[string]string{}
					}
					saved[stage.mod.ID][i] = true
					name := path.Join(path.Base(folder), rel)
					current[stage.mod.ID][FoldCase(name)] = file
				}
				return nil
			})
		}
	}
	notices := map[string][]KeptOnlyCapture{}
	for _, mod := range request.Modules {
		if mod == nil {
			continue
		}
		for i, rule := range mod.KeptOnly {
			if saved[mod.ID][i] || legacy.omittedKeptOnly[mod.ID][i] {
				notice := KeptOnlyCapture{Message: rule.Save, Saved: saved[mod.ID][i]}
				if !notice.Saved {
					notice.Message = fmt.Sprintf("You left out the files of %s that Endstate only keeps, so this save does not have them.", captureModuleName(mod))
				}
				notices[mod.ID] = append(notices[mod.ID], notice)
			}
		}
	}
	return notices, earlier.keptOnlyChanges(current)
}

// markKeptOnly finds the kept-only files of the earlier save. Only the person
// leaves them out of the new one.
func (k *keptSettings) markKeptOnly(id string, mod *modules.Module, files map[string]bool) {
	if mod == nil || len(mod.KeptOnly) == 0 || k.roots[id] == "" {
		return
	}
	root := k.roots[id]
	for _, file := range slices.Sorted(maps.Keys(files)) {
		for _, rule := range mod.KeptOnly {
			if _, matched := KeptOnlyRelative(KeptOnlyFolder(root, rule), file, rule); !matched {
				continue
			}
			if k.keptOnlyLeft == nil {
				k.keptOnlyLeft = map[string]bool{}
				k.keptOnlyEarlier = map[string][]string{}
			}
			if k.omitKeptOnly(id) {
				k.keptOnlyLeft[file], k.leave[file] = true, true
			} else {
				k.keptOnlyEarlier[id] = append(k.keptOnlyEarlier[id], file)
			}
			break
		}
	}
}

// keptOnlyChanges compares the kept-only files of the modules that this run read.
// Those of another module are in the new save as they were.
func (k *keptSettings) keptOnlyChanges(current map[string]map[string]string) (out []EarlierSettings) {
	if k == nil {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(k.keptOnlyEarlier)) {
		if !k.anew[id] {
			continue
		}
		missing := EarlierSettings{ModuleID: id, KeptOnly: true, Missing: true}
		changed := false
		for _, old := range k.keptOnlyEarlier[id] {
			name, _ := below(k.roots[id], old)
			if now := current[id][FoldCase(name)]; now == "" {
				missing.Names = append(missing.Names, name)
			} else if !changed {
				changed = k.keptOnlyBytesChanged(old, now)
			}
		}
		if len(missing.Names) > 0 {
			out = append(out, missing)
		}
		if changed {
			out = append(out, EarlierSettings{ModuleID: id, KeptOnly: true, Replaced: true})
		}
	}
	return out
}

func (k *keptSettings) keptOnlyBytesChanged(old, now string) bool {
	in, err := k.open(old)
	if err != nil {
		return false
	}
	defer in.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, in)
	if err != nil {
		return false
	}
	newSize, newDigest, err := hashRegularFile(now)
	return err == nil && (newSize != size || newDigest != hex.EncodeToString(digest.Sum(nil)))
}
