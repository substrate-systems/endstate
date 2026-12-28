// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var _ driver.InstalledEnumerator = (*ChocolateyDriver)(nil)

// EnumerateInstalled returns every entry in Chocolatey's local package ledger,
// including dependency and meta-packages, with versions as reported and the
// uninstall entries that Chocolatey recorded for each. Chocolatey leaves out a package that it
// cannot read and still succeeds, so its folder names that one.
func (c *ChocolateyDriver) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	packages, err := c.enumerate("")
	for i := range packages {
		pkg := &packages[i]
		pkg.InventoryLocalIdentifiers, pkg.InventoryRelationshipKnown = c.uninstallEntries(pkg.Ref, pkg.Version)
	}
	if len(packages) > 0 {
		folders, _ := c.packages()
		for _, folder := range folders {
			if !slices.ContainsFunc(packages, func(pkg driver.InstalledPackage) bool { return strings.EqualFold(pkg.Ref, folder) }) {
				packages = append(packages, driver.InstalledPackage{Ref: folder, DisplayName: folder, Unreadable: true})
			}
		}
	}
	return packages, err
}

// EnumerateInstalledWithin satisfies driver.TimedEnumerator.
func (c *ChocolateyDriver) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	limited := *c
	limited.ExecCommand = query.Within(ctx, c.ExecCommand)
	return limited.EnumerateInstalled()
}

func (c *ChocolateyDriver) enumerate(filter string) ([]driver.InstalledPackage, error) {
	major, err := c.majorVersion()
	if err != nil {
		return nil, err
	}

	args := []string{"list"}
	if filter != "" {
		args = append(args, filter)
	}
	if major < 2 {
		args = append(args, "--local-only")
	}
	if filter != "" {
		args = append(args, "--exact")
	}
	args = append(args, "--limit-output")

	result, err := c.run(args...)
	if err != nil {
		return nil, err
	}
	// Enhanced exit code 2 means the local query returned no results.
	if result.exitCode == 2 {
		return []driver.InstalledPackage{}, nil
	}
	if result.exitCode != 0 {
		return nil, fmt.Errorf("chocolatey local package listing failed with exit code %d", result.exitCode)
	}
	return parseLimitOutput(result.stdout), nil
}

// majorVersion takes the version from the package that Chocolatey has of itself, and starts the program only
// without a clear answer there. An older one would list what its sources offer, so that one says it itself.
// A version of 2 or later holds for the whole run: an update does not take it below 2.
func (c *ChocolateyDriver) majorVersion() (int, error) {
	if c.major != nil && c.major.Load() >= 2 {
		return int(c.major.Load()), nil
	}
	major, err := c.readMajorVersion()
	if err == nil && major >= 2 && c.major != nil {
		c.major.Store(int32(major))
	}
	return major, err
}

func (c *ChocolateyDriver) readMajorVersion() (int, error) {
	if inFolder(c.Folder, c.Executable) {
		var version string
		if own, err := c.state("chocolatey"); err == nil {
			version = own.Versions[0]
		} else {
			version = versionInPackage(filepath.Join(c.Folder, "lib", "chocolatey", "chocolatey.nupkg"))
		}
		if major, err := majorOf(version); err == nil && major >= 2 {
			return major, nil
		}
	}
	result, err := c.run("--version")
	if err != nil {
		return 0, err
	}
	if result.exitCode != 0 {
		return 0, fmt.Errorf("chocolatey version check failed with exit code %d", result.exitCode)
	}
	return majorOf(result.stdout)
}

// versionInPackage reads the version from the package file. The installer of Chocolatey can leave only that
// file of its own package, without the description beside it.
func versionInPackage(file string) string {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return ""
	}
	defer archive.Close()
	description, err := archive.Open("chocolatey.nuspec")
	if err != nil {
		return ""
	}
	defer description.Close()
	var own struct {
		Version string `xml:"metadata>version"`
	}
	if xml.NewDecoder(io.LimitReader(description, 1<<20)).Decode(&own) != nil {
		return ""
	}
	return own.Version
}

func majorOf(version string) (int, error) {
	text, _, _ := strings.Cut(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(version)), "v"), ".")
	major, err := strconv.Atoi(text)
	if err != nil || major < 1 {
		return 0, fmt.Errorf("chocolatey returned an unusable version %q", strings.TrimSpace(version))
	}
	return major, nil
}

// inFolder says that program is the one of folder, and not of another Chocolatey.
func inFolder(folder, program string) bool {
	if folder == "" || program == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(folder), filepath.Clean(chocolateyFolder("", program)))
}

func parseLimitOutput(output string) []driver.InstalledPackage {
	packages := make([]driver.InstalledPackage, 0)
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		ref, version, found := strings.Cut(line, "|")
		ref = strings.TrimSpace(ref)
		version = strings.TrimSpace(version)
		if !found || ref == "" || strings.Contains(version, "|") || line == "Id|Version" { // the person can switch on the row of headings
			continue
		}
		packages = append(packages, driver.InstalledPackage{
			Ref:         ref,
			DisplayName: ref,
			Version:     version,
		})
	}

	sort.SliceStable(packages, func(i, j int) bool {
		left, right := strings.ToLower(packages[i].Ref), strings.ToLower(packages[j].Ref)
		if left != right {
			return left < right
		}
		if packages[i].Version != packages[j].Version {
			return packages[i].Version < packages[j].Version
		}
		return packages[i].Ref < packages[j].Ref
	})
	return packages
}
