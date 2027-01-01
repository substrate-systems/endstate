// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package formertargets works out catalog/former-targets.json: the targets that saves of
// released versions have and that the modules do not have any more. It is release tooling;
// the engine only reads the file.
package formertargets

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Command makes both files again.
const Command = "cd go-engine && go run ./cmd/endstate-former-targets"

// Paths of the two files, below the root of the repository.
var (
	FormerFile   = filepath.Join("catalog", modules.FormerTargetsFile)
	RecordedFile = filepath.Join("go-engine", "testdata", "released-targets.json")
)

// Recorded has every target that a released module or a module of today restores into. With
// it the former targets can be worked out in a checkout without tags.
type Recorded struct {
	Releases []string `json:"releases"`
	// Modules has no Last for a target that the module has today.
	Modules map[string][]modules.FormerTarget `json:"modules"`
}

// ReadRecorded reads released-targets.json.
func ReadRecorded(root string) (recorded Recorded, err error) {
	data, err := os.ReadFile(filepath.Join(root, RecordedFile))
	if err != nil {
		return recorded, err
	}
	return recorded, json.Unmarshal(data, &recorded)
}

// known holds a target for each module, system and text.
type known map[[3]string]modules.FormerTarget

func (k known) add(id, goos string, def modules.RestoreDef, last string) {
	k[[3]string{id, goos, modules.TargetText(goos, def)}] = modules.FormerTarget{
		Type: def.Type, Target: def.Target, Pattern: def.Pattern, Key: def.Key, ValueName: def.ValueName, Last: last,
	}
}

// addSaved adds what a save has for module: the entries of a module without config sets. A
// config set names itself by its fingerprint instead.
func (k known) addSaved(module *modules.Module, last string) {
	if module.EffectiveSchemaVersion() != 1 {
		return
	}
	for _, goos := range modules.PlatformOSes() {
		restores, _ := module.PlatformEntries(goos)
		if form := module.SavedOn(goos); form != nil {
			restores = slices.Concat(restores, form.Restore) // a save there has these too
		}
		for _, def := range restores {
			k.add(module.ID, goos, def, last)
		}
	}
}

