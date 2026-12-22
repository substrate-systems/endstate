// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package bootstrap

import "os"

// isTerminal is only asked on Linux, where it selects how a setup gets root.
func isTerminal(*os.File) bool { return false }
