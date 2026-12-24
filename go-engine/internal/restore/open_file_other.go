// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

// fileHeldOpen is false: these systems replace and delete a file that a program holds open.
func fileHeldOpen(error, string) bool { return false }
