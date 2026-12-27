// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// chocolateyFolder is the folder of Chocolatey: its own variable, or else the folder
// that has its program, directly or in bin.
func chocolateyFolder(variable, program string) string {
	if variable != "" || program == "" {
		return variable
	}
	folder := filepath.Dir(program)
	if strings.EqualFold(filepath.Base(folder), "bin") {
		folder = filepath.Dir(folder)
	}
	return folder
}

// Recorded gives the packages from the folder of Chocolatey, without its program. A package whose
// description cannot be read has no version.
func (c *ChocolateyDriver) Recorded() ([]driver.InstalledPackage, error) {
	folders, err := c.packages()
	packages := make([]driver.InstalledPackage, 0, len(folders))
	for _, folder := range folders {
		pkg := driver.InstalledPackage{Ref: folder, DisplayName: folder}
		if state, err := c.state(folder); err == nil {
			pkg.Version = state.Versions[0]
		}
		pkg.InventoryLocalIdentifiers, pkg.InventoryRelationshipKnown = c.uninstallEntries(pkg.Ref, pkg.Version)
		packages = append(packages, pkg)
	}
	return packages, err
}

// uninstallEntries gives the uninstall entries that the record of a package names, as
// arp.Entry.LocalIdentifier has them. known is false when nothing says which entries
// the package has: it has no record, or a record that cannot be read. A record without
// the file .registry is one of a package that changed no entry.
func (c *ChocolateyDriver) uninstallEntries(ref, version string) (entries []string, known bool) {
	if strings.EqualFold(ref, "chocolatey") {
		return nil, true // its installer writes no record
	}
	record := c.record(ref, version)
	if record == "" {
		return nil, false
	}
	// Chocolatey gives this name to a file that it could not read itself.
	if _, err := os.Lstat(filepath.Join(record, ".registry.bad")); !os.IsNotExist(err) {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(record, ".registry"))
	if os.IsNotExist(err) {
		return nil, true
	}
	var snapshot struct {
		XMLName xml.Name `xml:"registrySnapshot"`
		Keys    []struct {
			View string `xml:"RegistryView"`
			Path string `xml:"KeyPath"`
		} `xml:"keys>key"`
	}
	if err != nil || xml.Unmarshal(raw, &snapshot) != nil {
		return nil, false
	}
	for _, key := range snapshot.Keys {
		found := uninstallKey.FindStringSubmatch(strings.TrimSpace(key.Path))
		if found == nil {
			continue
		}
		user, wow64 := strings.EqualFold(found[1], "HKEY_CURRENT_USER"), found[2] != ""
		id := arp.LocalIdentifier(user, wow64 || strings.EqualFold(strings.TrimSpace(key.View), "Registry32"), found[3])
		if !slices.ContainsFunc(entries, func(existing string) bool { return strings.EqualFold(existing, id) }) {
			entries = append(entries, id)
		}
	}
	return entries, true
}

var uninstallKey = regexp.MustCompile(`(?i)^(HKEY_CURRENT_USER|HKEY_LOCAL_MACHINE)\\SOFTWARE\\(WOW6432Node\\)?Microsoft\\Windows\\CurrentVersion\\Uninstall\\([^\\]+)$`)

// record is the folder with the record of a package, or "" without one. Its name is the
// ID and the version, and Chocolatey wrote that version in more than one way. Two folders
// for one version describe the same install, so the first one is enough.
func (c *ChocolateyDriver) record(ref, version string) string {
	if c.Folder == "" || strings.TrimSpace(version) == "" {
		return ""
	}
	store := filepath.Join(c.Folder, ".chocolatey")
	folders, err := os.ReadDir(store)
	if err != nil {
		return ""
	}
	wantVersion := plainVersion(version)
	for _, folder := range folders {
		name := folder.Name()
		if len(name) > len(ref)+1 && strings.EqualFold(name[:len(ref)+1], ref+".") && plainVersion(name[len(ref)+1:]) == wantVersion {
			return filepath.Join(store, name)
		}
	}
	return ""
}

// plainVersion is version without what two writings of it differ in: zeros before a
// part, parts of zero at the end, letter case and build metadata.
func plainVersion(version string) string {
	version, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(version)), "+")
	numbers, label, _ := strings.Cut(version, "-")
	parts := strings.Split(numbers, ".")
	for i := range parts {
		parts[i] = strings.TrimLeft(parts[i], "0")
	}
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, ".") + "-" + label
}
