// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// schemas names the KConfigXT description that the reader of a file installs. KConfig
// itself stores any key, so only this file tells whether the installed reader has the
// setting. A file without an entry has no description that Endstate checks: a module
// that sets a key of another file adds its entry here first.
var schemas = map[string]string{"kwinrc": "kwin.kcfg"}

// schemaTypes maps a target type to the KConfigXT types that store the same text.
var schemaTypes = map[string][]string{"boolean": {"bool"}, "integer": {"int", "uint"}, "string": {"string"}}

type schemaFile struct {
	Groups []struct {
		Name    string `xml:"name,attr"`
		Entries []struct {
			Name string `xml:"name,attr"`
			Key  string `xml:"key,attr"`
			Type string `xml:"type,attr"`
		} `xml:"entry"`
	} `xml:"group"`
}

// proveSchema requires that the installed reader describes the group, the key and the
// type of the target. dataDirs is the reader's XDG_DATA_DIRS.
func (s *session) proveSchema(dataDirs string) error {
	name, listed := schemas[s.target.File]
	if !listed {
		return nil
	}
	label := "config.kcfg/" + name
	data, err := s.readSchema(name, dataDirs)
	if errors.Is(err, fs.ErrNotExist) {
		return refuse(desktopsettings.ReasonSchemaUnavailable, "the file "+label+", which describes the settings of "+s.target.File+", is not installed").
			Fix("install the package of your distribution that contains " + label)
	}
	var schema schemaFile
	if err == nil {
		err = xml.Unmarshal(data, &schema)
	}
	if err != nil {
		return refuse(desktopsettings.ReasonSchemaUnavailable, "cannot read "+label+", which describes the settings of "+s.target.File).Because(err)
	}
	groups := s.target.Groups()
	for _, group := range schema.Groups {
		if len(groups) != 1 || group.Name != groups[0] {
			continue
		}
		for _, entry := range group.Entries {
			key := entry.Key
			if key == "" {
				key = entry.Name
			}
			if key != s.target.Key {
				continue
			}
			if !slices.Contains(schemaTypes[s.target.Type], strings.ToLower(entry.Type)) {
				return refuse(desktopsettings.ReasonSchemaUnavailable, "the installed release stores "+s.target.Identity()+" as "+entry.Type+", not as "+s.target.Type)
			}
			return nil
		}
	}
	return refuse(desktopsettings.ReasonSchemaUnavailable, "the installed release has no setting "+s.target.Identity())
}

// readSchema returns the first copy in the system data directories.
func (s *session) readSchema(name, dataDirs string) ([]byte, error) {
	dirs := slices.DeleteFunc(strings.Split(dataDirs, ":"), func(dir string) bool { return !path.IsAbs(dir) })
	if len(dirs) == 0 {
		dirs = s.host.SystemDataDirs
	}
	for _, dir := range dirs {
		data, err := readCascadeFile(filepath.Join(dir, "config.kcfg", name))
		if !errors.Is(err, fs.ErrNotExist) {
			return data, err
		}
	}
	return nil, fs.ErrNotExist
}
