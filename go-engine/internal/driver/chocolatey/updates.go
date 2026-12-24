// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// ListUpdates asks Chocolatey which packages its configured sources have in a newer version.
func (c *ChocolateyDriver) ListUpdates(ctx context.Context) (driver.UpdateList, error) {
	if c.resolveErr != nil {
		return driver.UpdateList{}, fmt.Errorf("%w: %w", exec.ErrNotFound, c.resolveErr)
	}
	program := c.Executable
	if program == "" {
		program = executable
	}
	out, code, err := query.Run(ctx, c.ExecCommand(program, "outdated", "--limit-output"))
	if err != nil {
		return driver.UpdateList{}, err
	}
	// With the feature useEnhancedExitCodes, 2 says that there are updates.
	if code != 0 && code != 2 {
		return driver.UpdateList{}, fmt.Errorf("choco outdated ended with exit code %d", code)
	}
	return parseOutdated(out)
}

// parseOutdated reads rows of "id|installed|offered|pinned". Chocolatey writes its messages between
// them, always in English.
func parseOutdated(out string) (driver.UpdateList, error) {
	var list driver.UpdateList
	unknownMessage := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		// Chocolatey goes on without the source, and its packages look as if nobody had them. The
		// second text is that of Chocolatey 1.
		if strings.HasPrefix(line, "Unable to connect to source") || strings.HasPrefix(line, "Error retrieving packages from source") {
			return driver.UpdateList{}, driver.ErrUpdatesUnreachable
		}
		if line == "" || strings.HasPrefix(line, "Id|Version|") {
			continue
		}
		if !strings.Contains(line, "|") {
			unknownMessage = true
			continue
		}
		column := strings.Split(line, "|")
		if len(column) != 4 || column[3] != "true" && column[3] != "false" {
			return driver.UpdateList{}, fmt.Errorf("%w: a row has other columns", driver.ErrUpdatesUnreadable)
		}
		var err error
		if column[1] == column[2] {
			// The same version twice: no source has the package.
			err = list.Skip(driver.NotChecked{Ref: column[0], Reason: driver.UpdateNotOffered})
		} else {
			err = list.Offer(driver.Update{Ref: column[0], Version: column[1], Available: column[2], Held: column[3] == "true"})
		}
		if err != nil {
			return driver.UpdateList{}, err
		}
	}
	// No source has any of the packages, and there is a message: it can be one about a source.
	if unknownMessage && len(list.NotChecked) > 0 && len(list.Updates) == 0 {
		return driver.UpdateList{}, fmt.Errorf("%w: a message and no version", driver.ErrUpdatesUnreadable)
	}
	return list, nil
}
