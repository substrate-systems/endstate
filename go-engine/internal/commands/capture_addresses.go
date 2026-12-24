// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// warningInputProvenance reports what capture left out because it has no address that a
// setup file can carry: none at all, or one with a password or a token.
const warningInputProvenance = "input_provenance_unavailable"

// withoutLogins leaves out each app whose package address holds a login. It looks at
// everything that is about to be written, so also at what --update takes over.
func withoutLogins(apps []capturedApp) ([]capturedApp, []CommandWarning) {
	kept := make([]capturedApp, 0, len(apps))
	var warnings []CommandWarning
	for _, app := range apps {
		if !appHoldsLogin(app) {
			kept = append(kept, app)
			continue
		}
		name := app.ID
		if addresses.HoldsLogin(name) {
			name = "without a usable name"
		}
		warnings = append(warnings, CommandWarning{Code: warningInputProvenance,
			Message: "Package " + name + " was left out, because its address holds a password or a token. Add it again with an address without one."})
	}
	return kept, warnings
}

func appHoldsLogin(app capturedApp) bool {
	for _, ref := range app.Refs {
		if addresses.HoldsLogin(ref) {
			return true
		}
	}
	return addresses.HoldsLogin(app.ID) || addresses.HoldsLogin(app.Name) || addresses.HoldsLogin(app.Source)
}

// homeWithoutLogins gives the Home Manager declaration without what holds an address with a
// login. A flake or a configuration is one address and goes whole. Settings lose only the
// program or the file that has it.
func homeWithoutLogins(home *manifest.HomeManagerConfig) (*manifest.HomeManagerConfig, []CommandWarning) {
	if home == nil {
		return nil, nil
	}
	warn := func(what string) []CommandWarning {
		return []CommandWarning{{Code: warningInputProvenance, Message: "The Home Manager " + what + " left out, because an address there holds a password or a token. Add it again without one."}}
	}
	if addresses.HoldsLogin(home.Flake) || addresses.HoldsLogin(home.Config) {
		return nil, warn("configuration was")
	}
	for _, secret := range home.Secrets {
		if addresses.HoldsLogin(secret.Name) || addresses.HoldsLogin(secret.Path) {
			return nil, warn("configuration was")
		}
	}
	if home.Settings == nil {
		return home, nil
	}
	data, err := json.Marshal(home.Settings)
	if err != nil {
		return nil, warn("settings were")
	}
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // a number stays as it was written
	if err := decoder.Decode(&fields); err != nil {
		return nil, warn("settings were")
	}
	var left []string
	for name, value := range fields {
		if parts, ok := value.(map[string]any); ok && (name == "programs" || name == "files") {
			for part, inner := range parts {
				if holdsLoginInside(part) || holdsLoginInside(inner) {
					delete(parts, part)
					left = append(left, partName(name, part))
				}
			}
			continue
		}
		if holdsLoginInside(value) {
			delete(fields, name)
			left = append(left, name)
		}
	}
	if len(left) == 0 {
		return home, nil
	}
	sort.Strings(left)
	warnings := warn(fmt.Sprintf("settings %s were", strings.Join(left, ", ")))
	kept := *home
	kept.Settings = new(manifest.HomeManagerSettings)
	if data, err = json.Marshal(fields); err != nil || json.Unmarshal(data, kept.Settings) != nil {
		return nil, warnings
	}
	return &kept, warnings
}

func partName(field, part string) string {
	if addresses.HoldsLogin(part) {
		return field
	}
	return field + "." + part
}

func holdsLoginInside(value any) bool {
	switch v := value.(type) {
	case string:
		return addresses.HoldsLogin(v)
	case []any:
		for _, inner := range v {
			if holdsLoginInside(inner) {
				return true
			}
		}
	case map[string]any:
		for name, inner := range v {
			if addresses.HoldsLogin(name) || holdsLoginInside(inner) {
				return true
			}
		}
	}
	return false
}
