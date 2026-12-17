// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package profilepath exposes executables from the managed Nix profile on Unix.
package profilepath

// Result describes executable names added, removed, or occupied by user files.
// Inspect returns the same fields as a preview of the next Sync.
type Result struct {
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Conflicts []string `json:"conflicts"`
}
