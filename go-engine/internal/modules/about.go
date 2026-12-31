// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// About says what an app is, for the rows of an answer. A part that is not known is absent.
type About struct {
	// Kind is KindTool, or absent for an app, and also when the engine is not sure.
	Kind string `json:"kind,omitempty"`
	// Description is one line of plain text. DescriptionBy says whose words it has, and is there with it.
	Description   string `json:"description,omitempty"`
	DescriptionBy string `json:"descriptionBy,omitempty"`
}

// The values of About.DescriptionBy.
const (
	ByEndstate = "endstate"
	ByPackage  = "package" // the maker's words, or those of the people who made the package
)

// Descriptions says in one line what an app is, by its package.
type Descriptions struct {
	own, packages map[string]string // by the identity of a package or a module, in small letters
}

// LoadDescriptions reads the descriptions of the catalogue. A file that is not there or is damaged costs
// what it says and nothing else.
func LoadDescriptions(root string) Descriptions {
	d := Descriptions{own: map[string]string{}, packages: map[string]string{}}
	folder := filepath.Join(root, "catalog")
	facts, _ := readFacts(filepath.Join(folder, "app-facts.json"))
	for _, raw := range facts.Apps {
		if entry, err := parseAppFacts(raw); err == nil && entry.What != "" {
			for _, key := range append(entry.From, entry.ModuleID) {
				d.own[strings.ToLower(key)] = entry.What
			}
		}
	}
	var file struct {
		Winget map[string]string `json:"winget"`
		Brew   map[string]string `json:"brew"`
	}
	if raw, err := os.ReadFile(filepath.Join(folder, "app-descriptions.json")); err == nil && json.Unmarshal(raw, &file) == nil {
		for id, text := range file.Winget {
			d.packages["winget:"+strings.ToLower(id)] = text
		}
		for ref, text := range file.Brew {
			d.packages[PlatformDarwin+":brew:"+strings.ToLower(ref)] = text
		}
	}
	return d
}

// LoadCaskNames reads the name of each Homebrew cask in the catalogue, by its token. Without the file, or
// with a damaged one, no cask has a name.
func LoadCaskNames(root string) map[string]string {
	var file struct {
		CaskNames map[string]string `json:"caskNames"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "catalog", "app-descriptions.json"))
	if err != nil || json.Unmarshal(raw, &file) != nil {
		return nil
	}
	return file.CaskNames
}

// Of gives the description of the first of names that has one, and whose words it is. A name is the
// identity of a package, as in PackageIdentity, or the ID of a module.
func (d Descriptions) Of(names ...string) (text, by string) {
	for _, from := range []struct {
		texts map[string]string
		by    string
	}{{d.own, ByEndstate}, {d.packages, ByPackage}} {
		for _, name := range names {
			if text = from.texts[strings.ToLower(name)]; name != "" && text != "" {
				return text, from.by
			}
		}
	}
	return "", ""
}

// KindTool is a tool, a library, a runtime or a driver: a person does not open it as an app.
const KindTool = "tool"
