// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	flatpakdriver "github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
)

var flatpakApplicationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.[A-Za-z0-9._-]+$`)

// FlatpakAdapter lists applications separately from runtimes so SDK/base
// closures are counted but never presented as user applications.
type FlatpakAdapter struct {
	Runner CommandRunner
}

func (FlatpakAdapter) ID() string { return "flatpak-applications" }

func (adapter FlatpakAdapter) Inventory(ctx context.Context) (AdapterInventory, error) {
	runner := adapter.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	appsOutput, err := runner.Run(ctx, Command{
		Path: "flatpak", Args: []string{"list", "--app", "--columns=application,version,installation"}, MaxOutputBytes: MaxCommandOutputBytes,
	})
	if err != nil {
		return AdapterInventory{}, fmt.Errorf("read installed Flatpak applications: %w", err)
	}
	runtimesOutput, err := runner.Run(ctx, Command{
		Path: "flatpak", Args: []string{"list", "--runtime", "--columns=application"}, MaxOutputBytes: MaxCommandOutputBytes,
	})
	if err != nil {
		return AdapterInventory{}, fmt.Errorf("count installed Flatpak runtimes: %w", err)
	}
	items, err := parseFlatpakApplications(appsOutput)
	if err != nil {
		return AdapterInventory{}, err
	}
	return AdapterInventory{Items: items, Ignored: len(normalizedLines(runtimesOutput))}, nil
}

// parseFlatpakApplications reads "application, version, installation" rows.
// Flatpak drops empty columns at the end of a row, so a row can be shorter. An
// application without a version is an ordinary one whose version is unknown.
func parseFlatpakApplications(output []byte) ([]InventoryItem, error) {
	items := make([]InventoryItem, 0)
	type row struct {
		position     int
		installation string
	}
	kept := make(map[string]row)
	for lineNumber, line := range normalizedLines(output) {
		fields := strings.Split(line, "\t")
		if len(fields) > 3 {
			return nil, fmt.Errorf("invalid Flatpak application inventory row %d has %d fields, want 1 to 3", lineNumber+1, len(fields))
		}
		fields = append(fields, "", "")
		id := strings.TrimSpace(fields[0])
		if !flatpakApplicationID.MatchString(id) {
			return nil, fmt.Errorf("invalid application ID in Flatpak inventory row %d", lineNumber+1)
		}
		item := InventoryItem{
			Source: "flatpak", Kind: EvidencePackage, Ref: id, DisplayName: id,
			Version: strings.TrimSpace(fields[1]), UserFacing: true, Explicit: true,
		}
		installation := strings.TrimSpace(fields[2])
		previous, seen := kept[id]
		switch {
		case !seen:
			kept[id] = row{position: len(items), installation: installation}
			items = append(items, item)
		case flatpakdriver.ReplacesCopy(previous.installation, installation):
			kept[id] = row{position: previous.position, installation: installation}
			items[previous.position] = item
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Ref < items[j].Ref })
	return items, nil
}
