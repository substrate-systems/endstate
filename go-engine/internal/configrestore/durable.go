// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import "github.com/Artexis10/endstate/go-engine/internal/safepath"

// A step of a restore counts only when the disk has it.
func syncDurableFile(path string) error      { return safepath.SyncFile(path) }
func syncDurableDirectory(path string) error { return safepath.SyncDirectory(path) }
