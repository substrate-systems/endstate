// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// AppPatch changes one entry of apps.
type AppPatch struct {
	ID    string          // the id of the entry
	Patch json.RawMessage // a JSON merge patch (RFC 7396) for that entry
}

// AppChanges is what ReplaceApps changes in a save.
type AppChanges struct {
	Patch  []AppPatch
	Remove []string                   // the ids of entries that go
	Add    []json.RawMessage          // whole new entries, put after the last one in this order
	Record map[string]json.RawMessage // members of the manifest beside apps; null takes one away
}

var (
	// ErrAppNotFound says that no entry of the save has the ID of a patch.
	ErrAppNotFound = errors.New("no app has this id")
	// ErrAppAmbiguous says that two entries have the ID of a patch, or that a
	// new entry has an ID that exists.
	ErrAppAmbiguous = errors.New("more than one app has this id")
)

// ReplaceApps writes the save at output: the save at base with these changes.
// Everything else has the content of base. output can be the same path as base.
func ReplaceApps(base, output string, changes AppChanges) error {
	return replaceAppsUsing(base, output, changes, writeSave, replaceFileAtomically)
}

func replaceAppsUsing(base, output string, changes AppChanges, write func(file *os.File, base string, manifestData []byte) error, replace func(temporary, destination string) error) error {
	data, err := manifest.ReadBundleManifest(base)
	if err != nil {
		return fmt.Errorf("replace apps: %w", err)
	}
	data, err = ChangeApps(manifest.StripJsoncComments(data), changes)
	if err != nil {
		return fmt.Errorf("replace apps: %w", err)
	}
	// The loader goes by the ending of the name. CreateTemp gives mode 0600.
	file, err := os.CreateTemp(filepath.Dir(output), "."+filepath.Base(output)+".tmp-*"+manifest.BundleExt)
	if err != nil {
		return fmt.Errorf("replace apps: create temporary save: %w", err)
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err := write(file, base, data); err != nil {
		return fmt.Errorf("replace apps: write save: %w", err)
	}
	if _, err := manifest.LoadManifestOrBundle(temporary); err != nil {
		return fmt.Errorf("replace apps: check save: %w", err)
	}
	if err := replace(temporary, output); err != nil {
		return fmt.Errorf("replace apps: publish save: %w", err)
	}
	return nil
}

// writeSave always closes file, and base is closed when it returns: Windows
// cannot replace or remove an open file.
func writeSave(file *os.File, base string, manifestData []byte) error {
	return errors.Join(copySave(file, base, manifestData), file.Sync(), file.Close())
}

func copySave(file *os.File, base string, manifestData []byte) error {
	archive, err := zip.OpenReader(base)
	if err != nil {
		return err
	}
	defer archive.Close()
	w := zip.NewWriter(file)
	if err := w.SetComment(archive.Comment); err != nil {
		return err
	}
	for _, entry := range archive.File {
		// The same comparison as in manifest.ReadBundleManifest.
		if path.Clean(strings.ReplaceAll(entry.Name, `\`, "/")) != manifest.BundleManifestEntry {
			if err := w.Copy(entry); err != nil {
				return fmt.Errorf("copy %q: %w", entry.Name, err)
			}
			continue
		}
		header := entry.FileHeader
		header.Extra = nil // CreateHeader adds the time again
		out, err := w.CreateHeader(&header)
		if err != nil {
			return err
		}
		if _, err := out.Write(manifestData); err != nil {
			return err
		}
	}
	return w.Close()
}

// ChangeApps gives the text of a manifest with these changes. data has no comments.
func ChangeApps(data []byte, changes AppChanges) ([]byte, error) {
	top, err := parseObject(data)
	if err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	var apps []json.RawMessage
	if i := top.last("apps"); i >= 0 {
		if err := json.Unmarshal(top[i].value, &apps); err != nil {
			return nil, fmt.Errorf("manifest: apps: %w", err)
		}
	}
	ids := make([]string, len(apps))
	for i, app := range apps {
		if ids[i], err = appID(app); err != nil {
			return nil, fmt.Errorf("manifest: app %d: %w", i, err)
		}
	}

	for _, change := range changes.Patch {
		if change.ID == "" {
			return nil, errors.New("a patch has no id")
		}
		i := slices.Index(ids, change.ID)
		if i < 0 {
			return nil, fmt.Errorf("%w: %q", ErrAppNotFound, change.ID)
		}
		if slices.Contains(ids[i+1:], change.ID) {
			return nil, fmt.Errorf("%w: %q", ErrAppAmbiguous, change.ID)
		}
		if _, err := parseObject(change.Patch); err != nil {
			return nil, fmt.Errorf("patch for app %q: %w", change.ID, err)
		}
		if apps[i], err = mergePatch(apps[i], change.Patch); err != nil {
			return nil, fmt.Errorf("patch for app %q: %w", change.ID, err)
		}
		if id, err := appID(apps[i]); err != nil || id != change.ID {
			return nil, fmt.Errorf("patch for app %q changes its id", change.ID)
		}
	}
	for _, id := range changes.Remove {
		i := slices.Index(ids, id)
		if i < 0 || id == "" {
			return nil, fmt.Errorf("%w: %q", ErrAppNotFound, id)
		}
		if slices.Contains(ids[i+1:], id) {
			return nil, fmt.Errorf("%w: %q", ErrAppAmbiguous, id)
		}
		apps, ids = slices.Delete(apps, i, i+1), slices.Delete(ids, i, i+1)
	}
	for i, app := range changes.Add {
		entry, err := parseObject(app)
		if err != nil {
			return nil, fmt.Errorf("new app %d: %w", i, err)
		}
		id, err := appID(app)
		if err != nil || id == "" || entry.last("id") < 0 {
			return nil, fmt.Errorf("new app %d has no id", i)
		}
		if slices.Contains(ids, id) {
			return nil, fmt.Errorf("%w: %q", ErrAppAmbiguous, id)
		}
		apps, ids = append(apps, app), append(ids, id)
	}

	if len(apps) > 0 || len(changes.Remove) > 0 {
		list := []byte("[")
		for i, app := range apps {
			if i > 0 {
				list = append(list, ',')
			}
			list = append(list, app...)
		}
		top.set(member{name: "apps", key: []byte(`"apps"`), value: append(list, ']')})
	}
	for _, name := range slices.Sorted(maps.Keys(changes.Record)) {
		value := changes.Record[name]
		if name == "apps" || !json.Valid(value) {
			return nil, fmt.Errorf("the member %q cannot be changed", name)
		}
		if string(bytes.TrimSpace(value)) == "null" {
			top = slices.DeleteFunc(top, func(m member) bool { return m.name == name })
			continue
		}
		key, _ := json.Marshal(name)
		top.set(member{name: name, key: key, value: value})
	}
	var out bytes.Buffer
	err = json.Indent(&out, top.encode(), "", "  ")
	return out.Bytes(), err
}

// appID reads the id as the loader does, which also takes a member "ID".
func appID(app json.RawMessage) (string, error) {
	var entry struct {
		ID string `json:"id"`
	}
	err := json.Unmarshal(app, &entry)
	return entry.ID, err
}

// mergePatch is MergePatch of RFC 7396 on raw text.
func mergePatch(target, patch json.RawMessage) (json.RawMessage, error) {
	if !isObject(patch) {
		return patch, nil
	}
	changes, err := parseObject(patch)
	if err != nil {
		return nil, err
	}
	var merged object
	if isObject(target) {
		if merged, err = parseObject(target); err != nil {
			return nil, err
		}
	}
	for _, change := range changes {
		if string(change.value) == "null" {
			merged = slices.DeleteFunc(merged, func(m member) bool { return m.name == change.name })
			continue
		}
		var old json.RawMessage
		if i := merged.last(change.name); i >= 0 {
			old = merged[i].value
		}
		value, err := mergePatch(old, change.value)
		if err != nil {
			return nil, err
		}
		merged.set(member{change.name, change.key, value})
	}
	return merged.encode(), nil
}

// object is a JSON object that keeps the order and the text of its members.
type object []member

type member struct {
	name       string
	key, value json.RawMessage // as in the source; key has its quotes
}

func isObject(data json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))
}

func parseObject(data json.RawMessage) (object, error) {
	if !json.Valid(data) || !isObject(data) {
		return nil, errors.New("not a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var members object
	for decoder.More() {
		start := decoder.InputOffset()
		name, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		m := member{name: name.(string), key: bytes.TrimLeft(data[start:decoder.InputOffset()], ", \t\r\n")}
		if err := decoder.Decode(&m.value); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, nil
}

// last finds the member that counts when a name occurs twice, or gives -1.
func (o object) last(name string) int {
	for i := len(o) - 1; i >= 0; i-- {
		if o[i].name == name {
			return i
		}
	}
	return -1
}

func (o *object) set(m member) {
	if i := o.last(m.name); i >= 0 {
		(*o)[i].value = m.value
	} else {
		*o = append(*o, m)
	}
}

func (o object) encode() json.RawMessage {
	out := []byte("{")
	for i, m := range o {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(append(append(out, m.key...), ':'), m.value...)
	}
	return append(out, '}')
}
