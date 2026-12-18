// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A destination profile selects published IDs only. Neither the incoming
// capture nor the choices file can supply a replacement package reference.
type Choice struct {
	PlaybackDevice string `json:"playbackDevice,omitempty"`
	AllowUnfree    bool   `json:"allowUnfree,omitempty"`
	Skip           bool   `json:"skip,omitempty"`
	Alternative    string `json:"alternative,omitempty"`
	AllowLossy     bool   `json:"allowLossy,omitempty"`
	// conflicting marks the skip made when one app's identities carry different
	// choices; it is not the person's exclusion.
	conflicting bool
}

type Alternative struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Note     string           `json:"note"`
	Platform string           `json:"platform"`
	From     []string         `json:"from"`
	ModuleID string           `json:"moduleId,omitempty"`
	Install  *PlatformInstall `json:"install,omitempty"`
}

type Preferences struct {
	Choices      map[string]Choice
	Alternatives map[string][]Alternative
}

func readData(file string, dest any) error {
	data, _, err := safepath.ReadRegularFileBounded(file, 1<<20)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(manifest.StripJsoncComments(data)))
	d.DisallowUnknownFields()
	if err = d.Decode(dest); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing data")
	}
	return nil
}

func LoadPreferences(root, osName, path string, catalog map[string]*Module) (Preferences, error) {
	p := Preferences{Alternatives: map[string][]Alternative{}}
	if path != "" {
		var choices struct {
			Version int               `json:"version"`
			Target  string            `json:"target"`
			Apps    map[string]Choice `json:"apps"`
		}
		if err := readData(path, &choices); err != nil || choices.Version != 1 || choices.Target != osName || choices.Apps == nil {
			return p, fmt.Errorf("expected a version 1 choices file for %s", osName)
		}
		for key, c := range choices.Apps {
			if c.PlaybackDevice != "" && (osName != "linux" || c.Skip || c.Alternative != "" || len(c.PlaybackDevice) > 128) || strings.TrimSpace(key) != key || !strings.Contains(key, ":") || c == (Choice{}) || c.Skip && (c.AllowLossy || c.AllowUnfree || c.Alternative != "") || (c.AllowLossy || c.AllowUnfree) && c.Alternative != "" {
				return p, fmt.Errorf("conflicting destination choices")
			}
		}
		p.Choices = choices.Apps
	}
	if root == "" {
		return p, nil
	}
	var index struct {
		Version      int           `json:"version"`
		Alternatives []Alternative `json:"alternatives"`
	}
	err := readData(filepath.Join(root, "catalog", "alternatives.json"), &index)
	if os.IsNotExist(err) || len(catalog) == 0 && path == "" {
		return p, nil
	}
	if err != nil || index.Version != 1 {
		return p, fmt.Errorf("cannot read the alternatives catalogue")
	}
	seen := map[string]bool{}
	for _, a := range index.Alternatives {
		if !isPlatformOS(a.Platform) || len(a.From) == 0 || a.ID == "" || a.Name == "" || a.Note == "" || seen[a.Platform+":"+a.ID] || (a.Install == nil) == (a.ModuleID == "") {
			return p, fmt.Errorf("invalid alternative %q", a.ID)
		}
		seen[a.Platform+":"+a.ID] = true
		if a.Platform != osName {
			continue
		}
		if a.ModuleID != "" {
			target := catalog[a.ModuleID]
			if target == nil || target.PlatformFor(osName) == nil || target.PlatformFor(osName).Class != ClassExact {
				return p, fmt.Errorf("unknown alternative target %q", a.ModuleID)
			}
			a.Install = target.PlatformFor(osName).Install
		}
		if a.Install == nil {
			return p, fmt.Errorf("missing install for %s", a.ID)
		}
		mod := &Module{ID: a.ID, Platforms: map[string]PlatformVariant{osName: {Class: ClassExact, Install: a.Install}}}
		if err := validatePlatforms(mod, "alternatives.json"); err != nil {
			return p, err
		}
		for _, source := range a.From {
			if !strings.Contains(source, ":") {
				return p, fmt.Errorf("expected qualified source identity")
			}
			p.Alternatives[source] = append(p.Alternatives[source], a)
		}
	}
	return p, nil
}

func (p Preferences) forApp(app manifest.App) (Choice, []Alternative) {
	var choice Choice
	var options []Alternative
	for _, id := range appIdentities(app) {
		c, ok := p.Choices[id]
		if ok {
			if choice != (Choice{}) && c != choice {
				choice = Choice{Skip: true, conflicting: true}
			} else {
				choice = c
			}
		}
		options = append(options, p.Alternatives[id]...)
	}
	return choice, options
}
