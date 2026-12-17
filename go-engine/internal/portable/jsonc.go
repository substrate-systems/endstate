// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package portable reads and changes only values selected by the local catalogue.
package portable

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/tailscale/hujson"
)

var errConflict = errors.New("setting changed after observation")

// IsConflict reports a preference that changed after it was recorded: its value,
// its file (now a link, not a regular file or over the size bound) or its
// catalogue entry. Only a failed read is not a conflict.
func IsConflict(err error) bool { return errors.Is(err, errConflict) }

// replacedFile marks a settings file that someone replaced with a link, a
// non-regular file or an oversized one. Such a change lasts, so undo keeps the
// preference; treating it as a read failure would strand the run.
func replacedFile(err error) error {
	if errors.Is(err, safepath.ErrLinkUnsupported) || errors.Is(err, safepath.ErrUnsafePath) || errors.Is(err, safepath.ErrByteLimit) {
		return fmt.Errorf("%w: %v", errConflict, err)
	}
	return err
}

const fileLimit = 8 << 20

type document struct {
	route        *playbackRoute
	ini          *configdoc.INIEntry
	registryType string
	data         []byte
	mode         os.FileMode
	tree         hujson.Value
	object       *hujson.Object
	index        int
	value        json.RawMessage
}

func read(home string, target modules.SettingTarget, def modules.PortableSettingDef) (*document, error) {
	if target.Format == "url-choice" {
		return readURLChoice(target)
	}
	base := home
	if target.Format == "xdg-default" {
		var err error
		base, target.File, err = mimeAppsLocation(home)
		if err != nil {
			return nil, err
		}
		target.Section = defaultApplications
	}
	if target.Format == "registry-string" || target.Format == "registry-dword" {
		kind := "REG_SZ"
		if target.Format == "registry-dword" {
			kind = "REG_DWORD"
		}
		val, found, _, err := registryvalue.Read(target.RegistryKey, target.Key)
		if err != nil {
			return nil, err
		}
		d := &document{registryType: kind}
		if found {
			if val.Type != kind || !def.Accepts(json.RawMessage(val.Data)) {
				return nil, fmt.Errorf("%w: unexpected registry value", errConflict)
			}
			d.value = json.RawMessage(val.Data)
			d.data = d.value
		}
		return d, nil
	}
	path, err := safepath.Resolve(base, target.File)
	if err != nil {
		return nil, replacedFile(err)
	}
	data, mode, err := safepath.ReadRegularFileBounded(path, fileLimit)
	if errors.Is(err, os.ErrNotExist) {
		data = nil
		mode = 0600
	} else if err != nil {
		return nil, replacedFile(err)
	}
	if target.Format == "alsa-device" {
		r, err := readRoute(data, target)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errConflict, err)
		}
		return &document{data: data, mode: mode, route: &r, value: r.encode()}, nil
	}
	if target.Format == "ini" || target.Format == "xdg-default" {
		entry, err := configdoc.ReadINIEntry(data, target.Section, target.Key)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errConflict, err)
		}
		d := &document{data: data, mode: mode, ini: &entry}
		if entry.Found {
			if target.Format == "xdg-default" {
				d.value, _ = json.Marshal(entry.Value)
				return d, nil
			}
			d.value = json.RawMessage(entry.Value)
			if !def.Accepts(d.value) {
				return nil, fmt.Errorf("%w: unexpected INI value", errConflict)
			}
		}
		return d, nil
	}
	if target.Format != "jsonc" {
		return nil, fmt.Errorf("unsupported document format")
	}
	input := data
	if data == nil {
		input = []byte("{}\n")
	}
	tree, err := hujson.Parse(input)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot parse settings file", errConflict)
	}
	obj, ok := tree.Value.(*hujson.Object)
	if !ok {
		return nil, fmt.Errorf("%w: expected a settings object", errConflict)
	}
	d := &document{data: data, mode: mode, tree: tree, object: obj, index: -1}
	for i, m := range obj.Members {
		if m.Name.Value.(hujson.Literal).String() != target.Key {
			continue
		}
		v, ok := m.Value.Value.(hujson.Literal)
		if d.index >= 0 || !ok || !def.Accepts(json.RawMessage(v)) {
			return nil, fmt.Errorf("%w: ambiguous or unsupported setting value", errConflict)
		}
		d.index = i
		d.value = json.RawMessage(v)
	}
	return d, nil
}

func (d *document) update(home string, target modules.SettingTarget, value json.RawMessage, removeEmpty bool) error {
	base := home
	if target.Format == "xdg-default" {
		var err error
		base, target.File, err = mimeAppsLocation(home)
		if err != nil {
			return err
		}
	}
	if d.registryType != "" {
		return writeRegistry(target, d.registryType, d.value, value)
	}
	var data []byte
	if d.route != nil {
		edited, err := replaceRoute(d.data, target, value, removeEmpty)
		if err != nil {
			return err
		}
		data = edited
	} else if d.ini != nil {
		var text *string
		if value != nil {
			v := string(value)
			if target.Format == "xdg-default" {
				if err := json.Unmarshal(value, &v); err != nil {
					return err
				}
			}
			text = &v
		}
		edited, err := d.ini.Replace(text, removeEmpty)
		if err != nil {
			return err
		}
		data = edited
	} else if value == nil {
		if d.index < 0 {
			return nil
		}
		d.object.Members = append(d.object.Members[:d.index], d.object.Members[d.index+1:]...)
	} else if d.index >= 0 {
		d.object.Members[d.index].Value.Value = hujson.Literal(value)
	} else {
		d.object.Members = append(d.object.Members, hujson.ObjectMember{
			Name:  hujson.Value{Value: hujson.String(target.Key)},
			Value: hujson.Value{Value: hujson.Literal(value)},
		})
	}
	if err := safepath.MkdirParent(base, target.File, 0700); err != nil {
		return err
	}
	path, err := safepath.Resolve(base, target.File)
	if err != nil {
		return err
	}
	now, _, err := safepath.ReadRegularFileBounded(path, fileLimit)
	if d.data == nil {
		if !errors.Is(err, os.ErrNotExist) {
			return errConflict
		}
	} else if err != nil || !bytes.Equal(d.data, now) {
		return errConflict
	}
	if d.ini == nil && d.route == nil {
		data = d.tree.Pack()
	}
	if removeEmpty && (len(data) == 0 || d.ini == nil && bytes.Equal(data, []byte("{}\n"))) {
		return os.Remove(path)
	}
	return safepath.AtomicWriteFile(path, data, d.mode.Perm())
}