// Derive gives both files for the modules of today: recorded with what they have, and the
// former targets. It keeps the exceptions, which a person writes. latest is the last
// release, for a target that the modules lost and that recorded had as one of today.
func Derive(recorded Recorded, former modules.FormerTargets, catalog map[string]*modules.Module, latest string) (Recorded, modules.FormerTargets, error) {
	all, today, holders := known{}, map[[3]string]bool{}, map[[2]string]string{}
	for id, targets := range recorded.Modules {
		for _, target := range targets {
			for _, goos := range target.On {
				last := target.Last
				if last == "" {
					last = latest
				}
				all.add(id, goos, target.Restore(), last)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		all.addSaved(catalog[id], "")
		for _, goos := range modules.PlatformOSes() {
			for _, def := range catalog[id].HostRestores(goos) {
				text := modules.TargetText(goos, def)
				today[[3]string{id, goos, text}] = true
				if _, taken := holders[[2]string{goos, text}]; !taken {
					holders[[2]string{goos, text}] = id
				}
			}
		}
	}
	gone := known{}
	for key, target := range all {
		if today[key] {
			continue
		}
		target.Now = holders[[2]string{key[1], key[2]}]
		if now := modules.CurrentID(key[0]); target.Now == "" && now != key[0] {
			target.Now = now
		}
		gone[key] = target
		if err := (modules.FormerTarget{On: []string{key[1]}, Type: target.Type, Target: target.Target, ValueName: target.ValueName, Key: target.Key}).Check(); err != nil {
			return Recorded{}, modules.FormerTargets{}, fmt.Errorf("%s: %w", key[0], err)
		}
	}
	for _, exception := range former.Exceptions {
		if exception.ConfigSet != "" || catalog[exception.Module].HoldsKey(exception.Target) {
			continue // the catalogue checks a config set
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(gone)), func(key [3]string) bool {
			return key[0] == exception.Module && strings.EqualFold(gone[key].Target, exception.Target)
		}) {
			return Recorded{}, modules.FormerTargets{}, fmt.Errorf("the exception %s %s is no former target, and no registry key that the module withholds below one of today", exception.Module, exception.Target)
		}
	}
	return Recorded{Releases: recorded.Releases, Modules: all.byModule()},
		modules.FormerTargets{Exceptions: former.Exceptions, Modules: gone.byModule()}, nil
}

// byModule joins the systems that have the same target.
func (k known) byModule() map[string][]modules.FormerTarget {
	result := map[string][]modules.FormerTarget{}
	keys := slices.SortedFunc(maps.Keys(k), func(a, b [3]string) int {
		order := modules.PlatformOSes()
		return 4*strings.Compare(a[0], b[0]) + 2*strings.Compare(strings.ToLower(a[2]), strings.ToLower(b[2])) +
			max(-1, min(1, slices.Index(order, a[1])-slices.Index(order, b[1])))
	})
	for _, key := range keys {
		target := k[key]
		list := result[key[0]]
		at := slices.IndexFunc(list, func(other modules.FormerTarget) bool {
			other.On = nil
			return equal(other, target)
		})
		if at < 0 {
			target.On = []string{key[1]}
			result[key[0]] = append(list, target)
			continue
		}
		list[at].On = append(list[at].On, key[1])
	}
	return result
}

func equal(a, b modules.FormerTarget) bool {
	return a.Restore().Type == b.Type && a.Target == b.Target && a.Pattern == b.Pattern && a.Key == b.Key &&
		a.ValueName == b.ValueName && a.Last == b.Last && a.Now == b.Now
}

// FromTags reads the modules of every release of the repository. It reports false when git
// does not have the tag of a release that recorded names, as in a shallow clone.
func FromTags(root string, recorded Recorded) (Recorded, bool, error) {
	out, err := exec.Command("git", "-C", root, "tag", "--list", "v*").Output()
	if err != nil {
		return recorded, false, nil
	}
	var releases []string
	for _, tag := range strings.Fields(string(out)) {
		if release := strings.TrimPrefix(tag, "v"); len(parts(release)) == 3 {
			releases = append(releases, release)
		}
	}
	slices.SortFunc(releases, func(a, b string) int { return slices.Compare(parts(a), parts(b)) })
	if len(releases) == 0 || slices.ContainsFunc(recorded.Releases, func(release string) bool { return !slices.Contains(releases, release) }) {
		return recorded, false, nil
	}
	all := known{}
	result := Recorded{}
	for _, release := range releases {
		archive, err := exec.Command("git", "-C", root, "archive", "v"+release, "modules").Output()
		if err != nil {
			continue // a release before the catalogue
		}
		if err := all.addArchive(archive, release); err != nil {
			return Recorded{}, false, fmt.Errorf("v%s: %w", release, err)
		}
		result.Releases = append(result.Releases, release)
	}
	result.Modules = all.byModule()
	return result, true, nil
}

func parts(release string) (numbers []int) {
	for _, part := range strings.Split(release, ".") {
		number, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		numbers = append(numbers, number)
	}
	return numbers
}

func (k known) addArchive(archive []byte, release string) error {
	reader := tar.NewReader(bytes.NewReader(archive))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !strings.HasSuffix(header.Name, "/module.jsonc") {
			continue
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		// An older module need not pass the checks of today, so nothing validates it.
		var module modules.Module
		if err := json.Unmarshal(manifest.StripJsoncComments(data), &module); err != nil {
			return fmt.Errorf("%s: %w", header.Name, err)
		}
		k.addSaved(&module, release)
	}
}

// Render writes one target on a line, so that a change of one shows as one.
func Render(head string, list any, targets map[string][]modules.FormerTarget) []byte {
	var out bytes.Buffer
	line := func(value any) []byte {
		var text bytes.Buffer
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(value); err != nil {
			panic(err) // plain texts
		}
		return bytes.TrimSpace(text.Bytes())
	}
	fmt.Fprintf(&out, "{\n  %q: ", head)
	if exceptions, ok := list.([]modules.FormerException); ok {
		out.WriteString("[")
		for i, exception := range exceptions {
			out.WriteString(map[bool]string{true: "\n    ", false: ",\n    "}[i == 0])
			out.Write(line(exception))
		}
		out.WriteString("\n  ]")
	} else {
		out.Write(line(list))
	}
	out.WriteString(",\n  \"modules\": {")
	for i, id := range slices.Sorted(maps.Keys(targets)) {
		out.WriteString(map[bool]string{true: "\n", false: ",\n"}[i == 0])
		fmt.Fprintf(&out, "    %q: [", id)
		for j, target := range targets[id] {
			out.WriteString(map[bool]string{true: "\n      ", false: ",\n      "}[j == 0])
			out.Write(line(target))
		}
		out.WriteString("\n    ]")
	}
	out.WriteString("\n  }\n}\n")
	return out.Bytes()
}

// Files gives the content of both files.
func Files(recorded Recorded, former modules.FormerTargets) map[string][]byte {
	return map[string][]byte{
		RecordedFile: Render("releases", recorded.Releases, recorded.Modules),
		FormerFile:   Render("exceptions", former.Exceptions, former.Modules),
	}
}

// LatestRelease is the version that the repository released last.
func LatestRelease(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, ".release-please-manifest.json"))
	if err != nil {
		return "", err
	}
	versions := map[string]string{}
	if err := json.Unmarshal(data, &versions); err != nil {
		return "", err
	}
	return versions["."], nil
}
