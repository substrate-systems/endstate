// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package verifier

import (
	"fmt"

	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// CheckCommandExists determines whether the command specified in the entry is
// on the PATH that a new process gets, so also right after an installation.
// Returns a pass result when found and a fail result with "Command not found"
// otherwise.
func CheckCommandExists(entry manifest.VerifyEntry) VerifyResult {
	return checkCommandExists(entry, commandpath.Look)
}

func checkCommandExists(entry manifest.VerifyEntry, look func(string) (string, error)) VerifyResult {
	path, err := look(entry.Command)
	if err == nil {
		return VerifyResult{
			Type:    entry.Type,
			Command: entry.Command,
			Pass:    true,
			Message: fmt.Sprintf("Command exists: %s", path),
		}
	}

	return VerifyResult{
		Type:    entry.Type,
		Command: entry.Command,
		Pass:    false,
		Message: fmt.Sprintf("Command not found: %s", entry.Command),
	}
}
