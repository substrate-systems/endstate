// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// FileWithoutLogin says how a save gets the settings of one file of SecretsDef.Files. Capture writes a
// new file from what it parsed, and only when it can show that the rule leaves nothing out. The file
// itself stays withheld for every other entry, link and name.
type FileWithoutLogin struct {
	File   string `json:"file"`   // the text of the entry in Files and in CaptureDef.Files
	Format string `json:"format"` // FormatXML or FormatJSON
	What   string `json:"what"`   // what the file holds, for a person
	// Setup tells a person what to look at in the app before they use the restored file. It is for
	// settings that can do harm on another computer or replace a login there.
	Setup string `json:"setup,omitempty"`
	// Names are the elements, attributes or keys that may come, at every depth and in any case.
	Names []string `json:"names"`
	// Complete keeps the file out when it has another name. It is for a file in which a lost option
	// can do harm, for example a filter that protects files.
	Complete bool           `json:"complete,omitempty"`
	Empty    []EmptiedName  `json:"empty,omitempty"`
	Replace  []ReplacedText `json:"replace,omitempty"`
	Forms    []ValueForm    `json:"forms,omitempty"`
}

// The formats of a FileWithoutLogin.
const (
	FormatXML  = "xml"
	FormatJSON = "json"
)

// EmptiedName takes out what is in an element, or a key of JSON with its value.
type EmptiedName struct {
	Name string `json:"name"`
	// Unless is a pattern for a value, or for an entry of a list, that stays.
	Unless string `json:"unless,omitempty"`
	// Words name for a person what was taken out. Without them the save says nothing about it.
	Words string `json:"words,omitempty"`
}

// ReplacedText changes a part of each value, or only of those with, or below, the name In.
type ReplacedText struct {
	In    string `json:"in,omitempty"`
	Match string `json:"match"`
	With  string `json:"with"`
	Words string `json:"words,omitempty"`
}

// ValueForm is what a value that matches Of has to look like in the end.
type ValueForm struct {
	Of string `json:"of"`
	Is string `json:"is"`
}

// WithoutLoginRule gives the rule for the entry of CaptureDef.Files with this source, or nil.
func (m *Module) WithoutLoginRule(source string) *FileWithoutLogin {
	if m.Secrets == nil {
		return nil
	}
	for i := range m.Secrets.WithoutLogin {
		if m.Secrets.WithoutLogin[i].File == source {
			return &m.Secrets.WithoutLogin[i]
		}
	}
	return nil
}

func validateWithoutLogin(mod *Module, filePath string) error {
	if mod.Secrets == nil {
		return nil
	}
	seen := map[string]bool{}
	for index, rule := range mod.Secrets.WithoutLogin {
		if problem := rule.problem(mod); problem != "" || seen[rule.File] {
			if problem == "" {
				problem = "the file has two rules"
			}
			return validationError(mod, filePath, DiagnosticInvalidValidation, "secrets.withoutLogin[%d]: %s", index, problem)
		}
		seen[rule.File] = true
	}
	return nil
}

func (r *FileWithoutLogin) problem(mod *Module) string {
	if !slices.Contains(mod.Secrets.Files, r.File) {
		return "secrets.files has to name the file with the same text"
	}
	if mod.Capture == nil || !slices.ContainsFunc(mod.Capture.Files, func(file CaptureFile) bool { return file.Source == r.File && len(file.IncludeGlobs) == 0 }) {
		return "capture.files has to name the file with the same text"
	}
	if r.Format != FormatXML && r.Format != FormatJSON {
		return fmt.Sprintf("format is %q or %q", FormatXML, FormatJSON)
	}
	if strings.TrimSpace(r.What) == "" || len(r.Names) == 0 {
		return "what and names are needed"
	}
	if r.Setup != "" && strings.TrimSpace(r.Setup) == "" {
		return "setup needs a sentence"
	}
	for _, empty := range r.Empty {
		if empty.Name == "" {
			return "empty needs a name"
		}
		if _, err := regexp.Compile(empty.Unless); err != nil {
			return err.Error()
		}
	}
	for _, replace := range r.Replace {
		if match, err := regexp.Compile(replace.Match); err != nil {
			return err.Error()
		} else if match.MatchString("") {
			return "replace cannot match an empty value"
		}
	}
	for _, form := range r.Forms {
		for _, pattern := range []string{form.Of, form.Is} {
			if _, err := regexp.Compile(pattern); err != nil {
				return err.Error()
			} else if pattern == "" {
				return "a form needs of and is"
			}
		}
	}
	return ""
}

func (r FileWithoutLogin) clone() FileWithoutLogin {
	r.Names, r.Empty = slices.Clone(r.Names), slices.Clone(r.Empty)
	r.Replace, r.Forms = slices.Clone(r.Replace), slices.Clone(r.Forms)
	return r
}

// CloneFilesWithoutLogin copies the rules of a module.
func CloneFilesWithoutLogin(rules []FileWithoutLogin) []FileWithoutLogin {
	cloned := slices.Clone(rules)
	for i := range cloned {
		cloned[i] = cloned[i].clone()
	}
	return cloned
}
