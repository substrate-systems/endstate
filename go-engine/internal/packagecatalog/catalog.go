// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package packagecatalog loads reviewed, source-qualified mappings from native
// Linux inventory to portable Nix realization intent.
package packagecatalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

var (
	portableIDPattern = regexp.MustCompile(`^[a-z0-9]+(?:[-._][a-z0-9]+)*$`)
	homebrewRef       = regexp.MustCompile(`^(?:cask:)?[a-z0-9][a-z0-9@.+_-]*$`)
	nixAttribute      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+_-]*(?:\.[A-Za-z0-9][A-Za-z0-9+_-]*)*$`)
)

// These namespaces belong to the versioned inventory protocol, not app names.
var allowedSources = map[string]struct{}{
	"nix": {}, "endstate-profile": {}, "debian": {}, "rpm": {}, "arch": {},
	"flatpak": {}, "snap": {}, "desktop": {}, "executable": {}, "config": {},
}

// NixTarget is the portable attribute under the release-owned Nixpkgs input.
type NixTarget struct {
	Attribute string `json:"attribute"`
}

// Entry is one reviewed portable application mapping.
type Entry struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	DisplayName   string    `json:"displayName"`
	Nix           NixTarget `json:"nix"`
	// Homebrew is what a Mac installs: a formula, or "cask:" with the name of a cask.
	Homebrew     string              `json:"homebrew,omitempty"`
	Aliases      map[string][]string `json:"aliases"`
	ConfigModule string              `json:"configModule,omitempty"`

	Revision string `json:"-"`
	FilePath string `json:"-"`
}

// Catalog holds entries indexed both by portable ID and exact
// source-qualified alias.
type Catalog struct {
	entries map[string]*Entry
	aliases map[string]*Entry
}

// ParseEntry parses one strict JSONC mapping and computes its canonical
// revision. Unknown fields are rejected because a misspelled alias or Nix
// target would otherwise silently change portability behavior.
func ParseEntry(data []byte, filePath string) (*Entry, error) {
	clean := manifest.StripJsoncComments(data)
	var entry Entry
	decoder := json.NewDecoder(bytes.NewReader(clean))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entry); err != nil {
		return nil, fmt.Errorf("parse package mapping %s: %w", filePath, err)
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, fmt.Errorf("parse package mapping %s: %w", filePath, err)
	}
	if err := validateEntry(&entry); err != nil {
		return nil, fmt.Errorf("invalid package mapping %s: %w", filePath, err)
	}

	var canonicalValue any
	canonicalDecoder := json.NewDecoder(bytes.NewReader(clean))
	canonicalDecoder.UseNumber()
	if err := canonicalDecoder.Decode(&canonicalValue); err != nil {
		return nil, fmt.Errorf("canonicalize package mapping %s: %w", filePath, err)
	}
	canonical, err := json.Marshal(canonicalValue)
	if err != nil {
		return nil, fmt.Errorf("canonicalize package mapping %s: %w", filePath, err)
	}
	sum := sha256.Sum256(canonical)
	entry.Revision = hex.EncodeToString(sum[:])
	entry.FilePath = filePath
	return &entry, nil
}

func validateEntry(entry *Entry) error {
	if entry.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schemaVersion %d", entry.SchemaVersion)
	}
	if !portableIDPattern.MatchString(entry.ID) {
		return fmt.Errorf("id %q is not a stable portable ID", entry.ID)
	}
	if strings.TrimSpace(entry.DisplayName) == "" {
		return fmt.Errorf("displayName is required")
	}
	if !nixAttribute.MatchString(entry.Nix.Attribute) {
		return fmt.Errorf("nix attribute %q is not a portable attribute path", entry.Nix.Attribute)
	}
	if entry.Homebrew != "" && !homebrewRef.MatchString(entry.Homebrew) {
		return fmt.Errorf("homebrew %q is not a formula or a cask of Homebrew itself", entry.Homebrew)
	}
	if len(entry.Aliases) == 0 {
		return fmt.Errorf("at least one source-qualified alias is required")
	}
	for _, source := range aliasSources(entry.Aliases) {
		refs := entry.Aliases[source]
		if _, ok := allowedSources[source]; !ok {
			return fmt.Errorf("alias source %q is not supported", source)
		}
		if len(refs) == 0 {
			return fmt.Errorf("alias source %q has no refs", source)
		}
		seen := make(map[string]struct{}, len(refs))
		for _, ref := range refs {
			if strings.TrimSpace(ref) == "" || ref != strings.TrimSpace(ref) {
				return fmt.Errorf("alias source %q contains an empty or padded ref", source)
			}
			switch source {
			case "executable":
				// An executable alias is a name searched on PATH, never a supplied path.
				if ref == "." || ref == ".." || strings.ContainsAny(ref, "/\\\x00") {
					return fmt.Errorf("executable alias %q must be a file name", ref)
				}
			case "config":
				if err := config.ValidateEnginePath(ref, "linux"); err != nil {
					return fmt.Errorf("config alias %q is not a Linux coordinate: %w", ref, err)
				}
			}
			if _, duplicate := seen[ref]; duplicate {
				return fmt.Errorf("alias source %q repeats ref %q", source, ref)
			}
			seen[ref] = struct{}{}
		}
	}
	if entry.ConfigModule != "" && !strings.HasPrefix(entry.ConfigModule, "apps.") {
		return fmt.Errorf("configModule %q must use the apps.* namespace", entry.ConfigModule)
	}
	return nil
}

// Load reads every JSON/JSONC entry in a directory and rejects ambiguous IDs or
// aliases before runtime resolution.
func Load(dir string) (*Catalog, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read package catalog %s: %w", dir, err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		return entry.IsDir() || ext != ".json" && ext != ".jsonc"
	})
	reads := make([]struct {
		entry *Entry
		err   error
	}, len(entries))
	safepath.SideBySide(safepath.FilesAtOnce, len(entries), func(i int) bool {
		read, path := &reads[i], filepath.Join(dir, entries[i].Name())
		data, err := os.ReadFile(path)
		if err != nil {
			read.err = fmt.Errorf("read package mapping %s: %w", path, err)
			return false
		}
		read.entry, read.err = ParseEntry(data, path)
		return read.err == nil
	})
	catalog := &Catalog{entries: make(map[string]*Entry), aliases: make(map[string]*Entry)}
	for _, read := range reads {
		if read.err != nil {
			return nil, read.err
		}
		entry := read.entry
		if previous := catalog.entries[entry.ID]; previous != nil {
			return nil, fmt.Errorf("duplicate portable package id %q in %s and %s", entry.ID, previous.FilePath, entry.FilePath)
		}
		for _, source := range aliasSources(entry.Aliases) {
			refs := entry.Aliases[source]
			for _, ref := range refs {
				key := aliasKey(source, ref)
				if previous := catalog.aliases[key]; previous != nil {
					return nil, fmt.Errorf("duplicate package alias %s:%s in %s and %s", source, ref, previous.FilePath, entry.FilePath)
				}
				catalog.aliases[key] = entry
			}
		}
		catalog.entries[entry.ID] = entry
	}
	return catalog, nil
}

// Resolve returns the mapping for one exact source namespace/ref pair.
func (catalog *Catalog) Resolve(source, ref string) (*Entry, bool) {
	if catalog == nil {
		return nil, false
	}
	entry, ok := catalog.aliases[aliasKey(source, ref)]
	return entry, ok
}

// Entry returns one portable entry by ID.
func (catalog *Catalog) Entry(id string) (*Entry, bool) {
	if catalog == nil {
		return nil, false
	}
	entry, ok := catalog.entries[id]
	return entry, ok
}

// Entries returns portable entries in deterministic ID order.
func (catalog *Catalog) Entries() []*Entry {
	if catalog == nil {
		return []*Entry{}
	}
	ids := make([]string, 0, len(catalog.entries))
	for id := range catalog.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	result := make([]*Entry, 0, len(ids))
	for _, id := range ids {
		result = append(result, catalog.entries[id])
	}
	return result
}

// Sort authored source names so competing validation errors stay deterministic.
func aliasSources(aliases map[string][]string) []string {
	sources := make([]string, 0, len(aliases))
	for source := range aliases {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	return sources
}

func aliasKey(source, ref string) string { return source + "\x00" + ref }

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}
