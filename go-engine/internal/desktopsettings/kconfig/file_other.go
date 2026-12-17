// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package kconfig

import "os"

// fileOwner reports no owner: a KConfig session exists only on a Unix desktop,
// so the user file is never proven to belong to the user here.
func fileOwner(os.FileInfo) (uint32, bool) { return 0, false }
