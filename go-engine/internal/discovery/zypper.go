// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
)

// ZypperAdapter asks the solver for explicit packages, without repository I/O.
type ZypperAdapter struct{ Runner CommandRunner }

func (ZypperAdapter) ID() string { return "zypper-explicit" }

func (a ZypperAdapter) Inventory(ctx context.Context) (AdapterInventory, error) {
	runner := a.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	output, err := runner.Run(ctx, Command{Path: "zypper", Args: []string{"-q", "--terse", "--non-interactive", "--disable-repositories", "--no-refresh", "packages", "--userinstalled"}, MaxOutputBytes: MaxCommandOutputBytes, NamesErrors: true})
	if err != nil && !errors.Is(err, ErrIncomplete) {
		return AdapterInventory{}, err
	}
	// Even XML mode wraps the package table as plain text. Ignore localized
	// headings, but require the table separator and all five fields.
	lines := normalizedLines(output)
	if len(lines) < 2 || strings.Count(lines[1], "+") != 4 || strings.Trim(lines[1], "-+ ") != "" {
		return AdapterInventory{}, fmt.Errorf("unrecognized Zypper package table")
	}
	var rows strings.Builder
	for i, line := range lines[2:] {
		fields := strings.Split(line, "|")
		if len(fields) != 5 || strings.TrimSpace(fields[0]) != "i+" {
			return AdapterInventory{}, fmt.Errorf("unexpected Zypper package row %d", i+1)
		}
		fmt.Fprintf(&rows, "%s\t%s\t%s\n", strings.TrimSpace(fields[2]), strings.TrimSpace(fields[3]), strings.TrimSpace(fields[4]))
	}
	items, ignored, parseErr := parseRPMExplicit([]byte(rows.String()))
	return AdapterInventory{Items: items, Ignored: ignored}, cmp.Or(parseErr, err)
}
